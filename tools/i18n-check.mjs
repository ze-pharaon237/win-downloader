// Contrôle des langues : mêmes clés dans chaque fichier de frontend/src/i18n, et toute clé écrite
// en dur dans le code (t('clé'), data-i18n="clé") existe en français. Les clés construites
// dynamiquement (t('s.fx.' + id)…) ne sont pas vues : elles retombent sur la clé si elles manquent.
// Lancement (aucune installation) : make i18n-check
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';

const root = new URL('../frontend/', import.meta.url).pathname;
const { LANGS } = await import(join(root, 'src/i18n/index.js')).catch(async () => {
  // index.js lit navigator/document seulement à l'appel : on importe les fichiers de langue un par un
  const dir = join(root, 'src/i18n');
  const files = readdirSync(dir).filter(f => f.endsWith('.js') && f !== 'index.js');
  return { LANGS: await Promise.all(files.map(async f => (await import(join(dir, f))).default)) };
});
const ref = LANGS.find(l => l.id === 'fr') || LANGS[0];
const refKeys = new Set(Object.keys(ref.strings));
let bad = 0;
for (const l of LANGS) {
  if (l === ref) continue;
  const k = new Set(Object.keys(l.strings));
  const miss = [...refKeys].filter(x => !k.has(x)), extra = [...k].filter(x => !refKeys.has(x));
  if (miss.length) { bad++; console.log(`${l.id} : ${miss.length} clé(s) manquante(s) (affichées en ${ref.id}) :`, miss.join(', ')); }
  if (extra.length) { bad++; console.log(`${l.id} : ${extra.length} clé(s) inconnue(s) de ${ref.id} :`, extra.join(', ')); }
}
const files = [];
const walk = d => readdirSync(d).forEach(f => { const p = join(d, f); statSync(p).isDirectory() ? walk(p) : /\.(js|html)$/.test(p) && files.push(p); });
walk(join(root, 'src')); files.push(join(root, 'index.html'));
const vizKeys = new Set();
for (const f of files) for (const m of readFileSync(f, 'utf8').matchAll(/'(viz\.[\w.]+)':/g)) vizKeys.add(m[1]);
for (const f of files) {
  if (f.includes('/i18n/')) continue;
  const src = readFileSync(f, 'utf8');
  const used = [...src.matchAll(/\bt\('([\w.]+)'/g), ...src.matchAll(/data-i18n(?:-title|-ph|-aria)?="([^"]+)"/g)].map(m => m[1]);
  const miss = [...new Set(used)].filter(k => !k.endsWith('.') && !refKeys.has(k) && !vizKeys.has(k)); // « préfixe. » + variable : dynamique
  if (miss.length) { bad++; console.log(`${f.slice(root.length)} : clé(s) absente(s) de ${ref.id} :`, miss.join(', ')); }
}
console.log(bad ? `${bad} problème(s).` : `OK : ${LANGS.map(l => l.id).join(', ')} · ${refKeys.size} clés.`);
process.exit(bad ? 1 : 0);
