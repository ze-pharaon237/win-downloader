// Point d'entrée de l'interface : connexion au backend (Wails ou simulé), thème, écrans, événements.
import { connect } from './core/bridge.js';
import { applyTheme } from './core/theme.js';
import { installTooltips } from './core/tooltip.js';
import { toast } from './core/toast.js';
import { setLang, t, translateDom } from './i18n/index.js';
import { fmtPct, fmtRate } from './core/util.js';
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
  if (relang) { translateDom(document); downloads.relang(); trayTexts(); tipText = ''; }
  settingsView.render(s);
}

// Icône de la zone de notification : menu dans la langue de l'interface, et progression au survol
// (au plus une mise à jour par seconde, seulement si le texte change).
const trayTexts = () => api.win.trayTexts?.({ open: t('tray.open'), pauseAll: t('tray.pauseAll'), resumeAll: t('tray.resumeAll'), quit: t('tray.quit') });
let tipText = '', tipAt = 0, tipLast = [], tipTimer = 0;
function trayTip(list) {
  tipLast = list;
  const wait = 1000 - (performance.now() - tipAt);
  if (wait > 0) { // trop tôt : on garde le dernier état pour plus tard (la fin d'un téléchargement n'est pas perdue)
    if (!tipTimer) tipTimer = setTimeout(() => { tipTimer = 0; trayTip(tipLast); }, wait);
    return;
  }
  tipAt = performance.now();
  const run = list.filter(d => ['probing', 'checking', 'downloading', 'verifying', 'moving'].includes(d.state));
  let txt = 'NgBlays - Downloader\n';
  if (!run.length) txt += t('tray.idle');
  else {
    const size = run.reduce((a, d) => a + (d.size || 0), 0), got = run.reduce((a, d) => a + (d.received || 0), 0);
    const spd = run.reduce((a, d) => a + (d.state === 'downloading' ? d.speed : 0), 0);
    txt += t('tray.active', { n: run.length }) + (size ? ' · ' + fmtPct(Math.floor(got / size * 100)) : '') + ' · ' + fmtRate(spd);
  }
  if (txt !== tipText) { tipText = txt; api.win.trayTip?.(txt); }
}
trayTexts();

function showTab(name) {
  document.querySelectorAll('[data-tab]').forEach(x => x.classList.toggle('on', x.dataset.tab === name));
  document.querySelectorAll('.view').forEach(v => v.classList.toggle('on', v.id === 'view-' + name));
}
const openDownload = id => { if (!id) return; showTab('downloads'); downloads.select(id); };

api.on('settings:changed', applySettings);
api.on('api:status', st => { info = { ...info, api: st }; downloads.setInfo(info); settingsView.setInfo(info); });
api.on('downloader:snapshot', data => trayTip(downloads.onSnapshot(data.downloads, data.full !== false)));
api.on('downloader:log', data => downloads.onLog(data.entries));
// notifications dans l'appli (le backend a déjà appliqué les réglages de chaque événement)
api.on('notify:show', n => toast({ level: n.level, title: n.title, body: n.body, duration: n.duration,
  onClick: n.id ? () => openDownload(n.id) : undefined }));
// clic sur une notification Windows : la fenêtre est déjà revenue au premier plan
api.on('notify:click', r => openDownload(r?.id));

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
