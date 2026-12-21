// Point d'entrée de l'interface : connexion au backend (Wails ou simulé), thème, écrans, événements.
import { connect } from './core/bridge.js';
import { applyTheme } from './core/theme.js';
import { installTooltips } from './core/tooltip.js';
import { toast } from './core/toast.js';
import { setLang, t, translateDom } from './i18n/index.js';
import { fmtNum1 } from './core/util.js';
import { createDownloadsView } from './views/downloads.js';
import { createSettingsView } from './views/settings.js';

const $ = s => document.querySelector(s);

const api = await connect();
let [info, settings] = await Promise.all([api.info(), api.settings.get()]);
setLang(settings.ui.lang);
translateDom(document);
let theme = applyTheme(settings.ui);
api.win.theme?.(theme.light);
document.body.classList.toggle('is-mock', api.mock);
installTooltips();

const downloads = createDownloadsView($('#view-downloads'), { api, info, theme, settings });
const settingsView = createSettingsView($('#view-settings'), { api, info, settings, getTheme: () => theme,
  // aperçu du thème personnalisé pendant qu'on fait glisser le sélecteur de couleur (non enregistré)
  preview: ui => { theme = applyTheme(ui); downloads.setTheme(theme); } });
const sameJSON = (a, b) => JSON.stringify(a) === JSON.stringify(b);

function applySettings(s) {
  const prev = settings;
  settings = s;
  if (!sameJSON(prev.ui.custom, s.ui.custom) || prev.ui.theme !== s.ui.theme || !sameJSON(prev.ui.glass, s.ui.glass)) {
    theme = applyTheme(s.ui);
    downloads.setTheme(theme);
    api.win.theme?.(theme.light);
  }
  if (prev.ui.visualizer !== s.ui.visualizer) downloads.setVisualizer(s.ui.visualizer);
  const relang = prev.ui.lang !== s.ui.lang && setLang(s.ui.lang);
  if (prev.ui.reduceMotion !== s.ui.reduceMotion) downloads.setReduceMotion(s.ui.reduceMotion);
  downloads.setSettings(s);
  if (relang) { translateDom(document); downloads.relang(); trayTexts(); }
  settingsView.render(s);
}

// Icône de la zone de notification, dans la langue de l'interface : libellés du menu, et textes de
// l'info-bulle (« 2 téléchargements · 45 % · 31,2 Mo/s »). L'info-bulle est calculée en Go chaque
// seconde : la page dort quand la fenêtre est cachée, justement quand l'info-bulle sert.
function trayTexts() {
  api.win.trayTexts?.({ open: t('tray.open'), pauseAll: t('tray.pauseAll'), resumeAll: t('tray.resumeAll'), quit: t('tray.quit') });
  api.win.trayTipTexts?.({ idle: t('tray.idle'), one: t('tray.one'), many: t('tray.many'), pct: t('u.pct'),
    rate: t('u.MBps'), decimal: fmtNum1(1.5).charAt(1) });
}
trayTexts();

function showTab(name) {
  document.querySelectorAll('[data-tab]').forEach(x => x.classList.toggle('on', x.dataset.tab === name));
  document.querySelectorAll('.view').forEach(v => v.classList.toggle('on', v.id === 'view-' + name));
}
const openDownload = id => { if (!id) return; showTab('downloads'); downloads.select(id); };

api.on('settings:changed', applySettings);
api.on('api:status', st => { info = { ...info, api: st }; downloads.setInfo(info); settingsView.setInfo(info); });
api.on('downloader:snapshot', data => downloads.onSnapshot(data.downloads, data.full !== false));
api.on('downloader:log', data => downloads.onLog(data.entries));
// notifications dans l'appli (le backend a déjà appliqué les réglages de chaque événement)
api.on('notify:show', n => toast({ level: n.level, title: n.title, body: n.body, duration: n.duration,
  onClick: n.id ? () => openDownload(n.id) : undefined }));
// clic sur une notification Windows : la fenêtre est déjà revenue au premier plan
api.on('notify:click', r => openDownload(r?.id));

// Veille de l'interface quand on ne la voit pas : fenêtre réduite ou cachée (signalé par Go, car
// WebView2 croit la page toujours visible), ou onglet caché dans un navigateur (make ui).
// Plus de visualiseur ni de rendu. Dans l'appli, Go cache puis suspend la page et retient ses
// messages : au réveil, la liste est relue en entier avant de redessiner.
let winVisible = true, winKnown = false, asleep = false, wakeSeq = 0;
async function applyAsleep() {
  const now = !winVisible || document.hidden;
  if (now === asleep) return;
  asleep = now;
  document.documentElement.classList.toggle('asleep', asleep);
  if (asleep) { downloads.setAsleep(true); return; }
  const seq = ++wakeSeq;
  try { const l = await api.downloads.list(); if (seq === wakeSeq && !asleep) downloads.onSnapshot(l); } catch { }
  if (seq === wakeSeq && !asleep) downloads.setAsleep(false);
}
api.on('win:visible', v => { winKnown = true; winVisible = v !== false; applyAsleep(); });
document.addEventListener('visibilitychange', applyAsleep);
// état de départ (fenêtre lancée cachée ou réduite), sauf si l'événement est déjà arrivé
api.win.visible?.().then(v => { if (!winKnown) { winVisible = v !== false; applyAsleep(); } }, () => { });

downloads.onSnapshot(await api.downloads.list());
api.downloads.warning().then(w => { if (w) $('#formErr').textContent = w; });
// l'API n'a pas pu démarrer (port occupé…) : prévenir, selon le réglage de l'événement « apiError »
if (info.api?.error && settings.notify.events.apiError?.app)
  toast({ level: 'error', title: t('apiErr.title'), body: t('apiErr.body', { e: info.api.error }), duration: settings.notify.durationSec });

// onglets
document.querySelectorAll('[data-tab]').forEach(b => b.addEventListener('click', () => showTab(b.dataset.tab)));

// boutons de la barre de titre (fenêtre sans cadre)
// — : réduit, ou cache dans la zone de notification si Réglages → Système le demande
$('#wMin').onclick = () => (settings.system.tray && settings.system.minimizeToTray && info.tray ? api.win.hide() : api.win.minimise());
$('#wMax').onclick = () => api.win.toggleMaximise();
// × : le backend décide (quitter, ou cacher dans la zone de notification selon Réglages → Système)
$('#wClose').onclick = () => api.win.quit();
