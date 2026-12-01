// Renders the launch video: shoots index.html frame by frame with a
// headless Chromium over the DevTools protocol, and encodes the frames
// with ffmpeg as H.264.
//
//   bun render.ts                 the whole video, to $OUT/writ-launch.mp4
//   bun render.ts --stills 2      one frame every 2 seconds, and sheets of four, to $OUT/stills
//
// OUT names the directory the frames and the video go to (default
// ~/Videos/writ-launch). It needs chromium and ffmpeg on PATH, and
// website/node_modules for the fonts. It reads only local files.

import { spawn, spawnSync } from 'node:child_process';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { homedir, tmpdir } from 'node:os';
import { join } from 'node:path';

const FPS = 30;
const dir = import.meta.dirname;
const out = process.env.OUT ?? join(homedir(), 'Videos', 'writ-launch');
const stillsAt = process.argv.indexOf('--stills');
const every = stillsAt > 0 ? Number(process.argv[stillsAt + 1]) : 0;

function run(cmd: string, args: string[]): void {
  const r = spawnSync(cmd, args, { cwd: dir, encoding: 'utf8', maxBuffer: 1 << 28 });
  if (r.status !== 0) throw new Error(`${cmd} ${args.join(' ')}: exit ${r.status}\n${r.stdout}${r.stderr}`);
}

run('bun', ['world.ts']);

const frames = join(out, every ? 'stills' : 'frames');
await rm(frames, { recursive: true, force: true });
await mkdir(frames, { recursive: true });

const profile = await mkdtemp(join(process.env.TMPDIR ?? tmpdir(), 'writ-video-'));
const browser = spawn(
  process.env.CHROMIUM ?? 'chromium',
  ['--headless=new', '--remote-debugging-port=0', `--user-data-dir=${profile}`, '--no-first-run', '--hide-scrollbars', '--disable-gpu', '--allow-file-access-from-files', '--force-color-profile=srgb', 'about:blank'],
  { stdio: ['ignore', 'ignore', 'pipe'] },
);
const wsUrl = await new Promise<string>((resolve, reject) => {
  let err = '';
  browser.stderr.on('data', (chunk: Buffer) => {
    err += chunk.toString();
    const m = /DevTools listening on (ws:\/\/\S+)/.exec(err);
    if (m) resolve(m[1]);
  });
  browser.on('exit', (code) => reject(new Error(`chromium exited with ${code}: ${err}`)));
});
const ws = new WebSocket(wsUrl);
await new Promise((resolve) => ws.addEventListener('open', resolve, { once: true }));
let next = 0;
const waiting = new Map<number, { resolve: (v: any) => void; reject: (e: Error) => void }>();
ws.addEventListener('message', (event) => {
  const msg = JSON.parse(String(event.data));
  if (msg.id === undefined) return;
  const w = waiting.get(msg.id);
  waiting.delete(msg.id);
  if (msg.error) w?.reject(new Error(msg.error.message));
  else w?.resolve(msg.result);
});
function send(method: string, params: object = {}, sessionId?: string): Promise<any> {
  const id = ++next;
  ws.send(JSON.stringify({ id, method, params, sessionId }));
  return new Promise((resolve, reject) => waiting.set(id, { resolve, reject }));
}

try {
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
  const evaluate = async (expression: string) => {
    const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true }, sessionId);
    if (r.exceptionDetails) throw new Error(`${expression}: ${r.exceptionDetails.exception?.description ?? r.exceptionDetails.text}`);
    return r.result.value;
  };
  await send('Page.enable', {}, sessionId);
  await send('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false }, sessionId);
  await send('Page.navigate', { url: `file://${join(dir, 'index.html')}` }, sessionId);
  for (let i = 0; (await evaluate('typeof window.seek')) !== 'function'; i++) {
    if (i > 100) throw new Error('render: index.html did not load its timeline');
    await new Promise((r) => setTimeout(r, 100));
  }
  await evaluate('window.ready');
  const total: number = await evaluate('window.TOTAL');
  const times: number[] = [];
  if (every) for (let t = 0; t < total; t += every) times.push(t);
  else for (let f = 0; f < Math.round(total * FPS); f++) times.push(f / FPS);

  const started = Date.now();
  for (const [i, t] of times.entries()) {
    await evaluate(`window.seek(${t}); new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r(true))))`);
    const { data } = await send('Page.captureScreenshot', { format: 'png', clip: { x: 0, y: 0, width: 1920, height: 1080, scale: 1 } }, sessionId);
    await writeFile(join(frames, `${String(i).padStart(5, '0')}.png`), Buffer.from(data, 'base64'));
    if (i % 150 === 0) console.error(`render: frame ${i} of ${times.length}`);
  }
  console.error(`render: ${times.length} frames of ${total.toFixed(1)} s in ${Math.round((Date.now() - started) / 1000)} s`);
} finally {
  ws.close();
  browser.kill();
  await rm(profile, { recursive: true, force: true });
}

if (every) {
  // Four stills to a sheet, large enough to read.
  run('ffmpeg', ['-y', '-loglevel', 'error', '-framerate', '1', '-i', join(frames, '%05d.png'), '-vf', 'scale=960:-1,tile=2x2', join(frames, 'sheet-%02d.png')]);
  console.log(frames);
} else {
  const mp4 = join(out, 'writ-launch.mp4');
  run('ffmpeg', ['-y', '-loglevel', 'error', '-framerate', String(FPS), '-i', join(frames, '%05d.png'), '-c:v', 'libx264', '-preset', 'slow', '-crf', '16', '-profile:v', 'high', '-pix_fmt', 'yuv420p', '-color_primaries', 'bt709', '-color_trc', 'bt709', '-colorspace', 'bt709', '-movflags', '+faststart', mp4]);
  await rm(frames, { recursive: true, force: true });
  console.log(mp4);
}
