// Onglet Torrents (module « torrents », internal/torrent). En haut, le formulaire d'ajout et les débits
// totaux ; en dessous, les panneaux dans la mise en page à zones (core/layout.js, réglage
// ui.layouts.torrents) : Liste, Général, Pairs, Pairs perdus, Fichiers, Trackers.
//
// La liste arrive par l'événement torrent:list (2 Hz pendant l'activité). Pairs, pairs perdus, fichiers,
// pièces et trackers ne sont relus que pour le torrent sélectionné, et seulement quand leur panneau est visible.
// Les tableaux (core/table.js) se trient par clic sur l'en-tête et n'affichent que les lignes visibles.
import { t, locale, translateDom } from '../i18n/index.js';
import { createLayout } from '../core/layout.js';
import { createTable } from '../core/table.js';
import { esc, fmtBytes, fmtNum1, fmtInt, fmtPct, fmtTime, rgba, hexRgb } from '../core/util.js';
import { toast } from '../core/toast.js';

// Disposition par défaut : liste et général au centre, détails du torrent en bas ; colonnes gauche et
// droite vides (elles apparaissent quand on y dépose un panneau).
export const TORRENTS_LAYOUT = {
  center: { panes: ['list', 'general'], active: 'list' },
  bottom: { panes: ['peers', 'lost', 'files', 'trackers'], active: 'peers' },
  leftW: 0.22, rightW: 0.26, bottomH: 0.42,
};

const RUNNING = ['metadata', 'checking', 'downloading'];
const HIST = 300; // points du graphe (un par seconde : 5 min)

// formats
const rate = b => !(b > 0) ? '' : b >= 1e6 ? fmtNum1(b / 1e6) + ' ' + t('u.MBps') : fmtInt(Math.max(1, b / 1e3)) + ' ' + t('u.KBps');
const rate0 = b => rate(b) || '0 ' + t('u.KBps');
const size = b => b > 0 ? fmtBytes(b) : '';
const pct = (done, sz) => sz > 0 ? Math.min(100, Math.floor(done / sz * 1000) / 10) : 0;
// taille de pièce : une puissance de deux, donc en Kio / Mio
const pieceSize = b => b >= 1 << 20 ? (b / (1 << 20)) + ' ' + t('u.MiB') : (b / 1024) + ' ' + t('u.KiB');
const pctTxt = p => fmtPct(p >= 100 ? '100' : fmtNum1(p));
const pbar = p => `<span class="tb-bar"><i style="width:${p}%"></i></span>`;
const date = s => s ? new Date(s).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' }) : '';
// Date relative : « il y a 12 s », « il y a 5 min », « il y a 3 h », « hier, 14:32 » ; au-delà, la date.
// Survol : la date complète.
function when(s) {
  if (!s) return '';
  const d = new Date(s), sec = Math.max(0, (Date.now() - d) / 1000);
  const rtf = new Intl.RelativeTimeFormat(locale(), { numeric: 'always', style: 'narrow' });
  if (sec < 60) return rtf.format(-Math.round(sec), 'second');
  if (sec < 3600) return rtf.format(-Math.floor(sec / 60), 'minute');
  if (sec < 86400) return rtf.format(-Math.floor(sec / 3600), 'hour');
  const y = new Date(); y.setDate(y.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return t('trs.yesterday', { t: d.toLocaleTimeString(locale(), { timeStyle: 'short' }) });
  return date(s);
}
const whenCell = s => s ? `<span title="${esc(new Date(s).toLocaleString(locale(), { dateStyle: 'full', timeStyle: 'medium' }))}">${esc(when(s))}</span>` : '';
const dur = s => s > 0 ? fmtTime(s) : '';
// Fichiers d'un torrent : chemins sans le premier dossier s'il est commun à tous (c'est en général le
// nom du torrent) ; « mame/folder1/file2 » devient « folder1/file2 ». Rien n'est retiré à un torrent
// d'un seul fichier, ni si les fichiers ne partagent pas ce dossier.
function relPaths(paths) {
  const parts = paths.map(p => String(p || '').split(/[\\/]/));
  const root = parts[0]?.[0];
  const common = parts.length > 0 && parts.every(a => a.length > 1 && a[0] === root);
  return parts.map(a => (common ? a.slice(1) : a).join('/'));
}
const ICON = {
  pause: '<svg viewBox="0 0 16 16"><rect x="4" y="3.5" width="2.6" height="9" rx="1" fill="currentColor"/><rect x="9.4" y="3.5" width="2.6" height="9" rx="1" fill="currentColor"/></svg>',
  play: '<svg viewBox="0 0 16 16"><path d="M5 3.3v9.4a.6.6 0 0 0 .9.5l7.4-4.7a.6.6 0 0 0 0-1L5.9 2.8a.6.6 0 0 0-.9.5z" fill="currentColor"/></svg>',
  folder: '<svg viewBox="0 0 16 16"><path d="M1.5 4.5a1 1 0 0 1 1-1h3.6l1.5 1.5h5.9a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1H2.5a1 1 0 0 1-1-1z" fill="none" stroke="currentColor" stroke-width="1.3"/></svg>',
  check: '<svg viewBox="0 0 16 16"><path d="M13.2 6.2A5.4 5.4 0 1 0 13.4 9" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/><path d="M13.6 2.8v3.6H10" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/><path d="M5.6 8.2 7.3 9.9l3-3.2" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  trash: '<svg viewBox="0 0 16 16"><path d="M2.5 4.5h11M6 4.5V3a1 1 0 0 1 1-1h2a1 1 0 0 1 1 1v1.5M4 4.5l.7 8.6a1 1 0 0 0 1 .9h4.6a1 1 0 0 0 1-.9l.7-8.6" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>',
  more: '<svg viewBox="0 0 16 16"><circle cx="3.5" cy="8" r="1.3" fill="currentColor"/><circle cx="8" cy="8" r="1.3" fill="currentColor"/><circle cx="12.5" cy="8" r="1.3" fill="currentColor"/></svg>',
};

// Menu déroulant sous un bouton (actions secondaires d'une ligne). items : [texte, action] ; null = séparateur.
// rect : position du bouton, relevée avant tout changement de la liste (une sélection repeint la ligne).
// key : ce qui a ouvert le menu ; un appui sur ce même bouton (owns) referme le menu au lieu de le rouvrir.
let popup = null, popKey = null, popOwns = null, popSkip = null;
function closePopup() {
  if (!popup) return;
  popup.remove(); popup = null; popKey = popOwns = null;
  removeEventListener('pointerdown', popOutside, true);
  removeEventListener('blur', closePopup);
}
function popOutside(e) {
  if (popup?.contains(e.target)) return;
  // appui sur le bouton qui a ouvert le menu : on ferme, et le clic qui suit ne doit pas le rouvrir
  if (popOwns?.(e.target)) {
    popSkip = popKey;
    // la prochaine pression (autre geste) annule l'exception, au cas où ce clic n'arrive jamais
    setTimeout(() => addEventListener('pointerdown', () => { popSkip = null; }, { capture: true, once: true }));
  }
  closePopup();
}
// faut-il ignorer ce clic (il vient de fermer le menu de key) ?
function popToggled(key) {
  if (popSkip === null || popSkip !== key) return false;
  popSkip = null;
  return true;
}
function popMenu(rect, items, { key = null, owns = null } = {}) {
  closePopup();
  popKey = key; popOwns = owns;
  popup = document.createElement('div');
  popup.className = 'lz-menu';
  popup.setAttribute('role', 'menu');
  for (const it of items) {
    if (!it) { popup.append(document.createElement('hr')); continue; }
    const b = document.createElement('button');
    b.type = 'button'; b.textContent = it[0]; b.setAttribute('role', 'menuitem');
    b.onclick = () => { closePopup(); it[1](); };
    popup.append(b);
  }
  popup.addEventListener('keydown', e => {
    const bs = [...popup.querySelectorAll('button')], i = bs.indexOf(document.activeElement);
    if (e.key === 'Escape') closePopup();
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); bs[(i + (e.key === 'ArrowDown' ? 1 : -1) + bs.length) % bs.length]?.focus(); }
  });
  document.body.append(popup);
  const a = rect, r = popup.getBoundingClientRect();
  popup.style.left = Math.max(6, Math.min(a.right - r.width, innerWidth - r.width - 6)) + 'px';
  popup.style.top = (a.bottom + 2 + r.height > innerHeight - 6 ? a.top - r.height - 2 : a.bottom + 2) + 'px';
  popup.querySelector('button')?.focus();
  addEventListener('pointerdown', popOutside, true);
  addEventListener('blur', closePopup);
}
const errMsg = e => String(e?.message || e);
const LOCK = '<svg class="lock" viewBox="0 0 12 12"><rect x="2" y="5.5" width="8" height="5.5" rx="1.2" fill="currentColor"/><path d="M4 5.5V4a2 2 0 0 1 4 0v1.5" fill="none" stroke="currentColor" stroke-width="1.3"/></svg>';

// relevé à intervalle tant qu'un panneau est visible ; now() relance tout de suite (sélection changée)
function poller(fn, ms) {
  let on = false, timer = 0, seq = 0;
  async function run() {
    clearTimeout(timer);
    if (!on) return;
    const s = ++seq;
    try { await fn(); } catch { /* l'erreur est affichée par fn */ }
    if (on && s === seq) timer = setTimeout(run, ms);
  }
  return { show() { if (!on) { on = true; run(); } }, hide() { on = false; clearTimeout(timer); }, now() { if (on) run(); } };
}

export function createTorrentsView(el, { api, settings, theme: th0, saveLayout, saveTable }) {
  let rows = [], byId = new Map(), sel = null, theme = th0, ev0 = null;
  const hist = new Map(); // id → [{ d, u }], un point par seconde
  const lastSample = new Map();
  const listeners = []; // panneaux à prévenir d'un changement de liste ou de sélection

  el.innerHTML = `
    <form class="newdl trs-form" id="trsForm" autocomplete="off">
      <svg class="lnk" viewBox="0 0 24 24"><path d="M6 3v7a6 6 0 0 0 12 0V3M6 3h4v7a2 2 0 0 0 4 0V3h4" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/></svg>
      <input id="trsSrc" spellcheck="false" data-i18n-ph="trs.placeholder">
      <button type="button" class="btn sm ghost" id="trsPick" data-i18n="trs.pick"></button>
      <label class="nfield" data-i18n-title="trs.paused.tip"><span class="cb"><input type="checkbox" id="trsPaused"><span></span></span><span data-i18n="trs.paused"></span></label>
      <button class="btn pri" id="trsAdd" data-i18n="trs.add"></button>
      <span class="trs-tot" id="trsTot"></span>
    </form>
    <div class="form-err" id="trsErr"></div>
    <div class="trs-warn" id="trsWarn" hidden></div>
    <div class="trs-lay" id="trsLay"></div>`;
  const $ = s => el.querySelector(s);
  translateDom(el);
  const showErr = e => { $('#trsErr').textContent = e ? errMsg(e) : ''; };

  // ---------- formulaire ----------
  $('#trsPick').onclick = async () => {
    try { const p = await api.pickOpenFile(t('trs.pick.title'), 'torrent'); if (p) $('#trsSrc').value = p; }
    catch (e) { showErr(e); }
  };
  $('#trsForm').onsubmit = async e => {
    e.preventDefault();
    showErr('');
    const src = $('#trsSrc').value.trim();
    if (!src) { $('#trsSrc').focus(); return; }
    $('#trsAdd').disabled = true;
    try {
      const id = await api.torrents.add(src, $('#trsPaused').checked);
      $('#trsSrc').value = '';
      select(id);
      refreshList();
    } catch (err) { showErr(err); }
    $('#trsAdd').disabled = false;
  };
  const refreshList = () => api.torrents.list().then(onList, () => { });

  // action sur un torrent : l'erreur s'affiche sous le formulaire
  const act = async f => { showErr(''); try { await f(); refreshList(); } catch (e) { showErr(e); } };
  // « Enregistrer le .torrent… » : proposé dans le dossier du torrent, sous son nom
  async function saveTorrent(r) {
    showErr('');
    try {
      const name = await api.torrents.torrentFileName(r.id);
      if (!name) { showErr(t('trs.noMeta')); return; }
      const p = await api.pickFile(t('trs.saveTorrent.title'), (r.dir ? r.dir + '\\' : '') + name, 'torrent');
      if (p) await api.torrents.saveTorrentFile(r.id, p);
    } catch (e) { showErr(e); }
  }

  // ---------- sélection ----------
  function select(id) {
    if (id === sel) return;
    sel = id;
    const r = byId.get(id);
    if (r?.state === 'files') layout?.show('files');
    listeners.forEach(f => f(true));
  }
  const cur = () => byId.get(sel) || null;
  // colonnes d'un tableau : réglage ui.tables[id]
  const tablePrefs = id => ({ prefs: settings.ui.tables?.[id], onPrefs: p => saveTable?.(id, p) });
  const copy = (text, title, body) => { api.copy(text); toast({ level: 'ok', title, body, duration: 2 }); };

  // ---------- panneau Liste ----------
  // Boutons sur chaque ligne (comme le downloader) ; actions secondaires dans le menu « ⋯ ». Supprimer
  // remplace la ligne par la question.
  function listPanel() {
    let confirm = null, tbl = null; // id du torrent dont on confirme la suppression
    const canResume = r => ['paused', 'error', 'done'].includes(r.state);
    const canCheck = r => r.pieces > 0 && r.state !== 'error' && r.state !== 'checking';
    function acts(r) {
      const play = canResume(r);
      const tip = play ? (r.state === 'done' ? 'trs.reseed' : r.state === 'error' ? 'trs.retry' : 'trs.resume') : 'trs.pause';
      return `<span class="tbl-acts">
        <button class="ib" data-act="${play ? 'resume' : 'pause'}" title="${esc(t(tip))}">${play ? ICON.play : ICON.pause}</button>
        <button class="ib" data-act="recheck" title="${esc(t('trs.recheck'))}"${canCheck(r) ? '' : ' disabled'}>${ICON.check}</button>
        <button class="ib" data-act="reveal" title="${esc(t('trs.reveal'))}">${ICON.folder}</button>
        <button class="ib del" data-act="del" title="${esc(t('trs.del'))}">${ICON.trash}</button>
        <button class="ib" data-act="more" title="${esc(t('trs.more'))}">${ICON.more}</button></span>`;
    }
    const askHtml = r => `<span class="q">${esc(t('trs.del.q', { name: r.name }))}</span>
      <button class="btn sm" data-act="rm">${esc(t('trs.del.list'))}</button>
      <button class="btn sm danger" data-act="rmFiles">${esc(t('trs.del.files'))}</button>
      <button class="btn sm ghost" data-act="cancel">${esc(t('common.cancel'))}</button>`;
    const ask = id => { confirm = id; tbl.repaint(); };
    function onAction(a, r, e) {
      if (a === 'pause') act(() => api.torrents.pause(r.id));
      else if (a === 'resume') act(() => api.torrents.resume(r.id));
      else if (a === 'recheck') { if (canCheck(r)) act(() => api.torrents.recheck(r.id)); }
      else if (a === 'reveal') act(() => api.torrents.reveal(r.id));
      else if (a === 'del') ask(r.id);
      else if (a === 'cancel') { confirm = null; tbl.repaint(); }
      else if (a === 'rm' || a === 'rmFiles') { confirm = null; act(() => api.torrents.remove(r.id, a === 'rmFiles')); }
      else if (a === 'more') {
        if (popToggled('more:' + r.id)) return; // ce clic vient de refermer le menu
        // position relevée avant select, qui repeint la ligne
        const rect = e.target.closest('[data-act]').getBoundingClientRect();
        select(r.id);
        const owns = node => !!node?.closest?.('[data-act="more"]') && tbl.rowOf(node)?.id === r.id;
        popMenu(rect, [
          [t('trs.copyMagnet'), () => copy(r.magnet, t('trs.copied'), r.name)],
          [t('trs.copyHash'), () => copy(r.id, t('trs.hashCopied'), r.id)],
          [t('trs.saveTorrent'), () => saveTorrent(r)],
          null,
          [t('trs.showFiles'), () => layout.show('files')],
          [t('trs.showGeneral'), () => layout.show('general')],
        ], { key: 'more:' + r.id, owns });
      }
    }
    const num = (id, label, w, get, fmt, hide = true) => ({ id, label: () => t(label), w, num: true, hide, value: get, html: r => fmt(get(r), r) });
    return {
      id: 'list', title: () => t('trs.p.list'),
      create(body) {
        body.classList.add('tp');
        body.innerHTML = '<div class="tp-bar" id="lsBar"></div><div class="tp-tbl" id="lsTbl"></div>';
        const barEl = body.querySelector('#lsBar');
        tbl = createTable(body.querySelector('#lsTbl'), {
          key: r => r.id,
          empty: () => t('trs.list.empty'),
          onSelect: r => select(r.id),
          onAction,
          full: r => r.id === confirm ? askHtml(r) : null,
          rowClass: r => 'st-' + r.state,
          ...tablePrefs('torrents-list'),
          columns: [
            { id: 'name', label: () => t('trs.c.name'), w: 180, grow: 1, fixed: true, value: r => r.name,
              html: r => `<i class="dot"></i><span class="nm" title="${esc(r.name)}">${esc(r.name)}</span>` },
            { id: 'size', label: () => t('trs.c.size'), w: 84, num: true, value: r => r.size, html: r => size(r.size) },
            { id: 'progress', label: () => t('trs.c.progress'), w: 118, value: r => pct(r.done, r.size),
              html: r => r.size ? `${pbar(pct(r.done, r.size))}<span class="pc">${pctTxt(pct(r.done, r.size))}</span>` : '' },
            { id: 'state', label: () => t('trs.c.state'), w: 118, value: r => t('trs.st.' + r.state),
              html: r => `<span class="stt" title="${esc(r.error || '')}">${esc(stateTxt(r))}</span>` },
            num('down', 'trs.c.down', 84, r => r.down, v => rate(v), false),
            num('up', 'trs.c.up', 84, r => r.up, v => rate(v), false),
            { id: 'peers', label: () => t('trs.c.peers'), w: 78, num: true, value: r => r.peers,
              html: r => r.peers || r.known ? `${fmtInt(r.peers)} <small>(${fmtInt(r.seeds)})</small>` : '' },
            num('seeds', 'trs.c.seeds', 64, r => r.seeds, v => v ? fmtInt(v) : ''),
            num('known', 'trs.c.known', 70, r => r.known, v => v ? fmtInt(v) : ''),
            num('ratio', 'trs.c.ratio', 58, r => r.ratio, v => v ? fmtNum1(v) : '', false),
            { id: 'eta', label: () => t('trs.c.eta'), w: 74, num: true, value: r => r.eta >= 0 ? r.eta : null, html: r => r.eta >= 0 ? fmtTime(r.eta) : '' },
            num('received', 'trs.c.received', 80, r => r.received, v => size(v)),
            num('left', 'trs.c.left', 80, r => r.size ? Math.max(0, r.size - r.done) : null, v => v ? size(v) : ''),
            num('total', 'trs.c.total', 84, r => r.total || null, v => size(v)),
            num('uploaded', 'trs.c.uploaded', 80, r => r.uploaded, v => size(v)),
            num('wasted', 'trs.c.wasted', 72, r => r.wasted, v => size(v)),
            num('avgDown', 'trs.c.avgDown', 92, r => r.avgDown, v => rate(v)),
            num('avgUp', 'trs.c.avgUp', 84, r => r.avgUp, v => rate(v)),
            num('maxDown', 'trs.c.maxDown', 84, r => r.maxDown, v => rate(v)),
            num('downTime', 'trs.c.downTime', 80, r => r.downTime, v => dur(v)),
            num('seedTime', 'trs.c.seedTime', 80, r => r.seedTime, v => dur(v)),
            num('files', 'trs.c.files', 64, r => r.files || null, v => v ? fmtInt(v) : ''),
            num('pieces', 'trs.c.pieces', 110, r => r.pieces || null, (v, r) => v ? esc(t('trs.g.piecesVal', { n: fmtInt(v), s: pieceSize(r.pieceLen) })) : ''),
            num('queue', 'trs.c.queue', 50, r => r.queue || null, v => v ? fmtInt(v) : ''),
            { id: 'private', label: () => t('trs.c.private'), w: 58, hide: true, value: r => r.private ? 1 : 0, html: r => r.private ? esc(t('trs.yes')) : '' },
            { id: 'hash', label: () => t('trs.c.hash'), w: 150, hide: true, cls: 'mono', value: r => r.id, html: r => esc(r.id) },
            { id: 'dir', label: () => t('trs.c.dir'), w: 160, hide: true, value: r => r.dir, html: r => `<span class="nm" title="${esc(r.dir)}">${esc(r.dir)}</span>` },
            { id: 'added', label: () => t('trs.c.added'), w: 104, num: true, value: r => r.added, html: r => whenCell(r.added) },
            { id: 'completed', label: () => t('trs.c.completed'), w: 104, num: true, hide: true, value: r => r.completed || null, html: r => whenCell(r.completed) },
            { id: 'lastActive', label: () => t('trs.c.lastActive'), w: 110, num: true, hide: true, value: r => r.lastActive || null, html: r => whenCell(r.lastActive) },
            { id: 'acts', label: () => '', menu: () => t('trs.c.acts'), w: 124, fixed: true, sort: false, resize: false, cls: 'acts', html: acts },
          ],
        });
        function renderBar() {
          const n = rows.length, act_ = rows.filter(x => RUNNING.includes(x.state)).length, seed = rows.filter(x => x.state === 'seeding').length;
          barEl.innerHTML = `<span class="tp-sum">${esc(t('trs.list.sum', { n, a: act_, s: seed }))}</span>`;
        }
        // Suppr : demander la confirmation ; Échap : l'annuler
        body.addEventListener('keydown', e => {
          if (e.key === 'Delete' && cur() && !e.target.closest('input')) ask(sel);
          else if (e.key === 'Escape' && confirm) { confirm = null; tbl.repaint(); }
        });
        listeners.push(selChanged => {
          if (confirm && !byId.has(confirm)) confirm = null;
          tbl.setRows(rows);
          tbl.setSelected(sel, selChanged);
          renderBar();
        });
        return { relang() { tbl.relang(); renderBar(); } };
      },
    };
  }
  function stateTxt(r) {
    if (r.state === 'queued' && r.queue) return t('trs.st.queuedN', { n: r.queue });
    if (r.state === 'error' && r.error) return t('trs.st.error') + ' : ' + r.error;
    return t('trs.st.' + r.state);
  }

  // ---------- panneau Général ----------
  function generalPanel() {
    let shown = false, cv = null, figs, grid, head, barI, emptyEl, wrap;
    function render() {
      const r = cur();
      emptyEl.hidden = !!r; wrap.hidden = !r;
      if (!r) return;
      head.innerHTML = `<b title="${esc(r.name)}">${esc(r.name)}</b><span class="stt st-${r.state}">${esc(stateTxt(r))}</span>`;
      const p = pct(r.done, r.size);
      figs.innerHTML = [
        ['trs.f.down', rate0(r.down)], ['trs.f.up', rate0(r.up)],
        ['trs.f.avg', r.avgDown > 0 ? rate0(r.avgDown) : '—'],
        ['trs.f.peers', `${fmtInt(r.peers)} <small>${esc(t('trs.f.seeds', { n: fmtInt(r.seeds) }))}</small>`],
        ['trs.f.known', fmtInt(r.known)],
        ['trs.f.progress', `${pctTxt(p)} <small>${esc(fmtBytes(r.done))} / ${esc(fmtBytes(r.size))}</small>`],
        ['trs.f.eta', r.eta >= 0 ? fmtTime(r.eta) : '—'],
      ].map(([k, v]) => `<div class="tg-fig"><span>${esc(t(k))}</span><b>${v}</b></div>`).join('');
      barI.style.width = p + '%';
      const dash = v => v || '—';
      const wasted = r.wasted > 0 ? `${esc(fmtBytes(r.wasted))}${r.received > 0 ? ` <small>(${esc(pctTxt(Math.round(r.wasted / r.received * 1000) / 10))})</small>` : ''}` : '—';
      const transfer = [
        ['trs.g.received', esc(fmtBytes(r.received))],
        ['trs.g.uploaded', esc(fmtBytes(r.uploaded))],
        ['trs.g.ratio', fmtNum1(r.ratio)],
        ['trs.g.wasted', wasted],
        ['trs.g.avgDown', dash(rate(r.avgDown))],
        ['trs.g.avgUp', dash(rate(r.avgUp))],
        ['trs.g.maxDown', dash(rate(r.maxDown))],
        ['trs.g.left', r.size ? esc(fmtBytes(Math.max(0, r.size - r.done))) : '—'],
        ['trs.g.downTime', dash(dur(r.downTime))],
        ['trs.g.seedTime', dash(dur(r.seedTime))],
        ['trs.g.lastActive', dash(whenCell(r.lastActive))],
      ];
      const info = [
        ['trs.g.hash', `<span class="mono copyable">${esc(r.id)}</span>`],
        ['trs.g.dir', `<span class="mono copyable">${esc(r.dir)}</span>`],
        ['trs.g.size', r.total ? esc(r.size === r.total ? fmtBytes(r.total) : t('trs.g.sizeOf', { a: fmtBytes(r.size), b: fmtBytes(r.total) })) : '—'],
        ['trs.g.files', r.files ? fmtInt(r.files) : '—'],
        ['trs.g.pieces', r.pieces ? esc(t('trs.g.piecesVal', { n: fmtInt(r.pieces), s: pieceSize(r.pieceLen) })) : '—'],
        ['trs.g.private', esc(t(r.private ? 'trs.yes' : 'trs.no'))],
        ['trs.g.added', whenCell(r.added)],
        ['trs.g.completed', dash(whenCell(r.completed))],
      ];
      if (r.queue) info.push(['trs.g.queue', fmtInt(r.queue)]);
      if (r.error) info.push(['trs.g.error', `<span class="err">${esc(r.error)}</span>`]);
      const sec = (title, d) => `<h4 class="tg-sec">${esc(t(title))}</h4><div class="tg-grid">${d.map(([k, v]) => `<div><span>${esc(t(k))}</span><b>${v}</b></div>`).join('')}</div>`;
      grid.innerHTML = sec('trs.sec.transfer', transfer) + sec('trs.sec.torrent', info);
      draw();
    }
    // Graphe : réception (aire, couleur d'accent) et envoi (ligne, couleur « succès ») du torrent sélectionné.
    function draw() {
      if (!shown || !cv || !sel) return;
      const r = devicePixelRatio || 1, w = cv.clientWidth, h = cv.clientHeight;
      if (!w || !h) return;
      if (cv.width !== w * r || cv.height !== h * r) { cv.width = w * r; cv.height = h * r; }
      const g = cv.getContext('2d');
      g.setTransform(r, 0, 0, r, 0, 0);
      g.clearRect(0, 0, w, h);
      const css = getComputedStyle(document.documentElement);
      const acc = hexRgb((theme?.accent || css.getPropertyValue('--accent')).trim()), ok = hexRgb((theme?.ok || css.getPropertyValue('--ok')).trim());
      const H = hist.get(sel) || [];
      const top = Math.max(1e6, ...H.map(p => Math.max(p.d, p.u))) * 1.15, n = Math.max(120, H.length);
      const x = i => (n - H.length + i) / (n - 1) * w, y = v => h - v / top * (h - 6);
      g.font = '10.5px ' + css.getPropertyValue('--mono');
      g.fillStyle = css.getPropertyValue('--dim').trim() || '#666';
      for (const v of [top / 1.15 / 2, top / 1.15]) { g.fillRect(0, Math.round(y(v)), w, 1); g.fillText(rate0(v), 4, y(v) - 3); }
      if (H.length > 1) {
        g.beginPath(); g.moveTo(x(0), h);
        H.forEach((p, i) => g.lineTo(x(i), y(p.d)));
        g.lineTo(x(H.length - 1), h); g.closePath();
        g.fillStyle = rgba(acc, .18); g.fill();
        g.beginPath(); H.forEach((p, i) => (i ? g.lineTo(x(i), y(p.d)) : g.moveTo(x(i), y(p.d))));
        g.strokeStyle = rgba(acc, .95); g.lineWidth = 1.5; g.stroke();
        g.beginPath(); H.forEach((p, i) => (i ? g.lineTo(x(i), y(p.u)) : g.moveTo(x(i), y(p.u))));
        g.strokeStyle = rgba(ok, .85); g.lineWidth = 1.2; g.stroke();
      }
    }
    return {
      id: 'general', title: () => t('trs.p.general'),
      create(body) {
        body.classList.add('tp', 'tp-pad');
        body.innerHTML = `<div class="tp-empty"></div><div class="tg">
          <div class="tg-head"></div><div class="tg-figs"></div><div class="tg-bar"><i></i></div>
          <div class="tg-gw"><canvas class="tg-graph"></canvas><div class="tg-leg"><i class="d"></i><span></span><i class="u"></i><span></span></div></div>
          <div class="tg-secs"></div></div>`;
        [emptyEl, wrap, head, figs, barI, cv, grid] = ['.tp-empty', '.tg', '.tg-head', '.tg-figs', '.tg-bar i', '.tg-graph', '.tg-secs'].map(s => body.querySelector(s));
        const leg = () => { const s = body.querySelectorAll('.tg-leg span'); s[0].textContent = t('trs.f.down'); s[1].textContent = t('trs.f.up'); emptyEl.textContent = t('trs.noSel'); };
        leg();
        new ResizeObserver(draw).observe(cv);
        listeners.push(() => { if (shown) render(); });
        return { show() { shown = true; render(); }, hide() { shown = false; }, relang() { leg(); if (shown) render(); }, draw };
      },
    };
  }

  // ---------- panneaux à relevé : pairs, fichiers, trackers ----------
  // fetch(id) → lignes ; le relevé ne part que si le panneau est visible et un torrent sélectionné.
  function polledPanel({ id, every, fetch, columns, sort, summary, bar, rowClass, onAction, key }) {
    const prefs = tablePrefs('torrents-' + id);
    let data = [], forId = null, err = '', tbl, sumEl, errEl, emptyEl, wrap;
    const p = poller(async () => {
      const want = sel;
      if (!want || !byId.has(want)) { data = []; forId = want; render(); return; }
      try { data = await fetch(want); err = ''; } catch (e) { err = errMsg(e); data = []; }
      if (want !== sel) return;
      forId = want;
      render();
    }, every);
    function render() {
      const r = cur();
      emptyEl.hidden = !!r; wrap.hidden = !r;
      if (!r) return;
      const rowsNow = forId === sel ? data : [];
      sumEl.innerHTML = summary(rowsNow, r);
      errEl.textContent = err; errEl.hidden = !err;
      bar?.render(r, rowsNow);
      tbl.setRows(rowsNow);
    }
    const api_ = {
      id, title: () => t('trs.p.' + id),
      create(body) {
        body.classList.add('tp');
        body.innerHTML = `<div class="tp-empty"></div><div class="tp-wrap"><div class="tp-bar"><span class="tp-sum"></span></div>
          <div class="tp-err" hidden></div><div class="tp-tbl"></div></div>`;
        [emptyEl, wrap, sumEl, errEl] = ['.tp-empty', '.tp-wrap', '.tp-sum', '.tp-err'].map(s => body.querySelector(s));
        if (bar) bar.mount(body.querySelector('.tp-bar'), () => data, () => p.now(), render);
        tbl = createTable(body.querySelector('.tp-tbl'), { key: key || (r => r.addr || r.url || r.path), columns, sort, rowClass, ...prefs,
          empty: () => t('trs.' + id + '.empty'), onAction: onAction && ((a, r, e) => onAction(a, r, e, () => render())) });
        emptyEl.textContent = t('trs.noSel');
        listeners.push(selChanged => {
          if (!selChanged) return;
          data = []; forId = null; err = '';
          bar?.reset?.();
          render();
          p.now();
        });
        return { show() { render(); p.show(); }, hide: p.hide, relang() { emptyEl.textContent = t('trs.noSel'); tbl.relang(); render(); } };
      },
    };
    return api_;
  }

  const SRC = s => t('trs.src.' + (s || 'other'));
  const peersPanel = () => polledPanel({
    id: 'peers', every: 1000, fetch: id => api.torrents.peers(id),
    sort: { col: 'down', desc: true },
    rowClass: p => p.down > 0 || p.up > 0 ? 'on' : '',
    summary: (l, r) => esc(t('trs.peers.sum', { n: fmtInt(l.length), s: fmtInt(l.filter(p => p.have === 1).length), k: fmtInt(r.known) })),
    columns: [
      { id: 'addr', label: () => t('trs.c.addr'), w: 150, grow: 1, fixed: true, cls: 'mono', value: p => p.addr, html: p => esc(p.addr) },
      { id: 'client', label: () => t('trs.c.client'), w: 130, grow: 1, value: p => p.client || null, html: p => `<span class="nm" title="${esc(p.client)}">${esc(p.client || '—')}</span>` },
      { id: 'src', label: () => t('trs.c.src'), w: 96, value: p => SRC(p.src), html: p => esc(SRC(p.src)) },
      { id: 'net', label: () => t('trs.c.net'), w: 64, value: p => (p.utp ? 'uTP' : 'TCP') + (p.encrypted ? '+' : ''),
        html: p => `${p.utp ? 'uTP' : 'TCP'}${p.encrypted ? ` <span title="${esc(t('trs.encrypted'))}">${LOCK}</span>` : ''}` },
      { id: 'down', label: () => t('trs.c.down'), w: 84, num: true, value: p => p.down, html: p => rate(p.down) },
      { id: 'up', label: () => t('trs.c.up'), w: 84, num: true, value: p => p.up, html: p => rate(p.up) },
      { id: 'got', label: () => t('trs.c.got'), w: 80, num: true, value: p => p.got, html: p => size(p.got) },
      { id: 'sent', label: () => t('trs.c.sent'), w: 80, num: true, value: p => p.sent, html: p => size(p.sent) },
      { id: 'have', label: () => t('trs.c.have'), w: 64, num: true, value: p => p.have >= 0 ? p.have : null, html: p => p.have >= 0 ? pctTxt(Math.floor(p.have * 100)) : '—' },
      { id: 'since', label: () => t('trs.c.since'), w: 64, num: true, value: p => p.since, html: p => fmtTime(p.since) },
    ],
  });

  // Pairs perdus : dernières connexions fermées, avec la raison. Un même pair peut y figurer plusieurs fois.
  function lostPanel() {
    let total = 0;
    const by = p => p.by ? t('trs.by.' + p.by) : '';
    return polledPanel({
      id: 'lost', every: 2000,
      fetch: async id => { const l = await api.torrents.lost(id); total = l.total; return l.peers.map((p, i) => ({ ...p, k: p.closed + p.addr + i })); },
      key: p => p.k,
      sort: { col: 'closed', desc: true },
      rowClass: p => p.got > 0 ? '' : 'off',
      summary: l => {
        if (!l.length) return '';
        const txt = esc(t('trs.lost.sum', { n: fmtInt(l.length), p: fmtInt(l.filter(p => p.by === 'peer').length),
          u: fmtInt(l.filter(p => p.by === 'us').length), g: fmtBytes(l.reduce((a, p) => a + p.got, 0)) }));
        return total > l.length ? txt + ' ' + esc(t('trs.lost.more', { n: fmtInt(l.length), t: fmtInt(total) })) : txt;
      },
      columns: [
        { id: 'addr', label: () => t('trs.c.addr'), w: 150, grow: 1, fixed: true, cls: 'mono', value: p => p.addr, html: p => esc(p.addr) },
        { id: 'client', label: () => t('trs.c.client'), w: 120, grow: 1, value: p => p.client || null, html: p => `<span class="nm" title="${esc(p.client)}">${esc(p.client || '—')}</span>` },
        { id: 'src', label: () => t('trs.c.src'), w: 90, value: p => SRC(p.src), html: p => esc(SRC(p.src)) },
        { id: 'net', label: () => t('trs.c.net'), w: 56, value: p => p.utp ? 'uTP' : 'TCP', html: p => p.utp ? 'uTP' : 'TCP' },
        { id: 'got', label: () => t('trs.c.got'), w: 76, num: true, value: p => p.got, html: p => size(p.got) },
        { id: 'sent', label: () => t('trs.c.sent'), w: 76, num: true, value: p => p.sent, html: p => size(p.sent) },
        { id: 'lived', label: () => t('trs.c.lived'), w: 64, num: true, value: p => p.lived, html: p => fmtTime(p.lived) },
        { id: 'closed', label: () => t('trs.c.closed'), w: 96, num: true, value: p => p.closed, html: p => whenCell(p.closed) },
        { id: 'by', label: () => t('trs.c.by'), w: 78, value: p => by(p) || null,
          html: p => p.by ? `<span class="by-${p.by}" title="${esc(t('trs.by.' + p.by + '.tip'))}">${esc(by(p))}</span>` : '' },
        { id: 'reason', label: () => t('trs.c.reason'), w: 160, grow: 2, value: p => p.reason || null,
          html: p => `<span class="nm" title="${esc(p.reason || '')}">${esc(p.reason || '')}</span>` },
      ],
    });
  }

  // Fichiers : cases à cocher modifiées sur place, puis « Appliquer » (ou « Démarrer » pour un torrent
  // qui attend le choix des fichiers). Le relevé continue (progression) sans toucher aux cases.
  function filesPanel() {
    let pending = null, barEl, getData, refresh, rerender;
    const wantedOf = (f, i) => pending ? pending[i] : f.wanted;
    const bar = {
      mount(el_, data, now, render) { barEl = el_; getData = data; refresh = now; rerender = render;
        el_.insertAdjacentHTML('beforeend', '<span class="tp-acts"></span>');
        el_.addEventListener('click', e => {
          const a = e.target.closest('[data-a]')?.dataset.a, r = cur(), d = getData();
          if (!a || !r) return;
          if (a === 'all' || a === 'none') { pending = d.map(() => a === 'all'); rerender(); }
          else if (a === 'reset') { pending = null; rerender(); }
          else if (a === 'apply') {
            const w = pending || d.map(f => f.wanted);
            act(async () => { await api.torrents.setFiles(r.id, w); pending = null; refresh(); });
          }
        });
      },
      render(r, d) {
        const acts = barEl.querySelector('.tp-acts'), choose = r.state === 'files';
        const changed = pending && pending.some((w, i) => w !== d[i]?.wanted);
        acts.innerHTML = !d.length ? '' : `${choose ? `<span class="tp-q">${esc(t('trs.files.choose'))}</span>` : ''}
          <button class="btn sm ghost" data-a="all">${esc(t('trs.files.all'))}</button>
          <button class="btn sm ghost" data-a="none">${esc(t('trs.files.none'))}</button>
          ${changed && !choose ? `<button class="btn sm ghost" data-a="reset">${esc(t('common.cancel'))}</button>` : ''}
          ${changed || choose ? `<button class="btn sm pri" data-a="apply" ${(pending || d.map(f => f.wanted)).includes(true) ? '' : 'disabled'}>${esc(t(choose ? 'trs.files.start' : 'trs.files.apply'))}</button>` : ''}`;
      },
      reset() { pending = null; },
    };
    // index du fichier dans l'ordre du torrent (le tableau peut être trié)
    return polledPanel({
      id: 'files', every: 2000, bar,
      fetch: async id => {
        const l = await api.torrents.files(id), rel = relPaths(l.map(f => f.path));
        return l.map((f, i) => ({ ...f, i, rel: rel[i] }));
      },
      summary: d => {
        if (!d.length) return '';
        const w = d.filter((f, i) => wantedOf(f, i));
        return esc(t('trs.files.sum', { n: fmtInt(d.length), w: fmtInt(w.length), s: fmtBytes(w.reduce((a, f) => a + f.size, 0)) }));
      },
      rowClass: f => wantedOf(f, f.i) ? '' : 'off',
      columns: [
        { id: 'wanted', label: () => '', menu: () => t('trs.c.wanted'), fixed: true, resize: false, w: 34, value: f => wantedOf(f, f.i) ? 1 : 0,
          html: f => `<span class="cb" data-act="want"><input type="checkbox" ${wantedOf(f, f.i) ? 'checked' : ''} tabindex="-1"><span></span></span>` },
        { id: 'path', label: () => t('trs.c.path'), w: 220, grow: 1, fixed: true, value: f => f.rel, html: f => `<span class="nm" title="${esc(f.path)}">${esc(f.rel)}</span>` },
        { id: 'size', label: () => t('trs.c.size'), w: 84, num: true, value: f => f.size, html: f => size(f.size) },
        { id: 'progress', label: () => t('trs.c.progress'), w: 118, value: f => pct(f.done, f.size),
          html: f => `${pbar(pct(f.done, f.size))}<span class="pc">${pctTxt(pct(f.done, f.size))}</span>` },
        { id: 'done', label: () => t('trs.c.received'), w: 80, num: true, hide: true, value: f => f.done, html: f => size(f.done) },
        { id: 'left', label: () => t('trs.c.left'), w: 80, num: true, hide: true, value: f => f.size - f.done, html: f => size(f.size - f.done) },
      ],
      onAction(a, f, e, render) {
        if (a !== 'want') return;
        e.preventDefault();
        const d = getData();
        pending ||= d.map(x => x.wanted);
        pending[f.i] = !pending[f.i];
        render();
      },
    });
  }

  const trackersPanel = () => polledPanel({
    id: 'trackers', every: 2000, fetch: id => api.torrents.trackers(id),
    summary: l => esc(t('trs.trackers.sum', { n: fmtInt(l.length), w: fmtInt(l.filter(x => x.status === 'working').length) })),
    rowClass: x => 'tr-' + x.status,
    columns: [
      { id: 'url', label: () => t('trs.c.url'), w: 220, grow: 2, fixed: true, cls: 'mono', value: x => x.url, html: x => `<span class="nm" title="${esc(x.url)}">${esc(x.url)}</span>` },
      { id: 'tier', label: () => t('trs.c.tier'), w: 58, num: true, hide: true, value: x => x.tier, html: x => fmtInt(x.tier + 1) },
      { id: 'status', label: () => t('trs.c.status'), w: 104, value: x => t('trs.ts.' + x.status), html: x => `<span class="stt">${esc(t('trs.ts.' + x.status))}</span>` },
      { id: 'seeds', label: () => t('trs.c.seeds'), w: 64, num: true, value: x => x.seeds >= 0 ? x.seeds : null, html: x => x.seeds >= 0 ? fmtInt(x.seeds) : '' },
      { id: 'leechers', label: () => t('trs.c.leechers'), w: 70, num: true, value: x => x.leechers >= 0 ? x.leechers : null, html: x => x.leechers >= 0 ? fmtInt(x.leechers) : '' },
      { id: 'peers', label: () => t('trs.c.got2'), w: 92, num: true, value: x => x.peers, html: x => x.peers ? fmtInt(x.peers) : '' },
      { id: 'last', label: () => t('trs.c.last'), w: 108, num: true, value: x => x.last || null, html: x => whenCell(x.last) },
      { id: 'next', label: () => t('trs.c.next'), w: 88, num: true, value: x => x.next >= 0 ? x.next : null, html: x => x.next >= 0 ? fmtTime(x.next) : '' },
      { id: 'msg', label: () => t('trs.c.msg'), w: 140, grow: 1, value: x => x.error || null, html: x => `<span class="nm" title="${esc(x.error || '')}">${esc(x.error || '')}</span>` },
    ],
  });

  const layout = createLayout($('#trsLay'), {
    panels: [listPanel(), generalPanel(), peersPanel(), lostPanel(), filesPanel(), trackersPanel()],
    defaults: TORRENTS_LAYOUT,
    saved: settings.ui.layouts?.torrents,
    onChange: l => saveLayout('torrents', l),
  });

  // ---------- liste (torrent:list) ----------
  function onList(ev) {
    ev0 = ev;
    const prev = byId;
    rows = ev.torrents || [];
    byId = new Map(rows.map(r => [r.id, r]));
    const now = Date.now();
    for (const r of rows) {
      if (now - (lastSample.get(r.id) || 0) < 950) continue;
      lastSample.set(r.id, now);
      const h = hist.get(r.id) || [];
      h.push({ d: r.down, u: r.up });
      if (h.length > HIST) h.shift();
      hist.set(r.id, h);
    }
    for (const id of hist.keys()) if (!byId.has(id)) { hist.delete(id); lastSample.delete(id); }
    $('#trsTot').innerHTML = rows.length ? `<span title="${esc(t('trs.f.down'))}">↓ ${esc(rate0(ev.down))}</span><span title="${esc(t('trs.f.up'))}">↑ ${esc(rate0(ev.up))}</span>` : '';
    const warns = [ev.error && t('trs.loadErr', { e: ev.error }), ev.warn && ev.warn].filter(Boolean);
    $('#trsWarn').hidden = !warns.length;
    $('#trsWarn').textContent = warns.join('\n');
    // sélection : gardée si le torrent existe encore, sinon le premier
    let selChanged = false;
    if (!byId.has(sel)) { sel = rows[0]?.id || null; selChanged = true; }
    if (byId.get(sel)?.state === 'files' && prev.get(sel)?.state !== 'files') layout.show('files');
    listeners.forEach(f => f(selChanged));
  }
  refreshList();
  // dates relatives (« il y a 5 min ») : reaffichées même sans activité
  setInterval(() => { if (ev0 && !document.hidden) listeners.forEach(f => f(false)); }, 30000);

  return {
    onList,
    // un torrent précis (clic sur une notification, torrent ouvert par Windows : la liste est relue
    // s'il n'y est pas encore)
    select(id) {
      if (byId.has(id)) select(id);
      else refreshList().then(() => { if (byId.has(id)) select(id); });
    },
    relang: () => { layout.relang(); if (ev0) onList(ev0); },
    setVisible: on => layout.setVisible(on),
    setTheme(th) { theme = th; },
  };
}
