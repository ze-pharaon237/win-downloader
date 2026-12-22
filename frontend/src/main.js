// Point d'entrée de l'interface : connexion au backend (Wails ou simulé), thème, écrans, événements.
import { connect } from './core/bridge.js';
import { applyTheme } from './core/theme.js';
import { installTooltips } from './core/tooltip.js';
import { toast } from './core/toast.js';
import { setLang, t, translateDom } from './i18n/index.js';
import { fmtNum1, isActive } from './core/util.js';
import { createDownloadsView } from './views/downloads.js';
import { createSettingsView } from './views/settings.js';
import { createTorrentsView } from './views/torrents.js';

const $ = s => document.querySelector(s);

const api = await connect();
let [info, settings] = await Promise.all([api.info(), api.settings.get()]);
setLang(settings.ui.lang);
translateDom(document);
let theme = applyTheme(settings.ui);
api.win.theme?.(theme.light);
document.body.classList.toggle('is-mock', api.mock);
installTooltips();

// Onglets des modules démarrés seulement (info.modules) : un module désactivé n'a ni onglet ni vue.
const has = m => (info.modules || []).includes(m);
document.querySelectorAll('[data-module]').forEach(b => {
  if (has(b.dataset.module)) return;
  b.remove();
  $('#view-' + b.dataset.tab)?.remove();
});
// openTorrent : un lien envoyé au module torrent mène à son torrent, onglet Torrents
const downloads = has('downloader') ? createDownloadsView($('#view-downloads'), { api, info, theme, settings,
  openTorrent: has('torrents') ? id => openDownload(id, 'torrents') : null }) : null;
// Disposition des panneaux d'un onglet (réglage ui.layouts) : enregistrée peu après le dernier changement,
// pour ne pas écrire le fichier à chaque cran d'une poignée.
// Les dispositions en attente sont posées sur les réglages du moment de l'envoi, pas sur ceux d'avant.
let layoutTimer = 0, pendingLayouts = {}, pendingTables = {};
function saveLayout(view, layout) {
  pendingLayouts[view] = layout;
  saveUISoon();
}
// colonnes d'un tableau (core/table.js) : réglage ui.tables
function saveTable(id, prefs) {
  pendingTables[id] = prefs;
  saveUISoon();
}
function saveUISoon() {
  clearTimeout(layoutTimer);
  layoutTimer = setTimeout(() => {
    const s = { ...settings, ui: { ...settings.ui, layouts: { ...settings.ui.layouts, ...pendingLayouts },
      tables: { ...settings.ui.tables, ...pendingTables } } };
    pendingLayouts = {}; pendingTables = {};
    api.settings.update(s).catch(e => toast({ level: 'error', title: t('toast.notSaved'), body: String(e?.message || e) }));
  }, 400);
}
const torrentsView = has('torrents') ? createTorrentsView($('#view-torrents'), { api, settings, theme, saveLayout, saveTable }) : null;
torrentsView?.setVisible(false); // affiché par showTab
// téléchargements ou torrents en cours (installer une mise à jour les met en pause : confirmation)
let dlBusy = false, trBusy = false;
const settingsView = createSettingsView($('#view-settings'), { api, info, settings, getTheme: () => theme, busy: () => dlBusy || trBusy,
  // aperçu du thème personnalisé pendant qu'on fait glisser le sélecteur de couleur (non enregistré)
  preview: ui => { theme = applyTheme(ui); downloads?.setTheme(theme); torrentsView?.setTheme(theme); } });
const sameJSON = (a, b) => JSON.stringify(a) === JSON.stringify(b);

function applySettings(s) {
  const prev = settings;
  settings = s;
  if (!sameJSON(prev.ui.custom, s.ui.custom) || prev.ui.theme !== s.ui.theme || !sameJSON(prev.ui.glass, s.ui.glass)) {
    theme = applyTheme(s.ui);
    downloads?.setTheme(theme);
    torrentsView?.setTheme(theme);
    api.win.theme?.(theme.light);
  }
  if (prev.ui.visualizer !== s.ui.visualizer) downloads?.setVisualizer(s.ui.visualizer);
  const relang = prev.ui.lang !== s.ui.lang && setLang(s.ui.lang);
  if (prev.ui.reduceMotion !== s.ui.reduceMotion) downloads?.setReduceMotion(s.ui.reduceMotion);
  downloads?.setSettings(s);
  if (relang) { translateDom(document); downloads?.relang(); torrentsView?.relang(); trayTexts(); tipText = ''; if (lastUpd) onUpdate(lastUpd); }
  settingsView.render(s);
}

// Icône de la zone de notification, dans la langue de l'interface : libellés du menu, et textes de
// l'info-bulle (« 2 téléchargements · 45 % · 31,2 Mo/s »). L'info-bulle est calculée en Go chaque
// seconde : la page dort quand la fenêtre est cachée, justement quand l'info-bulle sert.
function trayTexts() {
  api.win.trayTexts?.({ open: t('tray.open'), pauseAll: t('tray.pauseAll'), resumeAll: t('tray.resumeAll'), quit: t('tray.quit'),
    updateNew: t('tray.updateNew'), updateReady: t('tray.updateReady') });
  api.win.trayTipTexts?.({ idle: t('tray.idle'), one: t('tray.one'), many: t('tray.many'), pct: t('u.pct'),
    rate: t('u.MBps'), decimal: fmtNum1(1.5).charAt(1), update: t('tray.update') });
}
trayTexts();

function showTab(name) {
  document.querySelectorAll('[data-tab]').forEach(x => x.classList.toggle('on', x.dataset.tab === name));
  document.querySelectorAll('.view').forEach(v => v.classList.toggle('on', v.id === 'view-' + name));
  torrentsView?.setVisible(name === 'torrents' && !asleep);
  shownTab = name;
}
// clic sur une notification : l'onglet concerné (Téléchargements par défaut), puis l'élément
const openDownload = (id, tab) => {
  if (!id) return;
  if (tab === 'torrents') { if (torrentsView) { showTab('torrents'); torrentsView.select(id); } return; }
  if (downloads) { showTab('downloads'); downloads.select(id); }
};

// Pastille d'activité d'un onglet : 'on' (téléchargement en cours), 'seed' (envoi seulement) ou ''.
function setBadge(tab, level) {
  const b = document.querySelector(`[data-tab="${tab}"]`);
  if (!b) return;
  let dot = b.querySelector('.tab-dot');
  if (!level) { dot?.remove(); return; }
  if (!dot) { dot = document.createElement('i'); dot.className = 'tab-dot'; b.append(dot); }
  dot.classList.toggle('seed', level === 'seed');
}
const downloadsBadge = list => { dlBusy = (list || []).some(d => isActive(d.state)); setBadge('downloads', dlBusy ? 'on' : ''); };

api.on('settings:changed', applySettings);
api.on('api:status', st => { info = { ...info, api: st }; downloads?.setInfo(info); settingsView.setInfo(info); });
api.on('downloader:snapshot', data => downloads && downloadsBadge(downloads.onSnapshot(data.downloads, data.full !== false)));
api.on('downloader:log', data => downloads?.onLog(data.entries));
api.on('torrent:list', ev => { trBusy = !!ev.downloading; setBadge('torrents', ev.downloading ? 'on' : ev.seeding ? 'seed' : ''); torrentsView?.onList(ev); });
// notifications dans l'appli (le backend a déjà appliqué les réglages de chaque événement)
api.on('notify:show', n => toast({ level: n.level, title: n.title, body: n.body, duration: n.duration,
  onClick: n.id ? () => openDownload(n.id, n.tab) : undefined }));
// clic sur une notification Windows : la fenêtre est déjà revenue au premier plan
api.on('notify:click', r => openDownload(r?.id, r?.tab));
// Torrents ouverts par Windows (fichier .torrent, lien magnet:), au lancement ou appli déjà ouverte :
// onglet Torrents, le dernier sélectionné ; un refus ou un doublon le dit dans une notification.
async function takeOpened() {
  if (!torrentsView) return;
  let list;
  try { list = await api.torrents.takeOpened(); } catch { return; }
  if (!list?.length) return;
  for (const o of list) {
    if (o.error) toast({ level: 'error', title: t('trs.open.err'), body: o.error });
    else if (o.exists) toast({ level: 'info', title: t('trs.open.exists'), body: o.source.length > 90 ? o.source.slice(0, 90) + '…' : o.source });
  }
  const last = list.findLast(o => o.id);
  if (last) { showTab('torrents'); torrentsView.select(last.id); }
}
api.on('torrent:opened', takeOpened);
takeOpened();

// Nouvelle version (module update) : Réglages → À propos, icône après l'onglet Réglages (elle y
// mène), et une notification la première fois qu'une version est trouvée (ou prête) pendant cette session.
const openAbout = () => { showTab('settings'); settingsView.showAbout(); };
const updBtn = $('#updBtn');
updBtn.onclick = openAbout;
let updToast = '', lastUpd = null;
function onUpdate(u) {
  if (!u) return;
  lastUpd = u;
  settingsView.setUpdate(u);
  updBtn.hidden = !u.latest;
  updBtn.classList.toggle('ready', !!u.ready);
  if (u.latest) updBtn.title = t(u.ready ? 'up.toast.ready' : 'up.toast.new', { v: u.latest });
  const key = u.latest ? u.latest + (u.ready ? ':ready' : '') : '';
  if (key && key !== updToast) {
    updToast = key;
    toast({ level: 'info', title: t(u.ready ? 'up.toast.ready' : 'up.toast.new', { v: u.latest }), body: t('up.toast.body'),
      duration: settings.notify.durationSec, onClick: openAbout });
  }
}
if (api.update) {
  api.on('update:changed', onUpdate);
  api.update.status().then(onUpdate, () => { });
}
// menu de l'icône, « Nouvelle version… » : la fenêtre est déjà revenue au premier plan
api.on('update:show', openAbout);

// Veille de l'interface quand on ne la voit pas : fenêtre réduite ou cachée (signalé par Go, car
// WebView2 croit la page toujours visible), ou onglet caché dans un navigateur (make ui).
// Plus de visualiseur ni de rendu. Dans l'appli, Go cache puis suspend la page et retient ses
// messages : au réveil, la liste est relue en entier avant de redessiner.
let winVisible = true, winKnown = false, asleep = false, wakeSeq = 0, shownTab = 'downloads';
async function applyAsleep() {
  const now = !winVisible || document.hidden;
  if (now === asleep) return;
  asleep = now;
  document.documentElement.classList.toggle('asleep', asleep);
  torrentsView?.setVisible(shownTab === 'torrents' && !asleep);
  if (!downloads) return;
  if (asleep) { downloads.setAsleep(true); return; }
  const seq = ++wakeSeq;
  try { const l = await api.downloads.list(); if (seq === wakeSeq && !asleep) downloadsBadge(downloads.onSnapshot(l)); } catch { }
  if (seq === wakeSeq && !asleep) downloads.setAsleep(false);
}
api.on('win:visible', v => { winKnown = true; winVisible = v !== false; applyAsleep(); });
document.addEventListener('visibilitychange', applyAsleep);
// état de départ (fenêtre lancée cachée ou réduite), sauf si l'événement est déjà arrivé
api.win.visible?.().then(v => { if (!winKnown) { winVisible = v !== false; applyAsleep(); } }, () => { });

if (downloads) {
  downloadsBadge(downloads.onSnapshot(await api.downloads.list()));
  api.downloads.warning().then(w => { if (w) $('#formErr').textContent = w; });
}
if (has('torrents')) api.torrents.list().then(ev => { trBusy = !!ev.downloading; setBadge('torrents', ev.downloading ? 'on' : ev.seeding ? 'seed' : ''); }, () => { });
// l'API n'a pas pu démarrer (port occupé…) : prévenir, selon le réglage de l'événement « apiError »
if (info.api?.error && settings.notify.events.apiError?.app)
  toast({ level: 'error', title: t('apiErr.title'), body: t('apiErr.body', { e: info.api.error }), duration: settings.notify.durationSec });

// onglets (le premier présent s'affiche si celui des téléchargements n'existe pas)
document.querySelectorAll('[data-tab]').forEach(b => b.addEventListener('click', () => showTab(b.dataset.tab)));
if (!downloads) showTab(document.querySelector('[data-tab]').dataset.tab);

// boutons de la barre de titre (fenêtre sans cadre)
// — : réduit, ou cache dans la zone de notification si Réglages → Système le demande
$('#wMin').onclick = () => (settings.system.tray && settings.system.minimizeToTray && info.tray ? api.win.hide() : api.win.minimise());
$('#wMax').onclick = () => api.win.toggleMaximise();
// × : le backend décide (quitter, ou cacher dans la zone de notification selon Réglages → Système)
$('#wClose').onclick = () => api.win.quit();
