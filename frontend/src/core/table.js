// Tableau triable à défilement virtuel : seules les lignes visibles (et quelques-unes autour) sont dans
// le DOM, ce qui tient des milliers de lignes (pairs, fichiers) mises à jour chaque seconde.
// Le tableau défile dans son propre bloc ; l'en-tête reste en haut. Lignes de hauteur fixe (rowH).
// Les lignes à l'écran sont réutilisées : à chaque relevé, seules les cellules dont le contenu change
// sont réécrites (une bulle d'aide ou un survol sur un bouton ne clignote pas).
//
// En-tête : clic sur une colonne = tri croissant, puis décroissant ; glisser une colonne = changer sa
// place ; glisser le bord droit d'une colonne = largeur (double-clic sur le bord : largeur par défaut) ;
// clic droit = menu pour afficher ou masquer les colonnes. Colonnes affichées, ordre et largeurs :
// prefs { cols: { id: bool }, order: [id…], widths: { id: px } }, renvoyées par onPrefs à chaque
// changement (réglage ui.tables).
//
// Colonne : { id, label: () => texte, menu: () => texte dans le menu (label par défaut), w: largeur par
//   défaut (et minimale) en px, grow: part de la place restante (0 = largeur fixe), hide: masquée par
//   défaut, fixed: toujours affichée, num: aligné à droite, cls, value: ligne → valeur de tri (nombre
//   ou texte ; null en dernier), html: ligne → contenu (HTML déjà échappé), sort: false pour une
//   colonne non triable, resize: false pour une largeur fixe }.
// Options : key: ligne → identifiant, sort: { col, desc } de départ, onSort, onSelect (clic, flèches),
//   onAction(act, ligne, event) pour les éléments [data-act] d'une ligne, rowClass, empty: () => texte,
//   full: ligne → HTML d'une ligne sur toute la largeur (confirmation…) ou null, prefs, onPrefs.
import { esc } from './util.js';
import { t } from '../i18n/index.js';

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
const MIN_W = 28, DRAG_PX = 5;

export function createTable(el, opts) {
  const { columns, key, onSort, onSelect, onAction, rowClass, full, onPrefs, rowH = 26 } = opts;
  let rows = [], view = [], sel = null, sort = { col: null, desc: false, ...opts.sort }, pressing = false, dirty = false;
  let prefs = { cols: { ...opts.prefs?.cols }, order: [...(opts.prefs?.order || [])], widths: { ...opts.prefs?.widths } };
  let vis = [], justDone = false, menu = null, colsKey = '';

  el.classList.add('tbl');
  el.tabIndex = 0;
  el.innerHTML = '<div class="tbl-h"></div><div class="tbl-in"><div class="tbl-rows"></div></div><div class="tbl-empty"></div>';
  const head = el.querySelector('.tbl-h'), inner = el.querySelector('.tbl-in'), rowsEl = el.querySelector('.tbl-rows'), emptyEl = el.querySelector('.tbl-empty');
  el.style.setProperty('--rowh', rowH + 'px');

  const shown = c => c.fixed || (prefs.cols[c.id] ?? !c.hide);
  const widthOf = c => prefs.widths[c.id];
  // colonnes dans l'ordre choisi ; une colonne absente de l'ordre (nouvelle) reste après sa voisine par défaut
  function ordered() {
    const pos = new Map(prefs.order.map((id, i) => [id, i]));
    const out = columns.filter(c => pos.has(c.id)).sort((a, b) => pos.get(a.id) - pos.get(b.id));
    columns.forEach((c, i) => {
      if (pos.has(c.id)) return;
      const prev = columns.slice(0, i).reverse().find(p => out.includes(p));
      out.splice(prev ? out.indexOf(prev) + 1 : 0, 0, c);
    });
    return out;
  }

  // grille : largeur choisie, sinon largeur par défaut (les colonnes « grow » se partagent le reste) ;
  // si plus aucune colonne ne s'étire, une piste vide prend la place restante
  function applyCols() {
    vis = ordered().filter(shown);
    const tracks = vis.map(c => widthOf(c) ? `${widthOf(c)}px` : c.grow ? `minmax(${c.w}px, ${c.grow}fr)` : `${c.w}px`);
    if (!vis.some(c => c.grow && !widthOf(c))) tracks.push('minmax(0, 1fr)');
    el.style.setProperty('--cols', tracks.join(' '));
    el.style.setProperty('--minw', vis.reduce((a, c) => a + (widthOf(c) || c.w), 0) + 'px');
    const k = vis.map(c => c.id).join(',');
    if (k !== colsKey) { colsKey = k; rowsEl.replaceChildren(); } // autres colonnes : lignes refaites
  }
  const savePrefs = () => onPrefs?.({ cols: { ...prefs.cols }, order: [...prefs.order], widths: { ...prefs.widths } });

  function renderHead() {
    head.innerHTML = vis.map(c => {
      const on = sort.col === c.id;
      return `<button type="button" class="tbl-th${c.num ? ' n' : ''}${on ? ' on' : ''}" data-col="${c.id}"${c.sort === false ? ' data-nosort=""' : ''}>`
        + `<span>${esc(c.label())}</span>${on ? `<i>${sort.desc ? '▾' : '▴'}</i>` : ''}`
        + `${c.resize === false ? '' : `<b class="tbl-rz" data-rz="${c.id}" title="${esc(t('tbl.resize'))}"></b>`}</button>`;
    }).join('');
  }

  function doSort() {
    const c = columns.find(x => x.id === sort.col);
    if (!c) { view = rows; return; }
    const get = c.value || (r => r[c.id]), d = sort.desc ? -1 : 1;
    // valeurs calculées une fois ; ordre d'origine en cas d'égalité (le tri ne saute pas d'un relevé à l'autre)
    view = rows.map((r, i) => [get(r), i, r]).sort((a, b) => {
      const x = a[0], y = b[0];
      if (x == null || y == null) return x == null && y == null ? a[1] - b[1] : x == null ? 1 : -1;
      const k = typeof x === 'number' && typeof y === 'number' ? x - y : collator.compare(String(x), String(y));
      return k ? k * d : a[1] - b[1];
    }).map(e => e[2]);
  }

  // une ligne de l'écran (élément réutilisé) : on ne réécrit que ce qui a changé
  function fill(re, i) {
    const r = view[i], k = key(r), f = full?.(r);
    const cls = `tbl-r${k === sel ? ' is-sel' : ''}${f ? ' tbl-full' : ''}${rowClass ? ' ' + rowClass(r) : ''}`;
    if (re.className !== cls) re.className = cls;
    if (re.dataset.i !== String(i)) re.dataset.i = i;
    if (f) {
      if (re._full !== f) { re._full = f; re._cells = null; re.innerHTML = `<div class="tbl-fc">${f}</div>`; }
      return;
    }
    if (!re._cells) {
      re._full = null;
      re._cells = vis.map(() => null);
      re.innerHTML = vis.map(c => `<div class="tbl-c${c.num ? ' n' : ''}${c.cls ? ' ' + c.cls : ''}"></div>`).join('');
    }
    const cells = re.children;
    for (let j = 0; j < vis.length; j++) {
      const c = vis[j], h = c.html ? c.html(r) : esc(r[c.id]);
      if (re._cells[j] !== h) { re._cells[j] = h; cells[j].innerHTML = h; }
    }
  }

  function paint() {
    if (pressing) { dirty = true; return; } // pas pendant un clic : la ligne sous la souris ne doit pas changer
    dirty = false;
    const hh = head.offsetHeight, top = el.scrollTop - hh, h = el.clientHeight;
    const i0 = Math.max(0, Math.floor(top / rowH) - 6), i1 = Math.min(view.length, Math.ceil((top + h) / rowH) + 6);
    inner.style.height = view.length * rowH + 'px';
    rowsEl.style.transform = `translateY(${i0 * rowH}px)`;
    const n = Math.max(0, i1 - i0);
    while (rowsEl.children.length > n) rowsEl.lastChild.remove();
    while (rowsEl.children.length < n) rowsEl.append(document.createElement('div'));
    for (let i = i0; i < i1; i++) fill(rowsEl.children[i - i0], i);
    emptyEl.textContent = view.length ? '' : opts.empty?.() || '';
    emptyEl.hidden = view.length > 0;
  }
  const repaintAll = () => { rowsEl.replaceChildren(); paint(); };

  function reveal(i) {
    const hh = head.offsetHeight, y = hh + i * rowH;
    if (y - hh < el.scrollTop) el.scrollTop = y - hh;
    else if (y + rowH > el.scrollTop + el.clientHeight) el.scrollTop = y + rowH - el.clientHeight;
  }
  const settle = () => { justDone = true; setTimeout(() => { justDone = false; }); };

  // ---------- largeur des colonnes ----------
  head.addEventListener('pointerdown', e => {
    const rz = e.target.closest('.tbl-rz');
    if (!rz || e.button !== 0) return;
    e.preventDefault(); e.stopPropagation();
    const c = columns.find(x => x.id === rz.dataset.rz), th = rz.parentElement;
    const x0 = e.clientX, w0 = th.getBoundingClientRect().width;
    rz.setPointerCapture(e.pointerId);
    el.classList.add('tbl-resizing');
    const move = ev => {
      prefs.widths[c.id] = Math.round(Math.min(2000, Math.max(Math.max(MIN_W, Math.min(c.w, 60)), w0 + ev.clientX - x0)));
      applyCols();
    };
    const up = () => {
      rz.removeEventListener('pointermove', move);
      el.classList.remove('tbl-resizing');
      settle();
      if (Math.round(w0) !== prefs.widths[c.id] && prefs.widths[c.id] !== undefined) savePrefs();
    };
    rz.addEventListener('pointermove', move);
    rz.addEventListener('pointerup', up, { once: true });
    rz.addEventListener('pointercancel', up, { once: true });
  });
  head.addEventListener('dblclick', e => {
    const rz = e.target.closest('.tbl-rz');
    if (!rz || prefs.widths[rz.dataset.rz] === undefined) return;
    delete prefs.widths[rz.dataset.rz];
    applyCols(); savePrefs();
  });

  // ---------- ordre des colonnes : glisser un en-tête ----------
  head.addEventListener('pointerdown', e => {
    const th = e.target.closest('.tbl-th');
    if (!th || e.button !== 0 || e.target.closest('.tbl-rz')) return;
    const id = th.dataset.col, x0 = e.clientX, y0 = e.clientY;
    let ghost = null, mark = null, index = -1;
    function begin() {
      closeMenu();
      el.classList.add('tbl-moving');
      th.classList.add('lifted');
      ghost = document.createElement('div');
      ghost.className = 'lz-ghost tbl-ghost';
      ghost.textContent = columns.find(c => c.id === id).label() || (columns.find(c => c.id === id).menu?.() ?? '');
      document.body.append(ghost);
      mark = document.createElement('i');
      mark.className = 'tbl-mark';
      head.append(mark);
    }
    const move = ev => {
      if (!ghost && Math.hypot(ev.clientX - x0, ev.clientY - y0) < DRAG_PX) return;
      if (!ghost) begin();
      ghost.style.transform = `translate(${ev.clientX + 12}px, ${ev.clientY + 10}px)`;
      // place parmi les colonnes affichées : avant celle dont le milieu est à droite du pointeur
      const ths = [...head.querySelectorAll('.tbl-th')], hr = head.getBoundingClientRect();
      index = ths.length;
      let mx = ths.at(-1).getBoundingClientRect().right;
      for (let i = 0; i < ths.length; i++) {
        const r = ths[i].getBoundingClientRect();
        if (ev.clientX < r.left + r.width / 2) { index = i; mx = r.left; break; }
      }
      mark.style.left = Math.round(mx - hr.left - 1) + 'px';
      // près des bords, le tableau défile en largeur
      const er = el.getBoundingClientRect();
      if (ev.clientX < er.left + 24) el.scrollLeft -= 12;
      else if (ev.clientX > er.right - 24) el.scrollLeft += 12;
    };
    const stop = drop => {
      removeEventListener('pointermove', move);
      removeEventListener('pointerup', up);
      removeEventListener('pointercancel', cancel);
      removeEventListener('keydown', key, true);
      if (!ghost) return;
      ghost.remove(); mark.remove();
      el.classList.remove('tbl-moving');
      settle();
      if (drop && index >= 0) {
        // l'ordre porte sur toutes les colonnes (masquées comprises) : on insère avant la colonne visée
        const all = ordered().map(c => c.id), before = vis[index]?.id, last = vis.findLast(c => c.id !== id)?.id;
        if (before === id) return renderHead();
        all.splice(all.indexOf(id), 1);
        all.splice(before ? all.indexOf(before) : last ? all.indexOf(last) + 1 : all.length, 0, id);
        prefs.order = all;
        applyCols(); renderHead(); paint(); savePrefs();
      } else renderHead();
    };
    const up = () => stop(true), cancel = () => stop(false);
    const key = ev => { if (ev.key === 'Escape') { ev.stopPropagation(); stop(false); } };
    addEventListener('pointermove', move);
    addEventListener('pointerup', up);
    addEventListener('pointercancel', cancel);
    addEventListener('keydown', key, true);
  });

  // ---------- menu des colonnes (clic droit sur l'en-tête) ----------
  // Les colonnes s'y rangent en plusieurs colonnes si la fenêtre est trop basse, avec un défilement
  // horizontal si elles ne tiennent pas en largeur. Les boutons « par défaut » restent en bas.
  function closeMenu() {
    if (!menu) return;
    menu.remove(); menu = null;
    removeEventListener('pointerdown', outside, true);
    removeEventListener('blur', closeMenu);
  }
  const outside = e => { if (!menu?.contains(e.target)) closeMenu(); };
  function renderMenu() {
    const list = menu.querySelector('.tbl-mcols'), sl = list?.scrollLeft || 0;
    menu.innerHTML = '<div class="tbl-mcols">' + ordered().map(c => `<button type="button" role="menuitemcheckbox" aria-checked="${shown(c)}" data-c="${c.id}"${c.fixed ? ' disabled' : ''}>`
      + `<i>${shown(c) ? '✓' : ''}</i>${esc((c.menu || c.label)())}</button>`).join('')
      + `</div><hr><div class="tbl-mfoot"><button type="button" data-m="cols">${esc(t('tbl.defaultCols'))}</button>`
      + `<button type="button" data-m="order">${esc(t('tbl.defaultOrder'))}</button>`
      + `<button type="button" data-m="widths">${esc(t('tbl.defaultWidths'))}</button></div>`;
    fitMenu();
    menu.querySelector('.tbl-mcols').scrollLeft = sl;
  }
  // assez de lignes pour tenir dans la hauteur de la fenêtre ; au-delà, une colonne de plus
  function fitMenu() {
    const list = menu.querySelector('.tbl-mcols'), first = list.firstElementChild;
    if (!first) return;
    list.style.gridTemplateRows = '';
    const itemH = first.offsetHeight || 28, other = menu.offsetHeight - list.offsetHeight;
    const n = Math.max(3, Math.floor((innerHeight - 12 - other - 14) / itemH));
    const count = list.children.length, perCol = Math.ceil(count / Math.ceil(count / n));
    list.style.gridTemplateRows = `repeat(${Math.min(count, perCol)}, auto)`;
    menu.style.maxWidth = innerWidth - 12 + 'px';
  }
  function openMenu(x, y) {
    closeMenu();
    menu = document.createElement('div');
    menu.className = 'lz-menu tbl-menu';
    menu.setAttribute('role', 'menu');
    document.body.append(menu);
    renderMenu();
    menu.addEventListener('click', e => {
      const b = e.target.closest('button');
      if (!b || b.disabled) return;
      if (b.dataset.c) {
        const c = columns.find(x => x.id === b.dataset.c), on = !shown(c);
        if (!on && vis.length <= 1) return; // au moins une colonne
        if (on === !c.hide) delete prefs.cols[c.id]; else prefs.cols[c.id] = on;
      } else if (b.dataset.m === 'cols') prefs.cols = {};
      else if (b.dataset.m === 'order') prefs.order = [];
      else if (b.dataset.m === 'widths') prefs.widths = {};
      applyCols(); renderHead(); paint(); savePrefs();
      const focus = b.dataset.c || b.dataset.m;
      renderMenu();
      menu.querySelector(`[data-c="${focus}"], [data-m="${focus}"]`)?.focus({ preventScroll: true });
    });
    // molette : défilement horizontal de la liste quand elle déborde en largeur
    menu.addEventListener('wheel', e => {
      const list = e.target.closest('.tbl-mcols');
      if (!list || list.scrollWidth <= list.clientWidth || !e.deltaY) return;
      e.preventDefault();
      list.scrollLeft += e.deltaY;
    }, { passive: false });
    menu.addEventListener('keydown', e => {
      const bs = [...menu.querySelectorAll('button:not(:disabled)')], i = bs.indexOf(document.activeElement);
      if (e.key === 'Escape') { closeMenu(); el.focus(); }
      else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); bs[(i + (e.key === 'ArrowDown' ? 1 : -1) + bs.length) % bs.length]?.focus(); }
    });
    const r = menu.getBoundingClientRect();
    menu.style.left = Math.max(6, Math.min(x, innerWidth - r.width - 6)) + 'px';
    menu.style.top = Math.max(6, Math.min(y, innerHeight - r.height - 6)) + 'px';
    menu.querySelector('button:not(:disabled)')?.focus({ preventScroll: true });
    addEventListener('pointerdown', outside, true);
    addEventListener('blur', closeMenu);
  }
  head.addEventListener('contextmenu', e => {
    e.preventDefault();
    let { clientX: x, clientY: y } = e;
    if (!x && !y) { const r = head.getBoundingClientRect(); x = r.left + 8; y = r.bottom + 2; } // touche Menu du clavier
    openMenu(x, y);
  });

  el.addEventListener('scroll', paint, { passive: true });
  new ResizeObserver(() => paint()).observe(el);
  head.addEventListener('click', e => {
    const b = e.target.closest('.tbl-th');
    if (!b || justDone || e.target.closest('.tbl-rz') || b.dataset.nosort !== undefined) return;
    sort = sort.col === b.dataset.col ? { col: sort.col, desc: !sort.desc } : { col: b.dataset.col, desc: false };
    renderHead(); doSort(); paint();
    onSort?.({ ...sort });
  });
  rowsEl.addEventListener('pointerdown', () => {
    pressing = true;
    addEventListener('pointerup', () => { pressing = false; if (dirty) setTimeout(paint); }, { once: true });
  });
  rowsEl.addEventListener('click', e => {
    const re = e.target.closest('.tbl-r');
    if (!re) return;
    const r = view[+re.dataset.i];
    if (!r) return;
    const a = e.target.closest('[data-act]');
    if (a) { onAction?.(a.dataset.act, r, e); return; }
    onSelect?.(r);
  });
  el.addEventListener('keydown', e => {
    if (!onSelect || !view.length || e.target !== el) return;
    const i = view.findIndex(r => key(r) === sel);
    const j = { ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: view.length - 1, PageDown: i + Math.floor(el.clientHeight / rowH), PageUp: i - Math.floor(el.clientHeight / rowH) }[e.key];
    if (j === undefined) return;
    e.preventDefault();
    const k = Math.max(0, Math.min(view.length - 1, j));
    reveal(k);
    onSelect(view[k]);
  });

  applyCols();
  renderHead();
  paint();
  return {
    setRows(r) { rows = r || []; doSort(); paint(); },
    setSelected(id, show = false) {
      sel = id;
      const i = show ? view.findIndex(r => key(r) === id) : -1;
      if (i >= 0) reveal(i);
      paint();
    },
    repaint: paint,
    relang() { renderHead(); repaintAll(); if (menu) renderMenu(); },
    get sort() { return { ...sort }; },
    rows: () => view,
    // ligne d'un élément du tableau (bouton d'une ligne…), ou null
    rowOf: node => { const re = node?.closest?.('.tbl-r'); return re && el.contains(re) ? view[+re.dataset.i] ?? null : null; },
  };
}
