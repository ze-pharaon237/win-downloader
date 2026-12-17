// Icônes de fichier : d'abord une icône par catégorie (SVG, immédiate, aussi hors Windows), remplacée
// dès que Windows fournit la sienne : icône du type tant que le fichier n'est pas terminé, puis icône
// propre au fichier, et miniature du contenu dans le panneau Détails quand elle existe.
// Les réponses sont mises en cache ici (et côté Go) : une seule demande par extension ou par fichier.
import { esc } from './util.js';

const CATS = [
  ['archive', 0, 'zip rar 7z tar gz tgz bz2 xz zst cab lz lzma'],
  ['video', 2, 'mp4 mkv avi mov webm wmv flv m4v ts m2ts mpg mpeg'],
  ['audio', 5, 'mp3 flac wav ogg opus m4a aac wma aiff'],
  ['image', 3, 'jpg jpeg png gif webp bmp tif tiff heic avif svg ico psd raw'],
  ['doc', 1, 'pdf doc docx odt rtf txt md epub xls xlsx ods csv ppt pptx odp'],
  ['exe', 6, 'exe msi msix appx appxbundle bat cmd ps1 com scr'],
  ['disk', 4, 'iso img vhd vhdx vmdk dmg bin cue'],
  ['code', 7, 'js json xml html css py go rs java c cpp h sh yaml yml toml sql'],
];
const byExt = new Map(CATS.flatMap(([cat, c, exts]) => exts.split(' ').map(e => [e, { cat, c }])));

export const extOf = name => (/\.([a-z0-9]{1,10})$/i.exec(name || '') || [])[1]?.toLowerCase() || '';

// SVG : une feuille au coin plié, teintée d'une couleur de la palette selon la catégorie, avec l'extension.
export function catIcon(name) {
  const ext = extOf(name), k = byExt.get(ext), col = k ? `var(--c${k.c})` : 'var(--mut)';
  const label = esc(ext.slice(0, 4).toUpperCase());
  return `<svg class="fi-svg" viewBox="0 0 32 32" style="color:${col}">
    <path d="M8 3h11l7 7v17a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z" fill="currentColor" fill-opacity=".14" stroke="currentColor" stroke-width="1.4"/>
    <path d="M19 3v5a2 2 0 0 0 2 2h5" fill="none" stroke="currentColor" stroke-width="1.4"/>
    ${label ? `<text x="16" y="23.5" text-anchor="middle" font-size="${label.length > 3 ? 6 : 7}" font-weight="700" fill="currentColor" font-family="var(--ui)">${label}</text>` : ''}
  </svg>`;
}

const cache = new Map(); // clé → Promise<string>
function once(key, get) {
  if (!cache.has(key)) {
    if (cache.size > 1500) cache.clear();
    cache.set(key, Promise.resolve().then(get).catch(() => ''));
  }
  return cache.get(key);
}

// Icône Windows pour un téléchargement : celle du fichier s'il est terminé et présent, sinon celle du type.
// Renvoie { key, url } ; url = '' si Windows n'a rien fourni.
export function iconKey(d) {
  return d.state === 'done' && !d.missing && d.path ? 'f:' + d.path : 'e:' + (extOf(d.name) || '-');
}
export async function iconUrl(api, d) {
  const key = iconKey(d);
  let url = '';
  if (key.startsWith('f:')) url = await once(key, () => api.icons.file(d.path));
  if (!url) url = await once('e:' + (extOf(d.name) || '-'), () => api.icons.ext(d.name || ''));
  return { key, url };
}
// Miniature du contenu (images, vidéos, PDF…), seulement pour un fichier terminé et présent.
export function thumbUrl(api, d) {
  if (d.state !== 'done' || d.missing || !d.path) return Promise.resolve('');
  return once('t:' + d.path, () => api.icons.thumb(d.path));
}
// Oublie les images d'un fichier (supprimé, remplacé) : elles seront redemandées.
export function forget(path) { cache.delete('f:' + path); cache.delete('t:' + path); }
