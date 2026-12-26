// All artwork is drawn here in code: textures, the title landscape, and stand-in world pictures.
'use strict';
function rng(seed) {
  let a = 2166136261;
  for (const c of String(seed)) a = Math.imul(a ^ c.charCodeAt(0), 16777619);
  return () => { a = (a + 0x6D2B79F5) | 0; let t = Math.imul(a ^ (a >>> 15), 1 | a); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
}
function canvas(w, h) { const c = document.createElement('canvas'); c.width = w; c.height = h; return c; }
function tile(seed, colors, size = 16) {
  const c = canvas(size, size), g = c.getContext('2d'), r = rng(seed);
  for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) {
    g.fillStyle = colors[Math.floor(r() * colors.length)]; g.fillRect(x, y, 1, 1);
  }
  return c;
}
function css(name, c, k) {
  const b = canvas(c.width * k, c.height * k), g = b.getContext('2d');
  g.imageSmoothingEnabled = false; g.drawImage(c, 0, 0, b.width, b.height);
  document.documentElement.style.setProperty(name, `url(${b.toDataURL()})`);
}
css('--dirt', tile('soil', ['#4a3626', '#523c2a', '#45321f', '#5a4330', '#4d3928', '#3f2d1d']), 4);
css('--stone', tile('stone', ['#6e6e6e', '#727272', '#696969', '#757575', '#6b6b6b', '#707070']), 3);

const THEMES = [
  { sky: ['#6fb2ea', '#a5d2f2'], far: '#7f9fb0', land: ['#58a03f', '#4a8c34'], soil: ['#7a5638', '#6b4a2f'], leaf: '#2f6b2a', sun: '#fff3b8' },
  { sky: ['#f2a65e', '#f8d08c'], far: '#a5674e', land: ['#7c9a3c', '#6c8932'], soil: ['#74492d', '#643d25'], leaf: '#4d6b25', sun: '#fff0c4' },
  { sky: ['#1b2350', '#3b4684'], far: '#2c3566', land: ['#2f6240', '#275437'], soil: ['#43352e', '#392c26'], leaf: '#1b402a', sun: '#e8ecff' },
  { sky: ['#a9cfe6', '#dcebf4'], far: '#93aebf', land: ['#eef4f7', '#dde8ee'], soil: ['#75604f', '#665343'], leaf: '#355c4d', sun: '#ffffff' },
  { sky: ['#6cbbe8', '#c2e4ee'], far: '#c49a5e', land: ['#e2cc88', '#d6be78'], soil: ['#c9a964', '#b99a58'], leaf: '#4f8a3a', sun: '#fff6cf' },
];
// One landscape column set, reused by the title screen and the stand-in pictures.
function heights(r, n, base, amp) {
  const out = []; let h = base;
  for (let i = 0; i < n; i++) { if (r() < .45) h += r() < .5 ? -1 : 1; h = Math.max(base - amp, Math.min(base + amp, h)); out.push(h); }
  for (let i = 0; i < 12 && i < n; i++) out[n - 1 - i] = Math.round(out[n - 1 - i] + (out[0] - out[n - 1 - i]) * (1 - i / 12)); // loops without a jump
  return out;
}
function thumb(seed) {
  const r = rng(seed), t = THEMES[Math.floor(r() * THEMES.length)], c = canvas(32, 32), g = c.getContext('2d');
  g.fillStyle = t.sky[0]; g.fillRect(0, 0, 32, 32); g.fillStyle = t.sky[1]; g.fillRect(0, 9, 32, 12);
  g.fillStyle = t.sun; g.fillRect(3 + Math.floor(r() * 24), 3, 4, 4);
  const f = heights(r, 32, 14, 4), n = heights(r, 32, 20, 3);
  for (let x = 0; x < 32; x++) {
    g.fillStyle = t.far; g.fillRect(x, f[x], 1, 32);
    g.fillStyle = t.soil[x % 2]; g.fillRect(x, n[x], 1, 32);
    g.fillStyle = t.land[Math.floor(r() * 2)]; g.fillRect(x, n[x], 1, 2);
  }
  for (let i = 0; i < 3; i++) { const x = 3 + Math.floor(r() * 25), y = n[x]; g.fillStyle = t.soil[1]; g.fillRect(x, y - 4, 1, 4); g.fillStyle = t.leaf; g.fillRect(x - 2, y - 7, 5, 3); g.fillRect(x - 1, y - 8, 3, 1); }
  return c;
}
// Small marks for the two editions: a steaming mug and a layered block.
function mark(kind) {
  const c = canvas(16, 16), g = c.getContext('2d'), p = (col, ...rs) => { g.fillStyle = col; rs.forEach(a => g.fillRect(...a)); };
  if (kind === 'java') { p('#c9c9c9', [5, 1, 1, 2], [6, 3, 1, 1], [9, 1, 1, 2], [8, 3, 1, 1]); p('#8d5a34', [3, 6, 9, 8], [12, 7, 2, 1], [13, 8, 1, 3], [12, 11, 2, 1]); p('#b57a4b', [3, 6, 9, 1], [3, 6, 1, 8]); p('#3a2110', [4, 7, 7, 1]); }
  else { p('#4a4a50', [2, 2, 12, 12]); p('#6b6b73', [2, 2, 12, 3], [3, 8, 4, 2], [9, 10, 4, 2]); p('#85858e', [4, 2, 3, 1], [10, 3, 3, 1], [4, 8, 2, 1]); p('#2e2e33', [2, 6, 5, 1], [8, 7, 6, 1], [5, 12, 5, 1]); }
  return c;
}
// Title landscape: three layers sliding at different speeds.
const Sky = (() => {
  const el = document.getElementById('sky'), g = el.getContext('2d'), P = 6, N = 256;
  const r = rng('world saver'), H = 90, t = THEMES[0];
  const layer = (seed, base, amp, near) => {
    const c = canvas(N * 2, H * 2), q = c.getContext('2d'), rr = rng(seed), hs = heights(rr, N, base, amp);
    for (let k = 0; k < 2; k++) {
      const z = rng(seed + 'px');
      for (let x = 0; x < N; x++) {
        const X = x + k * N, y = hs[x];
        if (!near) { q.fillStyle = t.far; q.globalAlpha = .75; q.fillRect(X, y, 1, H * 2); q.globalAlpha = 1; continue; }
        for (let yy = y; yy < H * 2; yy++) {
          const d = yy - y;
          q.fillStyle = d < 2 ? t.land[z() < .5 ? 0 : 1] : d < 10 ? ['#7a5638', '#6b4a2f', '#74502f'][Math.floor(z() * 3)] : ['#77777a', '#6d6d70', '#7f7f83', '#717174'][Math.floor(z() * 4)];
          q.fillRect(X, yy, 1, 1);
        }
      }
      const tr = rng(seed + 'trees');
      if (near) for (let x = 6; x < N - 8; x += 9 + Math.floor(tr() * 22)) {
        const X = x + k * N, y = hs[x], h = 6 + Math.floor(tr() * 4);
        q.fillStyle = '#5a3d22'; q.fillRect(X, y - h, 2, h);
        for (const [a, b, w, hh] of [[-4, -h - 3, 10, 5], [-2, -h - 6, 6, 3]]) for (let i = 0; i < w; i++) for (let j = 0; j < hh; j++) { q.fillStyle = tr() < .5 ? '#2f6b2a' : '#397a32'; q.fillRect(X + a + i, y + b + j, 1, 1); }
      }
    }
    return c;
  };
  const far = layer('far', 44, 12, false), near = layer('near', 62, 9, true);
  const clouds = Array.from({ length: 14 }, () => [r() * N, 5 + r() * 26, 10 + Math.floor(r() * 16)]);
  let on = false, last = 0;
  const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
  function draw(ms) {
    const w = Math.ceil(innerWidth / P), h = Math.ceil(innerHeight / P);
    if (el.width !== w || el.height !== h) { el.width = w; el.height = h; }
    const s = still ? 0 : ms / 1000, off = h - H;
    ['#5fa6e4', '#74b4ea', '#8cc3ef', '#a6d2f3', '#c0e0f6'].forEach((c, i) => { g.fillStyle = c; g.fillRect(0, Math.floor(i * h / 6), w, h); });
    g.fillStyle = '#fff6c9'; g.fillRect(Math.floor(w * .8), 8, 12, 12);
    g.fillStyle = 'rgba(255,255,255,.85)';
    for (const [x, y, cw] of clouds) { const X = Math.floor((x + s * .6) % N) - 26; for (let k = 0; k <= Math.ceil(w / N); k++) { g.fillRect(X + k * N, Math.floor(y), cw, 3); g.fillRect(X + k * N + 3, Math.floor(y) - 2, cw - 8, 2); } }
    for (const [c, v] of [[far, .8], [near, 2]]) { const X = -Math.floor((s * v) % N); for (let k = 0; X + k * N < w; k += 2) g.drawImage(c, X + k * N, off); }
  }
  function loop(ms) { if (!on) return; if (ms - last > 100) { last = ms; draw(ms); } if (!still) requestAnimationFrame(loop); }
  addEventListener('resize', () => on && draw(last));
  return { show(v) { el.style.display = v ? '' : 'none'; if (v && !on) { on = true; draw(last); requestAnimationFrame(loop); } on = v; } };
})();
