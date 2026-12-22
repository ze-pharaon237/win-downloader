// Champs numériques : les flèches natives sont masquées (CSS) et remplacées par − et + aux couleurs du thème.
// Pas : attribut step (1 par défaut, 0.1 pour un ratio…). Clavier : ↑/↓ (Maj : ×10). Molette quand le champ a le focus. Valeur ramenée dans [min, max] en quittant le champ.
// Usage : enhanceNumbers(racine) après avoir créé des <input type="number">. Idempotent.
export function enhanceNumbers(root) {
  root.querySelectorAll('input[type=number]:not([data-step])').forEach(inp => {
    inp.dataset.step = '1';
    const wrap = document.createElement('span');
    wrap.className = 'stepper';
    inp.replaceWith(wrap);
    const minus = btn('−', -1), plus = btn('+', 1);
    wrap.append(minus, inp, plus);

    function btn(txt, dir) {
      const b = document.createElement('button');
      b.type = 'button'; b.className = 'st-b'; b.textContent = txt; b.tabIndex = -1;
      let rep = 0;
      const stop = () => { clearTimeout(rep); clearInterval(rep); };
      b.addEventListener('pointerdown', e => {
        e.preventDefault(); step(dir);
        rep = setTimeout(() => { rep = setInterval(() => step(dir), 70); }, 380); // maintien : défilement
      });
      b.addEventListener('pointerup', () => { stop(); commit(); });
      b.addEventListener('pointerleave', stop);
      return b;
    }
    const lim = () => [inp.min === '' ? -Infinity : +inp.min, inp.max === '' ? Infinity : +inp.max];
    const unit = +inp.step > 0 ? +inp.step : 1, dec = (String(unit).split('.')[1] || '').length;
    const snap = v => +(Math.round(v / unit) * unit).toFixed(dec);
    function step(dir, k = 1) {
      const [lo, hi] = lim(), v = Number.isFinite(+inp.value) && inp.value !== '' ? +inp.value : lo;
      inp.value = Math.min(hi, Math.max(lo, snap(v + dir * k * unit)));
      inp.dispatchEvent(new Event('input', { bubbles: true }));
      sync();
    }
    function commit() { inp.dispatchEvent(new Event('change', { bubbles: true })); }
    function sync() {
      const [lo, hi] = lim();
      minus.disabled = inp.disabled || +inp.value <= lo;
      plus.disabled = inp.disabled || +inp.value >= hi;
    }
    inp.addEventListener('keydown', e => {
      if (e.key !== 'ArrowUp' && e.key !== 'ArrowDown') return;
      e.preventDefault(); step(e.key === 'ArrowUp' ? 1 : -1, e.shiftKey ? 10 : 1); commit();
    });
    inp.addEventListener('wheel', e => {
      if (document.activeElement !== inp) return;
      e.preventDefault(); step(e.deltaY < 0 ? 1 : -1); commit();
    }, { passive: false });
    inp.addEventListener('blur', () => {
      const [lo, hi] = lim();
      if (inp.value === '') return;
      const v = Math.min(hi, Math.max(lo, snap(+inp.value)));
      if (String(v) !== inp.value) { inp.value = v; commit(); }
      sync();
    });
    inp.addEventListener('input', sync);
    sync();
  });
}
