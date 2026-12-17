// Langues de l'interface. Ajouter une langue = un fichier dans ce dossier (copie de en.js, traduite)
// + une ligne d'import ici (voir docs/langues.md). Rien à changer côté Go.
//
// Une clé absente de la langue choisie retombe sur le français (langue de référence, complète),
// puis sur la clé elle-même : une traduction incomplète reste utilisable.
//
// Les visualiseurs et les thèmes apportent leurs propres textes (champ `strings` du module, et
// label / description / hint sous la forme { fr: '…', en: '…' }) : ils restent autonomes.
import fr from './fr.js';
import en from './en.js';

export const LANGS = [fr, en];
const REF = fr;

let cur = REF;
const extra = {}; // textes apportés par les visualiseurs et les thèmes : { fr: {clé: texte}, en: {…} }

// 'auto' : langue de Windows (celle de WebView2), sinon la langue de référence.
export function resolveLang(id) {
  if (id && id !== 'auto') return LANGS.find(l => l.id === id) || REF;
  const want = (navigator.languages || [navigator.language || '']).map(x => String(x).toLowerCase());
  for (const w of want) {
    const l = LANGS.find(l => l.id === w) || LANGS.find(l => l.id === w.split('-')[0]);
    if (l) return l;
  }
  return REF;
}

// Renvoie true si la langue effective a changé.
export function setLang(id) {
  const next = resolveLang(id);
  const changed = next !== cur;
  cur = next;
  document.documentElement.lang = cur.id;
  return changed;
}

export const lang = () => cur;
export const locale = () => cur.locale || cur.id;

// t('clé', { n: 3 }) : texte simple avec {paramètres}, ou fonction (pluriels, accords) appelée avec les paramètres.
export function t(key, p = {}) {
  const v = cur.strings[key] ?? extra[cur.id]?.[key] ?? REF.strings[key] ?? extra[REF.id]?.[key];
  if (v === undefined) return key;
  if (typeof v === 'function') return v(p);
  return v.replace(/\{(\w+)\}/g, (m, k) => (p[k] ?? m));
}

// Textes d'un module (visualiseur, thème) : { fr: {…}, en: {…} }, fusionnés une fois au chargement.
export function addStrings(table) {
  for (const [id, strings] of Object.entries(table || {})) extra[id] = { ...extra[id], ...strings };
}

// Champ traduisible d'un module : chaîne simple (une seule langue) ou { fr, en, … }.
export function tx(v) {
  if (v == null || typeof v === 'string') return v ?? '';
  return v[cur.id] ?? v[REF.id] ?? Object.values(v)[0] ?? '';
}

// Textes statiques du HTML : data-i18n (contenu), data-i18n-title, data-i18n-ph (placeholder), data-i18n-aria.
export function translateDom(root = document) {
  root.querySelectorAll('[data-i18n]').forEach(e => { e.textContent = t(e.dataset.i18n); });
  root.querySelectorAll('[data-i18n-title]').forEach(e => { e.title = t(e.dataset.i18nTitle); delete e.dataset.tip; });
  root.querySelectorAll('[data-i18n-ph]').forEach(e => { e.placeholder = t(e.dataset.i18nPh); });
  root.querySelectorAll('[data-i18n-aria]').forEach(e => { e.setAttribute('aria-label', t(e.dataset.i18nAria)); });
}
