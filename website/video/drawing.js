// All distances are in half-resolution stage units.
const canvas = document.querySelector('canvas'),
  ctx = canvas.getContext('2d');
const ink = '#171a2c',
  amber = '#ecb233',
  red = '#c8372d',
  ivory = '#f6f4ec';
const pi = Math.PI,
  sin = Math.sin,
  cos = Math.cos;
const clamp = (x) => Math.max(0, Math.min(1, x));
function smooth(x) {
  x = clamp(x);
  return x * x * (3 - 2 * x);
}
function spring(x) {
  return x < 0
    ? -0.08 * sin(pi * clamp((x + 0.12) / 0.12))
    : 1 - Math.exp(-9 * x) * cos(13 * x);
}
function group(x, y, scale, angle, draw) {
  ctx.save();
  ctx.translate(x, y);
  ctx.rotate(angle);
  ctx.scale(scale, scale);
  draw();
  ctx.restore();
}
function path(d, color) {
  ctx.fillStyle = color;
  ctx.fill(new Path2D(d));
}
function box(x, y, w, h, c, r = 0) {
  ctx.fillStyle = c;
  ctx.beginPath();
  ctx.roundRect(x, y, w, h, r);
  ctx.fill();
}
function oval(x, y, rx, ry, c) {
  ctx.beginPath();
  ctx.ellipse(x, y, rx, ry, 0, 0, 2 * pi);
  ctx.fillStyle = c;
  ctx.fill();
}
function line(d, c, w) {
  ctx.lineWidth = w;
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';
  ctx.strokeStyle = c;
  ctx.stroke(new Path2D(d));
}
function label(s, x, y, size, col, font = 'Elite', align = 'left') {
  ctx.font = (font === 'Bricolage' ? '700 ' : '') + size + 'px "' + font + '"';
  ctx.fillStyle = col;
  ctx.textAlign = align;
  ctx.fillText(s, x, y);
}
function grad(x, y, x2, y2, colors) {
  let g = ctx.createLinearGradient(x, y, x2, y2);
  colors.forEach(([p, c]) => g.addColorStop(p, c));
  return g;
}
