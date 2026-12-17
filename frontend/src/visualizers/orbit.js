// Orbite (issue de la démo medium-2) : le fichier est un anneau ; chaque connexion le remplit
// depuis sa tête lumineuse, les données arrivent de l'extérieur en particules, un partage de
// plage fait sauter la tête à travers l'anneau, la fin déclenche un balayage et un éclat.
// Palette du thème au lieu des teintes bleu-violet d'origine.
import { Tracker } from '../core/tracker.js';
import { clamp, rand, lerp, ease, easeOut, mix, rgba, glowSprite, fmtBytes, fmtSpeed, fmtTime, fracPct } from '../core/util.js';
import { t } from '../i18n/index.js';

const CELLS = 1024, TAU = Math.PI * 2, JUMP = .6;

export default {
  id: 'orbit',
  label: { fr: 'Orbite', en: 'Orbit' },
  description: {
    fr: 'Le fichier en anneau, rempli depuis des têtes lumineuses où convergent les données. Spectaculaire et léger (Canvas 2D).',
    en: 'The file as a ring, filled from glowing heads where the data converges. Spectacular and light (Canvas 2D).',
  },
  strings: {
    fr: { 'viz.orbit.left': 'restant' },
    en: { 'viz.orbit.left': 'left' },
  },
  // Vignette de l'écran Réglages (SVG 120×60) ; var(--c0)… = couleurs des connexions du thème.
  preview: () => '<svg viewBox="0 0 120 60"><circle cx="60" cy="30" r="22" fill="none" stroke="rgba(255,255,255,.1)" stroke-width="5"/><path d="M60 8a22 22 0 0 1 21 15" fill="none" stroke="var(--c0)" stroke-width="5"/><path d="M82 34a22 22 0 0 1-15 17" fill="none" stroke="var(--c1)" stroke-width="5"/><path d="M45 46a22 22 0 0 1-6-22" fill="none" stroke="var(--c2)" stroke-width="5"/><circle cx="81" cy="23" r="3" fill="#fff"/></svg>',
  create,
};

function create(host, opts) {
  host.innerHTML = `<canvas class="vz-canvas"></canvas>
    <div class="or-center"><div class="or-pct"><span class="i">—</span><small></small></div>
    <div class="or-sub"></div><div class="or-spd"></div></div>
    <div class="or-ok"><svg viewBox="0 0 52 52"><circle cx="26" cy="26" r="24"/><path d="M15 27l7 7 15-16"/></svg></div>`;
  const cv = host.querySelector('canvas'), ctx = cv.getContext('2d');
  const centerEl = host.querySelector('.or-center'), okEl = host.querySelector('.or-ok');
  const pctI = host.querySelector('.or-pct .i'), pctD = host.querySelector('.or-pct small');
  const subEl = host.querySelector('.or-sub'), spdEl = host.querySelector('.or-spd');
  const tr = new Tracker(CELLS);
  let theme = opts.theme, reduce = opts.reduceMotion, alive = true, raf = 0, last = performance.now();
  let W = 0, H = 0, G = {}, gen = -1, parts = [], burst = [], jumps = new Map(), fx = new Map(), hist = [], doneAt = -1;

  const fxOf = id => { if (!fx.has(id)) fx.set(id, { hit: 0, flash: 0, acc: 0 }); return fx.get(id); };
  const ang = c => -Math.PI / 2 + c / CELLS * TAU;
  const pt = (c, r) => { const a = ang(c); return [G.cx + Math.cos(a) * r, G.cy + Math.sin(a) * r]; };
  const arc = (a, b, r) => { ctx.beginPath(); ctx.arc(G.cx, G.cy, r, ang(a), ang(b)); };

  function resize() {
    const dpr = Math.min(2, devicePixelRatio || 1), r = cv.getBoundingClientRect();
    W = r.width; H = r.height;
    if (!W || !H) return;
    cv.width = Math.round(W * dpr); cv.height = Math.round(H * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const R = Math.min(W, H - 90) * .34;
    G = { cx: W / 2, cy: H / 2 + 10, R, rw: Math.max(9, R * .075) };
    host.style.setProperty('--R', R + 'px');
  }

  function jumpCurve(j) {
    const p0 = pt(j.from, G.R), p2 = pt(j.to, G.R), mx = (p0[0] + p2[0]) / 2, my = (p0[1] + p2[1]) / 2;
    return [p0, [lerp(mx, G.cx, .55), lerp(my, G.cy, .55)], p2];
  }
  const bez = (p0, p1, p2, t) => { const u = 1 - t; return [u * u * p0[0] + 2 * u * t * p1[0] + t * t * p2[0], u * u * p0[1] + 2 * u * t * p1[1] + t * t * p2[1]]; };
  function headPos(h, now) {
    const j = jumps.get(h.id);
    if (j) { const u = clamp((now - j.t0) / (JUMP * 1000)); if (u < 1) { const [a, b, c] = jumpCurve(j); return bez(a, b, c, ease(u)); } }
    return pt(h.cell, G.R);
  }

  function render(now, dt) {
    if (!G.R) return;
    if (tr.gen !== gen) { gen = tr.gen; parts = []; burst = []; jumps.clear(); fx.clear(); hist = []; doneAt = tr.state === 'done' ? now - 1e5 : -1; }
    tr.frame(now); tr.drainFresh();
    for (const ev of tr.drainEvents()) {
      if (ev.type === 'steal') jumps.set(ev.conn, { from: ev.from, to: ev.to, t0: now });
      else if (ev.type === 'reconnect') fxOf(ev.conn).flash = 1;
      else if (ev.type === 'state' && ev.to === 'done') doneAt = ev.from === 'verifying' ? now : now - 1e5;
    }
    const { cx, cy, R, rw } = G, st = tr.state, prog = tr.snap ? tr.progress(now) : 0;
    const fin = doneAt >= 0 ? (now - doneAt) / 1000 : -1;
    ctx.clearRect(0, 0, W, H);

    let g = ctx.createRadialGradient(cx, cy, R * .2, cx, cy, R * 1.6);
    g.addColorStop(0, rgba(theme.diskOutRgb, .05 + .08 * prog)); g.addColorStop(1, 'rgba(0,0,0,0)');
    ctx.fillStyle = g; ctx.fillRect(0, 0, W, H);

    for (let i = 0; i < 120; i++) {
      const a = i / 120 * TAU - Math.PI / 2, long = i % 10 === 0, r1 = R + rw * .9 + 4, r2 = r1 + (long ? 9 : 4);
      ctx.strokeStyle = i / 120 < prog ? rgba(theme.diskInRgb, long ? .7 : .45) : `rgba(255,255,255,${long ? .14 : .07})`;
      ctx.lineWidth = long ? 1.4 : 1;
      ctx.beginPath(); ctx.moveTo(cx + Math.cos(a) * r1, cy + Math.sin(a) * r1); ctx.lineTo(cx + Math.cos(a) * r2, cy + Math.sin(a) * r2); ctx.stroke();
    }
    ctx.lineWidth = rw; ctx.strokeStyle = 'rgba(255,255,255,.035)'; ctx.beginPath(); ctx.arc(cx, cy, R, 0, TAU); ctx.stroke();
    ctx.lineWidth = 1; ctx.strokeStyle = 'rgba(255,255,255,.06)'; ctx.beginPath(); ctx.arc(cx, cy, R - rw / 2 - 5, 0, TAU); ctx.stroke();

    for (const t of tr.territories(now)) {
      if (t.to <= t.from) continue;
      const col = t.state === 'retry' ? theme.errRgb : theme.rgb[t.conn % 16];
      arc(t.from, t.to, R); ctx.lineWidth = rw; ctx.strokeStyle = rgba(col, .07); ctx.stroke();
      arc(t.from, t.to, R - rw / 2 - 5); ctx.lineWidth = 2; ctx.setLineDash([2, 5]); ctx.strokeStyle = rgba(col, .55); ctx.stroke(); ctx.setLineDash([]);
      const [x1, y1] = pt(t.to, R - rw / 2 - 8), [x2, y2] = pt(t.to, R + rw / 2 + 3);
      ctx.strokeStyle = rgba(col, .7); ctx.lineWidth = 1.5; ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2); ctx.stroke();
    }

    // cellules reçues, regroupées en arcs continus par connexion
    const mos = fin < 0 ? 1 : 1 - clamp((fin - .5) / .7);
    ctx.globalCompositeOperation = 'lighter';
    if (mos > 0) {
      let i = 0;
      while (i < CELLS) {
        const o = tr.owner[i];
        if (o < 0) { i++; continue; }
        let j = i; while (j < CELLS && tr.owner[j] === o) j++;
        const c = theme.rgb[o % 16];
        arc(i, j, R);
        ctx.lineWidth = rw * 2.6; ctx.strokeStyle = rgba(c, .09 * mos); ctx.stroke();
        ctx.lineWidth = rw; ctx.strokeStyle = rgba(c, .82 * mos); ctx.stroke();
        ctx.lineWidth = rw * .18; ctx.strokeStyle = rgba(mix(c, theme.warmRgb, .7), .5 * mos); ctx.stroke();
        i = j;
      }
    }
    // empreinte : un balayage de la couleur « ok » fait le tour
    const vf = tr.verifyFrac();
    if (st === 'verifying' && vf > 0) {
      arc(0, vf * CELLS, R); ctx.lineWidth = rw * .5; ctx.strokeStyle = rgba(theme.okRgb, .75); ctx.stroke();
      const [hx, hy] = pt(vf * CELLS, R), gs = rw * 4; ctx.drawImage(glowSprite(theme.okRgb), hx - gs, hy - gs, gs * 2, gs * 2);
    }
    if (fin >= 0) {
      const ua = clamp((fin - .5) / .7), cg = ctx.createConicGradient(-Math.PI / 2, cx, cy);
      cg.addColorStop(0, theme.ok); cg.addColorStop(.5, theme.palette[0]); cg.addColorStop(1, theme.ok);
      ctx.strokeStyle = cg;
      ctx.lineWidth = rw * 3; ctx.globalAlpha = ua * .15; ctx.beginPath(); ctx.arc(cx, cy, R, 0, TAU); ctx.stroke();
      ctx.lineWidth = rw; ctx.globalAlpha = ua * .9; ctx.stroke(); ctx.globalAlpha = 1;
      const sw = clamp(fin / 1.0);
      if (sw < 1) {
        const a1 = -Math.PI / 2 + ease(sw) * TAU;
        ctx.lineWidth = rw * .6; ctx.strokeStyle = 'rgba(255,255,255,.6)'; ctx.beginPath(); ctx.arc(cx, cy, R, Math.max(-Math.PI / 2, a1 - 1.2), a1); ctx.stroke();
      }
      if (fin > .95 && fin < 1.1 && !burst.length && !reduce) {
        for (let k = 0; k < 260; k++) {
          const a = rand(0, TAU), v = rand(60, 520);
          burst.push({ x: cx + Math.cos(a) * R, y: cy + Math.sin(a) * R, vx: Math.cos(a) * v, vy: Math.sin(a) * v, life: 1, d: rand(.6, 1.4), c: theme.rgb[(k * 7) % 16] });
        }
      }
      for (let w = 0; w < 3; w++) {
        const f = fin - .95 - w * .15; if (f <= 0 || f > 1.4) continue;
        ctx.strokeStyle = rgba(theme.diskInRgb, (1 - f / 1.4) * .6); ctx.lineWidth = 2 * (1 - f / 1.4) + .5;
        ctx.beginPath(); ctx.arc(cx, cy, R + easeOut(f / 1.4) * R * 1.4, 0, TAU); ctx.stroke();
      }
    }

    const heads = tr.heads(now);
    if (!reduce && st === 'downloading') for (const h of heads) {
      if (h.state !== 'active') continue;
      const f = fxOf(h.id);
      f.acc += h.speed * dt / .75e6;
      while (f.acc >= 1 && parts.length < 900) { f.acc--; parts.push({ id: h.id, a: ang(h.cell) + rand(-1, 1), r0: R * rand(1.7, 2.7), t: 0, d: rand(.5, .85), w: rand(.7, 1.8), curl: rand(-1, 1) }); }
      if (parts.length >= 900) f.acc = 0;
    }
    const hmap = new Map(heads.map(h => [h.id, h]));
    for (let k = parts.length - 1; k >= 0; k--) {
      const p = parts[k]; p.t += dt / p.d;
      const h = hmap.get(p.id);
      if (p.t >= 1 || !h) { if (p.t >= 1) fxOf(p.id).hit = 1; parts.splice(k, 1); continue; }
      const [hx, hy] = headPos(h, now), sx = cx + Math.cos(p.a) * p.r0, sy = cy + Math.sin(p.a) * p.r0;
      const P = tt => { const e = tt * tt, o = Math.sin(tt * Math.PI) * 40 * p.curl, dx = hx - sx, dy = hy - sy, L = Math.hypot(dx, dy) || 1; return [lerp(sx, hx, e) - dy / L * o, lerp(sy, hy, e) + dx / L * o]; };
      const [x1, y1] = P(Math.max(0, p.t - .09)), [x2, y2] = P(p.t);
      ctx.strokeStyle = rgba(mix(theme.rgb[p.id % 16], theme.warmRgb, .3), (.1 + .75 * p.t) * (h.state === 'active' ? 1 : .3)); ctx.lineWidth = p.w;
      ctx.beginPath(); ctx.moveTo(x1, y1); ctx.lineTo(x2, y2); ctx.stroke();
    }
    for (const h of heads) {
      const f = fxOf(h.id); f.hit = Math.max(0, f.hit - dt * 4); f.flash = Math.max(0, f.flash - dt * 1.6);
      const col = theme.rgb[h.id % 16], j = jumps.get(h.id), t = now / 1000;
      if (j && (now - j.t0) < JUMP * 1000) {
        const [p0, p1, p2] = jumpCurve(j), e = ease(clamp((now - j.t0) / (JUMP * 1000)));
        ctx.lineWidth = 2;
        for (let k = 0; k < 20; k++) {
          const a = bez(p0, p1, p2, e * k / 20), b = bez(p0, p1, p2, e * (k + 1) / 20);
          ctx.strokeStyle = rgba(col, (k / 20) * .8); ctx.beginPath(); ctx.moveTo(a[0], a[1]); ctx.lineTo(b[0], b[1]); ctx.stroke();
        }
      }
      const [x, y] = headPos(h, now);
      if (h.state === 'retry') {
        const gs = rw * 3.2, bl = .5 + .5 * Math.sin(t * 14);
        ctx.globalAlpha = .4 + .6 * bl; ctx.drawImage(glowSprite(theme.errRgb), x - gs, y - gs, gs * 2, gs * 2); ctx.globalAlpha = 1;
        ctx.strokeStyle = rgba(theme.errRgb, .9); ctx.lineWidth = 2; ctx.lineCap = 'round';
        ctx.beginPath(); ctx.arc(x, y, rw * 1.3, t * 7, t * 7 + 1.6); ctx.stroke(); ctx.lineCap = 'butt';
      } else {
        const gs = rw * (3 + f.hit * .6 + f.flash * 2.5);
        ctx.drawImage(glowSprite(col, theme.warmRgb), x - gs, y - gs, gs * 2, gs * 2);
        ctx.fillStyle = '#fff'; ctx.beginPath(); ctx.arc(x, y, rw * .22, 0, TAU); ctx.fill();
      }
      if (f.flash > 0) { ctx.strokeStyle = rgba(col, f.flash); ctx.lineWidth = 2; ctx.beginPath(); ctx.arc(x, y, rw * (.8 + (1 - f.flash) * 3.5), 0, TAU); ctx.stroke(); }
      const [lx, ly] = pt(h.cell, R + rw + 30);
      ctx.font = '600 11px "Segoe UI",system-ui'; ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
      ctx.fillStyle = h.state === 'retry' ? rgba(theme.errRgb, 1) : rgba(col, .9);
      ctx.fillText('#' + (h.id + 1), lx, ly);
    }
    for (let k = burst.length - 1; k >= 0; k--) {
      const b = burst[k]; b.life -= dt / b.d;
      if (b.life <= 0) { burst.splice(k, 1); continue; }
      b.vx *= Math.pow(.2, dt); b.vy *= Math.pow(.2, dt);
      const nx = b.x + b.vx * dt, ny = b.y + b.vy * dt;
      ctx.strokeStyle = rgba(b.c, b.life); ctx.lineWidth = 1.5;
      ctx.beginPath(); ctx.moveTo(b.x - b.vx * .04, b.y - b.vy * .04); ctx.lineTo(nx, ny); ctx.stroke();
      b.x = nx; b.y = ny;
    }
    ctx.globalCompositeOperation = 'source-over';

    // courbe de débit dans l'anneau
    if (st === 'downloading' && hist.length > 2) {
      const w = R * .9, h = R * .2, x0 = cx - w / 2, y0 = cy + R * .58, n = 150;
      const max = Math.max(1e6, ...hist) * 1.25;
      ctx.beginPath();
      hist.forEach((v, i) => { const x = x0 + (i + n - hist.length) / (n - 1) * w, y = y0 - v / max * h; i ? ctx.lineTo(x, y) : ctx.moveTo(x, y); });
      ctx.strokeStyle = rgba(theme.diskInRgb, .85); ctx.lineWidth = 1.4; ctx.stroke();
      ctx.lineTo(x0 + w, y0); ctx.lineTo(x0 + (n - hist.length) / (n - 1) * w, y0); ctx.closePath();
      g = ctx.createLinearGradient(0, y0 - h, 0, y0); g.addColorStop(0, rgba(theme.diskOutRgb, .3)); g.addColorStop(1, rgba(theme.diskOutRgb, 0));
      ctx.fillStyle = g; ctx.fill();
    }
    centerEl.classList.toggle('hide', fin > .5);
    okEl.classList.toggle('on', fin > 1);
  }

  function loop(now) {
    if (!alive) return;
    const dt = Math.min(.05, (now - last) / 1000); last = now;
    render(now, dt);
    raf = requestAnimationFrame(loop);
  }
  const ro = new ResizeObserver(resize); ro.observe(cv);
  resize();
  raf = requestAnimationFrame(loop);

  return {
    ingest(snap) {
      tr.ingest(snap);
      if (snap && snap.state === 'downloading') { hist.push(snap.speed); if (hist.length > 150) hist.shift(); }
      const s = tr.snap, p = !tr.snap ? null : tr.pct();
      pctI.textContent = p === null ? '—' : Math.floor(p);
      pctD.textContent = p === null ? '' : fracPct(p);
      subEl.textContent = s && s.size ? `${fmtBytes(s.received)} / ${fmtBytes(s.size)}` : '';
      spdEl.innerHTML = s && s.state === 'downloading' ? `<b>${fmtSpeed(s.speed)}</b> ${t('u.MBps')} · <b>${fmtTime((s.size - s.received) / Math.max(1, s.speed))}</b> ${t('viz.orbit.left')}` : '';
    },
    setTheme(t) { theme = t; },
    setReduceMotion(b) { reduce = b; if (b) parts = []; },
    destroy() { alive = false; cancelAnimationFrame(raf); ro.disconnect(); host.innerHTML = ''; },
  };
}
