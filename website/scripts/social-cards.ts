// Renders the homepage Open Graph card (public/og.png), per-page docs social
// cards (public/social/*.png), and PNG app icons (favicon-64.png,
// apple-touch-icon.png) using the bundled Geist fonts and headless Chromium
// over loopback. Run via `just social-cards`.

import { createServer } from 'node:http';
import { mkdir, readFile, rm } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { nav, pages, socialCardPath } from '../content.manifest';
import { site } from '../lib/site';
import { shoot, type Shot } from './shoot';

const websiteDir = join(import.meta.dirname, '..');
const publicDir = join(websiteDir, 'public');
const socialDir = join(publicDir, 'social');

function escapeHtml(s: string): string {
  return s
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;');
}

function sectionForSlug(slug: string): string {
  if (slug === 'index') return 'Documentation';
  let current = 'Documentation';
  for (const item of nav) {
    if (typeof item === 'object' && 'separator' in item) {
      current = item.separator;
    } else if (item === slug) {
      return current;
    }
  }
  return 'Documentation';
}

async function fontFaceCss(): Promise<string> {
  const sans = (
    await readFile(join(websiteDir, 'node_modules', '@fontsource-variable', 'geist', 'files', 'geist-latin-wght-normal.woff2'))
  ).toString('base64');
  const mono = (
    await readFile(join(websiteDir, 'node_modules', '@fontsource-variable', 'geist-mono', 'files', 'geist-mono-latin-wght-normal.woff2'))
  ).toString('base64');
  return `
    @font-face { font-family: "Geist"; src: url("data:font/woff2;base64,${sans}") format("woff2"); font-weight: 100 900; font-display: block; }
    @font-face { font-family: "Geist Mono"; src: url("data:font/woff2;base64,${mono}") format("woff2"); font-weight: 100 900; font-display: block; }
  `;
}

const markSvg = (size: number) => `
<svg viewBox="0 0 32 32" width="${size}" height="${size}" xmlns="http://www.w3.org/2000/svg">
  <rect width="32" height="32" rx="7" fill="#211e18"/>
  <rect x="0.75" y="0.75" width="30.5" height="30.5" rx="6.25" fill="none" stroke="#514b3e" stroke-width="1.5"/>
  <path d="M7 10H10L13 16L16 10V16L13 22Z" fill="#f2f2f2"/>
  <path d="M16 10L19 16L22 10H25L19 22L16 16Z" fill="#e0ab3a"/>
</svg>`;

function renderHomeCard(fonts: string, version: string): string {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<style>
${fonts}
* { box-sizing: border-box; margin: 0; padding: 0; }
body {
  width: 1200px;
  height: 630px;
  background: #191713;
  color: #eee8dd;
  font-family: "Geist", system-ui, sans-serif;
  padding: 56px 64px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  -webkit-font-smoothing: antialiased;
}
.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 14px;
  font-size: 28px;
  font-weight: 600;
  letter-spacing: -0.02em;
}
.ver {
  font-family: "Geist Mono", monospace;
  font-size: 18px;
  font-weight: 500;
  color: #c9c1b3;
  background: #211e18;
  border: 1px solid #514b3e;
  border-radius: 8px;
  padding: 6px 14px;
}
.mid {
  display: grid;
  grid-template-columns: 540px 1fr;
  gap: 44px;
  align-items: center;
}
h1 {
  font-size: 58px;
  line-height: 1.04;
  font-weight: 600;
  letter-spacing: -0.04em;
  color: #eee8dd;
}
.sub {
  margin-top: 22px;
  font-size: 22px;
  line-height: 1.45;
  color: #c9c1b3;
}
.diagram {
  display: grid;
  grid-template-columns: 112px 1fr 196px;
  align-items: center;
  padding: 24px 20px;
  border-radius: 16px;
  border: 1px solid #39352c;
  background: #211e18;
  min-height: 296px;
}
.rail {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 28px;
}
.actor {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 16px 10px;
  border-radius: 10px;
  border: 1px solid #514b3e;
  background: #161410;
  font-size: 16px;
  font-weight: 500;
}
.actor.apply { border-color: #e0ab3a; }
.lanes {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 54px;
  padding: 0 8px;
}
.lane {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  font-size: 15px;
  color: #c9c1b3;
  text-align: center;
}
.lane.apply { color: #e0ab3a; font-weight: 500; }
.server {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 20px 16px;
  border-radius: 12px;
  border: 1px solid #514b3e;
  background: #161410;
}
.srv-head {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 16px;
  font-weight: 600;
}
.srv-rows {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding-top: 12px;
  border-top: 1px solid #39352c;
  font-size: 15px;
  color: #c9c1b3;
}
.creds {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: #eee8dd;
  font-weight: 500;
}
.foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-top: 20px;
  border-top: 1px solid #39352c;
  font-family: "Geist Mono", monospace;
  font-size: 18px;
  color: #ada594;
}
.accent { color: #e0ab3a; }
</style>
</head>
<body>
  <div class="top">
    <div class="brand">${markSvg(40)}<span>Writ</span></div>
    <div class="ver">${escapeHtml(version)}</div>
  </div>
  <div class="mid">
    <div>
      <h1>Run OpenTofu on your own server</h1>
      <p class="sub">Review changes in GitHub or GitLab without giving CI cloud credentials. After merge, a teammate signs in to apply.</p>
    </div>
    <div class="diagram">
      <div class="rail">
        <div class="actor">
          <svg width="22" height="22" viewBox="0 0 20 20" fill="none" stroke="#c9c1b3" stroke-width="1.6">
            <circle cx="6" cy="5" r="2"/><circle cx="6" cy="15" r="2"/><circle cx="14" cy="8" r="2"/>
            <path d="M6 7v6M14 10c0 2.5-2 3-8 3"/>
          </svg>
          <span>CI</span>
        </div>
        <div class="actor apply">
          <svg width="22" height="22" viewBox="0 0 20 20" fill="none" stroke="#e0ab3a" stroke-width="1.6">
            <circle cx="10" cy="6.5" r="3"/>
            <path d="M4.5 16.5c.8-3 2.8-4.5 5.5-4.5s4.7 1.5 5.5 4.5" stroke-linecap="round"/>
          </svg>
          <span>Teammate</span>
        </div>
      </div>
      <div class="lanes">
        <div class="lane">
          <span>Sends commit ID</span>
          <svg width="100%" height="12" viewBox="0 0 120 12" fill="none" preserveAspectRatio="none">
            <path d="M0 6h112" stroke="#968a77" stroke-width="1.8"/>
            <path d="M107 2l6 4-6 4" stroke="#968a77" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
          </svg>
        </div>
        <div class="lane apply">
          <span>Starts apply</span>
          <svg width="100%" height="12" viewBox="0 0 120 12" fill="none" preserveAspectRatio="none">
            <path d="M0 6h112" stroke="#e0ab3a" stroke-width="1.8"/>
            <path d="M107 2l6 4-6 4" stroke="#e0ab3a" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
          </svg>
        </div>
      </div>
      <div class="server">
        <div class="srv-head">${markSvg(24)}<span>Your Writ server</span></div>
        <div class="srv-rows">
          <span>Runs OpenTofu</span>
          <span class="creds">
            <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="#e0ab3a" stroke-width="1.6">
              <circle cx="7" cy="10" r="3.5"/>
              <path d="M10.5 10h7M15 10v2.5M17.5 10v2" stroke-linecap="round"/>
            </svg>
            <span>Cloud credentials</span>
          </span>
        </div>
      </div>
    </div>
  </div>
  <div class="foot">
    <span>writ.mrkaran.dev</span>
    <span><span class="accent">Apache 2.0</span> · Single Go binary · OpenTofu 1.13.9</span>
  </div>
</body>
</html>`;
}

function renderDocCard(fonts: string, version: string, section: string, title: string, description: string, routePath: string): string {
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<style>
${fonts}
* { box-sizing: border-box; margin: 0; padding: 0; }
body {
  width: 1200px;
  height: 630px;
  background: #191713;
  color: #eee8dd;
  font-family: "Geist", system-ui, sans-serif;
  padding: 56px 68px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  border-top: 6px solid #e0ab3a;
  -webkit-font-smoothing: antialiased;
}
.top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 14px;
  font-size: 26px;
  font-weight: 600;
  letter-spacing: -0.02em;
}
.sep { color: #514b3e; font-weight: 400; }
.section {
  font-size: 20px;
  font-weight: 500;
  color: #e0ab3a;
}
.ver {
  font-family: "Geist Mono", monospace;
  font-size: 18px;
  color: #c9c1b3;
  background: #211e18;
  border: 1px solid #514b3e;
  border-radius: 8px;
  padding: 6px 14px;
}
.main {
  max-width: 980px;
}
h1 {
  font-size: 64px;
  line-height: 1.08;
  font-weight: 600;
  letter-spacing: -0.035em;
  color: #eee8dd;
}
.desc {
  margin-top: 24px;
  font-size: 28px;
  line-height: 1.45;
  color: #c9c1b3;
}
.foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-top: 20px;
  border-top: 1px solid #39352c;
  font-family: "Geist Mono", monospace;
  font-size: 18px;
  color: #ada594;
}
</style>
</head>
<body>
  <div class="top">
    <div class="brand">
      ${markSvg(38)}
      <span>Writ</span>
      <span class="sep">/</span>
      <span class="section">${escapeHtml(section)}</span>
    </div>
    <div class="ver">${escapeHtml(version)}</div>
  </div>
  <div class="main">
    <h1>${escapeHtml(title)}</h1>
    <p class="desc">${escapeHtml(description)}</p>
  </div>
  <div class="foot">
    <span>writ.mrkaran.dev${escapeHtml(routePath)}</span>
    <span>Run OpenTofu on your own server</span>
  </div>
</body>
</html>`;
}

function renderIcon(size: number, radius: number): string {
  return `<!doctype html>
<html>
<head><meta charset="utf-8" /><style>
* { margin: 0; padding: 0; }
html, body { width: ${size}px; height: ${size}px; background: transparent; overflow: hidden; }
svg { display: block; width: ${size}px; height: ${size}px; }
</style></head>
<body>
<svg viewBox="0 0 32 32" width="${size}" height="${size}" xmlns="http://www.w3.org/2000/svg">
  <rect width="32" height="32" rx="${radius}" fill="#211e18"/>
  <rect x="0.75" y="0.75" width="30.5" height="30.5" rx="${Math.max(0, radius - 0.75)}" fill="none" stroke="#514b3e" stroke-width="1.5"/>
  <path d="M7 10H10L13 16L16 10V16L13 22Z" fill="#f2f2f2"/>
  <path d="M16 10L19 16L22 10H25L19 22L16 16Z" fill="#e0ab3a"/>
</svg>
</body>
</html>`;
}

const landingData = JSON.parse(await readFile(join(websiteDir, 'content', 'landing.json'), 'utf8')) as { version?: string };
const version = landingData.version ?? site.version;
const fonts = await fontFaceCss();

const routes = new Map<string, string>();
routes.set('/og', renderHomeCard(fonts, version));
routes.set('/favicon-64', renderIcon(64, 7));
routes.set('/apple-touch-icon', renderIcon(180, 0));

await rm(socialDir, { recursive: true, force: true });
await mkdir(socialDir, { recursive: true });

const shots: Shot[] = [
  { url: '/og', out: join(publicDir, 'og.png'), width: 1200, height: 630, dpr: 1, scheme: 'dark' },
  { url: '/favicon-64', out: join(publicDir, 'favicon-64.png'), width: 64, height: 64, dpr: 1, scheme: 'dark' },
  { url: '/apple-touch-icon', out: join(publicDir, 'apple-touch-icon.png'), width: 180, height: 180, dpr: 1, scheme: 'dark' },
];

for (const page of pages) {
  const relCard = socialCardPath(page.slug).replace(/^\//, '');
  const outPath = join(publicDir, relCard);
  await mkdir(dirname(outPath), { recursive: true });
  const key = `/doc/${page.slug}`;
  const routePath = page.slug === 'index' ? '/docs' : `/docs/${page.slug}`;
  routes.set(key, renderDocCard(fonts, version, sectionForSlug(page.slug), page.title, page.description, routePath));
  shots.push({ url: key, out: outPath, width: 1200, height: 630, dpr: 1, scheme: 'dark' });
}

const server = createServer((req, res) => {
  const pathname = new URL(req.url ?? '/', 'http://127.0.0.1').pathname;
  const html = routes.get(pathname);
  if (!html) {
    res.writeHead(404).end('Not found');
    return;
  }
  res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' }).end(html);
});

await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
const addr = server.address();
if (!addr || typeof addr === 'string') throw new Error('social-cards: server failed to bind');

try {
  const base = `http://127.0.0.1:${addr.port}`;
  await shoot(shots.map((s) => ({ ...s, url: `${base}${s.url}` })));
  console.log(`social-cards: generated og.png, favicon-64.png, apple-touch-icon.png, and ${pages.length} docs social cards`);
} finally {
  server.close();
}
