// Mise en page à zones, réutilisable par les onglets : des panneaux répartis dans des zones à onglets.
//
//   ┌── gauche ──┬──────── centre ────────┬── droite ──┐
//   │   (haut)   │                        │   (haut)   │
//   ├────────────┤                        ├────────────┤
//   │   (bas)    │                        │   (bas)    │
//   ├────────────┴────────────────────────┴────────────┤
//   │                        bas                       │
//   └──────────────────────────────────────────────────┘
//
// Les colonnes gauche et droite se divisent en deux zones (haut, bas) ; si l'une est vide, l'autre prend
// toute la colonne. Chaque colonne s'arrête au-dessus de la zone du bas, ou descend jusqu'en bas
// (bouton discret dans son angle, ou clic droit sur un onglet) : la zone du bas se glisse alors entre.
//
// Un panneau change de zone en faisant glisser son onglet (sur les onglets d'une zone pour choisir sa
// place, ou n'importe où dans la zone), ou par clic droit sur l'onglet. Une zone vide disparaît ; pendant
// un glisser, les zones vides réapparaissent en pointillés pour pouvoir y déposer. Les poignées entre
// zones règlent les tailles (double-clic : taille par défaut). La disposition est rendue par onChange,
// à enregistrer (réglage ui.layouts) ; les tailles sont des parts, pas des pixels.
//
// Chaque panneau : { id, title: () => texte, create(body) → { show?(), hide?(), relang?() } }.
// create est appelé une fois : le panneau garde son élément d'une zone à l'autre (défilement, saisie).
// show / hide : le panneau devient visible ou non (onglet actif d'une zone, onglet de l'appli affiché),
// pour ne mettre à jour que ce qu'on voit.
//
// Tout est placé dans une seule grille (5 colonnes : gauche | poignée | centre | poignée | droite ;
// 3 lignes : haut | poignée | bas) : les éléments ne changent jamais de parent quand la disposition
// change, donc rien ne perd son défilement.
import { t } from '../i18n/index.js';

const ZONES = ['left', 'leftB', 'center', 'right', 'rightB', 'bottom'];
const COL = { left: 'left', leftB: 'left', right: 'right', rightB: 'right' }; // zone → colonne
const VERSION = 2;
const DEF = { leftW: 0.22, rightW: 0.26, bottomH: 0.4, leftH: 0.5, rightH: 0.5 };
const MIN_COL = 0.08, MIN_CENTER = 0.15, MIN = 0.15, MAX = 0.85, DRAG_PX = 6, HP = 6;
const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
const num = (v, d) => typeof v === 'number' && v > 0 ? v : d;

// Disposition valide à partir de celle enregistrée : panneaux inconnus retirés, panneaux absents
// (nouveaux dans cette version) remis dans leur zone par défaut, onglet affiché existant, tailles
// dans leurs bornes. Ancien format (3 zones : gauche = zone principale, droite, bas) converti.
function normalize(saved, defaults, ids) {
  if (saved && saved.v !== VERSION && (saved.left || saved.right || saved.bottom)) {
    saved = { v: VERSION, center: saved.left, right: saved.right, bottom: saved.bottom, bottomH: saved.bottomH,
      rightW: saved.right?.panes?.length ? clamp(1 - num(saved.leftW, 0.6), MIN_COL, 0.5) : 0 };
  }
  const lay = {}, seen = new Set();
  for (const z of ZONES) {
    const panes = (saved?.[z]?.panes || []).filter(id => ids.includes(id) && !seen.has(id));
    panes.forEach(id => seen.add(id));
    lay[z] = { panes, active: saved?.[z]?.active || '' };
  }
  for (const id of ids) {
    if (seen.has(id)) continue;
    const z = ZONES.find(z => defaults[z]?.panes?.includes(id)) || 'center';
    lay[z].panes.push(id);
  }
  for (const z of ZONES) if (!lay[z].panes.includes(lay[z].active)) lay[z].active = lay[z].panes[0] || '';
  const v = k => num(saved?.[k], num(defaults[k], DEF[k]));
  lay.leftW = clamp(v('leftW'), MIN_COL, 0.7);
  lay.rightW = clamp(v('rightW'), MIN_COL, 0.7);
  if (lay.leftW + lay.rightW > 1 - MIN_CENTER) { const k = (1 - MIN_CENTER) / (lay.leftW + lay.rightW); lay.leftW *= k; lay.rightW *= k; }
  lay.bottomH = clamp(v('bottomH'), MIN, MAX);
  lay.leftH = clamp(v('leftH'), MIN, MAX);
  lay.rightH = clamp(v('rightH'), MIN, MAX);
  lay.leftFull = !!(saved ? saved.leftFull : defaults.leftFull);
  lay.rightFull = !!(saved ? saved.rightFull : defaults.rightFull);
  return lay;
}

const ICON_FULL = '<svg viewBox="0 0 12 12"><path d="M3 4.5 6 7.5 9 4.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/><path d="M2.5 10h7" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>';
const ICON_SHORT = '<svg viewBox="0 0 12 12"><path d="M3 7.5 6 4.5 9 7.5" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/><path d="M2.5 10h7" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>';

export function createLayout(el, { panels, defaults, saved, onChange }) {
  const ids = panels.map(p => p.id);
  let lay = normalize(saved, defaults, ids);
  let viewOn = true, dragging = null, justDragged = false, menu = null;

  const zoneHtml = z => `<section class="lz" data-zone="${z}"><div class="lz-tabs" role="tablist"></div><div class="lz-body"></div><div class="lz-drop"></div></section>`;
  const colHtml = c => `<div class="lay-col" data-col="${c}">${zoneHtml(c)}<div class="lh lh-s" data-h="${c}H" role="separator" aria-orientation="horizontal" tabindex="0"></div>${zoneHtml(c + 'B')}`
    + `<button type="button" class="lay-full" data-full="${c}"></button></div>`;
  el.classList.add('lay');
  el.innerHTML = colHtml('left') + colHtml('right') + zoneHtml('center') + zoneHtml('bottom')
    + '<div class="lh lh-v" data-h="hL" role="separator" aria-orientation="vertical" tabindex="0"></div>'
    + '<div class="lh lh-v" data-h="hR" role="separator" aria-orientation="vertical" tabindex="0"></div>'
    + '<div class="lh lh-h" data-h="bottomH" role="separator" aria-orientation="horizontal" tabindex="0"></div>';
  const zoneEl = z => el.querySelector(`.lz[data-zone="${z}"]`);
  const colEl = c => el.querySelector(`.lay-col[data-col="${c}"]`);
  const handle = k => el.querySelector(`.lh[data-h="${k}"]`);

  const P = new Map(panels.map(p => {
    const tab = document.createElement('button');
    tab.className = 'lz-tab';
    tab.type = 'button';
    tab.setAttribute('role', 'tab');
    tab.dataset.pane = p.id;
    const body = document.createElement('div');
    body.className = 'lp';
    body.dataset.pane = p.id;
    body.setAttribute('role', 'tabpanel');
    return [p.id, { p, tab, body, ctl: null, shown: false }];
  }));
  for (const x of P.values()) x.ctl = x.p.create(x.body) || {};

  const zoneOf = id => ZONES.find(z => lay[z].panes.includes(id));
  const shownZone = z => lay[z].panes.length > 0 || dragging != null;
  const shownCol = c => shownZone(c) || shownZone(c + 'B');

  // Ce qui est visible, et la place de chacun dans la grille.
  function geometry() {
    const L = shownCol('left'), R = shownCol('right'), C = shownZone('center'), B = shownZone('bottom');
    const lf = L && lay.leftFull && B, rf = R && lay.rightFull && B; // « jusqu'en bas » n'a de sens qu'avec un bas
    // au-dessus du bas, entre les colonnes qui descendent : quelque chose ?
    const topMid = C || (L && !lf) || (R && !rf);
    // la colonne du centre a une largeur si le centre est là, ou si le bas n'aurait sinon aucune largeur
    const Cw = C || (B && !(L && !lf) && !(R && !rf));
    return { L, R, C, B, lf, rf, topMid, Cw, hL: L && (Cw || R), hR: R && Cw, hB: B && topMid };
  }
  const centerW = () => Math.max(MIN_CENTER, 1 - lay.leftW - lay.rightW);

  function applyGrid() {
    const g = geometry(), fr = v => `minmax(0,${v.toFixed(4)}fr)`;
    // des fr qui font moins de 1 ensemble ne prennent que cette part de la place : on les ramène à 1
    const sum = (g.L ? lay.leftW : 0) + (g.Cw ? centerW() : 0) + (g.R ? lay.rightW : 0) || 1, col = v => fr(v / sum);
    el.style.gridTemplateColumns = [g.L ? col(lay.leftW) : '0', g.hL ? HP + 'px' : '0', g.Cw ? col(centerW()) : '0',
      g.hR ? HP + 'px' : '0', g.R ? col(lay.rightW) : '0'].join(' ');
    el.style.gridTemplateRows = g.hB ? `${fr(1 - lay.bottomH)} ${HP}px ${fr(lay.bottomH)}` : 'minmax(0,1fr) 0 0';
    const place = (e, col, row) => { e.style.gridColumn = col; e.style.gridRow = row; };
    place(colEl('left'), '1', g.lf ? '1 / 4' : '1');
    place(colEl('right'), '5', g.rf ? '1 / 4' : '1');
    place(handle('hL'), '2', g.lf ? '1 / 4' : '1');
    place(handle('hR'), '4', g.rf ? '1 / 4' : '1');
    place(zoneEl('center'), '3', '1');
    // le bas va d'une colonne qui descend à l'autre ; toute la hauteur s'il n'y a rien au-dessus
    const span = `${g.lf ? 3 : 1} / ${g.rf ? 4 : 6}`;
    place(zoneEl('bottom'), span, g.topMid ? '3' : '1 / 4');
    place(handle('bottomH'), span, '2');
    colEl('left').hidden = !g.L;
    colEl('right').hidden = !g.R;
    zoneEl('center').hidden = !g.C;
    zoneEl('bottom').hidden = !g.B;
    handle('hL').hidden = !g.hL;
    handle('hR').hidden = !g.hR;
    handle('bottomH').hidden = !g.hB;
    // dans une colonne : haut et bas, ou une seule zone qui prend tout
    for (const c of ['left', 'right']) {
      const a = shownZone(c), b = shownZone(c + 'B'), h = lay[c + 'H'];
      zoneEl(c).style.flex = a && b ? `${h} 1 0` : '1 1 0';
      zoneEl(c + 'B').style.flex = a && b ? `${1 - h} 1 0` : '1 1 0';
      handle(c + 'H').hidden = !(a && b);
      const full = colEl(c).querySelector('.lay-full'), on = c === 'left' ? lay.leftFull : lay.rightFull;
      full.hidden = !g.B || dragging != null;
      full.classList.toggle('on', on);
      full.innerHTML = on ? ICON_SHORT : ICON_FULL;
      full.title = t(on ? 'lay.full.off' : 'lay.full.on');
      full.setAttribute('aria-pressed', on);
    }
  }

  function render() {
    for (const z of ZONES) {
      const ze = zoneEl(z), { panes, active } = lay[z];
      ze.hidden = !shownZone(z);
      ze.classList.toggle('lz-empty', !panes.length);
      ze.querySelector('.lz-tabs').replaceChildren(...panes.map(id => P.get(id).tab));
      // les corps ne bougent que s'ils changent de zone : déplacer un élément perd son défilement
      const bodyEl = ze.querySelector('.lz-body');
      for (const id of panes) {
        const x = P.get(id);
        if (x.body.parentNode !== bodyEl) bodyEl.append(x.body);
        x.body.hidden = id !== active;
        x.tab.classList.toggle('on', id === active);
        x.tab.setAttribute('aria-selected', id === active);
      }
    }
    applyGrid();
    syncShown();
  }

  // show / hide des panneaux, seulement quand ça change
  function syncShown() {
    for (const [id, x] of P) {
      const z = zoneOf(id), on = viewOn && !!z && lay[z].active === id;
      if (on === x.shown) continue;
      x.shown = on;
      (on ? x.ctl.show : x.ctl.hide)?.call(x.ctl);
    }
  }

  function relang() {
    for (const x of P.values()) { x.tab.textContent = x.p.title(); x.ctl.relang?.(); }
    el.querySelectorAll('.lz-drop').forEach(d => { d.textContent = t('lay.drop'); });
    el.querySelectorAll('.lh').forEach(h => { h.title = t('lay.handle'); });
    applyGrid();
    closeMenu();
  }

  const get = () => {
    const r = v => Math.round(v * 1000) / 1000;
    const out = { v: VERSION, leftW: r(lay.leftW), rightW: r(lay.rightW), bottomH: r(lay.bottomH), leftH: r(lay.leftH), rightH: r(lay.rightH),
      leftFull: lay.leftFull, rightFull: lay.rightFull };
    for (const z of ZONES) out[z] = { panes: [...lay[z].panes], active: lay[z].active };
    return out;
  };
  const changed = () => onChange?.(get());

  function activate(id) {
    const z = zoneOf(id);
    if (!z || lay[z].active === id) return;
    lay[z].active = id;
    render();
    changed();
  }

  // place id dans la zone z, à la position index (parmi les onglets de z, celui déplacé compris)
  function moveTo(id, z, index = Infinity) {
    const from = zoneOf(id), src = lay[from].panes, i = src.indexOf(id);
    src.splice(i, 1);
    if (from === z && i < index) index--;
    const dst = lay[z].panes;
    dst.splice(clamp(index, 0, dst.length), 0, id);
    lay[z].active = id;
    if (from !== z && lay[from].active === id) lay[from].active = src[Math.min(i, src.length - 1)] || '';
    render();
    changed();
  }

  function toggleFull(c) {
    const k = c === 'left' ? 'leftFull' : 'rightFull';
    lay[k] = !lay[k];
    applyGrid();
    changed();
  }

  function reset() {
    lay = normalize(null, defaults, ids);
    // les corps restent dans leur ancienne zone jusqu'au render, qui les déplace
    render();
    changed();
  }

  // ---------- glisser un onglet ----------
  function startDrag(id) {
    closeMenu();
    dragging = id;
    el.classList.add('dragging');
    P.get(id).tab.classList.add('lifted');
    render();
    const ghost = document.createElement('div');
    ghost.className = 'lz-ghost';
    ghost.textContent = P.get(id).p.title();
    document.body.append(ghost);
    const mark = document.createElement('i');
    mark.className = 'lz-mark';
    let target = null;

    function hit(x, y) {
      const ze = document.elementFromPoint(x, y)?.closest('.lz');
      if (!ze || !el.contains(ze)) return null;
      const z = ze.dataset.zone, bar = ze.querySelector('.lz-tabs'), tabs = [...bar.children].filter(c => c.classList.contains('lz-tab'));
      const br = bar.getBoundingClientRect();
      if (y > br.bottom || !tabs.length) return { z, ze, index: Infinity, bar: tabs.length ? null : bar, x: br.left + 4 };
      let index = tabs.length, mx = tabs.at(-1).getBoundingClientRect().right;
      for (let i = 0; i < tabs.length; i++) {
        const r = tabs[i].getBoundingClientRect();
        if (x < r.left + r.width / 2) { index = i; mx = r.left; break; }
      }
      return { z, ze, index, bar, x: mx };
    }
    return {
      move(x, y) {
        ghost.style.transform = `translate(${x + 12}px, ${y + 10}px)`;
        const h = hit(x, y);
        if (target?.ze !== h?.ze) { target?.ze.classList.remove('drop'); h?.ze.classList.add('drop'); }
        target = h;
        if (h?.bar) {
          if (mark.parentNode !== h.bar) h.bar.append(mark);
          mark.style.left = Math.round(h.x - h.bar.getBoundingClientRect().left + h.bar.scrollLeft - 1) + 'px';
        } else mark.remove();
      },
      end(drop) {
        ghost.remove();
        mark.remove();
        target?.ze.classList.remove('drop');
        el.classList.remove('dragging');
        P.get(id).tab.classList.remove('lifted');
        dragging = null;
        if (drop && target) moveTo(id, target.z, target.index);
        else render();
      },
    };
  }

  el.addEventListener('pointerdown', e => {
    const tab = e.target.closest('.lz-tab');
    if (!tab || e.button !== 0) return;
    const id = tab.dataset.pane, x0 = e.clientX, y0 = e.clientY;
    let drag = null;
    const move = ev => {
      if (!drag && Math.hypot(ev.clientX - x0, ev.clientY - y0) < DRAG_PX) return;
      drag ||= startDrag(id);
      drag.move(ev.clientX, ev.clientY);
    };
    const stop = drop => {
      removeEventListener('pointermove', move);
      removeEventListener('pointerup', up);
      removeEventListener('pointercancel', cancel);
      removeEventListener('keydown', key, true);
      if (!drag) return;
      justDragged = true;
      setTimeout(() => { justDragged = false; });
      drag.end(drop);
    };
    const up = () => stop(true), cancel = () => stop(false);
    const key = ev => { if (ev.key === 'Escape') { ev.stopPropagation(); stop(false); } };
    addEventListener('pointermove', move);
    addEventListener('pointerup', up);
    addEventListener('pointercancel', cancel);
    addEventListener('keydown', key, true);
  });
  el.addEventListener('click', e => {
    const full = e.target.closest('.lay-full');
    if (full) { toggleFull(full.dataset.full); return; }
    const tab = e.target.closest('.lz-tab');
    if (tab && !justDragged) activate(tab.dataset.pane);
  });
  // flèches gauche / droite entre les onglets d'une zone
  el.addEventListener('keydown', e => {
    const tab = e.target.closest('.lz-tab');
    if (!tab || (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight')) return;
    const panes = lay[zoneOf(tab.dataset.pane)].panes, i = panes.indexOf(tab.dataset.pane);
    const next = panes[(i + (e.key === 'ArrowRight' ? 1 : panes.length - 1)) % panes.length];
    activate(next);
    P.get(next).tab.focus();
    e.preventDefault();
  });

  // ---------- menu du clic droit ----------
  function closeMenu() {
    if (!menu) return;
    menu.remove();
    menu = null;
    removeEventListener('pointerdown', outside, true);
    removeEventListener('blur', closeMenu);
  }
  const outside = e => { if (!menu?.contains(e.target)) closeMenu(); };
  function openMenu(id, x, y) {
    closeMenu();
    const cur = zoneOf(id), col = COL[cur];
    const items = [
      ...ZONES.filter(z => z !== cur).map(z => [() => moveTo(id, z), t('lay.move.' + z)]),
      null,
    ];
    // colonne du panneau : jusqu'en bas ou non (seulement s'il y a une zone du bas)
    if (col && lay.bottom.panes.length) {
      const on = col === 'left' ? lay.leftFull : lay.rightFull;
      items.push([() => toggleFull(col), t('lay.full.' + col), on]);
    }
    items.push([reset, t('lay.reset')]);
    menu = document.createElement('div');
    menu.className = 'lz-menu';
    menu.setAttribute('role', 'menu');
    for (const it of items) {
      if (!it) { menu.append(document.createElement('hr')); continue; }
      const b = document.createElement('button');
      b.type = 'button';
      if (it.length > 2) {
        b.setAttribute('role', 'menuitemcheckbox');
        b.setAttribute('aria-checked', it[2]);
        b.className = 'lz-check';
        b.innerHTML = `<i>${it[2] ? '✓' : ''}</i>`;
        b.append(it[1]);
      } else {
        b.setAttribute('role', 'menuitem');
        b.textContent = it[1];
      }
      b.onclick = () => { closeMenu(); it[0](); };
      menu.append(b);
    }
    menu.addEventListener('keydown', e => {
      const bs = [...menu.querySelectorAll('button')], i = bs.indexOf(document.activeElement);
      if (e.key === 'Escape') { closeMenu(); P.get(id).tab.focus(); }
      else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') bs[(i + (e.key === 'ArrowDown' ? 1 : bs.length - 1)) % bs.length].focus();
      else return;
      e.preventDefault();
    });
    document.body.append(menu);
    const r = menu.getBoundingClientRect();
    menu.style.left = Math.min(x, innerWidth - r.width - 6) + 'px';
    menu.style.top = Math.min(y, innerHeight - r.height - 6) + 'px';
    menu.querySelector('button').focus();
    addEventListener('pointerdown', outside, true);
    addEventListener('blur', closeMenu);
  }
  el.addEventListener('contextmenu', e => {
    const tab = e.target.closest('.lz-tab');
    if (!tab) return;
    e.preventDefault();
    let { clientX: x, clientY: y } = e;
    if (!x && !y) { const r = tab.getBoundingClientRect(); x = r.left; y = r.bottom + 2; } // touche Menu du clavier
    openMenu(tab.dataset.pane, x, y);
  });

  // ---------- poignées ----------
  // Poignées verticales : hL entre la colonne de gauche et ce qui la suit (centre, ou colonne de droite
  // si le centre n'a pas de largeur), hR entre le centre et la colonne de droite. Les largeurs sont des
  // fr : la poignée répartit entre ses deux voisins la part qu'ils occupent ensemble.
  function setVertical(k, frac) {
    const g = geometry(), c = centerW();
    if (k === 'hL') {
      const T = (g.L ? lay.leftW : 0) + (g.Cw ? c : 0) + (g.R ? lay.rightW : 0);
      const want = frac * T;
      if (g.Cw) lay.leftW = clamp(want, MIN_COL, lay.leftW + c - MIN_CENTER);
      else { const S = lay.leftW + lay.rightW; lay.leftW = clamp(want, MIN_COL, S - MIN_COL); lay.rightW = S - lay.leftW; }
    } else {
      const T = (g.L ? lay.leftW : 0) + c + lay.rightW;
      lay.rightW = clamp((1 - frac) * T, MIN_COL, lay.rightW + c - MIN_CENTER);
    }
    applyGrid();
  }
  function setKey(k, v) { lay[k] = clamp(v, MIN, MAX); applyGrid(); }
  const defaultOf = k => normalize(null, defaults, ids)[k];

  el.querySelectorAll('.lh').forEach(h => {
    const k = h.dataset.h, vertical = k === 'hL' || k === 'hR';
    h.addEventListener('pointerdown', e => {
      if (e.button !== 0) return;
      e.preventDefault();
      h.setPointerCapture(e.pointerId);
      h.classList.add('on');
      // les fr se partagent la place moins celle des poignées
      const box = (k === 'leftH' || k === 'rightH' ? colEl(k.slice(0, -1)) : el).getBoundingClientRect();
      const nh = vertical ? [...el.querySelectorAll('.lh-v')].filter(x => !x.hidden).length * HP : HP;
      const move = ev => {
        if (vertical) setVertical(k, clamp((ev.clientX - box.left - (k === 'hL' ? HP / 2 : nh - HP / 2)) / (box.width - nh), 0, 1));
        else if (k === 'bottomH') setKey(k, (box.bottom - ev.clientY - HP / 2) / (box.height - HP));
        else setKey(k, (ev.clientY - box.top - HP / 2) / (box.height - HP));
      };
      const up = () => {
        h.removeEventListener('pointermove', move);
        h.removeEventListener('pointerup', up);
        h.removeEventListener('pointercancel', up);
        h.classList.remove('on');
        changed();
      };
      h.addEventListener('pointermove', move);
      h.addEventListener('pointerup', up);
      h.addEventListener('pointercancel', up);
    });
    h.addEventListener('dblclick', () => {
      if (k === 'hL') lay.leftW = defaultOf('leftW');
      else if (k === 'hR') lay.rightW = defaultOf('rightW');
      else lay[k] = defaultOf(k);
      if (lay.leftW + lay.rightW > 1 - MIN_CENTER) lay[k === 'hL' ? 'rightW' : 'leftW'] = 1 - MIN_CENTER - lay[k === 'hL' ? 'leftW' : 'rightW'];
      applyGrid();
      changed();
    });
    h.addEventListener('keydown', e => {
      const d = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -1, ArrowDown: 1 }[e.key];
      if (!d || vertical !== (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) return;
      e.preventDefault();
      if (k === 'hL') lay.leftW = clamp(lay.leftW + d * 0.02, MIN_COL, lay.leftW + centerW() - MIN_CENTER);
      else if (k === 'hR') lay.rightW = clamp(lay.rightW - d * 0.02, MIN_COL, lay.rightW + centerW() - MIN_CENTER);
      else setKey(k, lay[k] + (k === 'bottomH' ? -d : d) * 0.02);
      applyGrid();
      changed();
    });
  });

  relang();
  render();

  return {
    relang,
    reset,
    get,
    // l'onglet de l'appli qui contient la mise en page est affiché ou non
    setVisible(on) { if (viewOn !== on) { viewOn = on; if (!on) closeMenu(); syncShown(); } },
    // panneau à l'écran (onglet actif de sa zone, onglet de l'appli affiché)
    isShown: id => !!P.get(id)?.shown,
    // amène un panneau au premier plan de sa zone (sans le déplacer)
    show: id => activate(id),
  };
}
