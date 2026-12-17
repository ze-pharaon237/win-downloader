// Désert : un personnage en bâtons traverse un désert jusqu'à la ligne d'arrivée.
//   - sa POSITION est la progression du téléchargement (départ → drapeau d'arrivée) ;
//   - son ALLURE suit le débit global (0 → 100 Mo/s, échelle logarithmique) : immobile, marche lente,
//     marche, footing, puis course de ninja penché, bras en arrière ;
//   - chaque CONNEXION est une étoile de sa couleur qui avance avec lui en oscillant : plus elle
//     débite, plus elle brille ; coupée, elle vacille en rouge ; un partage de partie lance une étoile filante ;
//   - chaque ÉTAT du téléchargement est une SCÈNE (pose du personnage + accessoires) : voir SCENES,
//     ajouter un état ou changer une scène ne touche rien d'autre.
// Canvas 2D. Le décor (silhouettes) est calculé une fois par téléchargement et par taille.
import { Tracker } from '../core/tracker.js';
import { clamp, lerp, mix, rgba, hexRgb, glowSprite, fracPct, fmtPct } from '../core/util.js';
import { t as tl } from '../i18n/index.js'; // pas « t » : c'est le temps dans l'animation

const REF_SPEED = 100e6;   // octets/s : allure maximale (course de ninja)
const TRACK = 6;           // longueur du parcours, en largeurs d'écran
const TAU = Math.PI * 2;

// Allure 0..1 : logarithmique, pour que 1 et 5 Mo/s ne donnent pas la même marche.
const gaitOf = bps => clamp(Math.log10(1 + bps / 1e6) / Math.log10(1 + REF_SPEED / 1e6));
const smooth = (a, b, x) => { const t = clamp((x - a) / (b - a)); return t * t * (3 - 2 * t); };
const hash = s => { let h = 2166136261; for (const ch of String(s)) h = Math.imul(h ^ ch.charCodeAt(0), 16777619); return h >>> 0; };
const rng = a => () => { a = (a + 0x6D2B79F5) | 0; let t = Math.imul(a ^ (a >>> 15), 1 | a); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };

// ---------- poses ----------
// Une pose = 13 nombres (angles en radians, 0 = segment vertical vers le bas, + = vers l'avant).
const LEAN = 0, BOB = 1, ROT = 2, TL = 3, KL = 4, TR = 5, KR = 6, AL = 7, EL = 8, AR = 9, ER = 10, HEAD = 11, LIFT = 12, NP = 13;
function put(o, lean, bob, rot, tl, kl, tr, kr, al, el, ar, er, head, lift = 0) {
  o[LEAN] = lean; o[BOB] = bob; o[ROT] = rot; o[TL] = tl; o[KL] = kl; o[TR] = tr; o[KR] = kr;
  o[AL] = al; o[EL] = el; o[AR] = ar; o[ER] = er; o[HEAD] = head; o[LIFT] = lift;
}

const standPose = (o, c) => put(o, .02, .03 * Math.sin(c.t * 2), 0, .06, .1, -.06, .1, .12, .18, -.12, .18, 0);

function runPose(o, c) {
  const g = c.gait, p = c.phase, A = lerp(.22, .95, g), K = lerp(.35, 1.75, g), nb = smooth(.72, .93, g);
  const sL = Math.sin(p), sR = -sL;
  const kl = .08 + K * Math.max(0, Math.cos(p + .5)), kr = .08 + K * Math.max(0, Math.cos(p + Math.PI + .5));
  const e = .25 + 1.3 * g;
  const al = lerp(-A * .9 * sL, -2.0 + .06 * Math.sin(p * 2), nb), ar = lerp(-A * .9 * sR, -1.85 + .06 * Math.cos(p * 2), nb);
  const lean = lerp(.03, .32, g) + .22 * nb;
  put(o, lean, .2 * g * Math.abs(sL), 0, A * sL, kl, A * sR, kr, al, lerp(e, .12, nb), ar, lerp(e, .12, nb), -lean * .5);
}
const sitPose = (o, c) => put(o, .25, .02 * Math.sin(c.t * 1.6), 0, 1.45, 1.55, 1.32, 1.42, .95, .5, .8, .62, .12 + .05 * Math.sin(c.t * .7));
const fallenPose = (o, c) => put(o, 0, 0, -1.52, .14, .1, .26, .18, 2.3, .2, -.5, .3, .25 + .04 * Math.sin(c.t * 2), .18);
const mapPose = (o, c) => put(o, .06, .02 * Math.sin(c.t * 2), 0, .05, .1, -.05, .1, .95, 1.0, .85, 1.12, .38);
const waitPose = (o, c) => put(o, .02, .02 * Math.sin(c.t * 2), 0, .04, .08, .22 + .14 * Math.max(0, Math.sin(c.t * 7)), .3, .5, 2.1, .4, 2.25, -.05);
const stretchPose = (o, c) => {
  const s = Math.sin(c.t * 3);
  put(o, .05 * s, 0, 0, .2, .05, -.2, .05, Math.PI - .25 + .3 * s, .1, Math.PI + .25 - .3 * s, .1, -.1 * s);
};
const scratchPose = (o, c) => put(o, .04, .02 * Math.sin(c.t * 2), 0, .06, .1, -.06, .1, .1, .2, 2.75, 1.95 + .25 * Math.sin(c.t * 13), .18);
function donePose(o, c) {
  const since = c.t - c.doneAt;
  if (since < 5) { // vient de finir : sauts de joie, bras en l'air
    const s = Math.abs(Math.sin(since * 4.2));
    put(o, -.05, s * .9, 0, .55 * s, 1.3 * s, .25 * s, 1.1 * s, Math.PI - .4 + .15 * Math.sin(since * 9), .1, Math.PI + .4 - .15 * Math.sin(since * 9), .1, -.25);
  } else { // à l'arrivée, mains sur les hanches
    put(o, -.03, .02 * Math.sin(c.t * 2), 0, .1, .1, -.1, .1, .35, -1.6, .3, -1.6, -.08);
  }
}

// ---------- scènes : une par état ----------
// pose(o, c) remplit la pose ; back / front dessinent des accessoires derrière / devant le personnage.
// c : { ctx, t, dt, gait, phase, U, x, ground, doneAt, j (articulations à l'écran), col, tr }
const SCENES = {
  idle: { pose: standPose },
  queued: { pose: waitPose, front: bubble('…') },
  probing: { pose: stretchPose },
  checking: { pose: stretchPose },
  downloading: { pose: runPose },
  paused: { pose: sitPose, back: drawRock, front: drawZz },
  error: { pose: fallenPose, front: drawDizzy },
  exists: { pose: scratchPose, front: bubble('?') },
  verifying: { pose: mapPose, front: drawMap },
  moving: { pose: standPose },
  done: { pose: donePose },
};

function drawRock(c) {
  const { ctx, U, x, ground, col } = c;
  ctx.fillStyle = col.rock;
  ctx.beginPath(); ctx.ellipse(x - U * .15, ground - U * .45, U * .8, U * .62, 0, Math.PI, 0); ctx.lineTo(x + U * .65, ground); ctx.lineTo(x - U * .95, ground); ctx.fill();
}
function drawZz(c) {
  const { ctx, U, j, t, col } = c;
  ctx.fillStyle = col.accent; ctx.font = `600 ${Math.round(U * .5)}px ${col.font}`;
  for (let i = 0; i < 3; i++) {
    const k = (t * .35 + i / 3) % 1;
    ctx.globalAlpha = Math.sin(k * Math.PI) * .9;
    ctx.fillText('z', j.hx + U * (.5 + k * .9), j.hy - U * (.4 + k * 1.6));
  }
  ctx.globalAlpha = 1;
}
function drawDizzy(c) {
  const { ctx, U, j, t, col } = c;
  for (let i = 0; i < 3; i++) {
    const a = t * 3 + i * TAU / 3, x = j.hx + Math.cos(a) * U * .7, y = j.hy - U * .55 + Math.sin(a) * U * .22;
    ctx.globalAlpha = .55 + .45 * Math.sin(a); star(ctx, x, y, U * .16, col.err);
  }
  ctx.globalAlpha = 1;
}
function drawMap(c) {
  const { ctx, U, j, col, tr } = c;
  const mx = (j.p[16] + j.p[20]) / 2, my = (j.p[17] + j.p[21]) / 2, w = U * 1.25, h = U * .85;
  ctx.fillStyle = col.paper; ctx.fillRect(mx - w / 2, my - h * .8, w, h);
  ctx.strokeStyle = rgba(col.bgRgb, .5); ctx.lineWidth = 1; ctx.setLineDash([2, 3]);
  ctx.beginPath(); ctx.moveTo(mx - w * .38, my - h * .1); ctx.quadraticCurveTo(mx, my - h * .7, mx + w * .38, my - h * .3); ctx.stroke(); ctx.setLineDash([]);
  ctx.fillStyle = col.ok; ctx.fillRect(mx - w * .4, my + h * .05, w * .8 * tr.verifyFrac(), U * .07);
}
function bubble(txt) {
  return c => {
    const { ctx, U, j, t, col } = c, y = j.hy - U * 1.15 + Math.sin(t * 3) * U * .06;
    ctx.fillStyle = rgba(col.txRgb, .1); ctx.strokeStyle = col.accent; ctx.lineWidth = 1.5;
    ctx.beginPath(); ctx.arc(j.hx + U * .55, y, U * .42, 0, TAU); ctx.fill(); ctx.stroke();
    ctx.fillStyle = col.accent; ctx.font = `700 ${Math.round(U * .5)}px ${col.font}`; ctx.textAlign = 'center';
    ctx.fillText(txt, j.hx + U * .55, y + U * .18); ctx.textAlign = 'start';
  };
}
function star(ctx, x, y, r, color) {
  ctx.fillStyle = color; ctx.beginPath();
  for (let i = 0; i < 8; i++) { const a = i * Math.PI / 4 - Math.PI / 2, rr = i % 2 ? r * .42 : r; ctx.lineTo(x + Math.cos(a) * rr, y + Math.sin(a) * rr); }
  ctx.fill();
}

export default {
  id: 'desert',
  label: { fr: 'Désert', en: 'Desert' },
  description: {
    fr: 'Un personnage traverse le désert jusqu\'à l\'arrivée : il marche ou court selon le débit, chaque connexion est une étoile qui l\'accompagne.',
    en: 'A stick figure crosses the desert to the finish line: it walks or runs with the speed, each connection is a star travelling along.',
  },
  strings: {
    fr: { 'viz.desert.start': 'DÉPART' },
    en: { 'viz.desert.start': 'START' },
  },
  preview: () => `<svg viewBox="0 0 120 60">
    <defs><linearGradient id="dsk" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--bg)"/><stop offset="1" stop-color="var(--accent)" stop-opacity=".35"/></linearGradient></defs>
    <rect width="120" height="60" fill="url(#dsk)"/>
    <circle cx="88" cy="36" r="8" fill="var(--accent)" opacity=".55"/>
    <path d="M0 40 L14 40 L18 30 L34 30 L38 40 L70 40 L74 33 L90 33 L94 40 L120 40 V60 H0Z" fill="var(--accent)" opacity=".18"/>
    <rect y="46" width="120" height="14" fill="var(--bg)" opacity=".7"/>
    <g stroke="var(--tx)" stroke-width="1.8" stroke-linecap="round" fill="none">
      <circle cx="47" cy="27" r="2.6"/><path d="M46 30 L43 38 M43 38 L47 42 L45 46 M43 38 L39 41 L36 44 M45 32 L39 30 M45 32 L37 33"/></g>
    <path d="M43 24.6 h8 M45 24.6 l.6 -2.2 h3.4 l.4 2.2" stroke="var(--accent)" stroke-width="1.3" fill="none"/>
    <path d="M100 46 V24" stroke="var(--tx)" stroke-width="1.2"/><path d="M100 24 h9 v6 h-9z" fill="var(--accent)"/>
    ${[[30, 12, 0], [52, 8, 1], [70, 15, 2], [40, 18, 3]].map(([x, y, c]) => `<circle cx="${x}" cy="${y}" r="1.8" fill="var(--c${c})"/><circle cx="${x}" cy="${y}" r="4" fill="var(--c${c})" opacity=".2"/>`).join('')}
  </svg>`,
  create,
};

function create(host, opts) {
  host.innerHTML = `<canvas class="vz-canvas"></canvas><div class="vz-bigpct"><span class="i">—</span><small></small></div>`;
  const cv = host.querySelector('canvas'), ctx = cv.getContext('2d');
  const pctI = host.querySelector('.vz-bigpct .i'), pctD = host.querySelector('.vz-bigpct small'), big = host.querySelector('.vz-bigpct');
  const tr = new Tracker(64);
  const font = getComputedStyle(document.body).getPropertyValue('--ui') || 'sans-serif';
  let theme = opts.theme, reduce = opts.reduceMotion, alive = true, raf = 0, timer = 0, W = 0, H = 0, dpr = 1;
  let col = null, world = null, seed = 1, gen = -1, last = 0;
  // état de l'animation
  let disp = 0, gait = 0, phase = 0, camX = 0, camVel = 0, doneAt = -1e9, stumbleAt = -1e9, sceneKey = 'idle';
  const pose = new Float32Array(NP), target = new Float32Array(NP);
  const stars = new Map(); // id de connexion → { b, flash, ph }
  const dust = Array.from({ length: 90 }, () => ({ life: 0 }));
  const sparks = Array.from({ length: 260 }, () => ({ life: 0 }));
  const shoots = Array.from({ length: 8 }, () => ({ life: 0 }));
  const weeds = [{ x: 0, r: 0 }, { x: 0, r: 0 }];
  const j = { p: new Float32Array(26), hx: 0, hy: 0 };
  standPose(pose, { t: 0 });

  // ---------- couleurs (dérivées du thème) ----------
  function colors() {
    const bg = hexRgb(theme.bg), warm = theme.diskOutRgb, tx = hexRgb(theme.tx);
    col = {
      bgRgb: bg, txRgb: tx, tx: theme.tx, accent: theme.accent, ok: theme.ok, err: theme.err, font,
      skyTop: mix(bg, warm, theme.light ? .04 : .07), skyLow: mix(bg, warm, theme.light ? .25 : .4),
      sun: mix(warm, [255, 255, 255], .35), far: rgba(mix(bg, warm, .26), 1), mid: rgba(mix(bg, warm, .14), 1),
      ground: rgba(mix(mix(bg, [0, 0, 0], theme.light ? .04 : .3), warm, .07), 1), detail: rgba(mix(bg, warm, .34), 1),
      rock: rgba(mix(bg, warm, .3), 1), paper: rgba(mix(tx, warm, .25), .92), wood: rgba(mix(warm, bg, .45), 1),
    };
  }
  colors();

  // ---------- décor ----------
  function build() {
    const r = rng(seed), L = W * TRACK, ground = H * .8;
    const mk = (len, base, amp, mesas) => {
      const p = new Path2D(); p.moveTo(0, H);
      let x = 0, y = base;
      p.lineTo(0, y);
      while (x < len) {
        if (mesas && r() < .55) { // plateau : montée raide, sommet plat, descente
          const h = amp * (.4 + r() * .6), w = W * (.06 + r() * .14);
          p.lineTo(x + W * .015, base - h); p.lineTo(x + W * .015 + w, base - h); p.lineTo(x + w + W * .035, base); x += w + W * (.05 + r() * .1);
        } else {
          for (let k = 0; k < 6; k++) { x += W * .03; y = base - amp * .25 * (1 + Math.sin(x * .004 + r() * 2)) * r(); p.lineTo(x, y); }
        }
      }
      p.lineTo(len, base); p.lineTo(len, H); p.closePath();
      return { p, len };
    };
    const props = [];
    for (let x = W * .5; x < L - W * .3; x += W * (.12 + r() * .3)) {
      const k = r();
      props.push({ x, kind: k < .45 ? 'cactus' : k < .8 ? 'rock' : 'bush', s: .7 + r() * .6, f: r() < .5 ? -1 : 1 });
    }
    const pebbles = Array.from({ length: 40 }, () => ({ x: r() * W * 2, y: r(), w: 1 + r() * 3 }));
    const bgStars = Array.from({ length: 70 }, () => ({ x: r(), y: r() * .55, s: r(), ph: r() * TAU }));
    world = { L, ground, far: mk((L - W) * .12 + W * 1.3, ground - H * .14, H * .2, true), mid: mk((L - W) * .35 + W * 1.3, ground - H * .04, H * .12, false),
      props, pebbles, bgStars, start: W * .22, finish: L - W * .22 };
    weeds[0].x = W * 1.1; weeds[1].x = W * 1.9;
  }

  const ro = new ResizeObserver(() => {
    dpr = Math.min(2, devicePixelRatio || 1); W = host.clientWidth; H = host.clientHeight;
    if (!W || !H) return;
    cv.width = Math.round(W * dpr); cv.height = Math.round(H * dpr); ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    build(); wake();
  });
  ro.observe(host);

  function wake() { if (!raf && !timer && alive) raf = requestAnimationFrame(loop); }

  // ---------- boucle ----------
  function loop(now) {
    raf = 0;
    if (!W || !world) return;
    const t = now / 1000, dt = Math.min(.1, last ? t - last : .016); last = t;
    const snap = tr.snap, st = snap ? snap.state : 'idle';
    if (tr.gen !== gen || (snap && hash(snap.id) !== seed)) { // autre téléchargement : nouveau paysage
      gen = tr.gen; const s = snap ? hash(snap.id) : 1;
      if (s !== seed) { seed = s; build(); }
      disp = snap ? tr.progress(now) : 0; stars.clear(); camX = -1; doneAt = -1e9;
    }
    for (const ev of tr.drainEvents()) {
      if (ev.type === 'state' && ev.to === 'done' && ev.from === 'verifying') { doneAt = t; if (!reduce) fireworks(); }
      else if (ev.type === 'drop') { stumbleAt = t; const s = stars.get(ev.conn); if (s) s.flash = -1; }
      else if (ev.type === 'reconnect') { const s = stars.get(ev.conn); if (s) s.flash = 1; }
      else if (ev.type === 'steal' && !reduce) shoot(ev.conn);
    }

    // progression → position ; débit → allure
    const prog = !snap ? 0 : st === 'done' || st === 'verifying' || st === 'moving' ? 1 : tr.progress(now);
    disp += (prog - disp) * Math.min(1, dt * 4);
    gait += ((st === 'downloading' ? gaitOf(snap.speed) : 0) - gait) * Math.min(1, dt * 2);
    phase = (phase + dt * lerp(.9, 3.3, gait) * TAU) % (TAU * 1000);
    const manW = world.start + disp * (world.finish - world.start);
    const cam = clamp(manW - W * .34, 0, world.L - W);
    camVel = camX < 0 ? 0 : (cam - camX) / dt; camX = cam;
    const x = manW - camX, U = clamp(H * .052, 12, 30);

    // pose de la scène, adoucie (transitions entre états)
    sceneKey = SCENES[st] ? st : 'idle';
    const c = { ctx, t, dt, gait, phase, U, x, ground: world.ground, doneAt, j, col, tr };
    SCENES[sceneKey].pose(target, c);
    const sw = Math.sin(Math.PI * clamp((t - stumbleAt) / .6)); // trébuchement après une coupure
    if (st === 'downloading' && sw > 0) { target[LEAN] += .55 * sw; target[AL] += 1.3 * sw * Math.sin(t * 22); target[AR] -= 1.1 * sw * Math.sin(t * 19); }
    const k = Math.min(1, dt * (st === 'downloading' ? 14 : 7));
    for (let i = 0; i < NP; i++) pose[i] += (target[i] - pose[i]) * k;

    draw(c);

    const busy = st === 'downloading' || st === 'probing' || st === 'checking' || st === 'verifying' || st === 'moving'
      || t - doneAt < 6 || Math.abs(prog - disp) > .0005 || sparks.some(s => s.life > 0);
    if (busy) raf = requestAnimationFrame(loop);
    else if (!reduce) timer = setTimeout(() => { timer = 0; wake(); }, 70); // scènes calmes : ~14 images/s
  }

  function draw(c) {
    const { t, U } = c, g = world.ground, sky = ctx.createLinearGradient(0, 0, 0, g);
    const aTop = theme.glass ? 0 : 1, aLow = theme.glass ? .55 : 1;
    sky.addColorStop(0, rgba(col.skyTop, aTop)); sky.addColorStop(1, rgba(col.skyLow, aLow));
    ctx.clearRect(0, 0, W, H);
    ctx.fillStyle = sky; ctx.fillRect(0, 0, W, g);
    // étoiles fixes (thèmes sombres) et soleil couchant
    if (!theme.light) for (const s of world.bgStars) {
      ctx.globalAlpha = .15 + .35 * s.s * (.6 + .4 * Math.sin(t * (.5 + s.s) + s.ph));
      ctx.fillStyle = col.tx; ctx.fillRect(((s.x * W * 1.3 - camX * .02) % (W * 1.3) + W * 1.3) % (W * 1.3) - W * .15, s.y * g, 1.4, 1.4);
    }
    ctx.globalAlpha = 1;
    const sx = W * .74 - camX * .015, sy = g - H * .2, sr = H * .085;
    ctx.globalAlpha = .55; ctx.drawImage(glowSprite(col.sun, col.sun), sx - sr * 3, sy - sr * 3, sr * 6, sr * 6); ctx.globalAlpha = 1;
    ctx.fillStyle = rgba(col.sun, .9); ctx.beginPath(); ctx.arc(sx, sy, sr, 0, TAU); ctx.fill();
    // plans éloignés (parallaxe)
    layer(world.far, .12, col.far); layer(world.mid, .35, col.mid);
    // étoiles des connexions
    drawStars(c);
    // sol
    ctx.fillStyle = col.ground; ctx.fillRect(0, g, W, H - g);
    ctx.fillStyle = col.detail;
    for (const p of world.pebbles) { const px = ((p.x - camX) % (W * 2) + W * 2) % (W * 2) - W * .5; ctx.fillRect(px, g + 4 + p.y * (H - g - 8), p.w, 1.2); }
    ctx.fillStyle = rgba(col.txRgb, .1); ctx.fillRect(0, g, W, 1);
    // décor proche, panneaux, départ et arrivée
    for (const p of world.props) { const px = p.x - camX; if (px > -U * 3 && px < W + U * 3) prop(p, px, g, U); }
    for (const m of [.25, .5, .75]) sign(world.start + m * (world.finish - world.start) - camX, g, U, fmtPct(Math.round(m * 100)));
    sign(world.start - U * 1.6 - camX, g, U, tl('viz.desert.start'));
    flag(world.finish + U * 1.4 - camX, g, U, t);
    tumbleweeds(c);
    // personnage et sa scène
    const sc = SCENES[sceneKey];
    joints(c);
    sc.back?.(c);
    figure(c);
    sc.front?.(c);
    // poussière et feux d'artifice
    if (sceneKey === 'downloading' && !reduce) kickDust(c);
    particles(dust, c.dt, (d) => { ctx.globalAlpha = d.life / d.max * .45; ctx.fillStyle = col.detail; ctx.beginPath(); ctx.arc(d.x, d.y, d.s * (1.6 - d.life / d.max), 0, TAU); ctx.fill(); });
    particles(sparks, c.dt, (s) => { ctx.globalAlpha = Math.min(1, s.life * 1.5); ctx.drawImage(glowSprite(s.c), s.x - 5, s.y - 5, 10, 10); }, 60);
    ctx.globalAlpha = 1;
  }

  function layer(l, f, fill) {
    ctx.save(); ctx.translate(-camX * f, 0); ctx.fillStyle = fill; ctx.fill(l.p); ctx.restore();
  }

  function prop(p, px, g, U) {
    ctx.fillStyle = col.detail; ctx.strokeStyle = col.detail; ctx.lineCap = 'round';
    const s = p.s * U;
    if (p.kind === 'cactus') {
      ctx.lineWidth = s * .42;
      ctx.beginPath(); ctx.moveTo(px, g); ctx.lineTo(px, g - s * 2.6);
      ctx.moveTo(px, g - s * 1.2); ctx.lineTo(px + p.f * s * .7, g - s * 1.2); ctx.lineTo(px + p.f * s * .7, g - s * 1.9);
      ctx.moveTo(px, g - s * 1.6); ctx.lineTo(px - p.f * s * .55, g - s * 1.6); ctx.lineTo(px - p.f * s * .55, g - s * 2.1);
      ctx.stroke();
    } else if (p.kind === 'rock') {
      ctx.beginPath(); ctx.ellipse(px, g, s * .7, s * .4, 0, Math.PI, 0); ctx.fill();
    } else {
      ctx.lineWidth = 1.2; ctx.beginPath();
      for (let i = 0; i < 7; i++) { ctx.moveTo(px, g); ctx.lineTo(px + (i - 3) * s * .18, g - s * (.45 + .2 * Math.sin(i * 2.1))); }
      ctx.stroke();
    }
  }

  function sign(px, g, U, txt) {
    if (px < -U * 4 || px > W + U * 4) return;
    ctx.fillStyle = col.wood; ctx.fillRect(px - 1.5, g - U * 1.5, 3, U * 1.5);
    ctx.font = `700 ${Math.round(U * .42)}px ${font}`;
    const w = ctx.measureText(txt).width + U * .5;
    ctx.fillRect(px - w / 2, g - U * 2.1, w, U * .66);
    ctx.fillStyle = col.tx; ctx.textAlign = 'center'; ctx.fillText(txt, px, g - U * 1.62); ctx.textAlign = 'start';
  }

  function flag(px, g, U, t) {
    if (px < -U * 4 || px > W + U * 4) return;
    ctx.fillStyle = col.tx; ctx.fillRect(px - 1.5, g - U * 3.6, 3, U * 3.6);
    const cw = U * .4, rows = 3, cols = 4;
    for (let r = 0; r < rows; r++) for (let q = 0; q < cols; q++) {
      const wv = Math.sin(t * 5 - q * .9) * U * .12 * (q / cols);
      ctx.fillStyle = (r + q) % 2 ? col.accent : col.tx;
      ctx.fillRect(px + 1.5 + q * cw, g - U * 3.6 + r * cw + wv, cw + .5, cw + .5);
    }
  }

  function tumbleweeds(c) {
    const { U, dt, t } = c, g = world.ground;
    ctx.strokeStyle = col.detail; ctx.lineWidth = 1.1;
    for (const w of weeds) {
      w.x -= (camVel + U * 2.2) * dt; w.r -= (camVel + U * 2.2) * dt / (U * .5);
      if (w.x < -U * 2) w.x = W + U * 2 + Math.random() * W;
      const y = g - U * .5 - Math.abs(Math.sin(t * 3 + w.x * .01)) * U * .35;
      ctx.beginPath();
      for (let i = 0; i < 3; i++) ctx.ellipse(w.x, y, U * .5, U * (.2 + i * .14), w.r + i * 1.1, 0, TAU);
      ctx.stroke();
    }
  }

  // ---------- connexions : étoiles ----------
  function drawStars(c) {
    const snap = tr.snap;
    if (!snap || !snap.conns?.length) return;
    const { t, U, x } = c, n = snap.conns.length;
    let max = 1;
    for (const k of snap.conns) max = Math.max(max, k.speed);
    const spread = Math.min(W * .32, n * U * 1.25);
    snap.conns.forEach((k, i) => {
      let s = stars.get(k.id);
      if (!s) { s = { b: 0, flash: 0, ph: (k.id * 2.399) % TAU }; stars.set(k.id, s); }
      const want = snap.state !== 'downloading' ? .35 : k.state === 'active' ? .3 + .7 * (k.speed / max) : k.state === 'retry' ? .12 : .18;
      s.b += (want - s.b) * Math.min(1, c.dt * 3);
      s.flash *= Math.pow(.2, c.dt);
      const sx = x + U * 1.2 + (n > 1 ? (i / (n - 1) - .5) * 2 * spread : 0) + Math.sin(t * .7 + s.ph) * U * 1.1;
      const sy = world.ground * (.2 + .32 * ((i * 7) % 5) / 4) + Math.cos(t * .9 + s.ph * 1.3) * U * .55;
      s.x = sx; s.y = sy;
      const retry = k.state === 'retry' && snap.state === 'downloading';
      const rgb = retry ? theme.errRgb : theme.rgb[k.id % 16];
      const b = clamp(retry ? s.b + .25 * Math.sin(t * 14) : s.b + Math.max(0, s.flash));
      const gs = U * (.7 + 1.9 * b);
      ctx.globalAlpha = .25 + .75 * b; ctx.drawImage(glowSprite(rgb, theme.warmRgb), sx - gs, sy - gs, gs * 2, gs * 2);
      ctx.globalAlpha = .5 + .5 * b; star(ctx, sx, sy, U * (.18 + .22 * b), rgba(mix(rgb, [255, 255, 255], .55), 1));
    });
    ctx.globalAlpha = 1;
    // étoiles filantes (partage de partie)
    particles(shoots, c.dt, (s) => {
      const k = s.life / s.max, hx = s.x + s.vx * (1 - k) * s.max, hy = s.y + s.vy * (1 - k) * s.max;
      const gr = ctx.createLinearGradient(hx, hy, hx - s.vx * .25, hy - s.vy * .25);
      gr.addColorStop(0, rgba(s.c, k)); gr.addColorStop(1, rgba(s.c, 0));
      ctx.strokeStyle = gr; ctx.lineWidth = 2; ctx.beginPath(); ctx.moveTo(hx, hy); ctx.lineTo(hx - s.vx * .25, hy - s.vy * .25); ctx.stroke();
    }, 0, true);
  }

  function shoot(conn) {
    const s = stars.get(conn), p = shoots.find(q => q.life <= 0);
    if (!s || !p || s.x === undefined) return;
    Object.assign(p, { x: s.x, y: s.y, vx: (Math.random() < .5 ? -1 : 1) * W * .5, vy: H * .18, life: .8, max: .8, c: theme.rgb[conn % 16] });
  }

  function fireworks() {
    for (const [id, s] of stars) {
      if (s.x === undefined) continue;
      const rgb = theme.rgb[id % 16];
      for (let i = 0; i < 18; i++) {
        const p = sparks.find(q => q.life <= 0); if (!p) return;
        const a = Math.random() * TAU, v = 40 + Math.random() * 120;
        Object.assign(p, { x: s.x, y: s.y, vx: Math.cos(a) * v, vy: Math.sin(a) * v - 30, life: 1.2 + Math.random() * .8, max: 2, c: rgb });
      }
    }
  }

  function kickDust(c) {
    if (c.gait < .3 || Math.random() > c.gait * .7) return;
    const d = dust.find(q => q.life <= 0); if (!d) return;
    const f = c.j.p[9] > c.j.p[13] ? 8 : 12; // pied le plus bas
    Object.assign(d, { x: c.j.p[f], y: world.ground - 2, vx: -(30 + 60 * c.gait), vy: -10 - Math.random() * 20, s: 1.5 + c.gait * 3, life: .6, max: .6 });
  }

  // gravité g (px/s²) pour les étincelles ; shooting : pas de déplacement ici (dessiné par la fonction)
  function particles(arr, dt, paint, grav = 0, still = false) {
    for (const p of arr) {
      if (p.life <= 0) continue;
      p.life -= dt;
      if (p.life <= 0) continue;
      if (!still) { p.x += p.vx * dt; p.y += p.vy * dt; p.vy += grav * dt; }
      paint(p);
    }
  }

  // ---------- personnage ----------
  // Articulations à l'écran dans j.p (x, y) : 0 hanche, 2 cou, 4 tête, 6 genou et 8 pied du côté proche,
  // 10 genou et 12 pied du côté éloigné, 14 coude et 16 main proches, 18 coude et 20 main éloignés.
  function joints(c) {
    const { U, x } = c, g = world.ground, P = pose, p = j.p;
    const T = U * 1.25, A = U * .8, hr = U * .38;
    const fl = U * Math.cos(P[TL]) + U * Math.cos(P[TL] - P[KL]), fr = U * Math.cos(P[TR]) + U * Math.cos(P[TR] - P[KR]);
    const hipH = Math.max(fl, fr) + P[BOB] * U + P[LIFT] * U;
    const cr = Math.cos(P[ROT]), sr = Math.sin(P[ROT]);
    const set = (i, lx, ly) => { p[i] = x + lx * cr - ly * sr; p[i + 1] = g + lx * sr + ly * cr; };
    const hx = 0, hy = -hipH;
    set(0, hx, hy);
    const nx = hx + T * Math.sin(P[LEAN]), ny = hy - T * Math.cos(P[LEAN]);
    set(2, nx, ny);
    set(4, nx + (hr + 2) * Math.sin(P[LEAN] + P[HEAD]), ny - (hr + 2) * Math.cos(P[LEAN] + P[HEAD]));
    const leg = (i, th, kn) => {
      const kx = hx + U * Math.sin(th), ky = hy + U * Math.cos(th);
      set(i, kx, ky); set(i + 2, kx + U * Math.sin(th - kn), ky + U * Math.cos(th - kn));
    };
    leg(6, P[TL], P[KL]); leg(10, P[TR], P[KR]);
    const arm = (i, a, e) => {
      const sx = nx - U * .12 * Math.sin(P[LEAN]), sy = ny + U * .12 * Math.cos(P[LEAN]);
      const ua = a + P[LEAN] * .5, ex = sx + A * Math.sin(ua), ey = sy + A * Math.cos(ua);
      set(i, ex, ey); set(i + 2, ex + A * Math.sin(ua + e), ey + A * Math.cos(ua + e));
    };
    arm(14, P[AL], P[EL]); arm(18, P[AR], P[ER]);
    j.hx = p[4]; j.hy = p[5];
  }

  function figure(c) {
    const { U, gait, t } = c, p = j.p, P = pose;
    ctx.lineCap = 'round'; ctx.lineJoin = 'round';
    const line = (...ix) => { ctx.beginPath(); ctx.moveTo(p[ix[0]], p[ix[0] + 1]); for (let i = 1; i < ix.length; i++) ctx.lineTo(p[ix[i]], p[ix[i] + 1]); ctx.stroke(); };
    // côté éloigné, un peu plus sombre
    ctx.lineWidth = U * .17; ctx.strokeStyle = rgba(col.txRgb, .55);
    line(0, 10, 12); line(2, 18, 20);
    // bandana : la pointe flotte derrière, d'autant plus que l'allure est rapide
    const nx = p[2], ny = p[3], fl = U * (.35 + 1.4 * gait);
    ctx.strokeStyle = col.accent; ctx.lineWidth = U * .14; ctx.beginPath(); ctx.moveTo(nx, ny + U * .08);
    for (let i = 1; i <= 4; i++) ctx.lineTo(nx - fl * i / 4, ny + U * .08 + Math.sin(t * (8 + 10 * gait) - i * 1.3) * U * .09 * i / 2 + i * U * (.12 - .1 * gait));
    ctx.stroke();
    // corps
    ctx.lineWidth = U * .19; ctx.strokeStyle = col.tx;
    line(0, 2); line(0, 6, 8); line(2, 14, 16);
    // tête et chapeau de cow-boy
    const hx = p[4], hy = p[5], hr = U * .38, a = P[ROT] + P[LEAN] + P[HEAD];
    ctx.fillStyle = col.tx; ctx.beginPath(); ctx.arc(hx, hy, hr, 0, TAU); ctx.fill();
    ctx.save(); ctx.translate(hx, hy); ctx.rotate(a);
    ctx.fillStyle = col.accent;
    ctx.beginPath(); ctx.ellipse(0, -hr * .55, hr * 1.55, hr * .22, 0, 0, TAU); ctx.fill();
    ctx.beginPath(); ctx.moveTo(-hr * .8, -hr * .6); ctx.quadraticCurveTo(-hr * .85, -hr * 1.65, 0, -hr * 1.5); ctx.quadraticCurveTo(hr * .85, -hr * 1.65, hr * .8, -hr * .6); ctx.fill();
    ctx.restore();
  }

  return {
    ingest(snap) {
      tr.ingest(snap);
      const p = tr.pct();
      pctI.textContent = tr.snap ? Math.floor(p) : '—';
      pctD.textContent = tr.snap ? fracPct(p) : '';
      big.classList.toggle('ok', tr.state === 'done');
      wake();
    },
    setTheme(t) { theme = t; colors(); wake(); },
    setReduceMotion(v) { reduce = v; wake(); },
    destroy() { alive = false; cancelAnimationFrame(raf); clearTimeout(timer); ro.disconnect(); host.innerHTML = ''; },
  };
}
