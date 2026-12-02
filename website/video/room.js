function mug(x, y, k, t, steam) {
  group(x, y, k, 0, () => {
    line('M10 -15 C32 -25 29 2 12 -1', '#93663e', 6);
    path('M-17 -22 Q0 -26 16 -21 L13 1 Q0 9 -13 1Z', '#c88e45');
    path('M-16 -22 Q-11 -18 -10 0 L-4 3 L-7 -22Z', '#edc889');
    oval(0, -21, 16, 3.3, '#e1b87e');
    oval(1, -21, 12, 2.1, '#4e3740');
    if (steam)
      for (let j = 0; j < 2; j++)
        line(
          `M${-5 + j * 10} -26 q${8 * sin(t * 2 + j)} -7 0 -13 t${4 * sin(t * 2 - 1 + j)} -13`,
          '#d8d2c1',
          1.6,
        );
  });
}
function clock(x, y, str) {
  group(x, y, 1, 0, () => {
    box(-4, 4, 92, 36, '#242536', 5);
    box(0, 0, 88, 33, '#484553', 5);
    box(5, 4, 78, 25, '#171a2c', 3);
    label(str, 43, 23, 21, '#efba72', 'Elite', 'center');
  });
}
function room(W, t, u, warm, shot) {
  const wall = warm ? '#f6f4ec' : '#0d1020',
    wood = warm ? '#b78b61' : '#463c48';
  box(-100, -100, W + 200, 740, wall);
  const slide = 8 * sin(u * 1.6),
    win = W * 0.23 + slide;
  group(win, -8, 1, 0, () => {
    box(-130, -7, 254, 289, warm ? '#a8988b' : '#37374e');
    box(
      -122,
      0,
      236,
      272,
      grad(0, 0, 0, 275, [
        [0, warm ? '#bfced4' : '#242746'],
        [1, warm ? '#f7dba2' : shot === 3 ? '#bf8d70' : '#6c6384'],
      ]),
    );
    oval(48, 58, 26, 26, warm ? '#f9e9bb' : '#b0a2a6');
    for (let j = 0; j < 15; j++) {
      const h = 37 + ((j * 73) % 111),
        bx = -122 + j * 16;
      box(bx, 272 - h, 16, h, warm ? '#a4a9ac' : '#43445c');
      for (let r = 0; r < h / 18 - 1; r++)
        if ((r + j) % 4 === 0) box(bx + 5, 280 - h + r * 14, 5, 5, '#cfb38b');
    }
    if (!warm)
      for (let j = 0; j < 53; j++) {
        let h = (j * 37 + t * (94 + (j % 5) * 13)) % 263;
        line(`M${-118 + ((j * 59) % 220)} ${h} l-4 10`, '#898eae', 1.5);
      }
    box(-122, 121, 237, 6, wall);
    box(-14, 0, 6, 274, wall);
    box(-138, 273, 268, 10, wood);
    for (let j = 0; j < 6; j++)
      path(`M-128 ${j * 11} l250 -5 v5 l-250 8Z`, warm ? '#c5bbac' : '#3b3b50');
  });
  // Receding shelves and uneven spines behind the desk.
  group(W * 0.78 + slide * 0.5, 64, 1, 0, () => {
    for (let i = 0; i < 13; i++) {
      let h = 28 + ((i * 39) % 49);
      group(i * 9.4, -h + 38, 1, i < 2 ? -0.14 : 0, () => {
        box(0, 0, 8, h, [wood, '#8e7e7e', '#666882', '#545673'][i % 4]);
        box(2, 5, 3, 2, '#c9b898');
      });
    }
    box(-7, 38, 157, 7, wood);
  });
  box(-30, 340, W + 60, 20, wood);
  box(-30, 358, W + 60, 260, warm ? '#cab99d' : '#302d40');
  for (let j = 0; j < 7; j++)
    path(
      `M${-230 + j * 160 + slide} 355 l45 0 190 204 -90 0Z`,
      warm ? '#d3c3a8' : '#363347',
    );
}
function lamp(x, y, t, warm) {
  group(x, y, 1, -0.012 + sin(t * 1.5) * 0.003, () => {
    path(
      'M-9 0 L-2 0 20 -77 -3 -132 2 -136 29 -79 0 0Z',
      warm ? '#6a615d' : '#676178',
    );
    oval(0, 1, 28, 4, '#45414a');
    oval(23, -78, 6, 6, '#b69268');
    path(
      'M-7 -142 Q3 -151 14 -143 L35 -118 -22 -118Z',
      warm ? '#967141' : '#99703e',
    );
    oval(6, -118, 29, 4, '#efd5a1');
    path(
      'M-22 -117 L35 -117 133 0 -99 0Z',
      grad(0, -115, 0, 0, [
        [0, '#ecc58e4d'],
        [1, '#edb46e0a'],
      ]),
    );
  });
}
function board(x, y, k, t) {
  group(x, y, k, 0, () => {
    box(-200, -122, 400, 245, '#775f52', 4);
    box(-195, -117, 390, 235, '#ae8869');
    for (let j = 0; j < 260; j++)
      box(
        -194 + ((j * 71) % 385),
        -116 + ((j * 83) % 232),
        2 + (j % 3),
        1,
        '#80523f45',
      );
    box(-69, -111, 138, 26, ivory);
    label('SUSPECTS', 0, -91, 20, ink, 'Elite', 'center');
  });
}
function pin(x, y) {
  oval(x + 2, y + 3, 5, 4, '#653e384d');
  oval(x, y, 5, 5, red);
  oval(x - 1, y - 2, 1.6, 1.3, '#f3ab90');
}
function evidenceCard(x, y, k, angle, title, value, color) {
  group(x, y, k, angle, () => {
    box(-85, -39, 180, 87, '#31233045');
    box(-91, -43, 182, 86, '#faf0d9');
    label(title, 0, -12, 16, ink, 'Elite', 'center');
    label(value, 0, 31, 42, color, 'Elite', 'center');
    pin(0, -38);
  });
}
