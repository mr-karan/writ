// The clock of the launch video. Every motion is a Web Animation that
// spans the whole video and stays paused; seek(t) sets them all to one
// time, so render.ts can shoot any frame, in any order, and get the same
// picture. Open index.html#12.5 to look at second 12.5, or index.html#play
// to watch it.

// How long each beat lasts, in seconds. Change one and what follows moves.
const D = { s1: 5.2, s2: 4.6, a: 4.0, b: 3.2, c: 4.6, r: 6.4, d: 3.4, e: 3.0, f: 2.8, card: 1.6, tourHold: 0.3, s5: 5.6 };
const T = {};
T.s1 = 0;
T.s2 = T.s1 + D.s1;
T.a = T.s2 + D.s2;
T.b = T.a + D.a;
T.c = T.b + D.b;
T.r = T.c + D.c;
T.d = T.r + D.r;
T.e = T.d + D.d;
T.f = T.e + D.e;
T.s4 = T.f + D.f;
T.s5 = T.s4 + 7 * D.card + D.tourHold;
const TOTAL = T.s5 + D.s5;

const OUT = 'cubic-bezier(.16,.8,.24,1)';
const INOUT = 'cubic-bezier(.65,0,.35,1)';
const animations = [];
const $ = (q, root = document) => root.querySelector(q);
const $$ = (q, root = document) => [...root.querySelectorAll(q)];

/** One property of one element over the whole video: points of [time, value, easing to the next]. */
function track(el, prop, points, ease = OUT) {
  const pts = points.map(([t, v, e]) => [Math.min(Math.max(t, 0), TOTAL), v, e]);
  if (pts[0][0] > 0) pts.unshift([0, pts[0][1]]);
  if (pts[pts.length - 1][0] < TOTAL) pts.push([TOTAL, pts[pts.length - 1][1]]);
  const frames = pts.map(([t, v, e]) => ({ offset: t / TOTAL, [prop]: v, easing: e ?? ease }));
  const a = el.animate(frames, { duration: TOTAL * 1000, fill: 'both' });
  a.pause();
  animations.push(a);
}

/** An element that comes in at `from`, rising, and leaves at `to`. */
function show(el, from, to, { rise = 26, dur = 0.55, leave = 0.3 } = {}) {
  track(el, 'opacity', [[from, 0], [from + dur * 0.7, 1], [to - leave, 1, 'ease-in'], [to, 0]]);
  if (rise) track(el, 'transform', [[from, `translateY(${rise}px)`], [from + dur, 'translateY(0px)'], [to - leave, 'translateY(0px)', 'ease-in'], [to, `translateY(${-rise / 2}px)`]]);
}

/** A line of type that comes in word by word. */
function words(el, from, to, gap = 0.07) {
  const parts = el.textContent.trim().split(' ');
  el.textContent = '';
  parts.forEach((w, i) => {
    const span = document.createElement('span');
    span.className = 'w';
    span.textContent = i < parts.length - 1 ? `${w} ` : w;
    el.append(span);
    show(span, from + i * gap, to + i * 0.012, { rise: 34 });
  });
}

/** A terminal: a command is typed, `rate` characters a second, then what it printed comes a line at a time. Returns when it is done. */
function terminal(el, from, rate = 46) {
  let t = from;
  for (const ln of $$('.ln', el)) {
    if (ln.classList.contains('cmd')) {
      const text = ln.textContent;
      const n = text.length;
      ln.textContent = '';
      const typed = Object.assign(document.createElement('span'), { className: 'typed', textContent: text });
      const caret = Object.assign(document.createElement('span'), { className: 'caret' });
      ln.append(typed, caret);
      const end = t + n / rate;
      track(typed, 'width', [[t, '0ch', `steps(${n}, end)`], [end, `${n}ch`]]);
      track(caret, 'opacity', [[end + 0.25, 1, 'steps(1, end)'], [end + 0.26, 0]]);
      track(ln, 'opacity', [[t - 0.02, 0, 'steps(1, end)'], [t, 1]]);
      t = end + 0.3;
    } else {
      track(ln, 'opacity', [[t - 0.02, 0, 'steps(1, end)'], [t, 1]]);
      t += 0.1;
    }
  }
  return t;
}

/** A camera over a capture of the control UI: at each time, the region of the page, in its CSS pixels, that fills a frame `width` wide. */
function camera(img, width, shots) {
  track(img, 'transform', shots.map(([t, r, e]) => [t, `translate(${-r.x * (width / r.w)}px, ${-r.y * (width / r.w)}px) scale(${width / r.w})`, e]), INOUT);
}

// The world: the shore, then a pan to the keep, which comes back twice.
const world = $('#world');
world.innerHTML = WORLD.svg;
const svg = $('svg', world);
const cube = (cls) => {
  const g = document.createElementNS('http://www.w3.org/2000/svg', 'g');
  g.setAttribute('class', `cube ${cls}`);
  g.innerHTML = '<path class="top" d="M-8-4l8-4l8 4l-8 4z"/><path class="left" d="M-8-4l8 4v8l-8-4z"/><path class="right" d="M0 0l8-4v8l-8 4z"/>';
  svg.append(g);
  return g;
};

const pan = T.s2 + 0.2;
const cam = (x, y = 0, k = 1) => `translate(${x}px, ${y}px) scale(${k})`;
track(world, 'transform', [
  [0, cam(30), 'linear'],
  [pan, cam(0), INOUT],
  [pan + 2.2, cam(-1330), 'linear'],
  [T.a, cam(-1350), 'ease-in'],
  [T.a + 0.5, cam(-1350, 40)],
  [T.f - 0.01, cam(-1350, 40), 'steps(1, end)'],
  [T.f, cam(-1330, 0), 'linear'],
  [T.s4, cam(-1350, 0)],
  [T.s5 - 0.01, cam(-1350, 0), 'steps(1, end)'],
  [T.s5, cam(-1330, -64), 'linear'],
  [TOTAL, cam(-1350, -64)],
], 'linear');
track(world, 'opacity', [
  [0, 0], [0.6, 1],
  [T.a, 1, 'ease-in'], [T.a + 0.4, 0],
  [T.f, 0], [T.f + 0.5, 1],
  [T.s4 - 0.1, 1, 'ease-in'], [T.s4 + 0.3, 0],
  [T.s5, 0], [T.s5 + 0.6, 1],
]);

// Each outpost holds a key until Writ comes; then the keys cross to the keep.
WORLD.keys.forEach((from, i) => {
  const g = cube('key');
  const to = WORLD.tower;
  const leave = pan + 0.1 + i * 0.1;
  const land = leave + 1.4;
  const mid = { x: (from.x + to.x) / 2, y: Math.min(from.y, to.y) - 190 - i * 34 };
  const pts = [[0, `translate(${from.x}px, ${from.y}px)`, 'linear']];
  // Rest above the mast, bobbing a little, then cross along an arc.
  for (let t = 0.6; t < leave; t += 1.2) pts.push([t, `translate(${from.x}px, ${from.y - 5}px)`, 'ease-in-out'], [Math.min(t + 0.6, leave), `translate(${from.x}px, ${from.y}px)`, 'ease-in-out']);
  const ease = (p) => (p < 0.5 ? 4 * p * p * p : 1 - (-2 * p + 2) ** 3 / 2);
  for (let s = 1; s <= 24; s++) {
    const p = ease(s / 24);
    const x = (1 - p) ** 2 * from.x + 2 * (1 - p) * p * mid.x + p * p * to.x;
    const y = (1 - p) ** 2 * from.y + 2 * (1 - p) * p * mid.y + p * p * to.y;
    pts.push([leave + (s / 24) * (land - leave), `translate(${x}px, ${y}px)`, 'linear']);
  }
  track(g, 'transform', pts, 'linear');
  track(g, 'opacity', [[land - 0.1, 1], [land + 0.15, 0]]);
});

// The keep reaches the cloud: cubes of ochre climb from the tower, in turn.
WORLD.climb.forEach((at, i) => {
  const g = cube('climb');
  g.style.transform = `translate(${at.x}px, ${at.y}px)`;
  const pts = [[0, 0]];
  for (let t = pan + 3.0 + i * 0.22; t < TOTAL; t += 1.5) pts.push([t, 0, 'ease-out'], [t + 0.3, 1, 'ease-in'], [t + 0.95, 0]);
  track(g, 'opacity', pts, 'linear');
});

// 1. The problem.
words($('#l1a'), 0.4, T.s2 + 0.1);
words($('#l1b'), 1.6, T.s2 + 0.16);
words($('#l1c'), 2.8, T.s2 + 0.22);

// 2. The name.
show($('#l2a'), pan + 1.1, T.a + 0.25);
words($('#l2b'), pan + 1.4, T.a + 0.3);

// 3. The loop.
const loopEnd = T.f + 0.15;
show($('#stepper'), T.a + 0.25, loopEnd, { rise: -20 });
const beats = [
  { id: 'a', steps: ['commit', 'plan'], from: T.a, to: T.b },
  { id: 'b', steps: ['policy'], from: T.b, to: T.c },
  { id: 'c', steps: ['approve'], from: T.c, to: T.r },
  { id: 'r', steps: [], from: T.r, to: T.d },
  { id: 'd', steps: ['apply'], from: T.d, to: T.e },
  { id: 'e', steps: ['audit'], from: T.e, to: T.f },
];
const lit = {};
for (const b of beats) {
  // The first beat lights Commit, and then Plan once the commit has crossed to writ serve.
  b.steps.forEach((s, i) => (lit[s] = [b.from + 0.35 + i * 1.0, i < b.steps.length - 1 ? b.from + 0.35 + (i + 1) * 1.0 : b.to + 0.35]));
  words($(`#c3${b.id}`), b.from + 0.4, b.to + 0.25, 0.055);
  show($(`#v3${b.id}`), b.from + 0.45, b.to + 0.3, { rise: 60, dur: 0.7 });
}
// Approve stays lit through the reject beat: a review ends in one or the other.
lit.approve[1] = T.d + 0.35;
for (const step of $$('.step')) {
  const [on, off] = lit[step.dataset.step];
  const last = step.dataset.step === 'audit';
  track(step, 'backgroundColor', [[on - 0.2, 'rgba(230,232,246,0)'], [on, 'rgba(230,232,246,1)'], [off - 0.2, 'rgba(230,232,246,1)'], [off, last ? 'rgba(230,232,246,1)' : 'rgba(230,232,246,0)']]);
  track(step, 'color', [[on - 0.2, '#5d6072'], [on, '#1b1d2e']]);
  track($('i', step), 'backgroundColor', [[on - 0.2, 'rgba(51,64,154,0)'], [on, '#33409a'], [off - 0.2, '#33409a'], [off, last ? '#33409a' : '#1b6b4c']]);
  track($('i', step), 'borderColor', [[on - 0.2, '#c6c1b0'], [on, '#33409a'], [off - 0.2, '#33409a'], [off, last ? '#33409a' : '#1b6b4c']]);
}
track($('.wire u'), 'transform', [[T.a + 0.9, 'scaleX(0)', INOUT], [T.a + 1.4, 'scaleX(1)']]);

terminal($('#v3a'), T.a + 1.0);
camera($('#i3b'), 1640, [
  [T.b, { x: 266, y: 22, w: 1004 }],
  [T.b + 1.2, { x: 266, y: 22, w: 1004 }],
  [T.b + 2.2, { x: 268, y: 430, w: 1000 }],
  [T.c + 0.4, { x: 270, y: 434, w: 996 }, 'linear'],
]);
const said = terminal($('#t3c1'), T.c + 0.7);
show($('#t3c2'), said + 0.35, T.r + 0.3, { rise: 40 });
terminal($('#t3c2'), said + 0.65);
// Reject: bob ends the plan, its page says so, and alice's apply is refused.
const rejected = terminal($('#t3r1'), T.r + 0.6, 90);
show($('#w3r'), rejected + 0.2, T.d + 0.3, { rise: 40 });
camera($('#i3r'), 1640, [[T.r, { x: 268, y: 48, w: 1004 }]]);
show($('#t3r2'), rejected + 0.7, T.d + 0.3, { rise: 40 });
terminal($('#t3r2'), rejected + 1.0, 90);
const stations = [
  [T.d, { x: 266, y: 116, w: 1004 }],
  [T.e + 0.4, { x: 270, y: 120, w: 996 }, 'linear'],
];
camera($('#i3d'), 1640, stations);
camera($('#i3e'), 1640, [
  [T.e, { x: 266, y: 6, w: 1004 }],
  [T.e + 0.9, { x: 266, y: 6, w: 1004 }, 'ease-in-out'],
  [T.f + 0.4, { x: 266, y: 470, w: 1004 }],
]);

words($('#l3f'), T.f + 0.5, T.s4 + 0.1);

// 4. The tour: a card every D.card seconds.
$$('#s4 .card').forEach((card, i) => {
  const on = T.s4 + 0.2 + i * D.card;
  const off = i < 6 ? on + D.card : T.s5 + 0.15;
  words($('.cap', card), on, off + 0.1, 0.05);
  show($('.tslot', card), on + 0.08, off + 0.12, { rise: 50, dur: 0.5, leave: 0.2 });
});

// 5. The end card.
const end = T.s5 + 0.35;
show($('#l5a'), end, TOTAL + 1);
words($('#l5b'), end + 0.2, TOTAL + 1);
show($('#l5c'), end + 1.0, TOTAL + 1);
show($('#l5d'), end + 1.4, TOTAL + 1);
show($('#l5f'), end + 1.8, TOTAL + 1);

window.TOTAL = TOTAL;
window.TIMES = T;
window.seek = (t) => {
  for (const a of animations) a.currentTime = Math.min(t, TOTAL) * 1000;
};
window.ready = Promise.all([document.fonts.ready, ...$$('img').map((i) => i.decode().catch(() => {}))]).then(() => true);

const hash = location.hash.slice(1);
if (hash === 'play') {
  const t0 = performance.now();
  const tick = () => {
    window.seek(((performance.now() - t0) / 1000) % TOTAL);
    requestAnimationFrame(tick);
  };
  tick();
} else {
  window.seek(Number(hash) || 0);
}
