const images = {},
  W = innerWidth / 2,
  H = 540,
  square = W < 600;
canvas.width = innerWidth;
canvas.height = 1080;
let transcript, toolsList, addLines, shots;
window.ready = Promise.all([
  ...[
    'pending',
    'applied',
    'audit',
    'policies',
    'overview',
    'stack',
    'drift',
  ].map(async (key) => {
    let img = new Image();
    img.src = ['overview', 'stack', 'drift'].includes(key)
      ? '../public/ui/' + key + (key === 'drift' ? '' : '-1280') + '-light.webp'
      : 'shots/witness-' +
        (['audit', 'policies'].includes(key) ? key : 'plan-' + key) +
        '.webp';
    await img.decode();
    images[key] = img;
  }),
  ...['700 32px Bricolage', '24px Elite', '15px "Plex"'].map((f) =>
    document.fonts.load(f),
  ),
  fetch('shots/witness-mcp.txt')
    .then((r) => r.text())
    .then((s) => (toolsList = s.trim().split('\n'))),
  fetch('../../docs/agents/agents.md')
    .then((r) => r.text())
    .then(
      (s) =>
        (addLines = s
          .match(/^\$ claude mcp add.*\nAdded stdio.*$/m)[0]
          .split('\n')),
    ),
  fetch('shots/witness.txt')
    .then((r) => r.text())
    .then((s) => (transcript = s.trim().split('\n'))),
  fetch('generated/timing.json')
    .then((r) => r.json())
    .then((s) => {
      shots = s;
      window.TOTAL = s.at(-1).end;
    }),
]);
function phone(x, y, k, on, t) {
  group(
    x,
    y,
    k,
    on
      ? 0.075 *
          sin(t * 86) *
          Math.exp(-5 * (t - [0.3, 1.58, 2.82].findLast((b) => t >= b)))
      : 0,
    () => {
      box(-70, -39, 146, 86, '#100f1c70', 12);
      box(-72, -44, 144, 83, '#49495d', 12);
      box(-69, -42, 138, 77, on ? '#d6e0df' : '#202232', 10);
      if (on) {
        label('bob', -57, -28, 9, ink, 'Bricolage');
        const texts = ['who changed this?', 'hello??', 'ALICE'];
        texts.forEach((msg, i) => {
          if (t < [0.3, 1.58, 2.82][i]) return;
          box(-58, -22 + i * 18, i === 0 ? 118 : 61, 16, ivory, 4);
          label(msg, -54, -10 + i * 18, 12, ink, 'Bricolage');
        });
      }
    },
  );
}
function desk(t, warm, y = 345) {
  box(-40, y, W + 80, 20, warm ? '#c49667' : '#695253');
  box(-40, y + 15, W + 80, 8, warm ? '#9a725a' : '#493c47');
  path(`M-40 ${y + 23} H${W + 40} v105 H-40Z`, warm ? '#9d7962' : '#312c3c');
}
// Crop coordinates refer to a 640 px reference copy of each real page.
function clipping(key, x, y, w, h, dx, dy, width) {
  const image = images[key],
    ratio = image.width / 640;
  ctx.drawImage(
    image,
    x * ratio,
    y * ratio,
    w * ratio,
    h * ratio,
    dx,
    dy,
    width,
    (width * h) / w,
  );
}
function terminal(rows, x, y, w, size) {
  ctx.font = size + 'px Plex';
  const lines = [];
  for (const row of rows) {
    let current = '';
    for (const word of row.trim().split(/\s+/)) {
      if (current && ctx.measureText(current + ' ' + word).width > w - 30) {
        lines.push([current, row]);
        current = '';
      }
      current += (current ? ' ' : '') + word;
    }
    lines.push([current, row]);
  }
  const leading = size * 1.35,
    height = 29 + lines.length * leading;
  box(x + 4, y + 6, w, height, '#1b1d2e35', 7);
  box(x, y, w, height, ink, 7);
  for (let i = 0; i < 3; i++)
    oval(
      x + 12 + i * 8,
      y + 10,
      2.4,
      2.4,
      ['#d08470', '#edbc6b', '#9cafa5'][i],
    );
  lines.forEach(([text, row], i) => {
    let pen = x + 14;
    for (const token of text.split(
      /([a-f0-9]{32}|is superseded|cannot approve it|Policy: denied|plan the new commit|deny:)/g,
    )) {
      const identifier = /^[a-f0-9]{32}$/.test(token);
      const emphasized = [
        'is superseded',
        'cannot approve it',
        'Policy: denied',
        'plan the new commit',
        'deny:',
      ].includes(token);
      label(
        token,
        pen,
        y + 24 + (i + 0.6) * leading,
        size,
        identifier
          ? '#9b9aa9'
          : emphasized
            ? '#ffd383'
            : row.startsWith('Approved')
              ? '#aff2c2'
              : ivory,
        'Plex',
      );
      pen += ctx.measureText(token).width;
    }
  });
  return height;
}
function tag(text) {
  const size = square ? 14 : 17;
  ctx.font = size + 'px Elite';
  const w = ctx.measureText(text).width + 33,
    x = square ? (W - w) / 2 : 43;
  group(x, 33, 1, -0.012, () => {
    box(3, 3, w, 32, '#33251835');
    box(0, 0, w, 32, '#ffe5a6');
    pin(10, 10);
    label(text, 23, 22, size, ink);
  });
}
function scene(n, t, u) {
  const warm = n >= 5,
    mid = W / 2;
  if (n === 15) {
    box(0, 0, W, H, '#0d1020');
    const z = 1 + 0.025 * smooth(Math.min(1, u * 1.75));
    group(mid, 247, z, 0, () => {
      group(-95, -89, 2.35, 0, () => {
        box(0, 0, 32, 32, '#2a304c', 7);
        for (let i = 0; i < 4; i++)
          for (const side of [-1, 1])
            box(13.5 + side * 3 * i, 7.5 + i * 4.4, 5, 3.2, amber);
      });
      label('Writ', -5, -22, 79, ivory, 'Bricolage');
      line('M-95 -3 Q-4 -1 107 -4', red, 2.5);
      if (square) {
        label(
          'Plan, approve, and apply OpenTofu',
          0,
          48,
          23,
          ivory,
          'Bricolage',
          'center',
        );
        label('on your own server.', 0, 78, 23, ivory, 'Bricolage', 'center');
      } else
        label(
          'Plan, approve, and apply OpenTofu on your own server.',
          0,
          60,
          27,
          ivory,
          'Bricolage',
          'center',
        );
      label(
        'curl -fsSL https://writ.mrkaran.dev/install.sh | sh',
        0,
        131,
        square ? 15 : 18,
        '#edc77e',
        'Plex',
        'center',
      );
    });
    return;
  }
  const timing = shots[n - 1],
    age = t - timing.start;
  const whip = n > 1 && n < 14 ? 42 * (1 - spring(age * 3)) : 0;
  group(mid + whip, 240, 1 + 0.022 * smooth(u), 0, () => {
    ctx.translate(-mid, -240);
    room(W, t, u, warm, n);
    if (n === 1) {
      lamp(W * 0.12, 345, t, false);
      actor(
        W * 0.59,
        361 + 42 * (1 - spring((age - 0.3) * 2)),
        1.83,
        'phone',
        t,
        u,
        false,
      );
      desk(t, false);
      clock(W * 0.14, 296, '2:07');
      phone(
        W * 0.43 + 34 * u + 7 * (t > 1.58) + 12 * (t > 2.82),
        349 - 29 * Math.max(0, 1 - Math.abs(age - 2.98) / 0.18) ** 2,
        1.62,
        age > 0.3,
        age,
      );
      mug(W * 0.82, 346, 0.84, t, false);
    } else if (n === 2) {
      ctx.save();
      const swing = smooth((u - 0.28) * 16);
      ctx.translate(
        (square ? 14 : 60) * (1 - 2 * swing),
        square ? 18 - 36 * swing : 0,
      );
      board(mid, 194, square ? 1.24 : 1.68, t);
      const x1 = square ? mid - 52 : mid - 128,
        x2 = square ? mid + 56 : mid + 128;
      line(`M${x1} 110 Q${mid} 143 ${x2} ${square ? 222 : 158}`, red, 3);
      evidenceCard(x1, 156, 1.18, -0.06, 'REVIEWED TUESDAY', '+1', '#236044');
      if (u > 0.3)
        evidenceCard(
          x2,
          square ? 265 : 212,
          1.18,
          0.055,
          'RAN THURSDAY',
          '-3',
          red,
        );
      ctx.restore();
      actor(square ? 73 : W * 0.18, 393, 1.25, 'take', t, u, false);
    } else if (n === 3) {
      board(mid, 188, 1.47, t);
      group(mid + 43, 192, 1.38, -0.05, () => {
        box(-113, -71, 226, 151, ivory);
        box(-104, -63, 208, 112, '#8d8da3');
        box(-90, -10, 180, 50, '#525878', 9);
        box(-87, 11, 174, 24, '#686e92', 7);
        path('M-46 -43 L36 -43 L43 6 L-40 6Z', ink);
        path('M-40 -37 H31 L36 0 H-35Z', '#96abb9');
        path('M-40 6 H43 L61 17 H-53Z', '#adb6bd');
        label('APPLIED FROM: A LAPTOP', 0, 68, 16, ink, 'Elite', 'center');
        pin(0, -66);
      });
      actor(W * 0.16, 381, 1.3, 'palm', t, u, false);
      if (u > 0.57)
        group(
          W * 0.72,
          323 - 45 * (1 - spring((u - 0.57) * 9)),
          1,
          0.07,
          () => {
            box(-88, -23, 176, 46, '#f4d77e');
            label('WITNESSES: 0', 0, 8, 21, ink, 'Elite', 'center');
          },
        );
    } else if (n === 4) {
      board(mid, 160, 1.35, t);
      for (let j = 0; j < 6; j++) {
        const x = mid + cos((j * pi) / 3) * 160,
          y = 157 + sin((j * pi) / 3) * 85;
        line(`M${mid} 145 L${x} ${y}`, red, 2);
        evidenceCard(x, y, 0.49, 0.1 * sin(j), '', '?', ink);
      }
      evidenceCard(
        mid,
        161,
        0.86,
        -0.04,
        'WHO CHANGED THIS?',
        u > 0.16 ? 'ME?' : '?',
        ink,
      );
      const down = t >= timing.end - 1.3;
      actor(
        mid + (down ? 64 : -112),
        down ? 365 : 392,
        1.62,
        down ? 'sleep' : 'me',
        t,
        u,
        false,
      );
      if (!down)
        group(mid - 37, 293, 0.64, -0.13, () => {
          box(-39, -63, 78, 90, '#f4e9d5');
          ctx.save();
          ctx.beginPath();
          ctx.rect(-33, -57, 66, 54);
          ctx.clip();
          box(-33, -57, 66, 54, '#9e988c');
          actor(-3, 47, 0.68, 'me', t, u, false);
          ctx.restore();
          label('ME?', 0, 19, 16, ink, 'Elite', 'center');
        });
      desk(t, false);
      clock(W * 0.14, 311, '6:12');
    } else if (n === 5) {
      board(W * 0.78, 119, 0.82, t);
      evidenceCard(W * 0.78, 126, 0.55, -0.05, 'WHO CHANGED THIS?', 'ME?', ink);
      lamp(W * 0.16, 344, t, true);
      actor(mid, 346 + 68 * (1 - spring(age * 2)), 1.94, 'rule', t, u, true);
      desk(t, true);
      mug(W * 0.73, 342, 0.9, t, true);
    } else if (n <= 13) {
      reel(n, t, u, timing);
    } else if (n === 14) {
      const dusk = grad(0, 0, 0, 345, [
        [0, '#131a3e'],
        [1, '#53516a'],
      ]);
      ctx.globalAlpha = smooth((u - 0.32) / 0.6) * 0.83;
      box(-30, -30, W + 60, 380, dusk);
      ctx.globalAlpha = 1;
      const door = W * 0.74;
      box(door - 71, 38, 146, 302, '#6d615c');
      box(door - 62, 48, 128, 292, ink);
      const closed = smooth((u - 0.72) / 0.22);
      box(door - 62, 48, 12 + 116 * closed, 292, '#998475');
      oval(door - 56 + 110 * closed, 190, 3, 3, amber);
      group(W * 0.26, 107, 1, 0.11 * sin(u * 16) * Math.exp(-4 * u), () => {
        path('M-12 0 L0 -12 12 0 29 22 24 91 -27 94 -32 28Z', '#9b795e');
        path('M-19 11 L-8 -1 0 25 7 1 16 9 3 35 -1 79Z', '#705747');
        path('M-23 11 L-29 54 -18 56 -13 24Z', '#b69871');
        oval(0, -11, 4, 3, ink);
      });
      if (u < 0.85)
        actor(
          W * 0.35 + W * 0.41 * smooth(u / 0.85),
          285,
          1.1 - 0.28 * u,
          'walk',
          t,
          u,
          true,
        );
      desk(t, true, 347);
      phone(mid - 26, 347, 0.88, false, t);
      clock(mid + 71, 315, '6:00');
    }
  });
}
function caption(text, age) {
  const size = square ? 26 : 32,
    left = square ? 30 : 80,
    limit = square ? W - 60 : W - 160;
  ctx.font = '700 ' + size + 'px Bricolage';
  let rows = [[]],
    w = 0,
    idx = 0;
  for (const word of text.split(' ')) {
    const width = ctx.measureText(word + ' ').width;
    if (w + width > limit && w) {
      rows.push([]);
      w = 0;
    }
    rows.at(-1).push({ word, width, idx: idx++ });
    w += width;
  }
  box(
    0,
    382,
    W,
    158,
    grad(0, 382, 0, 540, [
      [0, '#10122100'],
      [0.55, '#101221de'],
      [1, '#101221fa'],
    ]),
  );
  rows.forEach((row, i) => {
    let x = square ? (W - row.reduce((s, e) => s + e.width, 0)) / 2 : left;
    for (const e of row) {
      let p = smooth((age - e.idx / 15) * 12);
      ctx.globalAlpha = p;
      label(
        e.word,
        x,
        492 - (rows.length - 1 - i) * (size + 3) + (1 - p) * 9,
        size,
        ivory,
        'Bricolage',
      );
      x += e.width;
    }
    ctx.globalAlpha = 1;
  });
}
const grain = (() => {
  const tile = document.createElement('canvas');
  tile.width = tile.height = 128;
  const c = tile.getContext('2d'),
    pixels = c.createImageData(128, 128);
  let seed = 207;
  for (let i = 0; i < pixels.data.length; i += 4) {
    seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
    pixels.data[i] = pixels.data[i + 1] = pixels.data[i + 2] = seed >>> 24;
    pixels.data[i + 3] = 255;
  }
  c.putImageData(pixels, 0, 0);
  return ctx.createPattern(tile, 'repeat');
})();
window.seek = (t) => {
  const shot = shots.find((s) => t < s.end) || shots.at(-1);
  ctx.setTransform(2, 0, 0, 2, 0, 0);
  ctx.clearRect(0, 0, W, H);
  box(0, 0, W, H, shot.shot < 5 ? '#191d33' : '#eee7d9');
  scene(shot.shot, t, clamp((t - shot.start) / (shot.end - shot.start)));
  if (shot.shot < 5) {
    const glow = ctx.createRadialGradient(
      W * 0.39,
      235,
      36,
      W * 0.44,
      240,
      W * 0.71,
    );
    glow.addColorStop(0, '#17132000');
    glow.addColorStop(0.6, '#0d102021');
    glow.addColorStop(1, '#080917b0');
    box(0, 0, W, H, glow);
    ctx.save();
    ctx.translate(Math.floor(t * 12) % 71, Math.floor(t * 12) % 113);
    ctx.globalAlpha = 0.04;
    ctx.fillStyle = grain;
    ctx.fillRect(-80, -120, W + 80, H + 120);
    ctx.restore();
  }
  if (shot.shot === 1) {
    const wake = smooth((t - 0.27) / 0.19);
    box(0, 0, W, H, `rgba(4,6,18,${0.76 * (1 - wake)})`);
    const light = ctx.createRadialGradient(
      W * 0.43,
      347,
      5,
      W * 0.45,
      310,
      188,
    );
    light.addColorStop(0, '#dfedff24');
    light.addColorStop(1, '#dfedff00');
    ctx.globalAlpha = wake;
    box(0, 0, W, H, light);
    ctx.globalAlpha = 1;
  }
  if (shot.tag) tag(shot.tag);
  const active = shots
    .flatMap((s) => s.lines)
    .findLast((l) => t >= l.start - 2 / 30 && t < l.end + 0.3);
  if (active && !active.file.endsWith('VO10.ogg'))
    caption(active.caption, t - active.start + 2 / 30);
};
