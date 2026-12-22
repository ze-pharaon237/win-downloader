// Écran « Téléchargements » : saisie d'un ou plusieurs liens (avec connexions et parties pour ces téléchargements),
// scène du visualiseur pour le téléchargement sélectionné (clic sur une ligne), panneau des débits
// par connexion, liste compacte avec pause / reprise / suppression confirmée.
import { getVisualizer } from '../visualizers/index.js';
import { fmtBytes, fmtSpeed, fmtRate, fmtNum1, fmtTime, fmtInt, fmtPct, fmtDate, esc, isActive, isResumable, rgba } from '../core/util.js';
import { t, translateDom } from '../i18n/index.js';
import { enhanceNumbers } from '../core/stepper.js';
import { toast } from '../core/toast.js';
import { catIcon, iconKey, iconUrl, thumbUrl, forget } from '../core/fileicon.js';

const label = st => { const k = 'state.' + st, v = t(k); return v === k ? st : v; };
// Liens http(s) et magnet d'un texte collé : un par ligne, ou séparés par des espaces (et, pour http(s),
// virgules, points-virgules). Doublons retirés, ordre conservé. Les magnets vont au module torrent (backend).
export function extractURLs(text) {
  const out = [];
  for (const m of String(text || '').matchAll(/https?:\/\/[^\s"'<>,;]+|magnet:\?[^\s"'<>]+/gi)) {
    const u = m[0].replace(/[).\]]+$/, '');
    if (!out.includes(u)) out.push(u);
  }
  return out;
}
const ICON = {
  folder: '<svg viewBox="0 0 16 16"><path d="M1.5 4.5a1 1 0 0 1 1-1h3.6l1.5 1.5h5.9a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1H2.5a1 1 0 0 1-1-1z" fill="none" stroke="currentColor" stroke-width="1.3"/></svg>',
  pause: '<svg viewBox="0 0 16 16"><rect x="4" y="3.5" width="2.6" height="9" rx="1" fill="currentColor"/><rect x="9.4" y="3.5" width="2.6" height="9" rx="1" fill="currentColor"/></svg>',
  play: '<svg viewBox="0 0 16 16"><path d="M5 3.3v9.4a.6.6 0 0 0 .9.5l7.4-4.7a.6.6 0 0 0 0-1L5.9 2.8a.6.6 0 0 0-.9.5z" fill="currentColor"/></svg>',
  trash: '<svg viewBox="0 0 16 16"><path d="M2.5 4.5h11M6 4.5V3a1 1 0 0 1 1-1h2a1 1 0 0 1 1 1v1.5M4 4.5l.7 8.6a1 1 0 0 0 1 .9h4.6a1 1 0 0 0 1-.9l.7-8.6" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  // colonne de droite : cadre + volet ; le volet se remplit quand la colonne est ouverte (CSS .on)
  side: '<svg viewBox="0 0 18 16"><rect x="1.2" y="1.7" width="15.6" height="12.6" rx="2.4" fill="none" stroke="currentColor" stroke-width="1.3"/><path class="pane" d="M11.2 2.4h3.6a1.4 1.4 0 0 1 1.4 1.4v8.4a1.4 1.4 0 0 1-1.4 1.4h-3.6z"/><path d="M10.6 2v12" stroke="currentColor" stroke-width="1.3"/></svg>',
  warn: '<svg viewBox="0 0 16 16"><path d="M8 2.2 14.3 13H1.7z" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"/><path d="M8 6.5v3" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="8" cy="11.3" r=".9" fill="currentColor"/></svg>',
  open: '<svg viewBox="0 0 16 16"><path d="M9 2.5h4.5V7M13.5 2.5 7.5 8.5M12 9.5v3a1 1 0 0 1-1 1H3.5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1h3" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  info: '<svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="6" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M8 7.2V11" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/><circle cx="8" cy="5" r=".9" fill="currentColor"/></svg>',
  copy: '<svg viewBox="0 0 16 16"><rect x="5.5" y="5.5" width="8" height="8" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M10.5 3.5v-.5a1 1 0 0 0-1-1h-6a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h.5" fill="none" stroke="currentColor" stroke-width="1.3"/></svg>',
  close: '<svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>',
  // liens torrent : aimant (envoyer au module torrent / voir dans Torrents), flèche (télécharger le fichier)
  magnet: '<svg viewBox="0 0 16 16"><path d="M3.5 2.5h3v6a1.5 1.5 0 0 0 3 0v-6h3v6a4.5 4.5 0 0 1-9 0z" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/><path d="M3.5 5.5h3M9.5 5.5h3" stroke="currentColor" stroke-width="1.3"/></svg>',
  down: '<svg viewBox="0 0 16 16"><path d="M8 2.5v8m0 0L4.8 7.3M8 10.5l3.2-3.2M3 13.5h10" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  // plafond de débit : compteur de vitesse ; l'aiguille passe à gauche quand le plafond est actif (CSS .on)
  gauge: '<svg viewBox="0 0 18 16"><path d="M2.2 12.6a7 7 0 1 1 13.6 0" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/><path class="tick" d="M4.4 6.1 5.3 6.9M9 3.4v1.2M13.6 6.1l-.9.8" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/><g class="needle"><path d="M9 11.6 12.4 7.4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></g><circle cx="9" cy="11.6" r="1.4" fill="currentColor"/></svg>',
};

export function createDownloadsView(el, ctx) {
  const { api } = ctx;
  let theme = ctx.theme, settings = ctx.settings, info = ctx.info;
  let list = [], selected = null, viz = null, vizId = null, lastPanel = 0, detailId = null, logId = null;
  let asleep = false; // veille : fenêtre réduite ou cachée (setAsleep)
  const rows = new Map(), confirming = new Set();
  // « Terminé en … » ne s'affiche que pour un téléchargement qu'on vient de voir se terminer,
  // pas à chaque clic sur une ligne terminée.
  const prevState = new Map(), justDone = new Set();
  // Enchaînement : quand le téléchargement affiché se termine, la sélection passe au suivant
  // après un court délai (le temps de voir la fin : carte « Terminé en … », animation du visualiseur).
  const AUTO_NEXT_MS = 4000;
  let autoNext = 0;
  // Suppression : l'option « supprimer le fichier » n'est proposée que si le fichier existe encore (vérifié à la demande).
  const fileOk = new Map();
  function askDelete(id) {
    confirming.add(id);
    fileOk.delete(id);
    renderList();
    rows.get(id)?.el.scrollIntoView({ block: 'nearest' });
    api.downloads.fileExists(id).then(ok => { fileOk.set(id, ok); renderList(); }).catch(() => { fileOk.set(id, false); renderList(); });
  }

  el.innerHTML = `
    <form class="newdl" id="newdl" autocomplete="off">
      <svg class="lnk" viewBox="0 0 24 24"><path d="M10 14a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-1 1M14 10a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l1-1" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>
      <textarea id="url" rows="1" data-i18n-ph="dl.placeholder" spellcheck="false" wrap="off"></textarea>
      <span class="ncount" id="ncount" hidden></span>
      <label class="nfield" data-i18n-title="dl.conn.tip"><input type="number" id="nconn" min="1" max="32"><span data-i18n="dl.conn.unit"></span></label>
      <label class="nfield" data-i18n-title="dl.parts.tip"><input type="number" id="nparts" min="1" max="256"><span data-i18n="dl.parts.unit"></span></label>
      <button class="btn pri" type="submit" id="submit"></button>
      <button class="btn" type="button" id="testfile" data-i18n="dl.testfile"></button>
    </form>
    <div class="form-err" id="formErr"></div>
    <section class="stage" id="stage">
      <div class="viz" id="viz"></div>
      <div class="stage-head">
        <div class="sel-name" id="selName"></div><span class="chip" id="chip"><i></i><span></span></span>
      </div>
      <div class="sel-note" id="selNote"></div>
      <div class="figs">
        <div class="fig"><div class="k"><span data-i18n="fig.speed"></span><span class="lim-k" id="fLim"></span></div><div class="v"><span id="fSpd">0,0</span><i data-i18n="u.MBps"></i></div></div>
        <div class="fig"><div class="k" data-i18n="fig.received"></div><div class="v" id="fRec">—</div></div>
        <div class="fig"><div class="k" data-i18n="fig.remaining"></div><div class="v" id="fEta">—</div></div>
        <button class="ib lim-toggle" id="limToggle">${ICON.gauge}</button>
        <button class="ib side-toggle" id="sideToggle">${ICON.side}</button>
      </div>
      <aside class="side" id="side">
        <section class="cpanel" id="cpanel"><div class="cp-h"><div><b data-i18n="side.connections"></b><small id="cpSum"></small></div></div><div class="cp-list" id="cpList"></div></section>
        <div class="splitter" id="splitter" data-i18n-title="side.splitter"></div>
        <section class="jpanel" id="jpanel"><div class="cp-h"><div><b data-i18n="side.journal"></b><small id="jSum"></small></div><button class="ib" id="jCopy" data-i18n-title="side.copyLog">${ICON.copy}</button></div><div class="j-list" id="jList"></div></section>
      </aside>
      <div class="empty" id="empty"><b data-i18n="empty.title"></b><span id="emptySub"></span></div>
      <div class="endcard" id="endcard"></div>
    </section>
    <section class="list" id="list"></section>
    <aside class="drawer" id="drawer" aria-hidden="true">
      <div class="dr-h"><div class="dr-id"><span class="dr-ico" id="drIco"></span><div><small data-i18n="drawer.title"></small><b id="drName"></b></div></div><button class="ib" id="drClose" data-i18n-title="drawer.close">${ICON.close}</button></div>
      <div class="dr-pic" id="drPic" hidden></div>
      <dl class="dr-b" id="drBody"></dl>
      <div class="dr-lim" id="drLim"><div><b data-i18n="dr.limit"></b><small data-i18n="dr.limit.sub"></small></div>
        <label class="nfield"><input type="number" id="drLimIn" min="0" max="10000"><span data-i18n="dr.limit.unit"></span></label></div>
      <div class="dr-acts" id="drActs"></div>
    </aside>`;

  const $ = s => el.querySelector(s);
  const urlIn = $('#url'), formErr = $('#formErr'), listEl = $('#list'), nconn = $('#nconn'), nparts = $('#nparts');
  const showErr = e => { formErr.textContent = e ? String(e?.message || e) : ''; };
  translateDom(el);
  enhanceNumbers($('#newdl'));
  enhanceNumbers($('#drLim'));

  // Saisie : un ou plusieurs liens. Le champ grandit avec les lignes collées (6 au plus) ;
  // Entrée lance, Maj+Entrée ajoute une ligne. Le bouton indique le nombre de liens trouvés.
  function syncUrls() {
    const n = extractURLs(urlIn.value).length, lines = urlIn.value.split('\n').length;
    urlIn.rows = Math.min(6, Math.max(1, lines));
    $('#newdl').classList.toggle('multi', lines > 1);
    const c = $('#ncount');
    c.hidden = n < 2;
    c.textContent = t('dl.count', { n });
    $('#submit').textContent = n > 1 ? t('dl.submitN', { n }) : t('dl.submit');
  }
  urlIn.addEventListener('input', syncUrls);
  urlIn.addEventListener('keydown', e => {
    if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); $('#newdl').requestSubmit(); }
  });

  // Colonne de droite : panneau des connexions et/ou journal (activés dans Réglages → Affichage).
  // Le bouton l'ouvre ou la ferme (mémorisé) ; grisé si aucun des deux panneaux n'est activé.
  function applySide() {
    const cp = settings.ui.connPanel, jp = settings.journal.enabled, any = cp || jp;
    const open = any && settings.ui.sidePanel;
    const b = $('#sideToggle');
    b.disabled = !any;
    b.classList.toggle('on', open);
    b.title = t(!any ? 'side.toggle.off' : open ? 'side.toggle.hide' : 'side.toggle.show');
    $('#stage').classList.toggle('side-on', open);
    $('#side').classList.toggle('both', cp && jp);
    $('#cpanel').hidden = !cp;
    $('#jpanel').hidden = !jp;
  }

  function applyDefaults() {
    if (document.activeElement !== nconn) nconn.value = settings.downloads.connections;
    if (document.activeElement !== nparts) nparts.value = settings.downloads.parts;
    nconn.dispatchEvent(new Event('input'));
    nparts.dispatchEvent(new Event('input'));
    const tf = $('#testfile'), on = info.devTab && settings.dev.testFile, ok = on && info.api?.running;
    tf.hidden = !on;
    tf.disabled = !ok;
    tf.title = t(ok ? 'dl.testfile.tip' : 'dl.testfile.noApi');
    $('#emptySub').textContent = t(on ? 'empty.subTest' : 'empty.sub');
    applySide();
    applyLimit();
  }

  // Plafond de débit global : le bouton l'active ou le retire sans changer sa valeur (Réglages → Téléchargements).
  function applyLimit() {
    const d = settings.downloads, b = $('#limToggle');
    b.classList.toggle('on', d.limitOn);
    b.title = t(d.limitOn ? 'lim.on' : 'lim.off', { v: fmtInt(d.limitMBps) });
    $('#fLim').textContent = d.limitOn ? t('lim.fig', { v: fmtInt(d.limitMBps) }) : '';
  }
  $('#limToggle').addEventListener('click', async () => {
    const s = structuredClone(settings);
    s.downloads.limitOn = !s.downloads.limitOn;
    $('#limToggle').classList.toggle('on', s.downloads.limitOn); // retour immédiat ; settings:changed confirme
    try { await api.settings.update(s); } catch (e) { showErr(e); applyLimit(); }
  });

  // Un lien : Start. Plusieurs : StartMany (tout ou rien : un lien invalide et rien n'est lancé).
  async function start(urls) {
    showErr('');
    try {
      const ids = urls.length === 1 ? [await api.downloads.start(urls[0], +nconn.value || 0, +nparts.value || 0)]
        : await api.downloads.startMany(urls, +nconn.value || 0, +nparts.value || 0);
      selected = ids[ids.length - 1] ?? selected;
      urlIn.value = '';
      syncUrls();
      if (ids.length > 1) toast({ level: 'ok', title: t('dl.added', { n: ids.length }), duration: 3 });
    } catch (e) { showErr(e); }
  }
  $('#newdl').addEventListener('submit', e => {
    e.preventDefault();
    if (!urlIn.value.trim()) return;
    const urls = extractURLs(urlIn.value);
    // aucun lien http(s) ou magnet reconnu : on envoie le texte tel quel, le backend explique ce qui ne va pas
    start(urls.length ? urls : [urlIn.value.trim()]);
  });
  $('#testfile').addEventListener('click', () => {
    const host = settings.api.addr.replace(/^0\.0\.0\.0/, '127.0.0.1').replace(/^\[::\]/, '127.0.0.1');
    start([`http://${host}/dev/testfile?size=2400MB&rate=15MB&fail=0.03`]);
  });
  // Ctrl+V hors d'un champ : les liens trouvés s'ajoutent à la saisie (un par ligne).
  document.addEventListener('paste', e => {
    if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement) return;
    const found = extractURLs(e.clipboardData?.getData('text'));
    if (!found.length) return;
    const have = extractURLs(urlIn.value);
    urlIn.value = [...have, ...found.filter(u => !have.includes(u))].join('\n');
    urlIn.focus();
    syncUrls();
  });
  $('#sideToggle').addEventListener('click', () => {
    const on = !settings.ui.sidePanel;
    settings = { ...settings, ui: { ...settings.ui, sidePanel: on } }; // tout de suite, sans attendre le backend
    applySide();
    api.settings.update(settings).catch(e => { toast({ level: 'error', title: t('toast.notSaved'), body: String(e?.message || e) }); });
  });

  // partage de la hauteur entre connexions et journal (glisser la séparation)
  $('#splitter').addEventListener('pointerdown', e => {
    const side = $('#side'), top = side.getBoundingClientRect().top, h = side.clientHeight;
    e.target.setPointerCapture(e.pointerId);
    const move = ev => side.style.setProperty('--cp-h', Math.round(Math.max(80, Math.min(h - 100, ev.clientY - top))) + 'px');
    const up = () => { e.target.removeEventListener('pointermove', move); e.target.removeEventListener('pointerup', up); };
    e.target.addEventListener('pointermove', move);
    e.target.addEventListener('pointerup', up);
  });

  // Actions sur un téléchargement : une erreur (fichier introuvable…) s'affiche en notification.
  async function run(act, ...args) {
    try { showErr(''); await api.downloads[act](...args); }
    catch (e) { toast({ level: 'warn', title: t('toast.actionFailed'), body: String(e?.message || e), duration: settings.notify?.durationSec || 6 }); }
  }

  function setVisualizer(id) {
    if (viz && vizId === id) return;
    viz?.destroy(); viz = null;
    vizId = id;
    if (asleep) return; // en veille : créé au réveil
    viz = getVisualizer(id).create($('#viz'), { theme, reduceMotion: settings.ui.reduceMotion });
    $('#viz').dataset.viz = id;
    viz.ingest(current());
  }
  const current = () => list.find(d => d.id === selected) || null;

  function select(id) {
    if (selected === id) return;
    justDone.delete(selected);
    selected = id;
    loadLog();
    onSnapshot(list);
  }

  // Suivant dans l'ordre de lancement (celui de la file d'attente), en repartant du début :
  // d'abord un téléchargement en cours, sinon un en attente. null s'il n'y en a pas.
  function nextAfter(id) {
    const i = list.findIndex(d => d.id === id);
    const order = [...list.slice(i + 1), ...list.slice(0, Math.max(0, i))];
    return (order.find(d => isActive(d.state)) || order.find(d => d.state === 'queued'))?.id ?? null;
  }
  function scheduleNext(id) {
    clearTimeout(autoNext);
    autoNext = setTimeout(() => {
      autoNext = 0;
      if (selected !== id) return; // une autre ligne a été choisie entre-temps : on n'y touche pas
      const next = nextAfter(id);
      if (next) select(next);
    }, AUTO_NEXT_MS);
  }

  // full : liste complète. Sinon, seulement les téléchargements actifs ou qui viennent de
  // changer d'état (l'historique n'est pas renvoyé 10 fois par seconde) : fusion par id.
  function onSnapshot(downloads, full = true) {
    if (full) list = downloads || [];
    else if (downloads?.length) {
      const at = new Map(list.map((d, i) => [d.id, i]));
      list = list.slice();
      for (const d of downloads) {
        const i = at.get(d.id);
        if (i === undefined) list.push(d); else list[i] = d;
      }
    }
    for (const d of list) {
      const p = prevState.get(d.id);
      if (p && p !== 'done' && d.state === 'done') { justDone.add(d.id); if (d.id === selected) scheduleNext(d.id); }
      prevState.set(d.id, d.state);
    }
    if (prevState.size > list.length) for (const id of prevState.keys()) if (!list.some(d => d.id === id)) { prevState.delete(id); justDone.delete(id); }
    if (!list.some(d => d.id === selected)) {
      const act = list.filter(d => isActive(d.state));
      selected = (act[act.length - 1] || list[list.length - 1] || {}).id ?? null;
    }
    if (asleep) return list; // en veille : données à jour, rendu au réveil
    if (logId !== selected) loadLog();
    viz?.ingest(current());
    renderStage();
    renderList();
    const now = performance.now();
    if (now - lastPanel > 200) { lastPanel = now; renderPanel(); renderDetails(); } // 5 i/s suffisent pour des chiffres
    return list;
  }

  // ---------- scène ----------

  function renderStage() {
    const d = current();
    $('#empty').classList.toggle('on', !d);
    $('#selName').textContent = d ? d.name || d.url : '';
    $('#selNote').textContent = d?.notice || '';
    const chip = $('#chip');
    chip.className = 'chip ' + (d ? d.state : 'none');
    chip.querySelector('span').textContent = d ? label(d.state) : '';
    $('#fSpd').textContent = fmtSpeed(d && d.state === 'downloading' ? d.speed : 0);
    $('#fRec').innerHTML = d && d.size ? `${fmtBytes(d.received)} <i>/ ${fmtBytes(d.size)}</i>` : '—';
    $('#fEta').textContent = !d ? '—' : d.state === 'downloading' ? fmtTime((d.size - d.received) / Math.max(1, d.speed))
      : d.state === 'verifying' ? fmtPct(Math.floor(d.verified / d.size * 100)) : d.state === 'done' ? '0:00' : '—';
    renderCard(d);
  }

  function renderCard(d) {
    const end = $('#endcard');
    const key = d ? d.id + d.state + (d.errorKind || '') + justDone.has(d.id) : '';
    if (end.dataset.key === key) return; // ne pas effacer un champ en cours de saisie
    end.dataset.key = key;
    let html = '';
    const pct = d && d.size ? Math.floor(d.received / d.size * 100) : 0;
    if (!d) html = '';
    else if (d.state === 'done' && justDone.has(d.id)) {
      html = `<div class="card ok"><button class="ib card-x" data-act="dismiss" title="${t('common.close')}">${ICON.close}</button><b>${t('card.doneIn', { time: fmtTime(d.elapsed) })}</b>
        <p>${esc(t('card.doneStats', { rate: fmtRate(d.size / Math.max(.1, d.elapsed)), conn: d.connections, parts: d.parts, splits: d.splits, drops: d.drops }))}<br>
        <span class="mono" title="${esc(d.sha256)}">sha256 ${esc((d.sha256 || '').slice(0, 16))}…</span></p>
        <div class="acts"><button class="btn pri" data-act="open">${t('act.open')}</button><button class="btn" data-act="reveal">${t('act.reveal')}</button></div></div>`;
    } else if (d.state === 'paused') {
      html = `<div class="card"><b>${t('card.paused', { pct: fmtPct(pct) })}</b>
        <p>${t('card.pausedText')}</p>
        <div class="acts"><button class="btn pri" data-act="resume">${t('act.resume')}</button><button class="btn" data-act="delete">${t('act.delete')}</button></div></div>`;
    } else if (d.state === 'exists') {
      html = `<div class="card"><b>${t('card.exists')}</b>
        <p class="mono-path">${esc(d.path)}</p>
        <div class="acts"><button class="btn pri" data-act="rename">${t('card.exists.rename')}</button><button class="btn" data-act="replace">${t('card.exists.replace')}</button>
          <button class="btn" data-act="reveal">${t('card.exists.show')}</button><button class="btn ghost" data-act="cancelExists">${t('common.cancel')}</button></div>
        <p class="hint">${t('card.exists.hint')}</p></div>`;
    } else if (d.state === 'torrent') {
      html = `<div class="card"><b>${t('card.torrent')}</b>
        <p class="mono-path">${esc(d.url)}</p>
        <div class="acts"><button class="btn pri" data-act="toTorrent">${t('card.torrent.send')}</button><button class="btn" data-act="dlNormal">${t('card.torrent.download')}</button>
          <button class="btn ghost" data-act="cancelExists">${t('common.cancel')}</button></div>
        <p class="hint">${t('card.torrent.hint')}</p></div>`;
    } else if (d.state === 'sent') {
      html = `<div class="card ok"><b>${t('card.sent')}</b>
        <p>${t('card.sent.text')}</p>
        <div class="acts">${d.torrentId && ctx.openTorrent ? `<button class="btn pri" data-act="goTorrent">${t('card.sent.go')}</button>` : ''}</div></div>`;
    } else if (d.state === 'queued') {
      const pos = list.filter(x => x.state === 'queued').findIndex(x => x.id === d.id) + 1;
      html = `<div class="card"><b>${t('card.queued', { pos })}</b>
        <p>${t('card.queuedText', { n: settings.downloads.maxActive })}</p>
        <div class="acts"><button class="btn" data-act="pause">${t('act.leaveQueue')}</button></div></div>`;
    } else if (d.state === 'error') {
      const link = d.errorKind === 'link';
      const title = t(link ? 'card.err.link' : d.errorKind === 'disk' ? 'card.err.disk' : 'card.err.other');
      html = `<div class="card bad"><b>${title}</b><p>${esc(d.error)}</p>
        ${d.size ? `<p class="hint">${t(link ? 'card.err.keptLink' : 'card.err.kept', { pct: fmtPct(pct) })}</p>` : ''}
        <form class="relink ${link ? 'on' : ''}" data-relink><input placeholder="${esc(t('card.relink.ph'))}" spellcheck="false"><button class="btn pri" type="submit">${t('card.relink.submit')}</button></form>
        <div class="acts">${link ? '' : `<button class="btn pri" data-act="resume">${t('card.retry')}</button><button class="btn" data-act="showRelink">${t('card.otherLink')}</button>`}
          ${link ? `<button class="btn" data-act="resume">${t('card.retryOld')}</button>` : ''}<button class="btn" data-act="delete">${t('act.delete')}</button></div></div>`;
    }
    end.innerHTML = html;
  }

  $('#endcard').addEventListener('click', e => {
    const act = e.target.closest('[data-act]')?.dataset.act, d = current();
    if (!act || !d) return;
    if (act === 'showRelink') { $('#endcard [data-relink]').classList.add('on'); $('#endcard [data-relink] input').focus(); }
    else if (act === 'delete') askDelete(d.id);
    else if (act === 'rename' || act === 'replace') run('resolve', d.id, act);
    else if (act === 'cancelExists') run('remove', d.id, false);
    else if (act === 'toTorrent') run('resolve', d.id, 'torrent');
    else if (act === 'dlNormal') run('resolve', d.id, 'download');
    else if (act === 'goTorrent') ctx.openTorrent?.(d.torrentId);
    else if (act === 'resume') run('resume', d.id, '');
    else if (act === 'dismiss') { justDone.delete(d.id); renderCard(d); }
    else run(act, d.id);
  });
  $('#endcard').addEventListener('submit', e => {
    e.preventDefault();
    const d = current(), u = e.target.querySelector('input').value.trim();
    if (d && u) run('resume', d.id, u);
  });

  // ---------- panneau des connexions ----------

  function renderPanel() {
    if (!settings.ui.connPanel || !$('#stage').classList.contains('side-on')) return;
    const d = current(), box = $('#cpList');
    if (!d) { $('#cpSum').textContent = ''; box.innerHTML = `<div class="cp-empty">${t('cp.none')}</div>`; return; }
    $('#cpSum').textContent = t('cp.sum', { conn: d.connections, parts: d.parts, splits: d.splits, drops: d.drops });
    if (d.state !== 'downloading' || !d.conns.length) {
      box.innerHTML = `<div class="cp-empty">${d.state === 'done' ? t('cp.done') : label(d.state)}</div>`;
      return;
    }
    const peak = Math.max(1, ...d.conns.map(c => c.speed));
    if (box.children.length !== d.conns.length || !box.querySelector('.cp-row')) {
      box.innerHTML = d.conns.map(c => `<div class="cp-row"><i style="background:var(--c${c.id % 16})"></i><span class="cp-id">${c.id + 1}</span>
        <div class="cp-bar"><b style="background:var(--c${c.id % 16})"></b></div><span class="cp-v"></span></div>`).join('');
    }
    d.conns.forEach((c, k) => {
      const r = box.children[k];
      r.dataset.st = c.state;
      r.querySelector('.cp-bar b').style.width = (c.state === 'active' ? c.speed / peak * 100 : 0).toFixed(1) + '%';
      r.querySelector('.cp-v').textContent = c.state === 'active' ? fmtRate(c.speed)
        : c.state === 'retry' ? t('cp.retry', { s: Math.ceil(c.retryIn) }) : c.state === 'connecting' ? t('cp.connecting') : t('cp.idle');
      r.title = t('cp.tip', { n: c.id + 1, bytes: fmtBytes(c.bytes) });
    });
  }

  // ---------- liste ----------

  function renderList() {
    const ids = new Set(list.map(d => d.id));
    for (const [id, r] of rows) if (!ids.has(id)) { r.el.remove(); rows.delete(id); confirming.delete(id); }
    let prev = null;
    for (const d of [...list].reverse()) {
      let r = rows.get(d.id);
      if (!r) {
        const row = document.createElement('div');
        row.className = 'row';
        row.innerHTML = `<div class="rmain"><i class="st"></i><div class="mid"><div class="nm"><span class="fi"></span><i class="miss" hidden data-i18n-title="row.missing">${ICON.warn}</i><span class="nmt"></span><small></small></div><canvas class="strip"></canvas></div>
            <div class="r1"></div><div class="r2"></div>
            <div class="acts"><button class="ib" data-act="toTorrent" data-i18n-title="card.torrent.send" hidden>${ICON.magnet}</button><button class="ib" data-act="dlNormal" data-i18n-title="card.torrent.download" hidden>${ICON.down}</button>
              <button class="ib" data-act="goTorrent" data-i18n-title="card.sent.go" hidden>${ICON.magnet}</button>
              <button class="ib" data-act="toggle"></button><button class="ib" data-act="open" data-i18n-title="row.open" hidden>${ICON.open}</button>
              <button class="ib" data-act="reveal" data-i18n-title="act.reveal">${ICON.folder}</button><button class="ib" data-act="details" data-i18n-title="row.details">${ICON.info}</button>
              <button class="ib del" data-act="ask" data-i18n-title="act.delete">${ICON.trash}</button></div></div>
          <div class="rconfirm"><span class="q"></span>
            <button class="btn sm" data-act="removeOnly" data-i18n="row.removeOnly"></button>
            <button class="btn sm danger" data-act="removeFile"></button>
            <button class="btn sm ghost" data-act="no" data-i18n="common.cancel"></button></div>`;
        translateDom(row);
        row.addEventListener('click', e => {
          const b = e.target.closest('[data-act]');
          if (!b) { select(d.id); return; }
          e.stopPropagation();
          const cur = list.find(x => x.id === d.id);
          switch (b.dataset.act) {
            case 'toggle': run(cur && (isActive(cur.state) || cur.state === 'queued') ? 'pause' : 'resume', d.id, ...(cur && isResumable(cur.state) ? [''] : [])); break;
            case 'reveal': run('reveal', d.id); break;
            case 'open': run('open', d.id); break;
            case 'toTorrent': run('resolve', d.id, 'torrent'); break;
            case 'dlNormal': run('resolve', d.id, 'download'); break;
            case 'goTorrent': if (cur?.torrentId) ctx.openTorrent?.(cur.torrentId); break;
            case 'details': openDetails(d.id); break;
            case 'ask': askDelete(d.id); break;
            case 'no': confirming.delete(d.id); renderList(); break;
            case 'removeOnly': confirming.delete(d.id); run('remove', d.id, false); break;
            case 'removeFile': confirming.delete(d.id); if (cur?.path) forget(cur.path); run('remove', d.id, fileOk.get(d.id) === true); break;
          }
        });
        r = { el: row, cv: row.querySelector('canvas') };
        rows.set(d.id, r);
      }
      // Ne déplacer la ligne que si elle n'est pas à sa place : la réinsérer à chaque
      // instantané (10 i/s) cassait le défilement et les clics sur la liste.
      const want = prev ? prev.nextSibling : listEl.firstChild;
      if (want !== r.el) listEl.insertBefore(r.el, want);
      prev = r.el;
      const row = r.el, conf = confirming.has(d.id);
      row.classList.toggle('sel', d.id === selected);
      row.classList.toggle('confirm', conf);
      row.dataset.state = d.state;
      if (conf) {
        const ok = fileOk.get(d.id), nm = `<b>${esc(d.name || d.url)}</b>`;
        const q = ok === false ? t(d.state === 'done' ? 'row.askGoneFile' : 'row.askGonePart', { name: nm }) : t('row.askDelete', { name: nm });
        const qe = row.querySelector('.q');
        if (qe.innerHTML !== q) qe.innerHTML = q;
        const rf = row.querySelector('[data-act="removeFile"]');
        rf.hidden = ok !== true;
        setText(rf, t(d.state === 'done' ? 'row.removeFile' : 'row.removePart'));
        continue;
      }
      setText(row.querySelector('.nm .nmt'), d.name || d.url);
      setIcon(r, d);
      const mi = row.querySelector('.miss');
      if (mi.hidden !== !d.missing) mi.hidden = !d.missing;
      row.classList.toggle('missing', !!d.missing);
      setText(row.querySelector('.nm small'), d.size ? fmtBytes(d.size) : '');
      setText(row.querySelector('.r1'), d.state === 'downloading' ? fmtRate(d.speed) : label(d.state));
      setText(row.querySelector('.r2'), d.size ? fmtPct(Math.floor((d.state === 'done' ? 1 : d.received / d.size) * 100)) : '');
      const t2 = row.querySelector('[data-act="toggle"]');
      const mode = ['done', 'exists', 'torrent', 'sent'].includes(d.state) ? 'none' : isActive(d.state) || d.state === 'queued' ? 'pause' : 'play';
      const ob = row.querySelector('[data-act="open"]');
      if (ob.hidden !== (d.state !== 'done')) ob.hidden = d.state !== 'done';
      // liens torrent : décision (état torrent), ou lien vers l'onglet Torrents (état sent) ; pas de fichier à montrer
      const show = (sel, on) => { const b = row.querySelector(sel); if (b.hidden !== !on) b.hidden = !on; };
      show('[data-act="toTorrent"]', d.state === 'torrent');
      show('[data-act="dlNormal"]', d.state === 'torrent');
      show('[data-act="goTorrent"]', d.state === 'sent' && !!d.torrentId && !!ctx.openTorrent);
      show('[data-act="reveal"]', d.state !== 'torrent' && d.state !== 'sent');
      if (t2.dataset.mode !== mode) {
        t2.dataset.mode = mode;
        t2.hidden = mode === 'none';
        t2.innerHTML = mode === 'pause' ? ICON.pause : ICON.play;
        t2.title = t(mode === 'pause' ? (d.state === 'queued' ? 'act.leaveQueue' : 'act.pause') : 'act.resume');
      }
      // La barre n'est redessinée que si elle a changé (inutile pour les lignes terminées ou en pause).
      const sk = [d.state, d.received, d.verified, d.segments?.length, r.cv.clientWidth, theme.light, theme.rgb?.[0]].join('|');
      if (r.sk !== sk) { r.sk = sk; drawStrip(r.cv, d); }
    }
  }

  function setText(node, v) { if (node.textContent !== v) node.textContent = v; }

  // ---------- journal du téléchargement sélectionné ----------
  // Chargé à la sélection (dernières lignes du fichier), puis complété en direct (événement downloader:log).
  // Ajout incrémental, 1000 lignes au plus dans la page ; défilement automatique seulement si on est en bas.
  const MAX_LOG = 1000;
  let logCount = 0;
  const two = n => String(n).padStart(2, '0');
  const hms = t => { const d = new Date(t); return `${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`; };
  function logLine(e) {
    const r = document.createElement('div');
    r.className = 'jl ' + e.l;
    r.innerHTML = `<time>${hms(e.t)}</time>${e.c ? `<b style="color:var(--c${(e.c - 1) % 16})">${e.c}</b>` : '<b></b>'}<span></span>`;
    r.lastChild.textContent = e.m;
    return r;
  }
  function appendLog(entries) {
    const box = $('#jList'), atEnd = box.scrollHeight - box.scrollTop - box.clientHeight < 24;
    const frag = document.createDocumentFragment();
    for (const e of entries) frag.append(logLine(e));
    box.querySelector('.cp-empty')?.remove();
    box.append(frag);
    logCount += entries.length;
    while (box.childElementCount > MAX_LOG) box.firstElementChild.remove();
    setText($('#jSum'), t('log.sum', { n: logCount, level: t('level.' + settings.journal.level) }));
    if (atEnd) box.scrollTop = box.scrollHeight;
  }
  async function loadLog() {
    if (asleep) return; // relu au réveil
    logId = selected;
    const box = $('#jList');
    box.innerHTML = '';
    logCount = 0;
    setText($('#jSum'), '');
    if (!selected || !settings.journal.enabled) { box.innerHTML = `<div class="cp-empty">${t(settings.journal.enabled ? 'cp.none' : 'log.off')}</div>`; return; }
    const id = selected;
    let entries = [];
    try { entries = await api.downloads.log(id) || []; } catch { }
    if (logId !== id) return; // sélection changée entre-temps
    if (!entries.length) box.innerHTML = `<div class="cp-empty">${t('log.empty')}</div>`;
    else appendLog(entries);
    box.scrollTop = box.scrollHeight;
  }
  function onLog(byId) {
    const es = logId && byId?.[logId];
    if (es?.length && !asleep) appendLog(es); // en veille : relu en entier au réveil
  }
  $('#jCopy').addEventListener('click', () => {
    const txt = [...$('#jList').querySelectorAll('.jl')].map(r => r.textContent.replace(/^(\d\d:\d\d:\d\d)/, '$1 ')).join('\n');
    api.copy(txt);
    toast({ level: 'ok', title: t('log.copied'), duration: 2 });
  });

  // ---------- panneau latéral « Détails » ----------
  // Les lignes sont créées à l'ouverture puis seulement mises à jour (5 i/s) : on peut sélectionner et copier.

  const pctOf = d => d.size ? (d.state === 'done' ? 100 : Math.floor(d.received / d.size * 1000) / 10) : 0;
  // [clé du libellé, valeur, classe] ; libellés traduits à l'ouverture du panneau
  const FIELDS = [
    ['f.state', d => label(d.state) + (d.size && d.state !== 'done' ? ` · ${fmtPct(fmtNum1(pctOf(d)))}` : '')],
    ['f.warn', d => d.missing ? t('row.missing') : '', 'bad'],
    ['f.url', d => d.url, 'mono wrap'],
    ['f.file', d => d.path, 'mono wrap'],
    ['f.part', d => d.state === 'done' ? '' : d.part, 'mono wrap'],
    ['f.size', d => d.size ? t('f.sizeVal', { size: fmtBytes(d.size), bytes: fmtInt(d.size) }) : ''],
    ['f.received', d => d.size && d.state !== 'done' ? fmtBytes(d.received) : ''],
    ['f.speed', d => d.state === 'downloading' ? fmtRate(d.speed) : ''],
    ['f.avg', d => d.state === 'done' && d.elapsed ? fmtRate(d.size / d.elapsed) : ''],
    ['f.duration', d => d.elapsed ? fmtTime(d.elapsed) : ''],
    ['f.connections', d => t('f.connVal', { conn: d.connections, parts: d.parts })],
    ['f.splits', d => `${d.splits} · ${d.drops}`],
    ['f.added', d => fmtDate(d.created)],
    ['f.finished', d => fmtDate(d.finished)],
    ['f.sha', d => d.sha256 || '', 'mono wrap'],
    ['f.notice', d => d.notice || ''],
    ['f.error', d => d.error || '', 'bad'],
  ];

  // Icône de la ligne : catégorie (SVG) tout de suite, puis celle de Windows dès qu'elle arrive.
  // Passage « type → fichier terminé » : l'icône du type reste affichée jusqu'à l'arrivée de la nouvelle.
  function setIcon(r, d) {
    const key = iconKey(d) + '|' + d.name;
    if (r.iconKey === key) return;
    const fi = r.el.querySelector('.fi');
    if (!r.iconKey || !key.startsWith('f:') || !fi.querySelector('img')) fi.innerHTML = catIcon(d.name);
    r.iconKey = key;
    iconUrl(api, d).then(({ url }) => { if (url && r.iconKey === key) fi.innerHTML = `<img src="${url}" alt="">`; });
  }

  function openDetails(id) {
    detailId = id;
    $('#drIco').dataset.k = '';
    select(id);
    $('#drBody').innerHTML = FIELDS.map(([k, , cls], i) => `<div class="dr-f" data-i="${i}"><dt>${t(k)}</dt><dd class="${cls || ''}"></dd></div>`).join('');
    $('#drActs').dataset.key = '';
    $('#drLimIn').dataset.id = '';
    $('#drawer').classList.add('on');
    $('#drawer').setAttribute('aria-hidden', 'false');
    renderDetails();
  }
  function closeDetails() {
    detailId = null;
    $('#drawer').classList.remove('on');
    $('#drawer').setAttribute('aria-hidden', 'true');
  }
  function renderDetails() {
    if (!detailId) return;
    const d = list.find(x => x.id === detailId);
    if (!d) { closeDetails(); return; }
    setText($('#drName'), d.name || d.url);
    // icône et miniature (images, vidéos, PDF… quand Windows sait la produire)
    const ico = $('#drIco'), pic = $('#drPic'), ik = iconKey(d) + '|' + d.name;
    if (ico.dataset.k !== ik) {
      ico.dataset.k = ik;
      ico.innerHTML = catIcon(d.name);
      pic.hidden = true; pic.innerHTML = '';
      iconUrl(api, d).then(({ url }) => { if (url && ico.dataset.k === ik) ico.innerHTML = `<img src="${url}" alt="">`; });
      thumbUrl(api, d).then(u => { if (u && ico.dataset.k === ik) { pic.innerHTML = `<img src="${u}" alt="">`; pic.hidden = false; } });
    }
    $('#drBody').querySelectorAll('.dr-f').forEach(f => {
      const v = FIELDS[+f.dataset.i][1](d);
      f.hidden = !v;
      setText(f.querySelector('dd'), v);
    });
    // plafond propre : affiché tant que le téléchargement n'est pas terminé ; la saisie en cours n'est pas écrasée
    const lim = $('#drLimIn');
    $('#drLim').hidden = d.state === 'done';
    if (lim.dataset.id !== d.id || (document.activeElement !== lim && +lim.value !== (d.limitMBps || 0))) {
      lim.dataset.id = d.id;
      lim.value = d.limitMBps || 0;
      lim.dispatchEvent(new Event('input'));
    }
    const acts = $('#drActs'), key = d.state + !!d.sha256;
    if (acts.dataset.key === key) return;
    acts.dataset.key = key;
    const noFile = d.state === 'torrent' || d.state === 'sent';
    acts.innerHTML = (d.state === 'done' ? `<button class="btn pri sm" data-d="open">${t('act.open')}</button>` : '')
      + (noFile ? '' : `<button class="btn sm" data-d="reveal">${t('act.reveal')}</button>`) + `<button class="btn sm" data-d="url">${t('dr.copyUrl')}</button>`
      + (d.sha256 ? `<button class="btn sm" data-d="sha">${t('dr.copySha')}</button>` : '');
  }
  $('#drClose').addEventListener('click', closeDetails);
  $('#drLimIn').addEventListener('change', async e => {
    const id = e.target.dataset.id, v = Math.max(0, Math.min(10000, parseInt(e.target.value, 10) || 0));
    e.target.value = v;
    try { await api.downloads.setLimit(id, v); } catch (err) { toast({ level: 'error', title: String(err?.message || err) }); }
  });
  document.addEventListener('keydown', e => { if (e.key === 'Escape' && detailId) closeDetails(); });
  $('#drActs').addEventListener('click', e => {
    const k = e.target.closest('[data-d]')?.dataset.d, d = list.find(x => x.id === detailId);
    if (!k || !d) return;
    if (k === 'open' || k === 'reveal') run(k, d.id);
    else {
      api.copy(k === 'url' ? d.url : d.sha256);
      const b = e.target.closest('button'), old = b.textContent;
      b.textContent = t('common.copied'); setTimeout(() => { b.textContent = old; }, 1200);
    }
  });

  function drawStrip(cv, d) {
    const dpr = Math.min(2, devicePixelRatio || 1), w = cv.clientWidth, h = cv.clientHeight;
    if (!w) return;
    if (cv.width !== Math.round(w * dpr)) { cv.width = Math.round(w * dpr); cv.height = Math.round(h * dpr); }
    const g = cv.getContext('2d');
    g.setTransform(dpr, 0, 0, dpr, 0, 0); g.clearRect(0, 0, w, h);
    g.fillStyle = theme.light ? 'rgba(0,0,0,.08)' : 'rgba(255,255,255,.06)'; g.beginPath(); g.roundRect(0, 0, w, h, h / 2); g.fill();
    if (!d.size) return;
    g.save(); g.clip();
    const k = w / d.size;
    if (d.state === 'done') { g.fillStyle = rgba(theme.okRgb, .8); g.fillRect(0, 0, w, h); }
    else {
      for (const s of d.segments) {
        g.fillStyle = rgba(d.state === 'error' ? theme.errRgb : theme.rgb[Math.max(0, s.conn) % 16], d.state === 'paused' || d.state === 'queued' ? .45 : .85);
        g.fillRect(s.start * k, 0, Math.max(.5, (s.pos - s.start) * k), h);
      }
      if (d.state === 'verifying') { g.fillStyle = rgba(theme.okRgb, .9); g.fillRect(0, 0, d.verified * k, h); }
    }
    g.restore();
  }

  // Changement de langue : textes statiques, puis tout ce qui est construit en JS.
  function relang() {
    translateDom(el);
    syncUrls();
    applyDefaults();
    for (const r of rows.values()) { const b = r.el.querySelector('[data-act="toggle"]'); if (b) b.dataset.mode = ''; }
    renderList();
    $('#endcard').dataset.key = '';
    renderStage();
    renderPanel();
    loadLog();
    if (detailId) openDetails(detailId);
    const id = vizId; vizId = null; viz?.destroy(); viz = null; setVisualizer(id); // textes dessinés dans le visualiseur
  }

  // Veille (fenêtre réduite ou cachée) : le visualiseur est détruit (boucle d'animation arrêtée,
  // contexte WebGL et mémoire graphique libérés) et plus rien n'est redessiné. Les instantanés
  // reçus sont encore fusionnés dans list (l'appelant relit la liste complète avant le réveil).
  // Au réveil : journal relu en entier (des lignes ont pu être retenues par Go), un rendu complet.
  function setAsleep(b) {
    if (b === asleep) return;
    asleep = b;
    if (b) { viz?.destroy(); viz = null; return; }
    logId = null; // onSnapshot relit le journal
    lastPanel = 0;
    onSnapshot(list);
    setVisualizer(vizId);
  }

  applyDefaults();
  syncUrls();
  setVisualizer(settings.ui.visualizer);
  loadLog();
  return {
    relang,
    onSnapshot,
    onLog,
    select,
    setAsleep,
    setVisualizer,
    setSettings(s) {
      const jChanged = settings.journal.enabled !== s.journal.enabled || settings.journal.level !== s.journal.level;
      settings = s; applyDefaults(); renderPanel(); $('#endcard').dataset.key = ''; renderStage();
      if (jChanged) loadLog();
    },
    setInfo(i) { info = i; applyDefaults(); },
    setTheme(t) { theme = t; viz?.setTheme(t); for (const r of rows.values()) r.sk = ''; renderList(); },
    setReduceMotion(b) { viz?.setReduceMotion(b); },
  };
}
