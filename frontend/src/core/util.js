// Petits utilitaires partagés (formatage, couleurs, maths).
// Les nombres et unités suivent la langue choisie (i18n) : virgule ou point, Mo ou MB.
import { t, locale } from '../i18n/index.js';

const fmts = new Map();
const nf = d => {
  const k = locale() + d;
  if (!fmts.has(k)) fmts.set(k, new Intl.NumberFormat(locale(), { minimumFractionDigits: d, maximumFractionDigits: d }));
  return fmts.get(k);
};

export const fmtBytes = b => b >= 1e9 ? nf(2).format(b / 1e9) + ' ' + t('u.GB') : b >= 1e6 ? Math.round(b / 1e6) + ' ' + t('u.MB') : Math.max(0, Math.round(b / 1e3)) + ' ' + t('u.KB');
export const fmtSpeed = bps => nf(1).format(bps / 1e6);                 // nombre seul (Mo/s), l'unité est à part
export const fmtRate = bps => fmtSpeed(bps) + ' ' + t('u.MBps');        // « 12,3 Mo/s »
export const fmtNum1 = v => nf(1).format(v);
export const fmtInt = v => nf(0).format(v);                             // « 2 097 152 000 »
export const fmtPct = v => t('u.pct', { v });                           // « 42 % » ou « 42% »
// partie décimale d'un pourcentage affiché en grand : « ,3 % » / « .3% »
export const fracPct = p => nf(1).format(1.5).charAt(1) + Math.floor((p % 1) * 10) + t('u.pctSuffix');
export const fmtDate = ms => { const d = ms && new Date(ms); return d && d.getFullYear() > 2000 ? d.toLocaleString(locale(), { dateStyle: 'medium', timeStyle: 'medium' }) : ''; };
export const fmtTime = s => {
  if (!isFinite(s) || s < 0) return '—';
  s = Math.round(s);
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, ss = String(s % 60).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
};
export const clamp = (v, a = 0, b = 1) => v < a ? a : v > b ? b : v;
export const rand = (a, b) => a + Math.random() * (b - a);
export const lerp = (a, b, t) => a + (b - a) * t;
export const ease = x => x < .5 ? 4 * x * x * x : 1 - Math.pow(-2 * x + 2, 3) / 2;
export const easeOut = x => 1 - Math.pow(1 - x, 3);
export const hexRgb = h => [1, 3, 5].map(i => parseInt(h.substr(i, 2), 16));
export const mix = (a, b, m) => [a[0] + (b[0] - a[0]) * m, a[1] + (b[1] - a[1]) * m, a[2] + (b[2] - a[2]) * m];
export const rgba = (c, a) => `rgba(${c[0] | 0},${c[1] | 0},${c[2] | 0},${clamp(a).toFixed(3)})`;
export const WHITE = [255, 255, 255];
export const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
// En cours (une goroutine travaille dessus) ; 'queued' attend une place, 'paused' et 'error' sont reprenables.
export const isActive = st => ['probing', 'checking', 'downloading', 'verifying', 'moving'].includes(st);
export const isResumable = st => st === 'paused' || st === 'error';

// Sprite lumineux (dégradé radial) mis en cache par couleur : bien moins coûteux que shadowBlur.
const sprites = new Map();
export function glowSprite(c, warm = [255, 244, 228]) {
  const k = c.join();
  if (sprites.has(k)) return sprites.get(k);
  const s = document.createElement('canvas'); s.width = s.height = 96;
  const g = s.getContext('2d'), gr = g.createRadialGradient(48, 48, 0, 48, 48, 48);
  gr.addColorStop(0, rgba(mix(c, warm, .85), 1)); gr.addColorStop(.16, rgba(c, .75));
  gr.addColorStop(.45, rgba(c, .18)); gr.addColorStop(1, rgba(c, 0));
  g.fillStyle = gr; g.fillRect(0, 0, 96, 96);
  sprites.set(k, s);
  return s;
}
