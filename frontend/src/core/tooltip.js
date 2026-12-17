// Infobulles aux couleurs du thème, pour toute l'appli.
// Un seul élément réutilisé et un seul écouteur délégué : aucun coût tant que la souris ne s'arrête pas
// sur un élément. Les attributs title existants sont repris automatiquement (au survol, title → data-tip),
// ce qui évite l'infobulle native de Windows ; le code continue d'écrire title normalement.
const DELAY = 450;

export function installTooltips() {
  const tip = document.createElement('div');
  tip.className = 'tip';
  document.body.append(tip);
  let target = null, timer = 0;

  const hide = () => { clearTimeout(timer); timer = 0; target = null; tip.classList.remove('on'); };
  function show() {
    if (!target?.isConnected) return hide();
    tip.textContent = target.dataset.tip;
    tip.classList.add('on');
    const r = target.getBoundingClientRect(), t = tip.getBoundingClientRect();
    let x = r.left + r.width / 2 - t.width / 2, y = r.bottom + 8;
    if (y + t.height > innerHeight - 6) y = r.top - t.height - 8;
    x = Math.max(6, Math.min(innerWidth - t.width - 6, x));
    tip.style.transform = `translate(${Math.round(x)}px,${Math.round(y)}px)`;
  }

  document.addEventListener('mouseover', e => {
    const el = e.target.closest?.('[title],[data-tip]');
    if (el?.hasAttribute('title')) { const t = el.getAttribute('title'); el.removeAttribute('title'); if (t) el.dataset.tip = t; }
    if (el === target) return;
    hide();
    if (el?.dataset.tip) { target = el; timer = setTimeout(show, DELAY); }
  });
  document.addEventListener('mousedown', hide, true);
  document.addEventListener('wheel', hide, { passive: true, capture: true });
  addEventListener('blur', hide);
}
