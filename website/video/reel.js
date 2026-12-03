// The product shots, 5 to 13. Every terminal line comes from shots/witness.txt
// and every page from a real capture. Page crops use a 640 px reference width,
// independent of capture DPR.
const STEPS = ['PLAN', 'CHECK', 'APPROVE', 'CHANGE'];
// stepbar draws the four steps across the top, with step `active` lit.
function stepbar(active, reveal = 1) {
  const pw = square ? 116 : 150,
    gap = square ? 7 : 12,
    x0 = square ? (W - 4 * pw - 3 * gap) / 2 : 43;
  STEPS.forEach((name, i) => {
    const p = smooth((reveal - i * 0.2) * 5);
    if (p <= 0) return;
    const x = x0 + i * (pw + gap),
      y = 30 - 12 * (1 - p);
    ctx.globalAlpha = p;
    const on = i === active,
      done = i < active;
    box(x + 3, y + 3, pw, 34, '#33251830', 6);
    box(x, y, pw, 34, on ? amber : done ? '#1b6b4c' : '#e6e0d0', 6);
    label(
      i + 1 + '  ' + name,
      x + pw / 2,
      y + 23,
      square ? 15 : 18,
      done ? ivory : on ? ink : '#77735f',
      'Elite',
      'center',
    );
    ctx.globalAlpha = 1;
  });
}
// find returns the first transcript line at or after `from` that starts with
// `prefix` once trimmed, and fails loudly when the capture changed.
function find(prefix, from = 0) {
  const i = transcript.findIndex(
    (l, j) => j >= from && l.trimStart().startsWith(prefix),
  );
  if (i < 0) throw Error('transcript has no line starting ' + prefix);
  return i;
}
function stamp(word, x, y, k, angle, color = '#af3e30') {
  group(x, y, k, angle, () => {
    box(-62, -19, 124, 38, color);
    label(word, 0, 10, 28, ivory, 'Elite', 'center');
  });
}
function ring(cx, cy, rx, ry, p) {
  ctx.beginPath();
  ctx.ellipse(cx, cy, rx, ry, -0.04, 0, 2 * pi * smooth(p));
  ctx.lineWidth = 3;
  ctx.strokeStyle = '#b68119';
  ctx.stroke();
}
function reel(n, t, u, shot) {
  const x = square ? 24 : W * 0.065,
    w = square ? W - 48 : W * 0.65;
  const y = square ? 92 : 98,
    ax = W * (square ? 0.81 : 0.835);
  const pose = {
    5: 'smug',
    6: 'smug',
    7: u < 0.5 ? 'caught' : 'delight',
    8: 'wag',
    9: u < 0.55 ? 'sneak' : 'five',
    10: 'pump',
    11: 'lens',
    12: 'smug',
    13: 'mug',
  }[n];
  const age = t - shot.start;
  const top = (n <= 10 ? y + 14 : y) + 20 * (1 - spring(age * 3));
  const size = square ? 13 : 15;
  if (n === 13) {
    if (square) board(x + w * 0.5, 242, 1.3, t);
    else board(x + w * 0.5, 219, 1.82, t);
  }
  desk(t, true, 390);
  if (!square && n !== 9) actor(ax, 376, 1.69, pose, t, u, true);
  const first = find('alice$ writ plan --remote');
  const tidy = find('alice$ git commit -q -am "tidy up"');
  if (n === 5) {
    // Step one: the plan of alice's first commit.
    const rows = [transcript[first]].concat(
      transcript
        .slice(first + 2, find('Plan:', first) + 1)
        .filter((l) => /^\s+\+|^Plan:/.test(l)),
    );
    const h = terminal(
      rows.slice(0, 1 + Math.ceil(clamp(u * 2.6) * (rows.length - 1))),
      x,
      top,
      w,
      size,
    );
    if (u > 0.62) {
      // The same plan page shows the token as (sensitive).
      const cw = square ? w * 0.6 : w * 0.45,
        cx = x + 6,
        cy = top + h + 44 + 30 * (1 - spring((u - 0.62) * 6));
      box(cx - 6, cy - 34, cw + 12, (cw * 61) / 193 + 40, '#fdfcf6', 8);
      label('SECRETS STAY HIDDEN', cx + 2, cy - 12, square ? 13 : 15, '#9a6204');
      clipping('pending', 160, 472, 193, 61, cx, cy, cw);
      ring(cx + cw * (156 / 193), cy + cw * (47 / 193), cw * 0.15, 13, (u - 0.7) * 5);
    }
  } else if (n === 6) {
    // Step two: the policy set, then a rule's real source.
    if (u < 0.42) clipping('policies', 144, 73, 480, 56, x, top, w);
    else {
      const lift = 40 * (1 - spring((u - 0.42) * 4));
      const lines = regoSource.filter((l) => !/^(package|import|# METADATA|# description)/.test(l) && l.trim());
      terminal(lines, x, top + lift, w, square ? 13 : 15, 'examples/policy/tls.rego');
    }
  } else if (n === 7) {
    // Three real denials: the first commit, then a commit that deletes a
    // resource in prod and replaces the protected key.
    const plan = find('alice$ writ plan --remote', tidy);
    const rows = [];
    if (u < 0.36) {
      rows.push(
        transcript[first],
        transcript.find((l) => l.includes('tls_private_key.key (create)')),
        transcript[find('deny:', first)],
      );
    } else {
      rows.push(transcript[plan]);
      if (!square)
        rows.push(...transcript.slice(plan + 3, plan + 6));
      const deny = find('deny:', plan);
      rows.push(transcript[deny]);
      if (u > 0.66) rows.push(transcript[deny + 1]);
      if (u > 0.86) rows.push(transcript[deny + 2]);
    }
    const h = terminal(rows, x, top, w, square ? 13 : 14);
    const phase = u < 0.36 ? 0.18 : u < 0.66 ? 0.5 : 0.8;
    if (u > phase - 0.04)
      stamp(
        'DENIED',
        x + w * (square ? 0.74 : 0.86),
        Math.min(top + h + 4, 362),
        0.92 + 0.16 * Math.exp(-18 * (u - phase + 0.04)),
        -0.1 + 0.07 * (phase > 0.4) - 0.05 * (phase > 0.7),
      );
  } else if (n === 8) {
    // A denied plan can't be approved, and the set holds 31 rules.
    const plan = find('alice$ writ plan --remote', tidy);
    const h = terminal(
      [transcript[find('Policy: denied', plan)], transcript[find('Plan ', plan + 2)]],
      x,
      top,
      w,
      size,
    );
    const vy = top + h + 12,
      vh = 372 - vy,
      scale = w / 480,
      refH = vh / scale,
      from = 172 + (1180 - refH - 172) * smooth(clamp((u - 0.15) / 0.8));
    const image = images.policies,
      r = image.width / 640;
    box(x - 2, vy - 2, w + 4, vh + 4, '#dcd6c6', 6);
    ctx.drawImage(image, 144 * r, from * r, 480 * r, refH * r, x, vy, w, vh);
    box(x, vy + vh - 24, w, 24, grad(0, vy + vh - 24, 0, vy + vh, [[0, '#f6f4ec00'], [1, '#f6f4ecff']]));
  } else if (n === 9) {
    // Step three: alice can't approve her own plan; bob can.
    const refusal = transcript.findIndex((l) => l.includes('cannot approve it'));
    const approved = transcript.findLastIndex((l) => l.startsWith('Approved plan'));
    const rows = [transcript[refusal - 1]];
    if (u > 0.26) rows.push(transcript[refusal]);
    if (u > 0.55) rows.push(transcript[approved - 1]);
    if (u > 0.66) rows.push(transcript[approved]);
    terminal(rows, x, top, w, size);
    const bx = W * (square ? 0.82 : 0.93) + 90 * (1 - spring((u - 0.5) * 3));
    actor(
      square ? W * 0.58 : W * 0.75,
      square ? 411 : 383,
      square ? 0.88 : 1.23,
      pose,
      t,
      u,
      true,
    );
    if (u > 0.45)
      actor(bx, square ? 405 : 375, square ? 0.92 : 1.18, 'bob', t, u, true);
  } else if (n === 10) {
    // Step four: the apply of the approved plan, and the page's stepper.
    const run = transcript.findLastIndex((l) => l.startsWith('alice$ writ apply --remote'));
    const rows = [transcript[run]].concat(
      transcript.slice(run + 2, find('Apply:', run) + 1),
    );
    const h = terminal(
      rows.slice(0, 1 + Math.ceil(clamp(u * 2.2) * (rows.length - 1))),
      x,
      top,
      w,
      size,
    );
    const stepY = top + h + 16;
    clipping('pending', 146, 69, 350, 27, x, stepY, w);
    if (u > 0.4) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(x, stepY, w * (u > 0.7 ? 1 : 0.72), w * 0.25);
      ctx.clip();
      clipping('applied', 146, 69, 350, 27, x, stepY, w);
      ctx.restore();
    }
    if (!square && u > 0.75)
      clipping('applied', 151, 133, 188, 15, x, stepY + w * 0.1, w * 0.58);
  } else if (n === 11) {
    clipping('overview', 150, 154, 217, 29, x, top, w * 0.81);
    if (u > 0.21) clipping('stack', 151, 84, 141, 21, x, top + 62, w * 0.58);
    if (u > 0.4) clipping('drift', 3, 1, 414, 109, x, top + 116, w);
  } else if (n === 12) {
    const h = terminal(addLines, x, top, w, square ? 13 : 15);
    const columns = 3,
      cw = w / columns;
    const count = Math.min(
      toolsList.length,
      Math.ceil(clamp((u - 0.14) * 2.1) * toolsList.length),
    );
    toolsList.slice(0, count).forEach((name, i) => {
      const xx = x + (i % columns) * cw,
        yy = top + h + 12 + Math.floor(i / columns) * 31;
      box(xx, yy, cw - 5, 26, name === 'plan' ? '#f2c965' : '#eae6d8', 3);
      label(
        name,
        xx + 8,
        yy + 18,
        Math.min(15, (cw - 15) / (name.length * 0.61)),
        ink,
        'Plex',
      );
    });
    group(square ? 120 : ax, square ? 371 : 348, 0.75, 0.06, () => {
      path('M-81 -46 H55 L69 42 H-66Z', '#48516b');
      path('M-66 42 H69 L91 48 H-79Z', '#2d3047');
      box(-26, -22, 52, 40, '#697d95', 8);
      line('M0 -22 v-10', ink, 3);
      oval(0, -32, 4, 4, amber);
      for (const eye of [-11, 11])
        oval(eye, -4, 4, Math.abs(u - 0.65) < 0.035 ? 1 : 5, ivory);
    });
  } else if (n === 13) {
    box(x - 9, top - 10, w + 18, 202, '#f6ecd2');
    clipping('audit', 142, 6, 113, 23, x, top, 170);
    [302, 323, 214].forEach((sy, j) => {
      const yy = top + 46 + j * 48;
      clipping('audit', 148, sy, 194, 17, x, yy, w);
      if (u > [0.2, 0.43, 0.66][j]) {
        line(
          `M${x - 32} ${yy - 33} Q${x - 18} ${yy - 9} ${x + 3} ${yy + 5}`,
          red,
          2,
        );
        pin(x + 3, yy + 5);
      }
    });
    if (!square)
      group(W * 0.87, 127, 0.64, 0.09, () => {
        box(-55, -61, 110, 134, ivory);
        ctx.save();
        ctx.beginPath();
        ctx.rect(-47, -52, 94, 85);
        ctx.clip();
        box(-47, -52, 94, 85, '#a5b8ae');
        actor(-4, 71, 0.84, 'bob', t, u, true);
        ctx.restore();
        label('BOB', 0, 56, 17, ink, 'Elite', 'center');
        pin(0, -54);
      });
  }
  if (square && n !== 9) actor(ax, 410, 0.77, pose, t, u, true);
  if (n <= 10) stepbar(n <= 5 ? 0 : n <= 8 ? 1 : n - 7);
}
