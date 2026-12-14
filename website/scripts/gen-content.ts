// Cuts the repository's Markdown into the pages content.manifest.ts lists and
// writes them to content/docs (for Fumadocs) and public/ (plain Markdown and
// llms.txt, for agents). Both outputs are git-ignored: docs/ stays the only
// copy of the text. A selector that no longer matches its source fails the
// build, so the site cannot drift from the docs without someone noticing.

import { spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { dirname, join, posix } from 'node:path';
import { fileRoutes, nav, pages, redirects, routeOf, socialCardPath, type NavEntry, type Page, type Part } from '../content.manifest';
import { canonicalUrl, repoUrl, site } from '../lib/site';

const websiteDir = join(import.meta.dirname, '..');
const repoDir = join(websiteDir, '..');
const contentDir = join(websiteDir, 'content', 'docs');
const rawDir = join(websiteDir, 'public', 'raw');
const redirectDir = join(websiteDir, 'public', 'docs');

interface Block {
  text: string;
  /** Heading level, or 0 when the block is not a heading. */
  level: number;
}

const sources = new Map<string, Block[]>();

async function blocksOf(file: string): Promise<Block[]> {
  const cached = sources.get(file);
  if (cached) return cached;
  const blocks = splitBlocks(await readFile(join(repoDir, file), 'utf8'));
  sources.set(file, blocks);
  return blocks;
}

/** Splits Markdown on blank lines, keeping each code fence whole. */
function splitBlocks(markdown: string): Block[] {
  const blocks: Block[] = [];
  let current: string[] = [];
  let fence: string | null = null;
  const flush = () => {
    if (current.length === 0) return;
    const text = current.join('\n');
    const heading = fence === null ? /^(#{1,6}) /.exec(text) : null;
    blocks.push({ text, level: heading && current.length === 1 ? heading[1].length : 0 });
    current = [];
  };
  for (const line of markdown.split('\n')) {
    const marker = /^\s*(`{3,}|~{3,})/.exec(line);
    if (fence !== null) {
      current.push(line);
      if (marker && marker[1].startsWith(fence)) {
        fence = null;
        flush();
      }
      continue;
    }
    if (marker) {
      // A fence directly under a list item stays in that item's block.
      fence = marker[1];
      current.push(line);
      continue;
    }
    if (line.trim() === '') {
      flush();
      continue;
    }
    if (/^#{1,6} /.test(line)) flush();
    current.push(line);
    if (/^#{1,6} /.test(line)) flush();
  }
  flush();
  return blocks;
}

function fail(page: Page, message: string): never {
  throw new Error(`content.manifest.ts, page "${page.slug}": ${message}`);
}

function headingText(block: Block): string {
  return block.text.replace(/^#+ /, '');
}

/** Moves every heading so that the shallowest one in the part sits at `top`. */
function relevel(blocks: Block[], top: number): Block[] {
  const levels = blocks.filter((b) => b.level > 0).map((b) => b.level);
  if (levels.length === 0) return blocks;
  const shift = top - Math.min(...levels);
  return blocks.map((b) =>
    b.level === 0 ? b : { level: b.level + shift, text: `${'#'.repeat(b.level + shift)} ${headingText(b)}` },
  );
}

async function select(page: Page, part: Part): Promise<Block[]> {
  if ('heading' in part) return [{ text: `## ${part.heading}`, level: 2 }];
  const blocks = await blocksOf(part.file);

  if ('whole' in part) {
    return blocks.filter((b) => b.level !== 1);
  }
  if ('intro' in part) {
    const start = blocks.findIndex((b) => b.level === 1) + 1;
    const end = blocks.findIndex((b, i) => i >= start && b.level > 0);
    return blocks.slice(start, end === -1 ? undefined : end);
  }
  if ('section' in part) {
    const at = blocks.findIndex((b) => b.level > 0 && headingText(b) === part.section);
    if (at === -1) fail(page, `${part.file} has no heading "${part.section}"`);
    const level = blocks[at].level;
    const end = blocks.findIndex((b, i) => i > at && b.level > 0 && b.level <= level);
    const body = blocks.slice(at + 1, end === -1 ? undefined : end);
    if (part.keepHeading) return relevel([blocks[at], ...body], 2);
    return relevel(body, 2);
  }
  if ('block' in part) {
    const at = blocks.findIndex((b) => b.text.startsWith(part.block));
    if (at === -1) fail(page, `${part.file} has no block starting with "${part.block}"`);
    return blocks.slice(at, at + (part.count ?? 1));
  }
  if ('table' in part) {
    const table = blocks.find((b) => b.text.startsWith(part.table));
    if (!table) fail(page, `${part.file} has no table starting with "${part.table}"`);
    const [header, rule, ...rows] = table.text.split('\n');
    const kept = part.rows.map((prefix) => {
      const row = rows.find((r) => r.startsWith(prefix));
      if (!row) fail(page, `the table "${part.table}" in ${part.file} has no row starting with "${prefix}"`);
      return row;
    });
    return [{ text: [header, rule, ...kept].join('\n'), level: 0 }];
  }
  for (const block of blocks) {
    const line = block.text.split('\n').find((l) => l.startsWith(`- ${part.item}`));
    if (line) return [{ text: line.slice(2), level: 0 }];
  }
  return fail(page, `${part.file} has no list item starting with "${part.item}"`);
}

/** Names a language for a fence that has none, so the site can highlight it. */
function fenceLanguage(code: string): string {
  const lines = code.split('\n').map((l) => l.trim());
  const first = lines.find((l) => l !== '') ?? '';
  if (lines.some((l) => l.startsWith('$ '))) return 'console';
  if (/^(error|warning)\[|^Plan[: ]|^ok: |^[+>~-] |^\+\/- |^-\/\+ |^ADDR\s/.test(first)) return 'console';
  if (/^(writ|just|mkdir|cp|cd|export|go|tofu|jq) /.test(first)) return 'sh';
  return 'text';
}

function tagFence(block: Block): Block {
  const match = /^(\s*)(`{3,}|~{3,})([^\n]*)\n([\s\S]*)\n\s*\2\s*$/.exec(block.text);
  if (!match) return block;
  const [, indent, fence, info, code] = match;
  if (info.trim() !== '') return block;
  return { ...block, text: `${indent}${fence}${fenceLanguage(code)}\n${code}\n${indent}${fence}` };
}

/** Rewrites a relative link so it lands on the site page, or in the repository. */
function rewriteLinks(page: Page, text: string, sourceFile: string): string {
  return text.replace(/\]\(([^)\s]+)\)/g, (whole, target: string) => {
    if (/^[a-z]+:/.test(target)) return whole;
    const [path, anchor] = target.split('#');
    const file = path === '' ? sourceFile : posix.normalize(posix.join(dirname(sourceFile), path));
    if (file.startsWith('..')) fail(page, `link "${target}" in ${sourceFile} leaves the repository`);
    const keyed = anchor ? fileRoutes[`${file}#${anchor}`] : undefined;
    if (keyed) return `](${keyed})`;
    const route = fileRoutes[file];
    if (route) return `](${route}${anchor ? `#${anchor}` : ''})`;
    if (file === sourceFile) fail(page, `anchor "${target}" in ${sourceFile} has no route in fileRoutes`);
    return `](${repoUrl(file)})`;
  });
}

async function render(page: Page): Promise<{ body: string; files: string[] }> {
  const out: string[] = [];
  const files: string[] = [];
  for (const part of page.parts) {
    const blocks = await select(page, part);
    const file = 'file' in part ? part.file : null;
    if (file && !files.includes(file)) files.push(file);
    for (const block of blocks) {
      const tagged = tagFence(block);
      const isFence = /^\s*(`{3,}|~{3,})/.test(tagged.text);
      out.push(isFence || !file ? tagged.text : rewriteLinks(page, tagged.text, file));
    }
  }
  return { body: out.join('\n\n') + '\n', files };
}

function frontMatter(page: Page, files: string[]): string {
  const quote = (s: string) => JSON.stringify(s);
  return [
    '---',
    `title: ${quote(page.title)}`,
    `description: ${quote(page.description)}`,
    `sources: [${files.map(quote).join(', ')}]`,
    '---',
    '',
  ].join('\n');
}

function metaFor(entries: NavEntry[]): { root: object; folders: Map<string, object> } {
  const folders = new Map<string, object>();
  const list = entries.map((entry) => {
    if (typeof entry === 'string') return entry;
    if ('separator' in entry) return `---${entry.separator}---`;
    folders.set(entry.folder, { title: entry.title, pages: entry.pages });
    return entry.folder;
  });
  return { root: { title: 'Docs', pages: list }, folders };
}

async function write(path: string, text: string): Promise<void> {
  await mkdir(dirname(path), { recursive: true });
  await writeFile(path, text);
}

// These directories hold only what this script writes, so stale pages are
// cleared before each run.
await rm(contentDir, { recursive: true, force: true });
await rm(rawDir, { recursive: true, force: true });
await rm(redirectDir, { recursive: true, force: true });

const llms: string[] = [
  `# ${site.name}`,
  '',
  `> ${site.description}`,
  '',
  'Every page of the documentation is also served as plain Markdown at the URLs below.',
  '',
  '## Docs',
  '',
];

for (const page of pages) {
  const { body, files } = await render(page);
  await write(join(contentDir, `${page.slug}.md`), frontMatter(page, files) + '\n' + body);
  const rawPath = `/raw/${page.slug.replace(/\/index$/, '')}.md`;
  await write(join(websiteDir, 'public', rawPath), `# ${page.title}\n\n${body}`);
  llms.push(`- [${page.title}](${rawPath}): ${page.description} (page: ${routeOf(page.slug)})`);
}

const meta = metaFor(nav);
await write(join(contentDir, 'meta.json'), JSON.stringify(meta.root, null, 2) + '\n');
for (const [folder, value] of meta.folders) {
  await write(join(contentDir, folder, 'meta.json'), JSON.stringify(value, null, 2) + '\n');
}
await write(join(websiteDir, 'public', 'llms.txt'), llms.join('\n') + '\n');

// The site is a static export with no server to answer a redirect, so each
// old URL is a small page that moves the reader on, keeping any #anchor.
const escape = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;');
for (const { from, to } of redirects) {
  const target = pages.find((p) => p.slug === to);
  if (!target) throw new Error(`content.manifest.ts, redirect "${from}": no page with slug "${to}"`);
  if (pages.some((p) => p.slug === from)) throw new Error(`content.manifest.ts, redirect "${from}": a page has that slug`);
  const href = `${routeOf(to)}/`;
  const html = [
    '<!doctype html>',
    '<html lang="en">',
    '<meta charset="utf-8">',
    `<title>${escape(target.title)}</title>`,
    `<link rel="canonical" href="${escape(href)}">`,
    `<meta name="robots" content="noindex">`,
    `<meta http-equiv="refresh" content="0; url=${escape(href)}">`,
    `<script>location.replace(${JSON.stringify(href)} + location.hash)</script>`,
    `<p>This page moved to <a href="${escape(href)}">${escape(target.title)}</a>.</p>`,
    '</html>',
  ].join('\n');
  await write(join(redirectDir, from, 'index.html'), html + '\n');
}

// What the landing page shows of the docs. Every list and every terminal
// output on it is cut from the same Markdown as the docs, so the page cannot
// state a gap or show an output that the repository does not.
async function listAt(file: string, start: string): Promise<string[]> {
  const block = (await blocksOf(file)).find((b) => b.text.startsWith(start));
  if (!block) throw new Error(`gen-content: ${file} has no list starting with "${start}"`);
  return block.text.split('\n').map((line) => line.replace(/^- /, ''));
}

/** The body of the code fence that holds a line starting with `line`, without its fence lines and indent. */
async function fenceWith(file: string, line: string): Promise<string> {
  const block = (await blocksOf(file)).find(
    (b) => /^\s*(`{3,}|~{3,})/.test(b.text) && b.text.split('\n').some((l) => l.trimStart().startsWith(line)),
  );
  if (!block) throw new Error(`gen-content: ${file} has no code fence with a line starting with "${line}"`);
  const lines = block.text.split('\n');
  const indent = /^\s*/.exec(lines[0])?.[0].length ?? 0;
  return lines
    .slice(1, -1)
    .map((l) => l.slice(indent))
    .join('\n');
}

/** A list item's bold lead and the first sentence after it, which states the limit. */
function leadAndFirst(item: string): { lead: string; text: string } {
  const m = /^\*\*(.+?)\*\* (.+)$/.exec(item);
  if (!m) throw new Error(`gen-content: the README's list item "${item.slice(0, 40)}" has no bold lead`);
  return { lead: m[1], text: m[2].split(/(?<=\.) +(?=[A-Z`])/)[0] };
}

/**
 * The lines of a transcript from the first that starts with `from` to the
 * first after it that starts with `to`, without the lines that `drop` matches.
 */
function cut(text: string, from: string, to: string, drop: RegExp): string {
  const lines = text.split('\n');
  const start = lines.findIndex((l) => l.startsWith(from));
  const end = lines.findIndex((l, i) => i > start && l.startsWith(to));
  if (start === -1 || end === -1) throw new Error(`gen-content: no lines from "${from}" to "${to}"`);
  return lines
    .slice(start, end + 1)
    .filter((l) => !drop.test(l))
    .join('\n');
}

function latestVersion(): string {
  const r = spawnSync('git', ['describe', '--tags', '--abbrev=0'], { cwd: repoDir, encoding: 'utf8' });
  const tag = r.status === 0 ? r.stdout.trim() : '';
  return tag || site.version;
}

/** Extracts the three local setup commands directly from docs/get-started/quick-start.md. */
async function extractSetupCommands(): Promise<string> {
  const installFence = await fenceWith('docs/get-started/quick-start.md', 'curl -fsSL ');
  const devFence = await fenceWith('docs/get-started/quick-start.md', '$ writ serve --dev');
  const installLines = installFence.split('\n').slice(0, 2).map((l) => l.trim());
  const devLine = devFence.split('\n')[0]?.replace(/^\$\s*/, '').trim() ?? '';
  if (
    installLines.length !== 2 ||
    !installLines[0].startsWith('curl -fsSL ') ||
    !installLines[1].startsWith('export PATH=') ||
    devLine !== 'writ serve --dev'
  ) {
    throw new Error('gen-content: quick-start.md setup commands changed shape; check install/dev fences');
  }
  return [...installLines, devLine].join('\n');
}

/** Extracts the masked plan text snippet from docs/server/secrets.md and verifies no raw canary leaks. */
async function extractMaskedOutput(): Promise<string> {
  const blocks = (await blocksOf('docs/server/secrets.md')).filter(
    (b) => /^\s*(`{3,}|~{3,})/.test(b.text) && b.text.split('\n').some((l) => l.trim() === '- api_key = "(sensitive)"'),
  );
  if (blocks.length !== 1) {
    throw new Error(`gen-content: expected exactly 1 masked fence in docs/server/secrets.md, found ${blocks.length}`);
  }
  const lines = blocks[0].text.split('\n');
  const indent = /^\s*/.exec(lines[0])?.[0].length ?? 0;
  const body = lines
    .slice(1, -1)
    .map((l) => l.slice(indent))
    .join('\n');
  if (body.includes('sk-canary') || !body.includes('(sensitive)')) {
    throw new Error('gen-content: maskedOutput failed secret-safety check');
  }
  return body;
}

// The landing page links where the README does.
const landingPage: Page = { slug: 'landing', title: '', description: '', parts: [] };
const landing = {
  version: latestVersion(),
  setupCommands: await extractSetupCommands(),
  limits: (await listAt('README.md', '- **OpenTofu only.**')).map((item) => leadAndFirst(rewriteLinks(landingPage, item, 'README.md'))),
  build: await fenceWith('docs/get-started/quick-start.md', 'curl -fsSL '),
  serveDev: await fenceWith('docs/get-started/quick-start.md', '$ writ serve --dev'),
  heroPlan: await fenceWith('docs/get-started/quick-start.md', 'OpenTofu 1.13.9 plan of app@prod'),
  heroApply: await fenceWith('docs/concepts/how-writ-works.md', 'OpenTofu apply of app@prod'),
  policyDeny: cut(await fenceWith('docs/policies/write-a-policy.md', 'deny: [examples]'), '  deny:', '  warn:', /(?!)/),
  policyFullPlan: await fenceWith('docs/policies/write-a-policy.md', 'deny: [examples]'),
  maskedOutput: await extractMaskedOutput(),
  sources: {
    heroPlan: 'Plan excerpt from TestTofuApproveApply with a local GitLab stand-in, 2026-11-16.',
    heroApply: 'Apply excerpt from TestTofuApproveApply with a local GitLab stand-in, 2026-11-16.',
    policyFullPlan: 'Plan excerpt from TestTofuPlanByCommit, 2026-11-15.',
    maskedOutput: 'Plan excerpt from TestPlanTextHidesWhatTheDocumentHides, 2026-12-10.',
  },
  githubForge: await fenceWith('docs/server/repositories.md', 'forge "github" {'),
  audit: cut(await fenceWith('docs/use/audit-log.md', '$ writ audit --remote --limit 2'), '$ writ audit --remote --limit 2', '2026-11-19T15:54:09Z  root (dev)  read  app@dev', /(?!)/),
  serverConfig: [
    cut(await fenceWith('docs/server/aws-credentials.md', 'env "prod" {'), 'env "prod" {', '}', /(?!)/),
  ].join('\n'),
};
await write(join(websiteDir, 'content', 'landing.json'), JSON.stringify(landing, null, 2) + '\n');

// SEO artifacts: sitemap.xml, robots.txt, and site.webmanifest.
const sitemapUrls = [canonicalUrl('/'), ...pages.map((p) => canonicalUrl(routeOf(p.slug)))];
const sitemapXml = [
  '<?xml version="1.0" encoding="UTF-8"?>',
  '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">',
  ...sitemapUrls.map((u) => `  <url><loc>${escape(u)}</loc></url>`),
  '</urlset>',
  '',
].join('\n');
await write(join(websiteDir, 'public', 'sitemap.xml'), sitemapXml);

const robotsTxt = [`User-agent: *`, `Allow: /`, ``, `Sitemap: ${site.url}/sitemap.xml`, ``].join('\n');
await write(join(websiteDir, 'public', 'robots.txt'), robotsTxt);

const manifest = {
  name: `${site.name} · ${site.tagline}`,
  short_name: site.name,
  description: site.description,
  start_url: '/',
  display: 'standalone',
  background_color: '#191713',
  theme_color: '#191713',
  icons: [
    { src: '/favicon-64.png', sizes: '64x64', type: 'image/png' },
    { src: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png' },
  ],
};
await write(join(websiteDir, 'public', 'site.webmanifest'), JSON.stringify(manifest, null, 2) + '\n');

// Verify homepage OG card, icons, and every per-page docs social card exist.
if (process.env.WRIT_SKIP_SOCIAL_CHECK !== '1') {
  const required = ['/og.png', '/favicon-64.png', '/apple-touch-icon.png', ...pages.map((p) => socialCardPath(p.slug))];
  const missingCards = required.filter((rel) => !existsSync(join(websiteDir, 'public', rel.replace(/^\//, ''))));
  if (missingCards.length > 0) {
    throw new Error(
      `gen-content: missing ${missingCards.length} social/icon asset(s) (run \`just social-cards\`): ${missingCards.slice(0, 5).join(', ')}`,
    );
  }
}

// The site serves release/install.sh at /install.sh with the release key
// stamped in and no version, so the one command always installs the latest
// release and checks its signature.
const installScript = await readFile(join(repoDir, 'release', 'install.sh'), 'utf8');
const releaseKey = (await readFile(join(repoDir, 'release', 'minisign.pub'), 'utf8')).trim().split('\n').at(-1) ?? '';
if (!installScript.includes('"@WRIT_MINISIGN_PUBKEY@"') || !/^[A-Za-z0-9+/=]+$/.test(releaseKey)) {
  throw new Error('gen-content: cannot stamp the release key into release/install.sh');
}
await write(join(websiteDir, 'public', 'install.sh'), installScript.replace('"@WRIT_MINISIGN_PUBKEY@"', `"${releaseKey}"`));

console.log(`gen-content: wrote ${pages.length} pages from ${sources.size} source files and ${redirects.length} redirects`);
