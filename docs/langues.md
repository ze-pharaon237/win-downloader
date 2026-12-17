# Langues

L'interface existe en **français** (langue de référence, complète) et en **anglais**. La langue se choisit dans Réglages → Affichage (`ui.lang` dans `settings.json`) : `auto` suit la langue de Windows, sinon l'identifiant d'un fichier de langue (`fr`, `en`). Le changement s'applique tout de suite.

Seule l'interface est traduite. Les messages produits par le moteur Go (erreurs, journal des téléchargements, notifications Windows, journal technique) restent en français.

## Ajouter une langue

1. Copier `frontend/src/i18n/en.js` en `frontend/src/i18n/<id>.js` (`de.js`, `es.js`…).
2. Changer `id` (minuscules, celui de `navigator.language` sans la région : `de`), `label` (nom de la langue **dans cette langue** : « Deutsch »), `locale` (format des nombres et des dates : `de-DE`).
3. Traduire les **valeurs**, jamais les clés.
4. Ajouter une ligne dans `frontend/src/i18n/index.js` :

```js
import de from './de.js';
export const LANGS = [fr, en, de];
```

Rien à changer côté Go : la langue apparaît dans la liste, et `auto` la choisit si Windows est dans cette langue.

Une clé oubliée s'affiche en français : une traduction partielle reste utilisable.

## Format d'un fichier de langue

```js
export default {
  id: 'en', label: 'English', locale: 'en-GB',
  strings: {
    'act.open': 'Open',                                   // texte simple
    'card.doneIn': 'Done in {time}',                      // paramètre
    'dl.count': p => `${p.n} link${p.n === 1 ? '' : 's'}`, // fonction : pluriels, accords, ordinaux
    'u.MB': 'MB', 'u.pct': '{v}%',                         // unités : Mo / MB, « 42 % » / « 42% »
  },
};
```

- Les clés sont regroupées par écran : `dl.*` formulaire, `card.*` cartes d'état, `cp.*` connexions, `row.*` liste, `f.*` détails, `s.*` réglages, `state.*` états, `level.*` niveaux de journal, `u.*` unités.
- Certaines valeurs contiennent du HTML (`<span class="mono">…</span>`, `<small>`) : le garder tel quel.
- Dans les Réglages, chaque champ a deux clés : `<clé>` (libellé) et `<clé>.sub` (explication).

## Traduire un visualiseur ou un thème

Ils restent autonomes : leurs textes sont dans leur propre fichier.

```js
export default {
  id: 'monviz',
  label: { fr: 'Mon visualiseur', en: 'My visualizer' },
  description: { fr: '…', en: '…' },
  strings: {                                       // fusionné au chargement par visualizers/index.js
    fr: { 'viz.monviz.start': 'DÉPART' },
    en: { 'viz.monviz.start': 'START' },
  },
  …
};
```

Dans le code du visualiseur : `import { t } from '../i18n/index.js'` puis `t('viz.monviz.start')`. Le visualiseur est recréé au changement de langue : les textes dessinés sur le canvas se mettent à jour.

Un thème fait pareil avec `label` et `hint`. Une chaîne simple à la place de `{ fr, en }` marche aussi : elle s'affiche dans toutes les langues.

Pour une nouvelle langue, ajouter son entrée (`de: '…'`) dans les visualiseurs et les thèmes ; sinon leur texte français s'affiche.

## Vérifier

`make i18n-check`, depuis WSL (Node dans un conteneur jetable, rien n'est installé) : mêmes clés dans chaque langue, et toute clé écrite en dur dans le code (`t('clé')`, `data-i18n="clé"`) existe en français. Les clés construites (`t('s.fx.' + id)`) ne sont pas vues : si l'une manque, c'est la clé elle-même qui s'affiche, ce qui se repère vite à l'écran.
