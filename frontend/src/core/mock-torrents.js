// Module torrent simulé (onglet Torrents, make ui) : même API et mêmes formats que internal/torrent.
// Il reproduit le module dans les grandes lignes : recherche des métadonnées, choix des fichiers, file
// d'attente (maxActive), seed jusqu'au ratio, pause / reprise, liste conservée (localStorage), et des
// centaines de pairs qui vont et viennent (et les connexions perdues), pour éprouver les tableaux.
// Au premier lancement, quelques torrents de démonstration ; « Disposition par défaut » n'y touche pas,
// vider localStorage les recrée. Un magnet contenant « lent » télécharge à ~1 Mo/s ; une source
// contenant « erreur » échoue au chargement.
import { rand } from './util.js';

const KEY = 'ngblays-downloader.mock.torrents';
const TICK = 500, GB = 1e9, MB = 1e6;
const CLIENTS = ['qBittorrent/4.6.5', 'qBittorrent/5.0.2', 'qBittorrent/5.1.0', 'Transmission 4.0.6', 'libtorrent/2.0.10', 'BitComet 2.10',
  'Deluge 2.1.1', 'µTorrent 3.6.0', 'BiglyBT 3.7.0', 'Tixati 3.29', ''];
const SRC = ['in', 'tracker', 'tracker', 'tracker', 'dht', 'pex', 'pex', 'holepunch'];
// raisons de fermeture, telles qu'anacrolix les donne ; by : comme closedBy (journal.go)
const REASONS = [['EOF', 'peer'], ['EOF', 'peer'], ['EOF', 'peer'], ['read udp: i/o timeout', 'peer'],
  ['read tcp 192.168.1.20:42069->{a}: wsarecv: An existing connection was forcibly closed by the remote host.', 'peer'],
  ['utp: connection timed out', 'peer'], ['use of closed network connection', 'us'], ['use of closed network connection', 'us'],
  ['peer sent bad have message: piece index out of range', 'us'], ['', '']];
const LOST_MAX = 500;
const pick = a => a[Math.floor(Math.random() * a.length)];
const hex = n => Array.from(crypto.getRandomValues(new Uint8Array(n / 2)), b => b.toString(16).padStart(2, '0')).join('');
// empreinte stable d'un texte (chemin d'un .torrent) : le même fichier donne le même torrent
function hashOf(s) {
  let out = '';
  for (let k = 0; out.length < 40; k++) {
    let h = 2166136261 ^ k;
    for (const c of s) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
    out += (h >>> 0).toString(16).padStart(8, '0');
  }
  return out.slice(0, 40);
}

function filesFor(name, n, total) {
  if (n === 1) return [{ path: name, size: total }];
  const w = Array.from({ length: n }, () => rand(.2, 1)), sw = w.reduce((a, b) => a + b, 0);
  const dirs = ['', 'Bonus/', 'Extras/', 'Sous-titres/', 'Data/', 'Data/Textures/', 'Data/Audio/'];
  return w.map((x, i) => {
    const d = n > 8 ? dirs[i % dirs.length] : '';
    return { path: `${name}/${d}${name.replace(/\W+/g, '_').toLowerCase()}_${String(i + 1).padStart(3, '0')}.${pick(['bin', 'dat', 'mkv', 'pak', 'txt'])}`, size: Math.round(total * x / sw) };
  });
}

function makeMeta(t, name, nfiles, total) {
  t.name = name;
  t.files = filesFor(name, nfiles, total);
  t.pieceLen = total > 8 * GB ? 8 << 20 : total > 2 * GB ? 4 << 20 : total > 500 * MB ? 2 << 20 : 1 << 20;
  t.pieces = Math.ceil(total / t.pieceLen);
  t.got = t.files.map(() => 0);
}

function makeTorrent(id, magnet, dir) {
  return { id, magnet, dir, name: id, added: new Date().toISOString(), completed: '', paused: false, chosen: false, wanted: null,
    seedDone: false, files: null, got: null, pieceLen: 0, pieces: 0, private: false, uploaded: 0, err: '',
    speed: rand(4, 28) * MB, metaIn: rand(2, 5), trackers: null,
    received: 0, wasted: 0, downTime: 0, seedTime: 0, maxDown: 0, lastActive: '', checkIn: 0 };
}

// Démonstration : un gros téléchargement, un en file, un en pause, un en seed, un fini, un magnet sans métadonnées.
function demo(dir) {
  const mk = (name, nfiles, total, f) => { const t = makeTorrent(hashOf(name), '', dir); makeMeta(t, name, nfiles, total); t.chosen = true; f?.(t); return t; };
  const frac = (t, x) => { t.got = t.files.map(f => Math.floor(f.size * x)); };
  return [
    mk('ubuntu-26.04-desktop-amd64.iso', 1, 6.1 * GB, t => { frac(t, .18); t.speed = 34 * MB; }),
    mk('Open Movies 4K Collection', 8, 18.4 * GB, t => { frac(t, .41); t.speed = 12 * MB; }),
    mk('Archive Jeu Libre 2.3 (portable)', 420, 11.5 * GB, t => { frac(t, .07); }),
    mk('Classiques du domaine public (EPUB)', 120, .82 * GB, t => { frac(t, 1); t.completed = new Date(Date.now() - 36e5).toISOString(); t.uploaded = .35 * GB; t.downTime = 61; t.seedTime = 3400; t.maxDown = 21 * MB; }),
    mk('debian-13.2.0-amd64-netinst.iso', 1, .66 * GB, t => { frac(t, 1); t.completed = new Date(Date.now() - 3 * 864e5).toISOString(); t.uploaded = .7 * GB; t.seedDone = true; t.downTime = 38; t.seedTime = 9200; t.maxDown = 26 * MB; t.lastActive = new Date(Date.now() - 2.9 * 864e5).toISOString(); }),
    mk('Wikipedia FR hors ligne (sans images)', 3, 9.7 * GB, t => { frac(t, .62); t.paused = true; }),
    Object.assign(makeTorrent(hashOf('magnet-demo'), 'magnet:?xt=urn:btih:' + hashOf('magnet-demo') + '&dn=Prelinger+Archives', dir), { name: hashOf('magnet-demo'), dn: 'Prelinger Archives', metaIn: 6 }),
  ].map((t, i) => {
    t.added = new Date(Date.now() - (7 - i) * 7e6 - (i === 4 ? 4 * 864e5 : 0)).toISOString();
    if (t.files) { t.received = doneAll(t); t.wasted = Math.round(t.received * .004); t.downTime ||= t.received / (14 * MB); t.maxDown ||= t.speed * 1.2; }
    return t;
  });
}

const doneAll = t => t.got.reduce((a, g) => a + g, 0);

export function torrentsMock(emit, getSettings, note, lists) {
  const cfg = () => getSettings()?.torrents || {};
  const stored = JSON.parse(localStorage.getItem(KEY) || 'null');
  const list = stored || demo(cfg().dir || 'C:\\Users\\vous\\Downloads\\Torrents');
  const live = new Map(); // id → { state, down, up, peers: [], known, rateRx, rateTx } (pas enregistré)
  let changed = true, saveAt = 0;
  const save = () => localStorage.setItem(KEY, JSON.stringify(list));
  if (!stored) save();

  const find = id => { const t = list.find(x => x.id === id); if (!t) throw new Error('torrent inconnu : ' + id); return t; };
  const L = t => { if (!live.has(t.id)) live.set(t.id, { state: 'paused', down: 0, up: 0, peers: [], known: 0, lost: [], lostTotal: 0 }); return live.get(t.id); };
  const wantedIdx = t => t.files ? t.files.map((_, i) => !t.wanted || t.wanted[i]) : [];
  const sizeOf = t => t.files ? t.files.reduce((a, f, i) => a + (wantedIdx(t)[i] ? f.size : 0), 0) : 0;
  const doneOf = t => t.files ? t.got.reduce((a, g, i) => a + (wantedIdx(t)[i] ? g : 0), 0) : 0;
  const total = t => t.files ? t.files.reduce((a, f) => a + f.size, 0) : 0;
  const complete = t => !!t.files && doneOf(t) >= sizeOf(t);
  const ratio = t => total(t) ? t.uploaded / total(t) : 0;
  const seedWanted = t => { const c = cfg(); return c.seedUntil === 'always' || (c.seedUntil === 'ratio' && ratio(t) < c.seedRatio); };

  // états, comme scheduleLocked (queue.go)
  function schedule() {
    const c = cfg();
    let active = 0;
    for (const t of list) {
      const l = L(t);
      let st;
      if (t.err) st = 'error';
      else if (t.checkIn > 0) st = 'checking';
      else if (!t.files) st = t.paused ? 'paused' : 'metadata';
      else if (c.askFiles && !t.chosen) st = 'files';
      else if (complete(t)) st = t.seedDone || !seedWanted(t) ? 'done' : t.paused ? 'paused' : 'seeding';
      else if (t.paused) st = 'paused';
      else st = active++ < (c.maxActive || 3) ? 'downloading' : 'queued';
      if (st === 'done' && !t.seedDone && complete(t) && l.state === 'seeding') t.seedDone = true;
      if (st !== l.state) { l.state = st; changed = true; }
    }
  }

  // pairs : churn de quelques pour cent à chaque relevé ; débits répartis selon le débit du torrent
  function newPeer(seedish) {
    const v6 = Math.random() < .08;
    const addr = v6 ? `[2a01:${hex(4)}:${hex(4)}::${hex(4)}]:${Math.floor(rand(1025, 65535))}`
      : `${Math.floor(rand(2, 223))}.${Math.floor(rand(0, 255))}.${Math.floor(rand(0, 255))}.${Math.floor(rand(1, 254))}:${Math.floor(rand(1025, 65535))}`;
    return { addr, client: pick(CLIENTS), src: pick(SRC), utp: Math.random() < .65, encrypted: Math.random() < .4,
      down: 0, up: 0, got: 0, sent: 0, have: seedish && Math.random() < .8 ? 1 : Math.random() < .05 ? -1 : rand(0, .99),
      since: 0, w: Math.random() < .1 ? rand(3, 12) : Math.random() < .5 ? rand(0, 1) : 0 };
  }
  function updPeers(t, l, dt) {
    const want = l.state === 'downloading' ? (t.id === list[0]?.id ? 320 : 120) : l.state === 'seeding' ? 25 : l.state === 'metadata' ? 6 : 0;
    const P = l.peers;
    if (!want) { P.length = 0; l.known = 0; return; } // pause : connexions coupées par nous, pas gardées
    for (let i = P.length - 1; i >= 0; i--) if (Math.random() < .015) lose(l, P.splice(i, 1)[0]);
    const add = Math.min(want - P.length, Math.ceil(want / 25));
    for (let i = 0; i < add; i++) P.push(newPeer(l.state === 'downloading'));
    const sw = P.reduce((a, p) => a + p.w, 0) || 1;
    for (const p of P) {
      p.since += dt;
      p.down = l.down * p.w / sw * rand(.8, 1.2);
      p.up = l.up > 0 && Math.random() < .3 ? l.up / (P.length * .3) * rand(.5, 1.5) : 0;
      p.got += p.down * dt; p.sent += p.up * dt;
      if (p.have >= 0 && p.have < 1) p.have = Math.min(1, p.have + rand(0, .002));
    }
    l.known = Math.round(want * rand(.4, 1.3));
  }

  function lose(l, p) {
    const [r, by] = pick(REASONS);
    l.lost.push({ addr: p.addr, client: p.client, src: p.src, utp: p.utp, got: Math.round(p.got), sent: Math.round(p.sent),
      lived: p.since, closed: new Date().toISOString(), reason: r.replace('{a}', p.addr) || undefined, by: by || undefined });
    if (l.lost.length > LOST_MAX) l.lost.shift();
    l.lostTotal++;
  }

  function trackersOf(t) {
    if (!t.trackers) {
      const n = Math.floor(rand(3, 9));
      t.trackers = Array.from({ length: n }, (_, i) => ({ url: pick(['udp', 'udp', 'http', 'https']) + `://tracker${i + 1}.example.${pick(['org', 'net', 'io'])}:${pick([1337, 6969, 80, 443, 2710])}/announce`,
        tier: i < 2 ? 0 : i, bad: Math.random() < .2 }));
    }
    const extra = (cfg().trackers || []).filter(u => !t.private && !t.trackers.some(x => x.url === u)).map(url => ({ url, tier: 99, bad: false }));
    const l = L(t), on = ['downloading', 'seeding', 'metadata'].includes(l.state), now = Date.now();
    return [...t.trackers, ...extra].map((x, i) => {
      if (!on) return { url: x.url, tier: x.tier, status: 'idle', seeds: -1, leechers: -1, peers: 0, next: -1 };
      x.last ||= now - rand(0, 18e5); x.every ||= pick([1800, 1800, 900, 3600]) * 1e3;
      if (now - x.last > x.every) x.last = now;
      const next = (x.last + x.every - now) / 1000;
      if (x.bad) return { url: x.url, tier: x.tier, status: 'error', error: pick(['délai dépassé', 'réponse 404 Not Found', 'connexion refusée', 'nom de domaine introuvable']),
        seeds: -1, leechers: -1, peers: 0, last: new Date(x.last).toISOString(), next };
      const announcing = next > x.every / 1000 - 2;
      x.s ||= Math.round(rand(20, 900)); x.le ||= Math.round(rand(5, 400));
      return { url: x.url, tier: x.tier, status: announcing ? 'announcing' : 'working', seeds: x.s, leechers: x.le, peers: Math.min(200, x.s + x.le),
        last: new Date(x.last).toISOString(), next: i % 3 === 2 ? -1 : next };
    });
  }

  function row(t, queue) {
    const l = L(t), size = sizeOf(t), done = doneOf(t);
    return { id: t.id, name: t.name, state: l.state, error: t.err || undefined, size, total: total(t), done, down: l.down, up: l.up,
      peers: l.peers.length, seeds: l.peers.filter(p => p.have === 1).length, known: l.known, ratio: ratio(t), uploaded: Math.round(t.uploaded),
      eta: l.state === 'downloading' && l.down > 0 ? (size - done) / l.down : -1, queue, files: t.files?.length || 0, private: t.private,
      pieces: t.pieces, pieceLen: t.pieceLen, dir: t.dir, magnet: t.magnet || 'magnet:?xt=urn:btih:' + t.id + '&dn=' + encodeURIComponent(t.name),
      added: t.added, completed: t.completed || undefined,
      received: Math.round(t.received || 0), wasted: Math.round(t.wasted || 0), downTime: t.downTime || 0, seedTime: t.seedTime || 0,
      avgDown: t.downTime ? (t.received || 0) / t.downTime : 0,
      avgUp: t.downTime + t.seedTime ? t.uploaded / (t.downTime + t.seedTime) : 0, maxDown: t.maxDown || 0, lastActive: t.lastActive || undefined };
  }
  function listEvent() {
    let q = 0;
    const rows = list.map(t => row(t, L(t).state === 'queued' ? ++q : 0));
    return { torrents: rows, downloading: rows.filter(r => ['downloading', 'metadata', 'checking'].includes(r.state)).length,
      seeding: rows.filter(r => r.state === 'seeding').length, down: rows.reduce((a, r) => a + r.down, 0), up: rows.reduce((a, r) => a + r.up, 0) };
  }

  let last = performance.now();
  setInterval(() => {
    const now = performance.now(), dt = (now - last) / 1000;
    last = now;
    const c = cfg(), upCap = c.upLimitOn ? c.upLimitKiB * 1024 : Infinity;
    schedule();
    let active = false;
    const seeders = list.filter(t => ['downloading', 'seeding'].includes(L(t).state)).length || 1;
    for (const t of list) {
      const l = L(t);
      if (l.state === 'checking' && (t.checkIn -= dt) <= 0) { t.checkIn = 0; changed = true; }
      if (l.state === 'downloading') t.downTime = (t.downTime || 0) + dt;
      if (l.state === 'seeding') t.seedTime = (t.seedTime || 0) + dt;
      if (l.state === 'metadata' && (t.metaIn -= dt) <= 0) {
        const nm = t.dn || 'Torrent ' + t.id.slice(0, 8);
        makeMeta(t, nm, /lent/.test(t.magnet) ? 1 : Math.floor(rand(1, 30)), rand(.3, 8) * GB);
        if (/lent/.test(t.magnet)) t.speed = 1 * MB;
        changed = true;
      }
      if (l.state === 'downloading') {
        l.down = t.speed * rand(.75, 1.15) * Math.min(1, (l.peers.length + 5) / 60);
        let rx = l.down * dt;
        const w = wantedIdx(t);
        for (let i = 0; i < t.files.length && rx > 0; i++) {
          if (!w[i]) continue;
          const k = Math.min(rx, t.files[i].size - t.got[i]);
          t.got[i] += k; rx -= k;
          t.received = (t.received || 0) + k; t.wasted = (t.wasted || 0) + k * .004;
        }
        t.maxDown = Math.max(t.maxDown || 0, l.down);
        if (complete(t)) {
          t.completed = new Date().toISOString(); l.down = 0; changed = true;
          note('done', t.id, 'Torrent terminé', t.name);
        }
      } else l.down = 0;
      l.up = ['downloading', 'seeding'].includes(l.state) ? Math.min(rand(.2, 2.5) * MB, upCap / seeders) : 0;
      t.uploaded += l.up * dt;
      if (l.down > 0 || l.up > 0) t.lastActive = new Date().toISOString();
      updPeers(t, l, dt);
      if (l.state !== 'paused' && l.state !== 'done' && l.state !== 'error' && l.state !== 'queued' && l.state !== 'files') active = true;
    }
    if (active || changed) emit('torrent:list', listEvent());
    if (changed || now - saveAt > 5000) { save(); saveAt = now; }
    changed = false;
  }, TICK);

  function parse(source) {
    const s = String(source || '').trim().replace(/^"|"$/g, '');
    if (!s) throw new Error('lien magnet ou fichier .torrent manquant');
    if (/^[0-9a-f]{40}$/i.test(s)) return { id: s.toLowerCase(), magnet: 'magnet:?xt=urn:btih:' + s.toLowerCase() };
    if (/^magnet:/i.test(s)) {
      const h = /btih:([0-9a-z]+)/i.exec(s)?.[1];
      if (!h) throw new Error('torrent refusé : magnet sans empreinte (xt=urn:btih:…)');
      const dn = /[?&]dn=([^&]+)/.exec(s)?.[1];
      return { id: h.length === 40 ? h.toLowerCase() : hashOf(h), magnet: s, dn: dn && decodeURIComponent(dn.replace(/\+/g, ' ')) };
    }
    if (/\.torrent$/i.test(s)) return { id: hashOf(s), file: s };
    throw new Error('ni lien magnet ni fichier .torrent : ' + s);
  }

  const api = {
    list: async () => listEvent(),
    add: async (source, paused = false) => {
      const p = parse(source);
      if (list.some(t => t.id === p.id)) throw new Error(`ce torrent est déjà dans la liste (${p.id})`);
      const t = makeTorrent(p.id, p.magnet || '', cfg().dir);
      t.paused = paused;
      if (/erreur/.test(source)) t.err = 'torrent refusé : données illisibles';
      if (p.dn) t.dn = p.dn;
      if (p.file) makeMeta(t, p.file.split(/[\\/]/).pop().replace(/\.torrent$/i, ''), Math.floor(rand(1, 60)), rand(.2, 12) * GB);
      list.push(t);
      schedule(); changed = true;
      return t.id;
    },
    pause: async id => {
      const t = find(id), st = L(t).state;
      if (st === 'done' || st === 'error') throw new Error('action impossible dans l\'état actuel : ' + st);
      t.paused = true; schedule(); changed = true;
    },
    resume: async id => { const t = find(id); t.paused = false; t.seedDone = false; t.err = ''; schedule(); changed = true; },
    remove: async (id, deleteFiles = false) => {
      find(id);
      list.splice(list.findIndex(t => t.id === id), 1); live.delete(id); changed = true;
      if (deleteFiles) console.info('simulation : fichiers du torrent supprimés');
    },
    files: async id => {
      const t = find(id);
      return t.files ? t.files.map((f, i) => ({ path: f.path, size: f.size, done: Math.round(t.got[i]), wanted: !t.wanted || t.wanted[i] })) : [];
    },
    setFiles: async (id, wanted) => {
      const t = find(id);
      if (!t.files) throw new Error('action impossible dans l\'état actuel : métadonnées pas encore reçues');
      if (wanted.length !== t.files.length) throw new Error(`${t.files.length} fichiers attendus, ${wanted.length} reçus`);
      if (!wanted.includes(true)) throw new Error('choisis au moins un fichier');
      t.wanted = wanted.includes(false) ? [...wanted] : null; t.chosen = true;
      if (!complete(t)) { t.seedDone = false; t.completed = ''; }
      schedule(); changed = true;
    },
    peers: async id => L(find(id)).peers.map(({ w, ...p }) => ({ ...p, got: Math.round(p.got), sent: Math.round(p.sent) })),
    trackers: async id => trackersOf(find(id)),
    lost: async id => { const l = L(find(id)); return { total: l.lostTotal, peers: [...l.lost].reverse() }; },
    recheck: async id => {
      const t = find(id);
      if (!t.files) throw new Error('action impossible dans l\'état actuel : métadonnées pas encore reçues');
      t.checkIn = Math.min(8, 2 + total(t) / (2 * GB)); schedule(); changed = true;
    },
    reveal: async id => { const t = find(id); console.info('simulation : explorateur ouvert sur', t.dir + '\\' + t.name); },
    torrentFileName: async id => { const t = find(id); return t.files ? t.name.replace(/[<>:"/\\|?*]/g, '_') + '.torrent' : ''; },
    saveTorrentFile: async (id, path) => { find(id); console.info('simulation : .torrent enregistré dans', path); },
    takeOpened: async () => opened.splice(0),
    ...lists,
  };
  // ouverture par Windows simulée (console : mockOpen('magnet:?xt=urn:btih:…') ou un chemin .torrent)
  const opened = [];
  window.mockOpen = async (...sources) => {
    for (const source of sources) {
      try { opened.push({ source, id: await api.add(source) }); }
      catch (e) {
        const id = parse(source)?.id, exists = list.some(t => t.id === id);
        opened.push(exists ? { source, id, exists } : { source, error: String(e.message || e) });
      }
    }
    emit('torrent:opened', {});
  };
  return api;
}
