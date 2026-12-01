// The voxel world of the launch video: the shore of outposts at the left,
// the keep at the right, and stepping stones that set out between them.
// It is built from the same pieces as the landing page's pictures
// (lib/voxel), wide enough for the camera to pan from one to the other.
// Run it with bun; it writes generated/world.js for index.html.

import { mkdir, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { A, B, type View, World } from '../lib/voxel/iso';
import { cloud, island, keep, outpost, pictureSvg, sea } from '../lib/voxel/scenes';

const view: View = { u: 0, v: 0, cols: 252, rows: 169 };
const at = (x: number, y: number, z: number) => ({ x: (x - y - view.u) * A, y: (x + y - 2 * z - view.v) * B });

const land = new World();
const sky = new World();

// The shore: three outposts, and ground that is still a plan.
const S = { x: 70, y: 30 };
const posts: [number, number, number][] = [
  [S.x, S.y, 8],
  [S.x - 11, S.y + 12, 6],
  [S.x - 1, S.y - 17, 5],
];
/** Where each outpost's key rests: one cube above its mast. */
const keys = posts.map(([x, y, r]) => {
  const ground = island(land, { cx: x, cy: y, r, h: 2, seed: 40 + x });
  outpost(land, x, y, ground(x, y));
  return at(x, y, ground(x, y) + 5);
});
island(land, { cx: S.x + 9, cy: S.y + 16, r: 7, h: 3, seed: 54, planned: () => true });
land.box(S.x + 8, S.y + 15, 4, S.x + 10, S.y + 17, 9, { family: 'b', level: 4, wire: true });
for (let i = 0; i < 9; i++) land.set(S.x + 9 + i * 2, S.y - 7 - i * 2, 1, { family: 'b', level: 4, fade: i > 6 ? 2 : i > 3 ? 1 : 0 });
sea(land, { cx: S.x - 3, cy: S.y + 4, near: 15, far: 27, seed: 9 });

// The keep: the only place that holds ochre, and the only thing that reaches the cloud.
const K = { x: 164, y: -54 };
const height = island(land, { cx: K.x, cy: K.y, r: 17, h: 3, seed: 31 });
const top = keep(land, { cx: K.x, cy: K.y, ground: 3, half: 6, wall: 3, tower: 12 });
for (let y = 7; y <= 16; y++) for (const x of [-1, 0, 1]) if (height(K.x + x, K.y + y) > 1) land.set(K.x + x, K.y + y, height(K.x + x, K.y + y), { family: 'b', level: 5 });
for (const x of [-1, 0, 1]) land.set(K.x + x, K.y + 8, height(K.x + x, K.y + 8), { family: 'o', level: 4 });
const open = (x: number, y: number) => (1010 - at(x, y, 0).x) / 150;
sea(land, { cx: K.x, cy: K.y + 3, near: 19, far: 31, seed: 6, open });
cloud(sky, K.x + 4, K.y - 4, 27, 7, 4);

const width = view.cols * A;
const height2 = view.rows * B;
const svg = pictureSvg({ width, height: height2, layers: [{ name: 'land', paths: land.paths(view) }, { name: 'sky', paths: sky.paths(view) }], sparks: [] });

const world = {
  width,
  height: height2,
  svg,
  keys,
  /** Where a key lands: the top of the keep's tower. */
  tower: at(K.x, K.y, top + 1),
  /** The cubes that climb from the tower to the cloud. */
  climb: [top + 2, top + 4, top + 6].map((z) => at(K.x, K.y, z)),
};

const out = join(import.meta.dirname, 'generated');
await mkdir(out, { recursive: true });
await writeFile(join(out, 'world.js'), `window.WORLD = ${JSON.stringify(world)};\n`);
console.log(`world: ${width}x${height2}, ${Math.round(svg.length / 1024)} KB`);
