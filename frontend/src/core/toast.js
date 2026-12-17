// Notifications dans l'appli (en bas à droite) : apparaissent, restent `duration` secondes
// (survol = pause), se ferment au clic sur × ; un clic ailleurs sur la notification lance onClick.
import { t } from '../i18n/index.js';

const ICON = {
  ok: '<svg viewBox="0 0 16 16"><path d="M3.5 8.5l3 3 6-7" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  info: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="1.4"/><path d="M8 7.2V11" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="8" cy="5" r=".9" fill="currentColor"/></svg>',
  warn: '<svg viewBox="0 0 16 16"><path d="M8 2.2 14.3 13H1.7z" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"/><path d="M8 6.5v3" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="8" cy="11.3" r=".9" fill="currentColor"/></svg>',
  error: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="1.4"/><path d="M5.8 5.8l4.4 4.4M10.2 5.8l-4.4 4.4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>',
};
const MAX = 5;
let box = null;

// toast({ level: 'ok'|'info'|'warn'|'error', title, body, duration (s), onClick })
export function toast({ level = 'info', title = '', body = '', duration = 6, onClick } = {}) {
  if (!box) { box = document.createElement('div'); box.className = 'toasts'; document.body.append(box); }
  const el = document.createElement('div');
  el.className = 'toast ' + level + (onClick ? ' link' : '');
  el.innerHTML = `<i>${ICON[level] || ICON.info}</i><div><b></b><p></p></div><button class="ib tx" aria-label="${t('common.close')}"><svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg></button><span class="bar"></span>`;
  el.querySelector('b').textContent = title;
  const p = el.querySelector('p');
  if (body) p.textContent = body; else p.remove();
  const bar = el.querySelector('.bar');
  bar.style.animationDuration = duration + 's';
  const close = () => { el.classList.add('out'); setTimeout(() => el.remove(), 220); };
  bar.addEventListener('animationend', close);
  el.querySelector('.tx').addEventListener('click', e => { e.stopPropagation(); close(); });
  if (onClick) el.addEventListener('click', () => { onClick(); close(); });
  box.append(el);
  while (box.children.length > MAX) box.firstElementChild.remove();
}
