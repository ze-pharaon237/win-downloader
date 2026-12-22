// Backend simulé : même API et même format d'instantanés que le vrai backend Go.
// Sert à développer l'interface dans un navigateur, sans Wails ni réseau.
// Il reproduit le vrai moteur dans les grandes lignes : parties, vol de travail, coupures, reprises,
// file d'attente, pause/reprise, liste conservée (localStorage) et liens morts :
//   - un lien contenant « 404 » échoue tout de suite (lien mort) ;
//   - un lien contenant « expire » meurt au milieu du téléchargement : tester « Nouveau lien ».
import { rand } from './util.js';
import { customFrom } from './theme.js';
import { torrentsMock } from './mock-torrents.js';

const MIN_SPLIT = 4e6, KEY_S = 'ngblays-downloader.mock.settings', KEY_L = 'ngblays-downloader.mock.downloads';

function parseSize(url) {
  const m = /size=([\d.]+)\s*(GB|MB|KB)?/i.exec(url);
  if (!m) return Math.round(rand(1.2e9, 3e9));
  return Math.round(parseFloat(m[1]) * ({ GB: 1e9, MB: 1e6, KB: 1e3 }[(m[2] || '').toUpperCase()] || 1));
}

const initialSettings = () => ({
  ui: { lang: 'auto', visualizer: 'bytemap', theme: 'braise', custom: customFrom('braise'), reduceMotion: false, connPanel: true, sidePanel: true, layouts: {}, tables: {},
    glass: { enabled: false, effect: 'acrylic', opacity: 72, grain: true, rim: true, panels: true } },
  downloads: { dir: 'C:\\Users\\vous\\Downloads', tempDir: '', connections: 8, parts: 16, maxActive: 3, stateFile: 'C:\\Outils\\ngblays-downloader\\downloads.json',
    bufferKiB: 1024, syncMiB: 256, syncDelaySec: 5, checkEverySec: 60, limitOn: false, limitMBps: 20,
    userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36', torrentLinks: 'ask' },
  system: { tray: true, closeToTray: false, minimizeToTray: false, autostart: false, startHidden: true, resumeOnStart: true, preventSleep: true, keepScreenOn: false },
  updates: { auto: true, when: 'daily', action: 'notify' },
  journal: { enabled: true, level: 'info', dir: 'C:\\Outils\\ngblays-downloader\\logs\\telechargements' },
  notify: { durationSec: 6, events: { done: { app: true, system: true }, error: { app: true, system: true }, linkDead: { app: true, system: true },
    exists: { app: true, system: false }, torrentLink: { app: true, system: true }, missing: { app: true, system: false }, doubtful: { app: true, system: false },
    queueDone: { app: false, system: false }, apiError: { app: true, system: false } } },
  api: { enabled: true, addr: '127.0.0.1:8787', token: 'simulation-0123456789abcdef', docs: true },
  torrents: { dir: 'C:\\Users\\vous\\Downloads\\Torrents', maxActive: 3, askFiles: true, upLimitOn: false, upLimitKiB: 1024,
    seedUntil: 'ratio', seedRatio: 1, trackers: [], trackerLists: [],
    net: { port: 42069, upnp: true, utp: true, dht: true, pex: true, lsd: false, encryption: 'prefer' },
    tuning: { conns: 150, pipeMiB: 512, dialRate: 30, halfOpen: 150, halfOpenTotal: 300, dialTimeoutSec: 7,
      retry: true, retryDelaySec: 60, retryMaxFails: 3, lowReserve: 50 } },
  dev: { testFile: true, logFile: 'C:\\Outils\\ngblays-downloader\\logs\\ngblays-downloader.log', logLevel: 'info', torrentJournal: false },
});

// Journal simulé (même format que le backend) et notifications simulées.
const LV = ['error', 'warn', 'info', 'debug'];
const logs = new Map();
let mockEmit = () => { }, mockSettings = null;
function jlog(d, l, c, m) {
  const st = mockSettings?.journal;
  if (!st?.enabled || LV.indexOf(l) > LV.indexOf(st.level)) return;
  const e = { t: new Date().toISOString(), l, c: c || undefined, m };
  if (!logs.has(d.id)) logs.set(d.id, []);
  const a = logs.get(d.id); a.push(e); if (a.length > 1000) a.shift();
  mockEmit('downloader:log', { entries: { [d.id]: [e] } });
}
function note(kind, d, title, body, tab) {
  const ev = mockSettings?.notify?.events?.[kind];
  if (ev?.app) mockEmit('notify:show', { kind, id: d?.id, tab, title, body, duration: mockSettings.notify.durationSec,
    level: { done: 'ok', queueDone: 'ok', error: 'error', linkDead: 'error', apiError: 'error' }[kind] || 'warn' });
}

function makeDownload(url, nconn, nparts, dir) {
  let name = 'telechargement';
  try { name = decodeURIComponent(new URL(url).pathname.split('/').pop()) || name; } catch { }
  if (/testfile/.test(url)) name = `testfile-${/size=([^&]+)/.exec(url)?.[1] || ''}.bin`;
  return { id: Math.random().toString(16).slice(2, 14), url, name, path: `${dir}\\${name}`, part: `${dir}\\${name}.part`,
    size: 0, state: 'queued', t: 0, nconn, nparts, segs: [], conns: [], splits: 0, drops: 0, verified: 0, sha: '',
    error: '', errorKind: '', notice: '', elapsed: 0, base: 0, pendingURL: '', created: new Date().toISOString(), finished: null };
}

function layout(d) {
  const parts = Math.max(1, Math.min(d.nparts, Math.floor(d.size / 1e6)));
  const per = Math.floor(d.size / parts);
  d.segs = Array.from({ length: parts }, (_, j) => ({ start: j * per, pos: j * per, end: j === parts - 1 ? d.size : (j + 1) * per, conn: -1, done: false }));
  d.splits = 0;
}

function resetConns(d) {
  d.base = 180e6 / (d.nconn + 4);
  for (const s of d.segs) { if (s.pos >= s.end) s.done = true; if (!s.done) s.conn = -1; }
  d.conns = Array.from({ length: d.nconn }, (_, j) => ({ id: j, seg: null, state: 'connecting', until: d.t + rand(.05, .6), speed: 0, bytes: 0, target: d.base * rand(.6, 1.4) }));
}

function next(d, c) {
  const free = d.segs.filter(s => !s.done && s.conn < 0).sort((a, b) => a.start - b.start)[0];
  if (free) { free.conn = c.id; return free; }
  let best = null, rem = 0;
  for (const s of d.segs) { if (s.done || s.conn < 0 || s.conn === c.id) continue; const r = s.end - s.pos; if (r > rem) { rem = r; best = s; } }
  if (!best || rem < MIN_SPLIT) return null;
  const mid = Math.floor(best.pos + rem / 2);
  const ns = { start: mid, pos: mid, end: best.end, conn: c.id, done: false };
  best.end = mid; d.segs.push(ns); d.splits++;
  jlog(d, 'info', c.id + 1, `Partage : reprend ${Math.round((ns.end - mid) / 1e6)} Mo à la connexion ${best.conn + 1}`);
  return ns;
}

function step(d, dt) {
  if (!['probing', 'checking', 'downloading', 'verifying'].includes(d.state)) return;
  d.t += dt; d.elapsed += dt;
  if (d.state === 'probing') {
    if (d.t < .35) return;
    if (/404/.test(d.url)) return failLink(d, 'le lien ne répond plus (404 Not Found)');
    d.size = parseSize(d.url); layout(d); resetConns(d); d.state = 'downloading';
    jlog(d, 'info', 0, `Fichier « ${d.name} », ${(d.size / 1e9).toFixed(2)} Go, reprises par plages : oui`);
    jlog(d, 'info', 0, `Transfert : ${d.nconn} connexion(s), ${d.segs.length} partie(s)`); return;
  }
  if (d.state === 'checking') {
    if (d.t < .6) return;
    if (/404|expire/.test(d.url)) return failLink(d, 'accès refusé (403 Forbidden) : lien expiré ou protégé ?');
    const n = d.segs.filter(s => !s.done && s.pos > s.start).length;
    d.notice = n ? `Raccord vérifié sur ${n} partie(s) : reprise exacte` : '';
    resetConns(d); d.state = 'downloading'; return;
  }
  if (d.state === 'verifying') {
    d.verified = Math.min(d.size, d.verified + 900e6 * dt);
    if (d.verified >= d.size) { d.state = 'done'; d.finished = new Date().toISOString(); jlog(d, 'info', 0, 'Terminé'); note('done', d, 'Téléchargement terminé', d.name); d.sha = Array.from({ length: 64 }, () => '0123456789abcdef'[(Math.random() * 16) | 0]).join(''); }
    return;
  }
  if (/expire/.test(d.url) && d.segs.reduce((a, s) => a + s.pos - s.start, 0) > d.size * .35) return failLink(d, 'le serveur renvoie une page web (HTML) au lieu des données : lien expiré ?');
  for (const c of d.conns) {
    if (!c.seg && c.state !== 'idle') { c.seg = next(d, c); if (!c.seg) { c.state = 'idle'; c.speed = 0; continue; } }
    if (c.state === 'connecting' || c.state === 'retry') { if (d.t < c.until) continue; c.state = 'active'; c.speed = c.target * .25; }
    if (c.state !== 'active') continue;
    if (Math.random() < dt * .7) c.target = d.base * rand(.5, 1.5);
    c.speed += (c.target - c.speed) * Math.min(1, dt * 2.5);
    const s = c.seg, before = s.pos;
    s.pos = Math.min(s.end, s.pos + c.speed * dt); c.bytes += s.pos - before;
    if (s.pos >= s.end) { s.done = true; c.seg = null; c.state = 'connecting'; c.until = d.t + rand(.1, .3); jlog(d, 'debug', c.id + 1, 'Partie terminée'); }
    else if (Math.random() < dt * .025) {
      c.state = 'retry'; c.speed = 0; c.until = d.t + rand(1.5, 3); d.drops++;
      jlog(d, 'warn', c.id + 1, `Coupure : connection reset by peer ; nouvel essai dans ${(c.until - d.t).toFixed(1)} s`);
    }
  }
  if (d.segs.every(s => s.done)) { d.state = 'verifying'; d.verified = 0; d.conns.forEach(c => { c.state = 'idle'; c.speed = 0; }); }
}

function failLink(d, msg) {
  d.state = 'error'; d.error = msg; d.errorKind = 'link';
  jlog(d, 'error', 0, 'Échec : ' + msg); note('linkDead', d, 'Lien mort : ' + d.name, msg);
  d.conns.forEach(c => { c.state = 'idle'; c.speed = 0; c.seg = null; });
}

function snapshot(d) {
  const run = ['probing', 'checking', 'downloading', 'verifying'].includes(d.state);
  return {
    id: d.id, url: d.url, name: d.name, path: d.path, part: d.part, size: d.size,
    received: d.segs.reduce((a, s) => a + (s.pos - s.start), 0), verified: Math.round(d.verified),
    speed: d.conns.reduce((a, c) => a + (c.state === 'active' ? c.speed : 0), 0),
    state: d.state, error: d.error, errorKind: d.errorKind, notice: d.notice, sha256: d.sha, torrentId: d.torrentId || '',
    connections: d.nconn, parts: d.nparts, splits: d.splits, drops: d.drops, elapsed: d.elapsed, created: d.created, finished: d.finished,
    conns: d.conns.map(c => ({ id: c.id, state: run ? c.state : 'idle', speed: run && c.state === 'active' ? c.speed : 0, bytes: Math.round(c.bytes),
      retryIn: c.state === 'retry' ? Math.max(0, c.until - d.t) : 0 })),
    segments: d.segs.map(s => ({ start: s.start, pos: Math.round(s.pos), end: s.end, conn: s.conn, done: s.done })),
    limitMBps: d.limitMBps || 0,
  };
}

// Listes de trackers lues sur des pages (Réglages → Torrents) : une adresse contenant « erreur » échoue.
function trackerListsMock(emit) {
  const st = new Map(); // adresse → état
  const addrs = () => mockSettings?.torrents?.trackerLists || [];
  const get = () => {
    const seen = new Set();
    const lists = addrs().map(url => structuredClone(st.get(url) || { url, trackers: [], busy: false }));
    lists.forEach(l => l.trackers.forEach(x => seen.add(x.toLowerCase())));
    return { lists, total: seen.size };
  };
  const pub = () => emit('torrent:trackerlists', get());
  async function refresh(url) {
    const l = st.get(url) || { url, trackers: [] };
    st.set(url, l);
    if (l.busy) throw new Error('lecture déjà en cours');
    l.busy = true; pub();
    await new Promise(r => setTimeout(r, 900));
    const now = new Date().toISOString();
    Object.assign(l, { busy: false, triedAt: now });
    if (/erreur/.test(url)) { l.error = 'réponse 404 Not Found'; pub(); throw new Error(`${url} : ${l.error}`); }
    const n = 20 + url.length % 30;
    Object.assign(l, { error: '', fetchedAt: now, trackers: Array.from({ length: n }, (_, i) => `udp://tracker${i + 1}.example.org:${1337 + i}/announce`) });
    pub();
  }
  return {
    trackerLists: async () => get(),
    refreshTrackerLists: async () => {
      if (!addrs().length) throw new Error('aucune adresse de liste de trackers');
      const errs = (await Promise.allSettled(addrs().map(refresh))).filter(r => r.status === 'rejected').map(r => r.reason.message);
      if (errs.length) throw new Error(errs.join(' ; '));
      return get();
    },
    // réglages changés : lire les nouvelles adresses, oublier les anciennes
    changed() {
      for (const u of st.keys()) if (!addrs().includes(u)) st.delete(u);
      pub();
      for (const u of addrs()) if (!st.has(u)) refresh(u).catch(() => { });
    },
  };
}

export function createMock() {
  const listeners = new Map();
  let settings = JSON.parse(localStorage.getItem(KEY_S) || 'null');
  if (!settings?.journal) settings = initialSettings(); // ancien format : on repart des valeurs initiales
  if (!settings.ui.glass) settings.ui.glass = initialSettings().ui.glass;
  if (!settings.ui.lang) settings.ui.lang = 'auto';
  if (!settings.ui.layouts) settings.ui.layouts = {};
  if (!settings.ui.tables) settings.ui.tables = {};
  if (!settings.system) settings.system = initialSettings().system;
  if (!settings.updates) settings.updates = initialSettings().updates;
  if (!settings.downloads.limitMBps) Object.assign(settings.downloads, { limitOn: false, limitMBps: 20 });
  if (!settings.downloads.userAgent) settings.downloads.userAgent = initialSettings().downloads.userAgent;
  if (!settings.downloads.torrentLinks) settings.downloads.torrentLinks = 'ask';
  if (!settings.notify.events.torrentLink) settings.notify.events.torrentLink = { app: true, system: true };
  if (!settings.torrents) settings.torrents = initialSettings().torrents;
  if (!settings.torrents.trackerLists) { // une seule liste dans l'ancienne version
    settings.torrents.trackerLists = settings.torrents.trackersURL ? [settings.torrents.trackersURL] : [];
    delete settings.torrents.trackersURL;
  }
  mockSettings = settings;
  // liste conservée : recharger la page simule une fermeture de l'appli
  const list = (JSON.parse(localStorage.getItem(KEY_L) || '[]')).map(d => {
    if (['probing', 'checking', 'downloading', 'verifying', 'queued'].includes(d.state)) { d.state = 'paused'; d.notice = 'Interrompu à la fermeture de l\'appli'; }
    d.conns = []; return d;
  });
  const emit = (ev, data) => (listeners.get(ev) || []).forEach(cb => cb(data));
  mockEmit = emit;
  const snaps = () => list.map(snapshot);
  const save = () => localStorage.setItem(KEY_L, JSON.stringify(list.map(d => ({ ...d, conns: [] }))));
  const running = () => list.filter(d => ['probing', 'checking', 'downloading', 'verifying'].includes(d.state)).length;
  const queue = [];
  function schedule() {
    while (queue.length && running() < settings.downloads.maxActive) {
      const d = queue.shift();
      if (d.pendingURL) { d.url = d.pendingURL; d.pendingURL = ''; }
      d.t = 0; d.error = ''; d.errorKind = ''; d.state = d.size ? 'checking' : 'probing';
    }
  }
  function enqueue(d, url = '') { d.state = 'queued'; d.pendingURL = url; d.notice = ''; queue.push(d); schedule(); }

  let last = performance.now(), saveT = 0;
  setInterval(() => {
    const now = performance.now(), dt = Math.min(.25, (now - last) / 1000);
    last = now;
    const before = running();
    list.forEach(d => step(d, dt));
    if (running() < before) schedule();
    if (list.length) emit('downloader:snapshot', { downloads: snaps() });
    if ((saveT += dt) > 1) { saveT = 0; save(); }
  }, 100);

  const torrents = torrentsMock(emit, () => mockSettings, (kind, id, title, body) => note(kind, { id }, title, body, 'torrents'), trackerListsMock(emit));
  const find = id => { const d = list.find(x => x.id === id); if (!d) throw new Error('téléchargement inconnu'); return d; };
  const changed = () => { save(); emit('downloader:snapshot', { downloads: snaps() }); };
  // Mise à jour simulée : « Vérifier » trouve une version 9.9.9.9 ; « Installer » la télécharge, puis
  // s'arrête là (rien à relancer dans un navigateur).
  let upd = { current: 'simulation', latest: '', url: 'https://github.com/ze-pharaon237/win-downloader/releases/latest',
    checking: false, busy: '', error: '', checkedAt: 0, portable: true, ready: false, updated: false, supported: true };
  const updSet = o => { upd = { ...upd, ...o }; emit('update:changed', { ...upd }); };
  const update = {
    status: async () => ({ ...upd }),
    check: async () => {
      updSet({ checking: true, error: '' });
      setTimeout(() => updSet({ checking: false, latest: '9.9.9.9', checkedAt: Math.floor(Date.now() / 1000) }), 800);
    },
    install: async () => {
      if (!upd.latest) throw new Error('aucune nouvelle version connue : vérifie d\'abord');
      updSet({ busy: 'download' });
      setTimeout(() => updSet({ busy: '', ready: true, error: 'simulation : rien à installer dans un navigateur' }), 1200);
    },
  };
  const api = {
    mock: true,
    info: async () => ({ version: 'simulation', settingsPath: 'C:\\Outils\\ngblays-downloader\\settings.json', configPath: 'C:\\Outils\\ngblays-downloader\\config.ini', appDir: 'C:\\Outils\\ngblays-downloader',
      devTab: true, forced: [], backdrop: false,
      modules: ['settings', 'notify', 'downloader', 'torrents', 'power', 'icons', 'update'],
      api: { running: settings.api.enabled, addr: settings.api.addr, docs: settings.api.docs } }),
    pickFolder: async (title, cur) => prompt(title + ' (simulation)', cur || '') || '',
    pickFile: async (title, cur) => prompt(title + ' (simulation)', cur || '') || '',
    pickOpenFile: async title => prompt(title + ' (simulation)', 'C:\\Users\\vous\\Downloads\\ubuntu.torrent') || '',
    cleanupNotifications: async () => 0,
    // simulation : .torrent pour l'appli dès que le réglage est actif, magnet: gardé par une autre application
    assocStatus: async () => ({ supported: true, torrent: !!settings.torrents?.associate, magnet: false }),
    openDefaultApps: async () => console.info('simulation : Paramètres → Applications par défaut'),
    copy: text => navigator.clipboard?.writeText(text),
    openURL: url => window.open(url, '_blank'),
    settings: {
      get: async () => structuredClone(settings),
      update: async s => {
        const listsChanged = JSON.stringify(s.torrents?.trackerLists) !== JSON.stringify(settings.torrents?.trackerLists);
        settings = structuredClone(s); mockSettings = settings; localStorage.setItem(KEY_S, JSON.stringify(settings));
        emit('settings:changed', structuredClone(settings));
        emit('api:status', { running: settings.api.enabled, addr: settings.api.addr, docs: settings.api.docs });
        schedule();
        if (listsChanged) torrents.changed();
        return settings;
      },
      defaults: async () => ({ ...initialSettings(), api: { ...initialSettings().api, token: '' } }),
      newToken: async () => Array.from(crypto.getRandomValues(new Uint8Array(24)), b => b.toString(16).padStart(2, '0')).join('').slice(0, 32),
    },
    downloads: {
      list: async () => snaps(),
      warning: async () => '',
      startMany: async (urls, connections = 0, parts = 0) => {
        const bad = urls.map((u, i) => /^(https?:\/\/.+|magnet:)/i.test(u) ? '' : `lien ${i + 1} : adresse invalide`).filter(Boolean);
        if (bad.length) throw new Error(bad.join(' ; ') + ' (aucun téléchargement lancé)');
        const ids = [];
        for (const u of urls) ids.push(await api.downloads.start(u, connections, parts));
        return ids;
      },
      start: async (url, connections = 0, parts = 0) => {
        const magnet = /^magnet:/i.test(url);
        if (!magnet && !/^https?:\/\/.+/.test(url)) throw new Error('adresse invalide : http:// ou https:// attendu');
        const d = makeDownload(url, connections || settings.downloads.connections, parts || settings.downloads.parts, settings.downloads.dir);
        list.push(d);
        // liens torrent : magnet toujours envoyé au module torrent ; .torrent selon le réglage
        const sent = () => { d.state = 'sent'; d.torrentId = '0123456789abcdef0123456789abcdef01234567'; d.path = d.part = ''; };
        const mode = settings.downloads.torrentLinks || 'ask';
        if (magnet) { d.name = new URLSearchParams(url.slice(url.indexOf('?') + 1)).get('dn') || 'magnet'; sent(); }
        else if (/\.torrent($|\?)/i.test(url) && mode !== 'download') { if (mode === 'torrent') sent(); else { d.state = 'torrent'; d.path = d.part = ''; } }
        else if (/exists/i.test(url)) { d.state = 'exists'; d.notice = 'Déjà présent : 1,24 Go, modifié le 14/12/2026 à 22:10'; } // simule un fichier déjà là
        else enqueue(d);
        changed(); return d.id;
      },
      resolve: async (id, action) => {
        const d = find(id);
        if (d.state === 'torrent' && (action === 'torrent' || action === 'download')) {
          if (action === 'torrent') { d.state = 'sent'; d.torrentId = '0123456789abcdef0123456789abcdef01234567'; changed(); return; }
          d.path = `${settings.downloads.dir}\\${d.name}`; d.part = d.path + '.part';
          enqueue(d); changed(); return;
        }
        if (d.state !== 'exists') throw new Error('pas en attente de décision');
        if (action === 'rename') { d.name = d.name.replace(/(\.[^.]*)?$/, ' (2)$1'); d.path = d.path.replace(/[^\\]*$/, d.name); }
        enqueue(d); changed();
      },
      fileExists: async id => find(id).state !== 'exists',
      setLimit: async (id, mbps) => { find(id).limitMBps = mbps; changed(); },
      pause: async id => {
        const d = find(id), i = queue.indexOf(d);
        if (i >= 0) queue.splice(i, 1);
        else if (!['probing', 'checking', 'downloading', 'verifying'].includes(d.state)) throw new Error('pas en cours');
        d.state = 'paused'; d.conns.forEach(c => { c.state = 'idle'; c.speed = 0; c.seg = null; });
        schedule(); changed();
      },
      resume: async (id, url = '') => {
        const d = find(id);
        if (!['paused', 'error'].includes(d.state)) throw new Error('action impossible dans l\'état actuel');
        enqueue(d, url); changed();
      },
      remove: async (id, deleteFile = false) => {
        const i = list.findIndex(d => d.id === id); if (i < 0) return;
        const q = queue.indexOf(list[i]); if (q >= 0) queue.splice(q, 1);
        logs.delete(id); list.splice(i, 1); schedule(); changed();
        if (deleteFile) console.info('simulation : fichier supprimé');
      },
      reveal: async () => alert('Simulation : ouvrirait l\'explorateur Windows.'),
      log: async id => logs.get(id) || [],
      open: async () => alert('Simulation : ouvrirait le fichier.'),
    },
    on: (ev, cb) => { if (!listeners.has(ev)) listeners.set(ev, []); listeners.get(ev).push(cb); },
    icons: { ext: async () => '', file: async () => '', thumb: async () => '' },
    torrents,
    update,
    win: { minimise() { }, toggleMaximise() { }, quit() { }, theme() { }, openAppDir: async () => { } },
  };
  return api;
}
