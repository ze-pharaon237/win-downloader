// Carte des octets (issue de la démo fort-3) : le fichier est une grille de blocs.
// Chaque bloc prend la couleur de la connexion qui l'a apporté ; les têtes de lecture brillent,
// les données y sont aspirées ; un partage de plage trace un arc ; l'empreinte balaie la grille.
//
// Coût maîtrisé : chaque bloc est peint une seule fois sur un calque hors écran ;
// par image on ne dessine que ce qui bouge, et plus rien une fois le téléchargement fini.
import { Tracker } from '../core/tracker.js';
import { clamp, rand, lerp, ease, mix, rgba, glowSprite, fmtBytes, fracPct } from '../core/util.js';
import { t } from '../i18n/index.js';

const COLS = 64, ROWS = 18, CELLS = COLS * ROWS, ARC = .6, TAU = Math.PI * 2;

export default {
  id: 'bytemap',
  label: { fr: 'Carte des octets', en: 'Byte map' },
  description: {
    fr: 'Le fichier en grille : chaque bloc dans la couleur de sa connexion, partages de plage visibles. Le plus lisible, le plus léger.',
    en: 'The file as a grid: each block in the colour of its connection, range splits visible. The clearest and lightest.',
  },
  // textes propres au visualiseur (clés « viz.bytemap.… »), fusionnés au chargement par visualizers/index.js
  strings: {
    fr: { 'viz.bytemap.block': 'bloc #{i}', 'viz.bytemap.hashed': 'empreinte calculée', 'viz.bytemap.conn': 'connexion {n}', 'viz.bytemap.waiting': 'en attente' },
    en: { 'viz.bytemap.block': 'block #{i}', 'viz.bytemap.hashed': 'hash computed', 'viz.bytemap.conn': 'connection {n}', 'viz.bytemap.waiting': 'waiting' },
  },
  // Vignette de l'écran Réglages (SVG 120×60) ; var(--c0)… = couleurs des connexions du thème.
  preview: () => '<svg viewBox="0 0 120 60">' + Array.from({ length: 48 }, (_, i) => `<rect x="${6 + (i % 12) * 9}" y="${8 + Math.floor(i / 12) * 11}" width="7" height="9" rx="1.5" fill="var(--c${i % 5})" opacity="${i < 30 ? .85 : .15}"/>`).join('') + '</svg>',
  create,
};

function create(host, opts) {
  host.innerHTML = `<canvas class="vz-canvas"></canvas>
    <div class="vz-bigpct"><span class="i">0</span><small></small></div>
    <div class="vz-tip"></div>`;
  const cv = host.querySelector('canvas'), ctx = cv.getContext('2d');
  const pctI = host.querySelector('.vz-bigpct .i'), pctD = host.querySelector('.vz-bigpct small'), tip = host.querySelector('.vz-tip');
  const base = document.createElement('canvas'), bx = base.getContext('2d');
  const tr = new Tracker(CELLS);
  let theme = opts.theme, reduce = opts.reduceMotion;
  let L = {}, hot = [], parts = [], arcs = [], burst = [], fx = new Map(), vRows = 0, gen = -1;
  let hover = -1, dirty = true, raf = 0, last = performance.now(), alive = true;

  const cxy = i => [(i % COLS) * L.pitch, ((i / COLS) | 0) * L.pitch];
  const ctr = i => { const [x, y] = cxy(i); return [L.ox + x + L.cell / 2, L.oy + y + L.cell / 2]; };
  const fxOf = id => { if (!fx.has(id)) fx.set(id, { hit: 0, flash: 0, acc: 0 }); return fx.get(id); };

  function layout() {
    const dpr = Math.min(2, devicePixelRatio || 1), r = host.getBoundingClientRect();
    if (!r.width || !r.height) return;
    const W = r.width, H = r.height;
    cv.width = Math.round(W * dpr); cv.height = Math.round(H * dpr);
    const gap = 3, cell = Math.max(4, Math.min((W - 72 - gap * (COLS - 1)) / COLS, (H - 150 - gap * (ROWS - 1)) / ROWS));
    const pitch = cell + gap, gw = COLS * pitch - gap, gh = ROWS * pitch - gap;
    L = { W, H, dpr, gap, cell, pitch, gw, gh, ox: (W - gw) / 2, oy: Math.max(96, (H - gh) / 2 + 30), r: Math.min(2.5, cell * .18) };
    base.width = Math.round(gw * dpr); base.height = Math.round(gh * dpr);
    bx.setTransform(dpr, 0, 0, dpr, 0, 0);
    repaintAll();
  }

  function paintCell(i) {
    const [x, y] = cxy(i), o = tr.owner[i];
    bx.clearRect(x - .5, y - .5, L.cell + 1, L.cell + 1);
    bx.fillStyle = o >= 0 ? rgba(theme.rgb[o % 16], .6) : 'rgba(255,255,255,.045)';
    bx.beginPath(); bx.roundRect(x, y, L.cell, L.cell, L.r); bx.fill();
  }
  function paintRowOK(row) {
    for (let c = 0; c < COLS; c++) {
      const x = c * L.pitch, y = row * L.pitch;
      bx.clearRect(x - .5, y - .5, L.cell + 1, L.cell + 1);
      bx.fillStyle = rgba(theme.okRgb, .5); bx.beginPath(); bx.roundRect(x, y, L.cell, L.cell, L.r); bx.fill();
    }
  }
  function repaintAll() {
    if (!L.cell) return;
    bx.clearRect(0, 0, L.gw, L.gh);
    for (let i = 0; i < CELLS; i++) paintCell(i);
    for (let k = 0; k < vRows; k++) paintRowOK(k);
    dirty = true;
  }

  function onEvents(now) {
    for (const ev of tr.drainEvents()) {
      if (ev.type === 'steal') arcs.push({ ...ev, t0: now });
      else if (ev.type === 'reconnect') fxOf(ev.conn).flash = 1;
      else if (ev.type === 'state' && ev.to === 'done' && ev.from === 'verifying' && !reduce) {
        const cx = L.ox + L.gw / 2, cy = L.oy + L.gh / 2;
        for (let k = 0; k < 320; k++) {
          const [x, y] = ctr((Math.random() * CELLS) | 0), a = Math.atan2(y - cy, x - cx) + rand(-.4, .4), v = rand(120, 620);
          burst.push({ x, y, vx: Math.cos(a) * v, vy: Math.sin(a) * v, life: 1, d: rand(.6, 1.4), c: Math.random() < .6 ? theme.okRgb : mix(theme.okRgb, theme.warmRgb, .6) });
        }
      }
    }
  }

  function render(now, dt) {
    if (tr.gen !== gen) { gen = tr.gen; hot = []; parts = []; arcs = []; burst = []; fx.clear(); vRows = 0; repaintAll(); }
    tr.frame(now);
    for (const i of tr.drainFresh()) { paintCell(i); if (tr.at[i] > now - 1000) hot.push(i); }
    onEvents(now);
    const target = Math.min(ROWS, Math.floor(tr.verifyFrac() * ROWS + (tr.state === 'done' ? 1 : 0)));
    while (vRows < target) paintRowOK(vRows++);

    const st = tr.state, running = st === 'downloading' || st === 'probing' || st === 'checking' || st === 'verifying';
    if (!running && !burst.length && !hot.length && !arcs.length && !dirty) return;
    dirty = false;
    const { W, H, dpr, cell, ox, oy, r } = L;
    if (!cell) return;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0); ctx.clearRect(0, 0, W, H);
    ctx.drawImage(base, ox, oy, L.gw, L.gh);

    for (const t of tr.territories(now)) {
      const col = t.state === 'retry' ? theme.errRgb : theme.rgb[t.conn % 16];
      ctx.fillStyle = rgba(col, .075);
      for (let i = Math.max(0, t.from); i < t.to;) {
        const row = (i / COLS) | 0, endRow = Math.min(t.to, (row + 1) * COLS), [x, y] = cxy(i);
        ctx.fillRect(ox + x, oy + y + cell * .42, (endRow - i) * L.pitch - L.gap, cell * .16);
        i = endRow;
      }
    }
    for (let k = hot.length - 1; k >= 0; k--) {
      const i = hot[k], h = Math.exp(-(now - tr.at[i]) / 450);
      if (h < .03) { hot.splice(k, 1); continue; }
      const [x, y] = cxy(i);
      ctx.fillStyle = rgba(theme.warmRgb, h * .8); ctx.beginPath(); ctx.roundRect(ox + x, oy + y, cell, cell, r); ctx.fill();
    }

    ctx.globalCompositeOperation = 'lighter';
    const heads = tr.heads(now), hp = new Map();
    for (const h of heads) { const i = Math.min(Math.ceil(h.endCell) - 1, Math.floor(h.cell)); hp.set(h.id, Math.max(0, i)); }
    if (!reduce) for (const h of heads) {
      if (h.state !== 'active') continue;
      const f = fxOf(h.id);
      f.acc += h.speed * dt / .9e6;
      while (f.acc >= 1 && parts.length < 600) { f.acc--; parts.push({ id: h.id, a: rand(0, TAU), r0: rand(70, 200) + cell * 4, t: 0, d: rand(.45, .8), w: rand(.7, 1.7), curl: rand(-1, 1) }); }
      if (parts.length >= 600) f.acc = 0;
    }
    for (let k = parts.length - 1; k >= 0; k--) {
      const p = parts[k]; p.t += dt / p.d;
      const i = hp.get(p.id);
      if (p.t >= 1 || i === undefined) { if (p.t >= 1) fxOf(p.id).hit = 1; parts.splice(k, 1); continue; }
      const [hx, hy] = ctr(i), sx = hx + Math.cos(p.a) * p.r0, sy = hy + Math.sin(p.a) * p.r0 * .7;
      const P = q => { const e = q * q, o = Math.sin(q * Math.PI) * 36 * p.curl, dx = hx - sx, dy = hy - sy, l = Math.hypot(dx, dy) || 1; return [lerp(sx, hx, e) - dy / l * o, lerp(sy, hy, e) + dx / l * o]; };
      const [x1, y1] = P(Math.max(0, p.t - .1)), [x2, y2] = P(p.t);
      ctx.strokeStyle = rgba(mix(theme.rgb[p.id % 16], theme.warmRgb, .25), .08 + .8 * p.t); ctx.lineWidth = p.w;
      ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2); ctx.stroke();
    }
    for (const h of heads) {
      const f = fxOf(h.id); f.hit = Math.max(0, f.hit - dt * 4); f.flash = Math.max(0, f.flash - dt * 1.8);
      const i = hp.get(h.id), [x, y] = cxy(i), X = ox + x, Y = oy + y, cx = X + cell / 2, cy = Y + cell / 2, col = theme.rgb[h.id % 16];
      if (h.state === 'active') {
        const fr = h.cell - Math.floor(h.cell), gs = cell * (3.2 + f.hit * .7 + f.flash * 3);
        ctx.drawImage(glowSprite(col, theme.warmRgb), cx - gs, cy - gs, gs * 2, gs * 2);
        ctx.fillStyle = rgba(theme.warmRgb, .95); ctx.beginPath(); ctx.roundRect(X, Y, Math.max(1.5, cell * fr), cell, r); ctx.fill();
      } else if (h.state === 'retry') {
        const b = .5 + .5 * Math.sin(now / 1000 * 14), gs = cell * 3;
        ctx.globalAlpha = .35 + .65 * b; ctx.drawImage(glowSprite(theme.errRgb), cx - gs, cy - gs, gs * 2, gs * 2); ctx.globalAlpha = 1;
        ctx.strokeStyle = rgba(theme.errRgb, .9); ctx.lineWidth = 2; ctx.lineCap = 'round';
        ctx.beginPath(); ctx.arc(cx, cy, cell * 1.1, now / 1000 * 7, now / 1000 * 7 + 1.7); ctx.stroke(); ctx.lineCap = 'butt';
      } else if (!arcs.some(a => a.conn === h.id && now - a.t0 < ARC * 1000)) {
        const k = (now / 1000 * 1.8) % 1; ctx.strokeStyle = rgba(col, 1 - k); ctx.lineWidth = 1.5;
        ctx.beginPath(); ctx.arc(cx, cy, cell * (.6 + k * 1.6), 0, TAU); ctx.stroke();
      }
      if (f.flash > 0) { ctx.strokeStyle = rgba(col, f.flash); ctx.lineWidth = 1.6; ctx.beginPath(); ctx.arc(cx, cy, cell * (.8 + (1 - f.flash) * 3.5), 0, TAU); ctx.stroke(); }
    }
    for (let k = arcs.length - 1; k >= 0; k--) {
      const a = arcs[k], u = (now - a.t0) / (ARC * 1000);
      if (u > 1.05 || st !== 'downloading') { arcs.splice(k, 1); continue; }
      const A = ctr(a.from), B = ctr(a.to), d = Math.hypot(B[0] - A[0], B[1] - A[1]), C = [(A[0] + B[0]) / 2, Math.min(A[1], B[1]) - 30 - d * .25];
      const p = ease(clamp(u)), col = theme.rgb[a.conn % 16];
      ctx.lineWidth = 2;
      for (let q = 0; q < 18; q++) {
        const b0 = bz(A, C, B, p * q / 18), b1 = bz(A, C, B, p * (q + 1) / 18);
        ctx.strokeStyle = rgba(col, (q / 18) * .85); ctx.beginPath(); ctx.moveTo(b0[0], b0[1]); ctx.lineTo(b1[0], b1[1]); ctx.stroke();
      }
      const P = bz(A, C, B, p), gs = cell * 3.4;
      ctx.drawImage(glowSprite(col, theme.warmRgb), P[0] - gs, P[1] - gs, gs * 2, gs * 2);
    }
    if (st === 'verifying') {
      const y = oy + clamp(tr.verifyFrac()) * L.gh, gr = ctx.createLinearGradient(0, y - 60, 0, y);
      gr.addColorStop(0, rgba(theme.okRgb, 0)); gr.addColorStop(1, rgba(theme.okRgb, .35));
      ctx.fillStyle = gr; ctx.fillRect(ox - 12, y - 60, L.gw + 24, 60);
      ctx.fillStyle = rgba(mix(theme.okRgb, [255, 255, 255], .7), .95); ctx.fillRect(ox - 12, y, L.gw + 24, 1.5);
    }
    for (let k = burst.length - 1; k >= 0; k--) {
      const b = burst[k]; b.life -= dt / b.d;
      if (b.life <= 0) { burst.splice(k, 1); continue; }
      b.vx *= Math.pow(.18, dt); b.vy *= Math.pow(.18, dt);
      const nx = b.x + b.vx * dt, ny = b.y + b.vy * dt;
      ctx.strokeStyle = rgba(b.c, b.life); ctx.lineWidth = 1.5;
      ctx.beginPath(); ctx.moveTo(b.x - b.vx * .04, b.y - b.vy * .04); ctx.lineTo(nx, ny); ctx.stroke();
      b.x = nx; b.y = ny;
    }
    ctx.globalCompositeOperation = 'source-over';
    if (hover >= 0) { const [x, y] = cxy(hover); ctx.strokeStyle = '#fff'; ctx.lineWidth = 1.5; ctx.beginPath(); ctx.roundRect(ox + x - 1, oy + y - 1, cell + 2, cell + 2, r + 1); ctx.stroke(); }
  }

  function loop(now) {
    if (!alive) return;
    const dt = Math.min(.05, (now - last) / 1000); last = now;
    render(now, dt);
    raf = requestAnimationFrame(loop);
  }

  function showTip(x, y) {
    if (hover < 0 || !tr.snap || !(tr.snap.size > 0)) { tip.style.opacity = 0; return; }
    const i = hover, o = tr.owner[i], sz = tr.snap.size / CELLS, ok = ((i / COLS) | 0) < vRows;
    tip.innerHTML = `${t('viz.bytemap.block', { i })} <span class="d">· ${fmtBytes(i * sz)} → ${fmtBytes((i + 1) * sz)}</span><br>` +
      (ok ? `<span style="color:var(--ok)">${t('viz.bytemap.hashed')}</span>` : o >= 0 ? `<span style="color:${theme.palette[o % 16]}">${t('viz.bytemap.conn', { n: o + 1 })}</span>` : `<span class="d">${t('viz.bytemap.waiting')}</span>`);
    tip.style.transform = `translate(${Math.min(x + 14, L.W - tip.offsetWidth - 6)}px,${y + 16}px)`; tip.style.opacity = 1;
  }
  const onMove = ev => {
    const r = host.getBoundingClientRect(), x = ev.clientX - r.left, y = ev.clientY - r.top;
    const c = Math.floor((x - L.ox) / L.pitch), w = Math.floor((y - L.oy) / L.pitch);
    const nh = (c >= 0 && c < COLS && w >= 0 && w < ROWS) ? w * COLS + c : -1;
    if (nh !== hover) dirty = true;
    hover = nh; showTip(x, y);
  };
  const onLeave = () => { hover = -1; tip.style.opacity = 0; dirty = true; };
  host.addEventListener('pointermove', onMove);
  host.addEventListener('pointerleave', onLeave);
  const ro = new ResizeObserver(layout); ro.observe(host);
  layout();
  raf = requestAnimationFrame(loop);

  return {
    ingest(snap) {
      tr.ingest(snap);
      const p = tr.pct();
      pctI.textContent = tr.snap ? Math.floor(p) : '—';
      pctD.textContent = tr.snap ? fracPct(p) : '';
      host.querySelector('.vz-bigpct').classList.toggle('ok', tr.state === 'done');
      dirty = true;
    },
    setTheme(t) { theme = t; repaintAll(); },
    setReduceMotion(b) { reduce = b; if (b) parts = []; },
    destroy() { alive = false; cancelAnimationFrame(raf); ro.disconnect(); host.removeEventListener('pointermove', onMove); host.removeEventListener('pointerleave', onLeave); host.innerHTML = ''; },
  };
}

const bz = (A, C, B, u) => { const v = 1 - u; return [v * v * A[0] + 2 * v * u * C[0] + u * u * B[0], v * v * A[1] + 2 * v * u * C[1] + u * u * B[1]]; };
