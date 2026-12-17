// Banc des visualiseurs Canvas 2D, sans navigateur : chaque visualiseur est créé dans un faux DOM
// dont le canvas enregistre les appels, puis reçoit un téléchargement qui passe par tous les états,
// à plusieurs tailles. Échec si une image lève une exception (le reste de l'image n'est alors
// jamais dessiné) ou si un tracé reçoit une valeur non finie (NaN, Infinity).
// Les visualiseurs WebGL (Horizon) ne sont pas couverts.
// Lancement (aucune installation) : make viz-check
const SKIP = new Set(['horizon']);
const SIZES = [[1000, 320], [1500, 720], [480, 170]];
const STATES = ['queued', 'probing', 'downloading', 'paused', 'downloading', 'error', 'exists',
  'checking', 'downloading', 'verifying', 'moving', 'done'];

let bad = 0, now = 1000, rafQ = [], timers = [];
const ctxProxy = () => new Proxy({}, {
  get(o, k) {
    if (k in o) return o[k];
    if (k === 'createLinearGradient' || k === 'createRadialGradient' || k === 'createPattern') return () => ({ addColorStop() { } });
    if (k === 'measureText') return s => ({ width: String(s).length * 6 });
    if (k === 'getImageData') return (x, y, w, h) => ({ data: new Uint8ClampedArray(Math.max(1, w * h * 4)) });
    return (...a) => { if (a.some(v => typeof v === 'number' && !Number.isFinite(v))) { bad++; report(`${String(k)}(${a.map(v => typeof v === 'number' ? v : typeof v).join(', ')})`); } };
  },
  set(o, k, v) { o[k] = v; return true; },
});
const el = () => ({
  style: { setProperty() { } }, dataset: {}, classList: { add() { }, remove() { }, toggle() { } }, textContent: '', innerHTML: '',
  appendChild: c => c, append() { }, remove() { }, addEventListener() { }, removeEventListener() { }, setAttribute() { },
  getContext: () => ctxProxy(), querySelector: () => el(), querySelectorAll: () => [],
  getBoundingClientRect: () => ({ left: 0, top: 0, width: 100, height: 100 }), width: 0, height: 0,
});
globalThis.Path2D = class { moveTo() { } lineTo() { } closePath() { } arc() { } quadraticCurveTo() { } bezierCurveTo() { } rect() { } ellipse() { } };
globalThis.document = { createElement: el, body: el(), documentElement: { lang: 'fr', style: {} } };
globalThis.getComputedStyle = () => ({ getPropertyValue: () => 'sans-serif' });
globalThis.devicePixelRatio = 1;
globalThis.ResizeObserver = class { constructor(cb) { this.cb = cb; } observe() { this.cb([]); } disconnect() { } unobserve() { } };
globalThis.requestAnimationFrame = f => { rafQ.push(f); return rafQ.length; };
globalThis.cancelAnimationFrame = () => { };
globalThis.setTimeout = f => { timers.push(f); return timers.length; };
globalThis.clearTimeout = () => { };
globalThis.addEventListener = globalThis.removeEventListener = () => { };
for (const [k, v] of [['navigator', { language: 'fr' }], ['performance', { now: () => now }]])
  Object.defineProperty(globalThis, k, { value: v, configurable: true });

let where = '', reported = 0;
function report(msg) { if (reported++ < 5) console.log(`  ✗ ${where} : ${msg}`); }

const { getTheme } = await import('../frontend/src/core/theme.js');
const { VISUALIZERS } = await import('../frontend/src/visualizers/index.js');
const size = 2e9;
const snap = (st, recv, speed) => ({
  id: 'banc', url: 'https://exemple/x.rar', name: 'x.rar', path: '', part: '', size, received: recv, verified: Math.min(recv, size / 2),
  speed, state: st, connections: 4, parts: 8, splits: 1, drops: 0, elapsed: 3, created: new Date(0).toISOString(),
  ...(st === 'done' ? { finished: new Date(0).toISOString() } : {}), ...(st === 'error' ? { error: 'x', errorKind: 'network' } : {}),
  conns: [0, 1, 2, 3].map(i => ({ id: i, state: st === 'downloading' ? (i === 3 ? 'retry' : 'active') : 'idle', speed: speed / 4, bytes: recv / 4, retryIn: i === 3 ? 2 : 0 })),
  segments: [0, 1, 2, 3].map(i => ({ start: i * size / 4, pos: i * size / 4 + recv / 4, end: (i + 1) * size / 4, conn: i, done: recv >= size })),
});

for (const viz of VISUALIZERS.filter(v => !SKIP.has(v.id))) {
  for (const [W, H] of SIZES) {
    where = `${viz.id} ${W}×${H}`; reported = 0;
    const before = bad;
    rafQ = []; timers = [];
    const host = { ...el(), clientWidth: W, clientHeight: H };
    try {
      const v = viz.create(host, { theme: getTheme({ theme: 'braise' }), reduceMotion: false });
      for (let f = 0; f < STATES.length * 50; f++) {
        now += 16;
        const st = STATES[Math.floor(f / 50)];
        if (f % 6 === 0) v.ingest(snap(st, st === 'done' ? size : Math.min(size, f * 3e6), st === 'downloading' ? 50e6 : 0));
        const q = rafQ; rafQ = [];
        for (const fn of q) fn(now);
        for (const fn of timers.splice(0)) fn();
      }
      v.destroy?.();
    } catch (e) {
      bad++; report(`exception : ${e.stack?.split('\n').slice(0, 2).join(' ← ')}`);
    }
    if (bad === before) console.log(`  ✓ ${where}`);
  }
}
if (bad) { console.log(`ÉCHEC : ${bad} problème(s)`); process.exit(1); }
console.log('OK : visualiseurs Canvas sans exception ni valeur invalide');
