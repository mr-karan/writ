import { spawn, spawnSync } from 'node:child_process';
import { mkdir, mkdtemp, rename, rm, writeFile } from 'node:fs/promises';
import { homedir, tmpdir } from 'node:os';
import { join } from 'node:path';

const FPS = 30;
const dir = import.meta.dirname;
const out = process.env.OUT ?? join(homedir(), 'Videos', 'writ-launch');
const stills = process.argv.includes('--stills');
const square = process.argv.includes('--square');
const width = square ? 1080 : 1920;
const ratio = square ? '1x1' : '16x9';

function run(cmd: string, args: string[]): void {
  const r = spawnSync(cmd, args, {
    cwd: dir,
    encoding: 'utf8',
    maxBuffer: 1 << 28,
  });
  if (r.status !== 0)
    throw new Error(
      `${cmd} ${args.join(' ')}: exit ${r.status}\n${r.stdout}${r.stderr}`,
    );
}

run('python3', ['audio.py']);
await mkdir(out, { recursive: true });
const frames = stills
  ? join(out, 'stills', ratio)
  : await mkdtemp(join(process.env.TMPDIR ?? tmpdir(), 'writ-frames-'));
await mkdir(frames, { recursive: true });

const profile = await mkdtemp(
  join(process.env.TMPDIR ?? tmpdir(), 'writ-video-'),
);
const browser = spawn(
  process.env.CHROMIUM ?? 'chromium',
  [
    '--headless=new',
    '--remote-debugging-port=0',
    `--user-data-dir=${profile}`,
    '--no-first-run',
    '--hide-scrollbars',
    '--disable-gpu',
    '--allow-file-access-from-files',
    '--force-color-profile=srgb',
    'about:blank',
  ],
  { stdio: ['ignore', 'ignore', 'pipe'] },
);
const wsUrl = await new Promise<string>((resolve, reject) => {
  let err = '';
  browser.stderr.on('data', (chunk: Buffer) => {
    err += chunk.toString();
    const m = /DevTools listening on (ws:\/\/\S+)/.exec(err);
    if (m) resolve(m[1]);
  });
  browser.on('exit', (code) =>
    reject(new Error(`chromium exited with ${code}: ${err}`)),
  );
});
const ws = new WebSocket(wsUrl);
await new Promise((resolve) =>
  ws.addEventListener('open', resolve, { once: true }),
);
let next = 0;
const waiting = new Map<
  number,
  { resolve: (v: any) => void; reject: (e: Error) => void }
>();
ws.addEventListener('message', (event) => {
  const msg = JSON.parse(String(event.data));
  if (msg.id === undefined) return;
  const w = waiting.get(msg.id);
  waiting.delete(msg.id);
  if (msg.error) w?.reject(new Error(msg.error.message));
  else w?.resolve(msg.result);
});
function send(
  method: string,
  params: object = {},
  sessionId?: string,
): Promise<any> {
  const id = ++next;
  ws.send(JSON.stringify({ id, method, params, sessionId }));
  return new Promise((resolve, reject) => waiting.set(id, { resolve, reject }));
}

try {
  const { targetId } = await send('Target.createTarget', {
    url: 'about:blank',
  });
  const { sessionId } = await send('Target.attachToTarget', {
    targetId,
    flatten: true,
  });
  const evaluate = async (expression: string) => {
    const r = await send(
      'Runtime.evaluate',
      { expression, awaitPromise: true, returnByValue: true },
      sessionId,
    );
    if (r.exceptionDetails)
      throw new Error(
        `${expression}: ${r.exceptionDetails.exception?.description ?? r.exceptionDetails.text}`,
      );
    return r.result.value;
  };
  await send('Page.enable', {}, sessionId);
  await send(
    'Emulation.setDeviceMetricsOverride',
    { width, height: 1080, deviceScaleFactor: 1, mobile: false },
    sessionId,
  );
  await send(
    'Page.navigate',
    { url: `file://${join(dir, 'index.html')}` },
    sessionId,
  );
  for (let i = 0; (await evaluate('typeof window.seek')) !== 'function'; i++) {
    if (i > 100)
      throw new Error('render: index.html did not load its timeline');
    await new Promise((r) => setTimeout(r, 100));
  }
  await evaluate('window.ready');
  const total: number = await evaluate('window.TOTAL');
  const times: number[] = [];
  if (stills)
    times.push(
      ...(await evaluate(
        'shots.flatMap(s => (s.shot===6?[.26,.73,.89]:[4,9,11].includes(s.shot)?[.26,.89]:[.73]).map(p=>s.start+p*(s.end-s.start)))',
      )),
    );
  else for (let f = 0; f < Math.round(total * FPS); f++) times.push(f / FPS);

  const started = Date.now();
  for (const [i, t] of times.entries()) {
    const data: string = await evaluate(
      `window.seek(${t}); canvas.toDataURL('image/jpeg', .96).split(',')[1]`,
    );
    await writeFile(
      join(frames, `${String(i).padStart(5, '0')}.jpg`),
      Buffer.from(data, 'base64'),
    );
    if (i % 150 === 0) console.error(`render: frame ${i} of ${times.length}`);
  }
  console.error(
    `render: ${times.length} frames of ${total.toFixed(1)} s in ${Math.round((Date.now() - started) / 1000)} s`,
  );
} catch (error) {
  if (!stills) await rm(frames, { recursive: true, force: true });
  throw error;
} finally {
  ws.close();
  if (browser.exitCode === null && browser.signalCode === null) {
    const exited = new Promise((resolve) => browser.once('exit', resolve));
    browser.kill();
    await exited;
  }
  await rm(profile, { recursive: true, force: true });
}

if (stills) {
  run('ffmpeg', [
    '-y',
    '-loglevel',
    'error',
    '-i',
    join(frames, '%05d.jpg'),
    '-vf',
    'scale=384:-1,tile=4x5',
    '-frames:v',
    '1',
    join(frames, 'sheet.jpg'),
  ]);
} else {
  const encoding = await mkdtemp(join(out, '.encode-'));
  const filename = `writ-launch-${ratio}.mp4`;
  try {
    run('ffmpeg', [
      '-y',
      '-loglevel',
      'error',
      '-framerate',
      String(FPS),
      '-i',
      join(frames, '%05d.jpg'),
      '-i',
      join(dir, 'generated/mix.wav'),
      '-c:v',
      'libx264',
      '-threads',
      '6',
      '-preset',
      'fast',
      '-crf',
      '17',
      '-pix_fmt',
      'yuv420p',
      '-c:a',
      'aac',
      '-ar',
      '48000',
      '-ac',
      '2',
      '-b:a',
      '160k',
      '-movflags',
      '+faststart',
      join(encoding, filename),
    ]);
    await rename(join(encoding, filename), join(out, filename));
  } finally {
    await rm(encoding, { recursive: true, force: true });
    await rm(frames, { recursive: true, force: true });
  }
}
