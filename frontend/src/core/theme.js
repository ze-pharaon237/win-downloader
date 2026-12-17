// Thèmes : couleurs de l'interface + palette des connexions (16 couleurs) + couleurs du disque (Horizon).
// Les thèmes prédéfinis sont des modules de src/themes/ ; ce fichier en déduit le reste.
//
// La palette des connexions doit rester CATÉGORIELLE : 16 teintes nettement différentes, pour qu'on
// distingue chaque connexion dans les animations. L'ambiance du thème vient du fond, de l'accent et du disque.
// Le thème « custom » part des couleurs choisies dans Réglages (fond, accent, succès, erreur, 16 connexions)
// et en déduit le reste.
import { hexRgb, mix } from './util.js';

import { THEMES, findTheme } from '../themes/index.js';

export { THEMES };

const hex = c => '#' + c.map(v => Math.round(Math.max(0, Math.min(255, v))).toString(16).padStart(2, '0')).join('');
const lum = c => (0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]) / 255;

// Complète un thème de base (fond, accent, succès, erreur, palette) avec les couleurs dérivées.
function derive(b) {
  const bg = hexRgb(b.bg), ac = hexRgb(b.accent), light = lum(bg) > .5;
  // Texte et traits : blanc ou noir neutres, teintés seulement par le fond (Braise garde son blanc chaud).
  const fg = b.fg && !light ? b.fg : light ? [0, 0, 0] : [255, 255, 255];
  const t = {
    ...b,
    light,
    panel: `rgba(${fg.join()},${light ? .05 : .035})`,
    line: `rgba(${fg.join()},${light ? .14 : .08})`,
    tx: hex(mix(bg, fg, .94)),
    mut: hex(mix(bg, fg, .58)),
    dim: hex(mix(bg, fg, .36)),
    glow: b.glow || `rgba(${ac.join()},.13)`,
    warm: hex(mix(ac, [255, 255, 255], .9)),
    diskIn: b.diskIn || hex(mix(ac, [255, 255, 255], .7)),
    diskOut: b.diskOut || hex(mix(ac, bg, .25)),
    onAccent: lum(ac) > .55 ? hex(mix(ac, [0, 0, 0], .9)) : '#ffffff',
  };
  return t;
}

// ui : { theme, custom } (réglages). Renvoie le thème complet + les couleurs en tableaux RVB pour les canvas.
export function getTheme(ui) {
  const name = ui?.theme || THEMES[0].id;
  const base = name === 'custom' && ui.custom ? { label: { fr: 'Personnalisé', en: 'Custom' }, ...ui.custom } : findTheme(name);
  const t = derive(base);
  return { ...t, name, glass: !!ui?.glass?.enabled, rgb: t.palette.map(hexRgb), okRgb: hexRgb(t.ok), errRgb: hexRgb(t.err),
    warmRgb: hexRgb(t.warm), diskInRgb: hexRgb(t.diskIn), diskOutRgb: hexRgb(t.diskOut) };
}

export function applyTheme(ui) {
  const t = getTheme(ui), s = document.documentElement.style;
  for (const k of ['bg', 'panel', 'line', 'tx', 'mut', 'dim', 'accent', 'ok', 'err', 'glow', 'onAccent']) s.setProperty('--' + k, t[k]);
  t.palette.forEach((c, i) => s.setProperty('--c' + i, c));
  document.documentElement.classList.toggle('light', t.light);
  applyGlass(ui?.glass, t);
  return t;
}

// Transparence de la fenêtre, indépendante du thème. Le matériau (flou, Mica…) est posé par Windows
// derrière la page (Go : App.ApplyGlass) ; ici, l'opacité du fond par-dessus, le grain et le reflet.
function applyGlass(g, t) {
  const root = document.documentElement, on = !!g?.enabled;
  root.classList.toggle('glass', on);
  root.classList.toggle('glass-grain', on && g.grain);
  root.classList.toggle('glass-rim', on && g.rim);
  root.classList.toggle('glass-panels', on && g.panels);
  const [r, gg, b] = hexRgb(t.bg), a = on ? Math.max(.1, Math.min(1, g.opacity / 100)) : 1;
  root.style.setProperty('--win-bg', `rgba(${r},${gg},${b},${a})`);
}

// Point de départ du thème personnalisé : les couleurs d'un thème prédéfini.
export const customFrom = id => {
  const t = findTheme(id);
  return { bg: t.bg, accent: t.accent, ok: t.ok, err: t.err, palette: [...t.palette] };
};
