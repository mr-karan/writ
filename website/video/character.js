// The shoulder and wrist determine the elbow with a two-link IK solve. A wrist
// out of reach is pulled in, so the hand never leaves the sleeve, and the elbow
// takes the solution that points away from the body and down.
const REACH = 68;
function sleeve(side, wx, wy, theme, hand) {
  const sx = side * 30,
    sy = -53;
  let dx = wx - sx,
    dy = wy - sy,
    d = Math.max(0.01, Math.hypot(dx, dy));
  if (d > REACH) {
    wx = sx + (dx * REACH) / d;
    wy = sy + (dy * REACH) / d;
    dx = wx - sx;
    dy = wy - sy;
    d = REACH;
  }
  const bend = Math.sqrt(Math.max(0, 35 ** 2 - (d / 2) ** 2)),
    mx = (wx + sx) / 2,
    my = (wy + sy) / 2;
  const a = [mx - (dy * bend) / d, my + (dx * bend) / d],
    b = [mx + (dy * bend) / d, my - (dx * bend) / d];
  const score = (e) => side * e[0] + 0.6 * e[1];
  const [ex, ey] = score(a) >= score(b) ? a : b;
  line(`M${sx} ${sy} L${ex} ${ey} L${wx} ${wy}`, theme.shadow, 23);
  line(`M${sx - 2} ${sy - 2} L${ex - 2} ${ey - 2} L${wx - 1} ${wy - 3}`, theme.coat, 19);
  palm(wx, wy, Math.atan2(wy - ey, wx - ex), theme, hand);
}
// palm draws a cuff and a mitten hand at the end of a forearm at angle fa.
function palm(wx, wy, fa, theme, hand) {
  group(wx, wy, 1, fa, () => box(-5, -11.5, 8, 23, theme.shadow, 4));
  const hx = wx + 9 * cos(fa),
    hy = wy + 9 * sin(fa);
  group(hx, hy, 1, fa, () => {
    if (hand === 'point') {
      line('M2 -3 L17 -4', theme.skinDark, 7.5);
      line('M2 -3 L17 -4', theme.skin, 5);
    }
    const open = hand === 'open';
    oval(0, 0, open ? 10.5 : 8.8, open ? 8.6 : 8.3, theme.skinDark);
    oval(-0.5, -0.5, open ? 9.3 : 7.6, open ? 7.4 : 7.1, theme.skin);
    if (open) {
      for (const fy of [-2.5, 1.5]) line(`M3 ${fy} L8 ${fy}`, theme.skinDark, 1.2);
      oval(-2, -8, 4.2, 3, theme.skin);
    } else if (hand !== 'thumb') oval(1, -5.5, 3.6, 2.6, theme.light);
  });
  if (hand === 'thumb') {
    line(`M${hx - 2} ${hy - 4} l0 -12`, theme.skinDark, 7.5);
    line(`M${hx - 2} ${hy - 4} l0 -12`, theme.skin, 5);
  }
}
function actor(x, y, k, pose, t, u, warm, beat = 0) {
  const bob = pose === 'bob',
    walk = pose === 'walk',
    down = pose === 'sleep',
    doze = pose === 'doze',
    pin = pose === 'pin',
    rule = pose === 'rule',
    shrug = pose === 'shrug',
    back = walk;
  const startled = ['phone', 'caught', 'take'].includes(pose),
    smug = pose === 'smug' || pose === 'wag',
    laugh = ['delight', 'pump', 'rule'].includes(pose);
  const breath = sin(t * 2.5),
    stride = sin(u * pi * 12),
    nod = bob
      ? 12 *
        Math.exp(-10 * Math.max(0, u - 0.45)) *
        Math.max(0, sin((u - 0.45) * 18))
      : 0;
  const th = {
    coat: warm ? '#c49454' : '#9b795e',
    shadow: warm ? '#8d623a' : '#635365',
    skin: warm ? '#dc9a70' : '#bb897b',
    skinDark: warm ? '#b5764f' : '#936a62',
    light: warm ? '#f1b78b' : '#dba993',
    hood: warm ? '#778494' : '#696f8d',
  };
  if (bob || walk) {
    th.coat = bob ? '#536d63' : th.hood;
    th.shadow = bob ? '#334e49' : '#4f596e';
  }
  // Closed-form damped response to a shoulder impulse, evaluated at shot time.
  const kick = Math.max(0, u - (rule ? 0.38 : shrug ? 0.62 : 0));
  const lag =
    2 * sin(t * 3 - 0.6) +
    9 * Math.exp(-kick * 15) * sin(kick * 42) +
    (walk ? 4 * sin(u * pi * 12 - 0.6) : 0);
  group(
    x,
    y -
      (pose === 'pump' ? 22 * Math.abs(sin(pi * u * 2)) : 0) +
      (walk ? -Math.abs(stride) * 4 : breath * 1.3),
    k,
    down
      ? -1.4
      : pose === 'sneak'
        ? 0.22
        : pose === 'caught'
          ? -0.15
          : pin
            ? 0.085
            : shrug
              ? -0.045
              : 0,
    () => {
      const bounce = Math.exp(-8 * u) * sin(16 * u);
      ctx.scale(1 - 0.15 * bounce, 1 + 0.18 * bounce);
      for (const side of [-1, 1]) {
        group(
          side * 18,
          5,
          1,
          walk ? side * stride * 0.52 : side * 0.04,
          () => {
            path('M-12 -9 Q-3 -15 14 -6 L12 51 Q2 57 -10 50Z', '#373b52');
            path('M-9 45 Q6 50 13 44 Q29 48 27 57 L-11 57Z', ink);
          },
        );
      }
      group(0, -16, 1, lag * 0.012, () =>
        path(
          'M-37 -28 Q-44 -7 -56 26 L-16 31 L-7 8 L7 30 L46 26 Q37 3 36 -30Z',
          th.shadow,
        ),
      );
      path(
        'M-34 -67 Q-9 -84 22 -70 Q37 -67 42 -39 L44 12 Q22 26 -44 16 Q-39 -22 -40 -39Z',
        th.coat,
      );
      path('M-36 -54 Q-28 -42 -20 -7 L-8 18 L-45 16Z', th.shadow);
      path(
        'M-27 -74 Q-11 -85 18 -75 L29 -59 Q14 -48 2 -34 Q-20 -46 -27 -74Z',
        th.hood,
      );
      if (!walk && !bob) {
        path('M-30 -78 L-3 -43 L-17 -48 L-13 -34 L-39 -55Z', th.shadow);
        path('M30 -76 L5 -44 L18 -49 L17 -34 L38 -57Z', th.light);
        for (let j = 0; j < 3; j++) oval(9, -25 + j * 15, 2.2, 2.2, th.shadow);
      }
      for (let j = 0; j < 2; j++) {
        const xx = -8 + j * 16;
        line(
          `M${xx} -60 Q${xx + lag} -51 ${xx + lag * 1.8 + j * 2} ${-36 + j * 5}`,
          ivory,
          1.8,
        );
      }
      let wrist = rule
        ? [61, -47 - 48 * spring((u - 0.38) * 4)]
        : pin
          ? [55 + beat * 20, -83 - beat * 12]
          : shrug
            ? [61, -73]
            : bob
              ? [47, -56 - 22 * smooth((u - 0.5) * 4)]
              : pose === 'mug'
                ? [32, -68]
                : pose === 'phone'
                  ? [25, -50]
                  : walk
                    ? [30 + stride * 22, -1]
                    : [40, 6 + sin(t * 2.5) * 1.5];
      let left = [
        shrug ? -63 : walk ? -30 - stride * 20 : -40,
        shrug ? -69 : walk ? -3 : 6,
      ];
      if (startled) {
        left = pose === 'take' ? [-76, -60] : [-56, -85];
        wrist = pose === 'take' ? [75, -60] : [63, -90];
      }
      if (pose === 'smug') {
        left = [22, -41];
        wrist = [-24, -45];
      }
      if (pose === 'five') wrist = [66, -97];
      if (bob && u > 0.23 && u < 0.56) left = [-58, -103];
      if (pose === 'pump') {
        left = [-62, -50];
        wrist = [58, -118];
      }
      if (pose === 'delight') wrist = [76, -85];
      if (pose === 'wag') wrist = [57 + sin(u * 32) * 9, -87];
      if (pose === 'sneak') wrist = [66, -36 + 4 * sin(t * 20)];
      if (pose === 'lens') wrist = [39, -84];
      if (pose === 'smug') {
        // Crossed arms: the upper arms hang and the forearms fold over the chest.
        for (const side of [-1, 1]) {
          line(`M${side * 30} -53 L${side * 43} -22`, th.shadow, 23);
          line(`M${side * 30 - 2} -55 L${side * 43 - 2} -24`, th.coat, 19);
        }
        line('M-43 -22 L22 -36', th.shadow, 22);
        line('M-43 -24 L22 -38', th.coat, 18);
        palm(22, -37, -0.2, th, 'hold');
        line('M43 -18 L-22 -27', th.shadow, 23);
        line('M43 -20 L-22 -29', th.coat, 19);
        palm(-22, -28, pi + 0.14, th, 'hold');
      } else {
      sleeve(-1, ...left, th, 'open');
      if (pose !== 'palm')
      sleeve(
        1,
        ...wrist,
        th,
        rule || pin || ['delight', 'wag', 'sneak'].includes(pose)
          ? 'point'
          : bob
            ? 'thumb'
            : 'hold',
      );
      }
      group(
        0,
        -101 + nod + breath + (doze ? 12 : 0),
        1,
        pose === 'take'
          ? 0.36 * Math.tanh(5 * sin(u * 13))
          : smug
            ? 0.1 + 0.08 * sin(u * 7)
            : down
              ? 0.28
              : doze
              ? 0.32 + 0.03 * sin(t * 1.3)
              : shrug
                ? -0.15
                : pin
                  ? -0.08
                  : pose === 'phone'
                    ? 0.13
                    : sin(t * 1.7) * 0.018,
        () => {
          ctx.scale(1 + breath * 0.007, 1 - breath * 0.009);
          path(
            'M-42 21 Q-51 -32 -26 -46 Q-4 -60 24 -46 Q45 -36 43 0 L48 29 Q33 41 13 33 L-21 35Z',
            '#27283d',
          );
          if (back) {
            path('M-38 -16 Q-29 -43 -10 -44 Q-32 -27 -29 -6Z', '#45475e');
            path('M-34 25 Q-12 39 24 25 Q7 40 -31 33Z', '#37384e');
            return;
          }
          path(
            'M-32 -20 Q-20 -45 9 -42 Q38 -38 37 -10 L38 1 Q49 8 37 11 Q36 32 17 36 Q-10 41 -23 24 Q-41 14 -32 -20Z',
            th.skin,
          );
          path(
            'M-9 -30 Q27 -49 34 -21 L35 0 L42 8 L32 10 Q32 26 19 30 Q7 30 -1 23 Q-12 10 -9 -30Z',
            th.light,
          );
          oval(-27, 6, 9, 12, th.skin);
          oval(-27, 7, 4, 6, th.shadow);
          if (!bob) {
            path(
              'M-43 -6 Q-45 -44 -15 -50 Q23 -61 39 -29 L28 -18 L22 -30 Q17 -16 -8 -11 L-3 -24 Q-15 -3 -23 -1 L-22 22 L-33 16 L-35 34 L-45 26Z',
              '#2e2e43',
            );
            path('M-38 -23 Q-26 -52 1 -47 Q-22 -41 -38 -16Z', '#54536c');
          } else
            path(
              'M-38 -5 Q-48 -25 -36 -35 Q-40 -49 -22 -47 Q-11 -58 2 -49 Q19 -59 26 -47 Q43 -47 38 -30 Q32 -19 13 -25 Q-17 -30 -24 -1Z',
              '#40302f',
            );
          const blink = Math.pow(Math.max(0, cos(t * 2.05 + 0.9)), 90);
          for (const [i, ex] of [-3, 23].entries()) {
            const lid = down || doze ? 0.92 : smug ? 0.57 : pose === 'mug' ? 0.55 : 0;
            const eyeH = Math.max(
                0.8,
                (1 - Math.max(blink, lid)) * (startled ? 8 : 4.1),
              ),
              ey = -1 + i;
            if (bob) {
              line(`M${ex - 9} -7 q9 -4 17 0 l-1 10 q-9 8 -16 -1Z`, ink, 2.2);
              line('M6 -4 Q10 -7 14 -4', ink, 2);
            }
            if (startled) oval(ex, ey, 7.6, eyeH + 1, ivory);
            oval(ex + sin(t * (bob ? 4 : 1.4)) * 1.8, ey, 2.6, eyeH, ink);
            group(
              ex,
              ey - 10 - (startled ? 8 : laugh ? 6 : 0) - (shrug && i ? 12 : 0),
              1,
              pin ? (i ? -0.2 : 0.24) : shrug ? -0.14 : 0,
              () => path('M-7 1 Q-2 -3 5 -2 L6 1 Q-1 0 -7 3Z', ink),
            );
          }
          if (pose === 'rule') {
            path('M4 16 Q18 20 31 12 Q27 34 10 27Z', '#804d48');
            path('M6 17 Q18 21 28 15 L25 20 Q18 24 9 22Z', ivory);
          } else if (laugh || startled) {
            oval(15, 20, laugh ? 12 : 9, laugh ? 8 : 5, '#633b40');
            box(7, 16, 16, startled ? 7 : 3, ivory, 2);
          } else if (pose === 'me' || down || doze)
            oval(17, 21, down ? 7 : 4, down ? 3 : 5, '#754c50');
          else
            line(
              shrug || bob || smug || pose === 'mug'
                ? 'M9 18 Q17 25 26 16'
                : pose === 'phone'
                  ? 'M9 20 Q15 16 22 19'
                  : 'M12 20 Q17 21 22 19',
              '#805557',
              2.4,
            );
          for (let j = 0; j < 4; j++)
            oval(-10 + j * 3, 12 + sin(j * 2) * 2, 0.9, 0.9, '#ac745f');
        },
      );
      if (pose === 'palm') sleeve(1, 11, -112 + 14 * u, th, 'open');
      if (pose === 'lens') {
        line('M34 -81 l-12 -16', ink, 6);
        oval(13, -105, 18, 18, ink);
        oval(13, -105, 15, 15, '#d9edf1');
        oval(17, -105, 6, 10, '#293044');
        oval(14, -110, 2, 3, ivory);
      }
      if (pose === 'mug' || bob)
        mug(
          bob ? wrist[0] + 8 : wrist[0] + 12,
          bob ? wrist[1] + 12 : wrist[1] + 4,
          0.65,
          t,
          true,
        );
    },
  );
}
