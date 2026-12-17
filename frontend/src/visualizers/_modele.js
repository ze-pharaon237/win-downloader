// MODÈLE DE VISUALISEUR — copier ce fichier, le renommer, l'ajouter dans visualizers/index.js.
// Documentation complète : docs/visualiseurs.md.
//
// Ce modèle fonctionne tel quel : une barre par connexion et le pourcentage. Il montre le contrat,
// le cycle d'animation économe et l'usage du Tracker ; remplace le dessin par le tien.
import { Tracker } from '../core/tracker.js';
import { rgba, fmtBytes, fracPct } from '../core/util.js';
import { t } from '../i18n/index.js'; // textes traduits (voir strings ci-dessous)

const CELLS = 400; // résolution : le fichier est découpé en CELLS cellules pour le Tracker

export default {
  id: 'modele',                 // identifiant unique : minuscules, chiffres, tirets (enregistré dans settings.json)
  // Nom et description affichés dans Réglages → Visualiseur : une entrée par langue (fr = référence ;
  // une langue absente retombe sur fr). Une chaîne simple marche aussi si on ne traduit pas.
  label: { fr: 'Modèle', en: 'Template' },
  description: { fr: 'Exemple minimal pour écrire un visualiseur.', en: 'Minimal example for writing a visualizer.' },
  // Textes dessinés ou affichés par le visualiseur : clés préfixées « viz.<id>. », lues avec t('clé', {params}).
  strings: {
    fr: { 'viz.modele.conn': 'connexion {n}' },
    en: { 'viz.modele.conn': 'connection {n}' },
  },
  // Vignette de Réglages → Visualiseur : SVG 120×60, couleurs des connexions en var(--c0)…var(--c15).
  preview: () => '<svg viewBox="0 0 120 60">' + [0, 1, 2, 3].map(i =>
    `<rect x="10" y="${10 + i * 11}" width="${30 + i * 18}" height="6" rx="3" fill="var(--c${i})"/>`).join('') + '</svg>',
  create,
};

// host : un <div> vide qui occupe toute la scène. opts : { theme, reduceMotion }.
function create(host, opts) {
  host.innerHTML = '<canvas class="vz-canvas"></canvas>';
  const cv = host.querySelector('canvas'), ctx = cv.getContext('2d');
  const tr = new Tracker(CELLS);
  let theme = opts.theme, reduce = opts.reduceMotion, raf = 0, alive = true, W = 0, H = 0;

  // Taille : suivre le conteneur, en tenant compte de la densité de l'écran (plafonnée à 2).
  const ro = new ResizeObserver(() => {
    const dpr = Math.min(2, devicePixelRatio || 1);
    W = host.clientWidth; H = host.clientHeight;
    cv.width = Math.round(W * dpr); cv.height = Math.round(H * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    wake();
  });
  ro.observe(host);

  // Boucle d'animation : elle ne tourne que s'il y a quelque chose qui bouge,
  // et s'arrête quand la fenêtre est cachée (le navigateur suspend requestAnimationFrame).
  function wake() { if (!raf && alive) raf = requestAnimationFrame(loop); }
  function loop(now) {
    raf = 0;
    tr.frame(now);                       // avance les cellules reçues entre deux instantanés
    for (const ev of tr.drainEvents()) { // { type: 'state' | 'steal' | 'drop' | 'reconnect', … }
      void ev;                           // ex. déclencher un effet sur un partage ('steal')
    }
    draw(now);
    if (tr.active && !reduce) wake();    // en cours : animation continue ; sinon une seule image
  }

  function draw(now) {
    ctx.clearRect(0, 0, W, H);
    if (!tr.snap) return;
    const heads = tr.heads(now);          // [{ id, state, speed, cell, startCell, endCell }]
    heads.forEach((h, i) => {
      const y = 70 + i * 16, w = (W - 80) * Math.min(1, h.speed / 20e6);
      ctx.fillStyle = rgba(theme.rgb[h.id % 16], h.state === 'active' ? .9 : .3);
      ctx.fillRect(40, y, Math.max(2, w), 8);
      ctx.fillStyle = theme.mut; ctx.font = '10px sans-serif';
      ctx.fillText(t('viz.modele.conn', { n: h.id + 1 }), W - 110, y + 8); // texte traduit
    });
    ctx.fillStyle = theme.tx;
    ctx.font = '600 40px ' + getComputedStyle(document.body).getPropertyValue('--disp');
    ctx.fillText(Math.floor(tr.pct(now)) + fracPct(tr.pct(now)), 40, 50); // « 42,3 % » ou « 42.3% » selon la langue
    ctx.font = '12px monospace';
    ctx.fillText(`${fmtBytes(tr.snap.received)} / ${fmtBytes(tr.snap.size)}`, 40, H - 24);
  }

  return {
    // Instantané du téléchargement sélectionné (≈10 par seconde), ou null : rien de sélectionné.
    ingest(snap) { tr.ingest(snap); wake(); },
    // Nouveau thème (couleurs déjà converties : theme.rgb[i], theme.okRgb, theme.tx…).
    setTheme(t) { theme = t; wake(); },
    // Animations réduites : moins d'effets, pas d'animation continue.
    setReduceMotion(v) { reduce = v; wake(); },
    // Changement de visualiseur : tout libérer.
    destroy() { alive = false; cancelAnimationFrame(raf); ro.disconnect(); host.innerHTML = ''; },
  };
}
