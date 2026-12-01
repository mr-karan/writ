// Shoots the control UI pages the launch video shows, from the showcase
// test of internal/ui at HEAD, into website/video/shots/ as WebP files.
//
// It works like scripts/ui-shots.ts: it copies HEAD into a scratch
// directory, gives the showcase's demo data the names the landing page
// uses (alice, bob, infra, billing, dns), builds the showcase test, serves
// it on loopback, and shoots each page at 1280 CSS pixels wide and twice
// the density. Run it as `bun capture.ts` inside the nix shell the README
// names. It reaches only loopback.

import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { createWriteStream, existsSync } from 'node:fs';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { shoot, type Shot } from '../scripts/shoot';

const videoDir = import.meta.dirname;
const repoDir = join(videoDir, '..', '..');
const outDir = join(videoDir, 'shots');

// A page of the showcase, and for a crop, the element it is cut to.
const images: { name: string; page: string; clip?: string; scheme?: 'light' | 'dark' }[] = [
  { name: 'plan-refused', page: 'plan-refused' },
  { name: 'plan-applied', page: 'plan-applied' },
  { name: 'audit', page: 'audit' },
  { name: 'stack-outside', page: 'stack-outside' },
  { name: 'stack-drift', page: 'stack-drift' },
  { name: 'plan-others', page: 'plan-others' },
];

const renames: [string, string][] = [
  ['DevUser: "tester"', 'DevUser: "alice"'],
  ['DevUser: "reviewer"', 'DevUser: "bob"'],
  ['"slow"', '"billing"'],
  ['"queue"', '"dns"'],
  ['"demo"', '"infra"'],
  ['/ui/repos/demo', '/ui/repos/infra'],
  ['Customer A', 'Alice'],
];

function run(cmd: string, args: string[], cwd: string): string {
  const r = spawnSync(cmd, args, { cwd, encoding: 'utf8', maxBuffer: 1 << 28 });
  if (r.status !== 0) throw new Error(`${cmd} ${args.join(' ')}: exit ${r.status}\n${r.stdout}${r.stderr}`);
  return r.stdout.trim();
}

const work = await mkdtemp(join(process.env.TMPDIR ?? tmpdir(), 'writ-video-shots-'));
const src = join(work, 'src');
const served = join(work, 'served');
const pngs = join(work, 'png');
let test: ChildProcess | undefined;
try {
  await mkdir(src);
  run('sh', ['-c', `git archive HEAD | tar -x -C ${JSON.stringify(src)}`], repoDir);
  const file = join(src, 'internal', 'ui', 'showcase_test.go');
  let text = await readFile(file, 'utf8');
  for (const [from, to] of renames) {
    if (!text.includes(from)) throw new Error(`capture: the showcase has no ${from}; update the renames`);
    text = text.replaceAll(from, to);
  }
  await writeFile(file, text);
  run('go', ['test', '-c', '-tags', 'uishowcase', '-o', join(work, 'showcase.test'), './internal/ui'], src);

  await mkdir(served);
  await mkdir(pngs);
  const log = join(work, 'showcase.log');
  const logFile = createWriteStream(log);
  test = spawn(join(work, 'showcase.test'), ['-test.run', '^TestShowcase$'], {
    cwd: join(src, 'internal', 'ui'),
    env: { ...process.env, WRIT_SHOWCASE_OUT: served, WRIT_SHOWCASE_HOLD: '10m' },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  test.stdout?.on('data', (b) => logFile.write(b));
  test.stderr?.on('data', (b) => logFile.write(b));
  for (let i = 0; !existsSync(join(served, 'pages.json')); i++) {
    if (test.exitCode !== null || i > 900) throw new Error(`capture: the showcase served nothing:\n${await readFile(log, 'utf8')}`);
    await new Promise((r) => setTimeout(r, 200));
  }

  const [site] = JSON.parse(await readFile(join(served, 'pages.json'), 'utf8')) as { base: string; login: string; pages: Record<string, string> }[];
  const shots: Shot[] = [{ url: site.login, width: 1280, height: 720 }];
  for (const image of images) {
    if (!site.pages[image.page]) throw new Error(`capture: the showcase has no page ${image.page}`);
    shots.push({ url: site.base + site.pages[image.page], out: join(pngs, `${image.name}.png`), width: 1280, height: 720, dpr: 2, scheme: 'light', full: !image.clip, maxHeight: 1700, clip: image.clip });
  }
  await shoot(shots);

  await mkdir(outDir, { recursive: true });
  for (const image of images) {
    run('cwebp', ['-quiet', '-q', '90', '-m', '6', join(pngs, `${image.name}.png`), '-o', join(outDir, `${image.name}.webp`)], work);
    console.log(`capture: shots/${image.name}.webp`);
  }
} finally {
  if (test && test.exitCode === null) {
    await writeFile(join(served, 'stop'), '');
    await new Promise((r) => setTimeout(r, 500));
    test.kill();
  }
  await rm(work, { recursive: true, force: true });
}
