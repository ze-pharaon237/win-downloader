// Écran « Réglages », en onglets. Chaque changement est enregistré tout de suite par le backend
// (settings.json, à côté de l'exe) ; l'événement « settings:changed » met ensuite toute l'interface à jour.
// Une valeur refusée (dossier impossible à créer, port occupé…) affiche l'erreur et ne change rien.
//
// Les champs sont décrits par leur chemin dans settings.json (data-path) : un seul câblage générique
// pour l'enregistrement, le bouton « Par défaut » et le badge « forcé » (valeur imposée par config.ini).
// Tous les textes passent par t() (frontend/src/i18n) : clés « s.… ».
import { toast } from '../core/toast.js';
import { VISUALIZERS } from '../visualizers/index.js';
import { THEMES, customFrom } from '../core/theme.js';
import { esc, fmtPct } from '../core/util.js';
import { enhanceNumbers } from '../core/stepper.js';
import { t, tx, LANGS, resolveLang } from '../i18n/index.js';

const BASE_COLORS = ['bg', 'accent', 'ok', 'err'];
const NOTIFY = ['done', 'error', 'linkDead', 'exists', 'missing', 'doubtful', 'queueDone', 'apiError'];
const KIB = [64, 128, 256, 512, 1024, 2048, 4096];
const MIB = [64, 128, 256, 512, 1024, 2048];
const kib = v => v >= 1024 ? v / 1024 + ' ' + t('u.MiB') : v + ' ' + t('u.KiB');
const mib = v => v >= 1024 ? v / 1024 + ' ' + t('u.GiB') : v + ' ' + t('u.MiB');

const get = (o, p) => p.split('.').reduce((a, k) => a?.[k], o);
const set = (o, p, v) => { const k = p.split('.'), last = k.pop(); k.reduce((a, x) => a[x], o)[last] = v; };

export function createSettingsView(el, { api, info, settings, preview, getTheme }) {
  let cur = settings, inf = info, showToken = false, defaults = null, defaultsErr = '', tab = 'theme';
  api.settings.defaults().then(d => { defaults = d; render(cur); })
    .catch(e => { defaultsErr = String(e?.message || e); render(cur); });

  async function save(mutate) {
    const s = structuredClone(cur);
    mutate(s);
    try { el.querySelector('#setErr').textContent = ''; await api.settings.update(s); }
    catch (e) { el.querySelector('#setErr').textContent = String(e?.message || e); render(cur); }
  }

  // ---------- briques ----------
  const forced = p => (inf.forced || []).includes(p)
    ? `<span class="forced" title="${esc(t('s.forced.tip'))}">${t('s.forced')}</span>` : '';
  const reset = p => {
    if (!defaults) return '';
    const v = get(defaults, p), same = v === get(cur, p), shown = esc(String(v) || t('s.empty'));
    return `<button class="btn ghost sm" data-reset="${p}" ${same ? 'disabled' : ''} title="${esc(t(same ? 's.reset.same' : 's.reset.to'))}${shown}">${t('s.reset')}</button>`;
  };
  // libellé et explication d'un champ : clés « <k> » et « <k>.sub »
  const row = (p, k, ctl) => `<div class="frow"><div class="fl"><b>${t(k)}${forced(p)}</b><small>${t(k + '.sub')}</small></div>
    <div class="fc">${ctl}${reset(p)}</div></div>`;
  const pathRow = (p, k, kind, ph = '') => row(p, k,
    `<input class="path" data-path="${p}" data-type="str" value="${esc(get(cur, p))}" spellcheck="false" placeholder="${esc(ph)}">
     <button class="btn" data-pick="${p}" data-kind="${kind}">${t('s.browse')}</button>`);
  const numRow = (p, k, min, max, unit = '') => row(p, k,
    `<input class="num" type="number" data-path="${p}" data-type="num" value="${get(cur, p)}" min="${min}" max="${max}"><span class="range">${unit ? unit + ' · ' : ''}${t('s.range', { min, max })}</span>`);
  const selRow = (p, k, opts, type = 'num', extra = '') => row(p, k,
    `<select class="sel" data-path="${p}" data-type="${type}">${opts.map(([v, l]) => `<option value="${v}" ${String(v) === String(get(cur, p)) ? 'selected' : ''}>${l}</option>`).join('')}</select>${extra}`);
  const toggle = (p, k, subP) => `<label class="toggle"><input type="checkbox" data-path="${p}" data-type="bool" ${get(cur, p) ? 'checked' : ''}><span class="tg"></span>
    <span><b>${t(k)}${forced(p)}</b><br><small>${t(k + '.sub', subP)}</small></span></label>`;
  const levels = ks => ks.map(k => [k, t('level.' + k + '.long')]);

  const TABS = () => ['theme', 'viz', 'display', 'downloads', 'system', 'journal', 'notify', 'api', ...(inf.devTab ? ['dev'] : []), 'about'];

  // Transparence : indépendante du thème choisi.
  const EFFECTS = ['acrylic', 'mica', 'tabbed', 'clear'];
  function glassPane() {
    const g = cur.ui.glass, mat = inf.backdrop;
    return `<h3>${t('s.glass')}</h3>
      <p class="hint">${t('s.glass.hint')}${mat ? '' : ` <b>${t('s.glass.noBackdrop')}</b>`}</p>
      <div class="stack">
        ${toggle('ui.glass.enabled', 's.glass.enabled')}
      </div>
      <div class="glass-opts ${g.enabled ? '' : 'off'}">
        <div class="effects">${EFFECTS.map(id => {
          const dis = !mat && id !== 'clear';
          return `<button class="ecard ${g.effect === id ? 'on' : ''}" data-effect="${id}" ${dis || !g.enabled ? 'disabled' : ''}>
            <i class="ev ev-${id}"></i><b>${t('s.fx.' + id)}</b><span>${t('s.fx.' + id + '.sub')}</span></button>`;
        }).join('')}</div>
        <div class="form">
          ${row('ui.glass.opacity', 's.glass.opacity',
            `<input type="range" class="rng" data-path="ui.glass.opacity" data-type="num" min="10" max="100" step="1" value="${g.opacity}" ${g.enabled ? '' : 'disabled'}><span class="range" id="opVal">${fmtPct(g.opacity)}</span>`)}
        </div>
        <div class="stack">
          ${toggle('ui.glass.panels', 's.glass.panels')}
          ${toggle('ui.glass.grain', 's.glass.grain')}
          ${toggle('ui.glass.rim', 's.glass.rim')}
        </div>
      </div>`;
  }

  // ---------- onglets ----------
  const PANES = {
    theme() {
      const u = cur.ui;
      return `<h2>${t('s.tab.theme')}</h2>
        <div class="themes">${THEMES.map(th => `
          <button class="tcard ${u.theme === th.id ? 'on' : ''}" data-theme="${th.id}">
            <div class="sw" style="background:${th.bg}">${th.palette.slice(0, 8).map(c => `<i style="background:${c}"></i>`).join('')}</div>
            <b>${esc(tx(th.label))}</b><span>${esc(tx(th.hint))}</span>
          </button>`).join('')}
          <button class="tcard ${u.theme === 'custom' ? 'on' : ''}" data-theme="custom">
            <div class="sw" style="background:${u.custom.bg}">${u.custom.palette.slice(0, 8).map(c => `<i style="background:${c}"></i>`).join('')}</div>
            <b>${t('s.custom')}</b><span>${t('s.custom.sub')}</span>
          </button></div>
        ${u.theme === 'custom' ? `
        <div class="custom">
          <div class="cbase">${BASE_COLORS.map(k => `<label class="cpick"><input type="color" data-ck="${k}" value="${u.custom[k]}"><span>${t('s.color.' + k)}</span></label>`).join('')}</div>
          <div class="clabel">${t('s.custom.conn')}</div>
          <div class="cpal">${u.custom.palette.map((c, i) => `<label class="cpick sm" title="${esc(t('s.custom.connN', { n: i + 1 }))}"><input type="color" data-ci="${i}" value="${c}"><span>${i + 1}</span></label>`).join('')}</div>
          <div class="cfrom">${t('s.custom.from')} ${THEMES.map(th => `<button class="btn sm" data-from="${th.id}">${esc(tx(th.label))}</button>`).join('')}</div>
        </div>` : ''}
        ${glassPane()}`;
    },
    viz() {
      return `<h2>${t('s.tab.viz')}</h2>
        <div class="cards">${VISUALIZERS.map(v => `
          <button class="vcard ${cur.ui.visualizer === v.id ? 'on' : ''}" data-viz="${v.id}">
            <div class="pv">${v.preview ? v.preview(getTheme?.()) : ''}</div>
            <b>${esc(tx(v.label))}</b><span>${esc(tx(v.description))}</span>
          </button>`).join('')}</div>`;
    },
    display() {
      return `<h2>${t('s.tab.display')}</h2>
        <div class="form">
          ${selRow('ui.lang', 's.lang', [['auto', esc(t('s.lang.auto', { name: resolveLang('auto').label }))], ...LANGS.map(l => [l.id, esc(l.label)])], 'str')}
        </div>
        <div class="stack">
          ${toggle('ui.connPanel', 's.connPanel')}
          ${toggle('journal.enabled', 's.journalPanel')}
          ${toggle('ui.reduceMotion', 's.reduceMotion')}
        </div>
        <p class="hint">${t('s.display.hint')}</p>`;
    },
    downloads() {
      const d = cur.downloads, mem = d.bufferKiB * d.connections * d.maxActive;
      return `<h2>${t('s.tab.downloads')}</h2>
        <div class="form">
          ${pathRow('downloads.dir', 's.dl.dir', 'dir')}
          ${pathRow('downloads.tempDir', 's.dl.temp', 'dir', t('s.dl.temp.ph'))}
          ${numRow('downloads.maxActive', 's.dl.maxActive', 1, 16)}
          ${numRow('downloads.connections', 's.dl.connections', 1, 32)}
          ${numRow('downloads.parts', 's.dl.parts', 1, 256)}
          ${pathRow('downloads.stateFile', 's.dl.state', 'json')}
          ${selRow('downloads.checkEverySec', 's.dl.check',
            [[0, t('s.every.never')], [30, t('s.every.30s')], [60, t('s.every.1m')], [300, t('s.every.5m')], [600, t('s.every.10m')]])}
        </div>
        <h3>${t('s.disk')}</h3>
        <div class="form">
          ${selRow('downloads.bufferKiB', 's.dl.buffer', KIB.map(v => [v, kib(v)]), 'num',
            `<span class="range">${t('s.dl.buffer.mem', { v: mib(Math.max(1, Math.round(mem / 1024))) })}</span>`)}
          ${selRow('downloads.syncMiB', 's.dl.sync', MIB.map(v => [v, mib(v)]))}
          ${numRow('downloads.syncDelaySec', 's.dl.syncDelay', 1, 60, 's')}
        </div>
        <h3>${t('s.limit')}</h3>
        <p class="hint">${t('s.limit.hint')}</p>
        <div class="stack">${toggle('downloads.limitOn', 's.dl.limitOn')}</div>
        <div class="form">${numRow('downloads.limitMBps', 's.dl.limit', 1, 10000, t('u.MBps'))}</div>
        <h3>${t('s.net')}</h3>
        <div class="form">
          ${row('downloads.userAgent', 's.dl.ua', `<input class="path mono" data-path="downloads.userAgent" data-type="str" value="${esc(cur.downloads.userAgent || '')}" spellcheck="false">`)}
        </div>`;
    },
    system() {
      const sy = cur.system, off = c => c ? '' : ' off';
      return `<h2>${t('s.tab.system')}</h2>
        <h3>${t('s.sys.tray')}</h3>
        ${inf.tray ? '' : `<p class="hint">${t('s.sys.noTray')}</p>`}
        <div class="stack">
          ${toggle('system.tray', 's.sys.trayOn')}
          <div class="sub-opts${off(sy.tray)}">
            ${toggle('system.closeToTray', 's.sys.closeToTray')}
            ${toggle('system.minimizeToTray', 's.sys.minToTray')}
          </div>
        </div>
        <h3>${t('s.sys.start')}</h3>
        <div class="stack">
          ${toggle('system.autostart', 's.sys.autostart')}
          <div class="sub-opts${off(sy.autostart)}">${toggle('system.startHidden', 's.sys.startHidden')}</div>
          ${toggle('system.resumeOnStart', 's.sys.resume')}
        </div>
        <h3>${t('s.sys.power')}</h3>
        <div class="stack">
          ${toggle('system.preventSleep', 's.sys.sleep')}
          <div class="sub-opts${off(sy.preventSleep)}">${toggle('system.keepScreenOn', 's.sys.screen')}</div>
        </div>`;
    },
    journal() {
      return `<h2>${t('s.tab.journal')}</h2>
        <div class="stack">${toggle('journal.enabled', 's.journal.enabled')}</div>
        <div class="form">
          ${selRow('journal.level', 's.journal.level', levels(['error', 'warn', 'info', 'debug']), 'str')}
          ${pathRow('journal.dir', 's.journal.dir', 'dir')}
        </div>`;
    },
    notify() {
      const ev = cur.notify.events;
      return `<h2>${t('s.tab.notify')}</h2>
        <table class="ntable"><thead><tr><th>${t('s.n.event')}</th><th>${t('s.n.app')}</th><th>${t('s.n.system')}</th></tr></thead><tbody>
          ${NOTIFY.map(k => `<tr><td>${t('s.n.' + k)}${forced('notify.events.' + k + '.app') || forced('notify.events.' + k + '.system')}</td>
            <td><label class="cb"><input type="checkbox" data-path="notify.events.${k}.app" data-type="bool" ${ev[k]?.app ? 'checked' : ''}><span></span></label></td>
            <td><label class="cb"><input type="checkbox" data-path="notify.events.${k}.system" data-type="bool" ${ev[k]?.system ? 'checked' : ''}><span></span></label></td></tr>`).join('')}
        </tbody></table>
        <div class="form">
          ${numRow('notify.durationSec', 's.n.duration', 2, 60, 's')}
        </div>
        <h3>${t('s.n.windows')}</h3>
        <p class="hint">${t('s.n.windows.hint')}</p>
        <div class="acts-row"><button class="btn" data-act="cleanup">${t('s.n.cleanup')}</button><span class="hint" id="cleanupMsg"></span></div>`;
    },
    api() {
      const a = cur.api, st = inf.api || {};
      const live = st.addr || a.addr, all = /^(0\.0\.0\.0|\[::\]|):/.test(live);
      const apiURL = `http://${live.replace(/^(0\.0\.0\.0|\[::\]|)(?=:)/, '127.0.0.1')}`;
      return `<h2>${t('s.tab.api')}</h2>
        <div class="stack">
          ${toggle('api.enabled', 's.api.enabled', { status: st.running ? t(all ? 's.api.listeningAll' : 's.api.listening', { url: `<span class="mono">${esc(apiURL)}</span>`, addr: `<span class="mono">${esc(live)}</span>` }) : st.error ? `<span class="bad">${esc(st.error)}</span>` : t('s.api.off') })}
        </div>
        <div class="form">
          ${row('api.addr', 's.api.addr', `<input class="path mono" data-path="api.addr" data-type="str" value="${esc(a.addr)}" spellcheck="false">`)}
          <div class="frow"><div class="fl"><b>${t('s.api.token')}${forced('api.token')}</b><small>${t('s.api.token.sub')}</small></div>
            <div class="fc"><input class="path mono" data-path="api.token" data-type="str" type="${showToken ? 'text' : 'password'}" value="${esc(a.token)}" spellcheck="false">
              <button class="btn" data-tok="show">${t(showToken ? 's.api.hide' : 's.api.show')}</button><button class="btn" data-tok="copy">${t('common.copy')}</button><button class="btn" data-tok="new">${t('s.api.regen')}</button></div></div>
        </div>
        <div class="stack">
          ${toggle('api.docs', 's.api.docs', { link: st.running && a.docs ? ` <a href="#" data-open="${esc(apiURL)}/docs">${t('s.api.openDocs')}</a>` : '' })}
        </div>`;
    },
    dev() {
      return `<h2>Dev</h2>
        <p class="hint">${t('s.dev.hint')}</p>
        <div class="stack">
          ${toggle('dev.testFile', 's.dev.testFile')}
        </div>
        <h3>${t('s.dev.log')}</h3>
        <div class="form">
          ${pathRow('dev.logFile', 's.dev.logFile', 'log')}
          ${selRow('dev.logLevel', 's.dev.logLevel', levels(['error', 'warn', 'info', 'debug', 'trace']), 'str')}
        </div>`;
    },
    about() {
      return `<h2>${t('s.tab.about')}</h2>
        <dl class="about">
          <dt>${t('s.about.app')}</dt><dd>NgBlays - Downloader</dd>
          <dt>${t('s.about.version')}</dt><dd>${esc(inf.version)}${api.mock ? ' ' + t('s.about.mock') : ''}</dd>
          <dt>${t('s.about.dir')}</dt><dd><span class="mono">${esc(inf.appDir || '')}</span> <button class="btn" data-act="appdir">${t('s.about.open')}</button></dd>
          <dt>${t('s.about.settings')}</dt><dd class="mono">${esc(inf.settingsPath || '')}</dd>
          <dt>${t('s.about.deploy')}</dt><dd class="mono">${esc(inf.configPath || '')}</dd>
          <dt>${t('s.about.forced')}</dt><dd class="mono">${(inf.forced || []).length ? (inf.forced || []).map(esc).join(', ') : t('s.about.none')}</dd>
        </dl>`;
    },
  };

  function render(s) {
    cur = s;
    if (!TABS().includes(tab)) tab = 'theme';
    const scroll = el.querySelector('.set-body')?.scrollTop || 0;
    el.innerHTML = `
      <div class="set">
        <nav class="set-nav">${TABS().map(id => `<button data-tab-s="${id}" class="${id === tab ? 'on' : ''}">${id === 'dev' ? 'Dev' : t('s.tab.' + id)}</button>`).join('')}</nav>
        <div class="set-body"><div class="set-wrap">
          <div class="form-err set-err" id="setErr">${defaultsErr ? esc(t('s.defaultsErr', { e: defaultsErr })) : ''}</div>
          ${PANES[tab]()}
        </div></div>
      </div>`;
    el.querySelector('.set-body').scrollTop = scroll;
    enhanceNumbers(el);
    wire();
  }

  function wire() {
    const q = s => el.querySelector(s), qa = s => el.querySelectorAll(s);
    qa('[data-tab-s]').forEach(b => b.onclick = () => { tab = b.dataset.tabS; render(cur); el.querySelector('.set-body').scrollTop = 0; });

    // champs génériques
    qa('[data-path]').forEach(i => i.onchange = () => {
      const p = i.dataset.path, ty = i.dataset.type;
      const v = ty === 'bool' ? i.checked : ty === 'num' ? (parseInt(i.value, 10) || 0) : i.value.trim();
      save(s => set(s, p, v));
    });
    qa('[data-reset]').forEach(b => b.onclick = () => save(s => set(s, b.dataset.reset, get(defaults, b.dataset.reset))));
    qa('[data-pick]').forEach(b => b.onclick = async () => {
      const p = b.dataset.pick, k = b.dataset.kind, v = get(cur, p);
      try {
        const r = k === 'dir' ? await api.pickFolder(t('s.pickDir'), v || cur.downloads.dir) : await api.pickFile(t('s.pickFile'), v, k);
        if (r) save(s => set(s, p, r));
      } catch (e) { q('#setErr').textContent = String(e?.message || e); }
    });

    // thème et visualiseur
    qa('[data-viz]').forEach(b => b.onclick = () => save(s => { s.ui.visualizer = b.dataset.viz; }));
    qa('[data-theme]').forEach(b => b.onclick = () => save(s => { s.ui.theme = b.dataset.theme; }));
    qa('[data-from]').forEach(b => b.onclick = () => save(s => { s.ui.custom = customFrom(b.dataset.from); }));
    // transparence : effet, et aperçu en direct de l'opacité pendant le glissement
    qa('[data-effect]').forEach(b => b.onclick = () => save(s => { s.ui.glass.effect = b.dataset.effect; }));
    const op = q('.rng[data-path="ui.glass.opacity"]');
    if (op) op.oninput = () => {
      q('#opVal').textContent = fmtPct(op.value);
      preview?.({ ...cur.ui, glass: { ...cur.ui.glass, opacity: +op.value } });
    };
    // couleurs : aperçu en direct pendant le choix, enregistrement à la fermeture du sélecteur
    const customNow = () => {
      const c = structuredClone(cur.ui.custom);
      qa('[data-ck]').forEach(i => { c[i.dataset.ck] = i.value; });
      qa('[data-ci]').forEach(i => { c.palette[+i.dataset.ci] = i.value; });
      return c;
    };
    qa('[data-ck],[data-ci]').forEach(i => {
      i.oninput = () => preview?.({ ...cur.ui, custom: customNow() });
      i.onchange = () => save(s => { s.ui.custom = customNow(); });
    });

    // API
    qa('[data-tok]').forEach(b => b.onclick = async () => {
      const k = b.dataset.tok;
      if (k === 'show') { showToken = !showToken; render(cur); }
      else if (k === 'copy') { await api.copy(cur.api.token); b.textContent = t('common.copied'); setTimeout(() => { b.textContent = t('common.copy'); }, 1200); }
      else { const tok = await api.settings.newToken(); save(s => { s.api.token = tok; }); }
    });
    qa('[data-open]').forEach(a => a.onclick = e => { e.preventDefault(); api.openURL(a.dataset.open); });

    const ad = q('[data-act=appdir]');
    if (ad) ad.onclick = () => api.win.openAppDir().catch(e => toast({ level: 'error', title: t('s.about.dir'), body: String(e?.message || e) }));

    // notifications Windows
    const c = q('[data-act=cleanup]');
    if (c) c.onclick = async () => {
      const m = q('#cleanupMsg');
      try {
        const n = await api.cleanupNotifications();
        m.textContent = n ? t('s.n.cleaned', { n }) : t('s.n.nothing');
      } catch (e) { m.textContent = String(e?.message || e); }
    };
  }

  render(settings);
  return { render, setInfo(i) { inf = i; render(cur); } };
}
