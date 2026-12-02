// The page crops use a 640 px reference width, independent of capture DPR.
function reel(n, t, u, shot) {
  const x = square ? 24 : W * 0.065,
    w = square ? W - 48 : W * 0.65;
  const y = square ? 106 : 113,
    ax = W * (square ? 0.81 : 0.835);
  const pose = {
    6: u < 0.62 ? 'caught' : 'delight',
    7: 'smug',
    8: u < 0.7 ? 'sneak' : 'caught',
    9: 'pump',
    10: 'wag',
    11: 'lens',
    12: 'smug',
    13: 'mug',
  }[n];
  const age = t - shot.start;
  const evidenceY = y + 20 * (1 - spring(age * 3));
  if (n === 13) {
    // The square cut centres its tag at the top, so the board sits lower.
    if (square) board(x + w * 0.5, 242, 1.3, t);
    else board(x + w * 0.5, 219, 1.82, t);
    for (let j = 0; j < 6; j++) {
      const drop = smooth((u - j * 0.018) * 4);
      if (drop < 1)
        evidenceCard(
          x + w * (0.16 + (j % 3) * 0.32),
          165 + Math.floor(j / 3) * 71 + 360 * drop,
          0.51,
          drop * 0.65,
          '',
          '?',
          ink,
        );
    }
  }
  desk(t, true, 390);
  if (!square && n !== 9) actor(ax, 376, 1.69, pose, t, u, true);
  const refusalIndex = transcript.findIndex((l) =>
    l.includes('cannot approve it'),
  );
  const staleIndex = transcript.findIndex((l) =>
    /is stale|is superseded/.test(l),
  );
  const approved = transcript.findLastIndex((l) =>
    l.startsWith('Approved plan'),
  );
  const stamp = (word, x, y, k, angle) => {
    group(x, y, k, angle, () => {
      box(-59, -19, 118, 38, '#af3e30');
      label(word, 0, 10, 28, ivory, 'Elite', 'center');
    });
  };
  if (n === 6) {
    const rows = [transcript[0]];
    if (!square) rows.push(transcript[1].split(', sent to')[0]);
    rows.push(
      ...['Plan:', 'Policy: denied', 'deny:'].map((prefix) =>
        transcript.find((l) => l.trimStart().startsWith(prefix)),
      ),
    );
    if (u < 0.85) {
      const height = terminal(
        rows.slice(0, 1 + Math.ceil(Math.min(1, u * 3.3) * (rows.length - 1))),
        x,
        evidenceY,
        w,
        square ? 14 : 16,
      );
      if (u > 0.6) {
        ctx.beginPath();
        ctx.ellipse(
          x + 44,
          evidenceY + height - (square ? 32 : 36),
          34,
          12,
          -0.06,
          0,
          2 * pi * smooth((u - 0.6) * 14),
        );
        ctx.lineWidth = 2;
        ctx.strokeStyle = amber;
        ctx.stroke();
      }
      if (u > 0.66)
        stamp(
          'DENIED',
          x + w * 0.8,
          square ? 268 : 328,
          0.96 + 0.14 * Math.exp(-18 * (u - 0.61)),
          -0.11,
        );
    } else {
      clipping('policies', 148, 143, 149, 18, x, evidenceY, w * 0.57);
      clipping('policies', 165, 183, 132, 18, x, evidenceY + 63, w * 0.77);
      clipping(
        'policies',
        513,
        168,
        55,
        37,
        x + w * 0.78,
        evidenceY + 57,
        w * 0.22,
      );
    }
  } else if (n === 7) {
    clipping('pending', 160, 472, 193, 61, x, evidenceY, w);
    if (u > 0.35) {
      ctx.strokeStyle = '#b68119';
      ctx.lineWidth = 3;
      ctx.beginPath();
      ctx.ellipse(
        x + w * (156 / 193),
        evidenceY + w * (47 / 193),
        w * 0.147,
        14,
        -0.035,
        0,
        2 * pi * smooth((u - 0.35) * 5),
      );
      ctx.stroke();
    }
  } else if (n === 8) {
    const command = transcript[refusalIndex - 1];
    const h = terminal(
      [
        command.slice(0, Math.ceil(command.length * clamp(u * 2.7))),
        ...(!square && u > 0.5 ? [transcript[refusalIndex]] : []),
      ],
      x,
      evidenceY,
      w,
      square ? 14 : 15,
    );
    if (u > 0.5)
      clipping('pending', 149, 126, 175, 20, x, evidenceY + h + 12, w * 0.9);
  } else if (n === 9) {
    terminal(
      [transcript[approved - 1], ...(u > 0.14 ? [transcript[approved]] : [])],
      x,
      evidenceY,
      w,
      square ? 14 : 16,
    );
    const stepY = evidenceY + 124;
    clipping('pending', 146, 69, 350, 27, x, stepY, w);
    if (u > 0.18) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(x, stepY, w * (u > 0.54 ? 1 : 0.72), w * 0.25);
      ctx.clip();
      clipping('applied', 146, 69, 350, 27, x, stepY, w);
      ctx.restore();
      clipping('applied', 151, 115, 151, 16, x, stepY + w * 0.08, w * 0.46);
      if (!square && u > 0.54)
        clipping('applied', 151, 133, 188, 15, x, stepY + w * 0.14, w * 0.58);
    }
    const bx = W * (square ? 0.81 : 0.93) + 70 * (1 - spring(age * 3));
    const handoff = smooth((u - 0.25) * 4);
    const aliceX = square ? W * 0.55 + 38 * handoff : W * 0.76 + 20 * handoff;
    actor(
      aliceX,
      square ? 411 : 383,
      square ? 0.88 : 1.23,
      u < 0.49 ? 'five' : 'pump',
      t,
      u,
      true,
    );

    actor(bx, square ? 405 : 375, square ? 0.92 : 1.18, 'bob', t, u, true);
    if (t < shot.lines[0].end + 0.3) {
      group(bx - 6, square ? 281 : 166, 1, -0.035, () => {
        box(-62, -26, 124, 37, ivory, 12);
        path('M12 10 l13 13 -2 -14Z', ivory);
        label(shot.lines[0].caption, 0, 1, 23, ink, 'Bricolage', 'center');
      });
    }
  } else if (n === 10) {
    const toss = smooth((u - 0.79) * 5);
    evidenceCard(
      x + 110 + W * toss,
      107 - 132 * toss,
      0.79,
      -0.07 + 1.55 * toss,
      'REVIEWED TUESDAY',
      '+1',
      '#216742',
    );
    terminal(
      [
        transcript[staleIndex - 1],
        ...(u > 0.22 ? [transcript[staleIndex]] : []),
      ],
      x,
      158,
      w,
      square ? 14 : 16,
    );
  } else if (n === 11) {
    clipping('overview', 150, 154, 217, 29, x, evidenceY, w * 0.81);
    if (u > 0.21)
      clipping('stack', 151, 84, 141, 21, x, evidenceY + 62, w * 0.58);
    if (u > 0.4) clipping('drift', 3, 1, 414, 109, x, evidenceY + 116, w);
  } else if (n === 12) {
    const h = terminal(addLines, x, evidenceY, w, square ? 13 : 15);
    const columns = 3,
      cw = w / columns;
    const count = Math.min(
      toolsList.length,
      Math.ceil(clamp((u - 0.14) * 2.1) * toolsList.length),
    );
    toolsList.slice(0, count).forEach((name, i) => {
      const xx = x + (i % columns) * cw,
        yy = evidenceY + h + 12 + Math.floor(i / columns) * 31;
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
    box(x - 9, evidenceY - 10, w + 18, 202, '#f6ecd2');
    clipping('audit', 142, 6, 113, 23, x, evidenceY, 170);
    [302, 323, 214].forEach((sy, j) => {
      const yy = evidenceY + 46 + j * 48;
      clipping('audit', 148, sy, 194, 17, x, yy, w);
      if (u > [0.2, 0.43, 0.69][j]) {
        line(
          `M${x - 32} ${yy - 33} Q${x - 18} ${yy - 9} ${x + 3} ${yy + 5}`,
          red,
          2,
        );
        pin(x + 3, yy + 5);
      }
    });
    clock(W * 0.08, 341, '5:55');
    if (u > 0.8)
      group(x + w * 0.54, 363, 1, -0.03, () => {
        path('M-76 -18 h55 l6 6 h83 v29 h-146Z', '#c89752');
        const fold = spring((u - 0.8) * 14);
        path(
          `M-78 17 l9 ${-65 + 37 * fold} h139 l-4 ${65 - 37 * fold}Z`,
          '#efc27d',
        );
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
  if (square && n !== 9)
    actor(ax, 410, n === 6 ? 0.85 : 0.77, pose, t, u, true);
}
