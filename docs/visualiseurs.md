# Ajouter un visualiseur

Un visualiseur est **un seul fichier** dans `frontend/src/visualizers/`, aperçu des Réglages compris. Il ne connaît ni Wails ni le reste de l'interface : il reçoit des instantanés et dessine dans un `<div>`.

**Ce qu'il faut donner à un agent pour en écrire un** : ce document, [`_modele.js`](../frontend/src/visualizers/_modele.js) (modèle qui fonctionne tel quel), [`core/tracker.js`](../frontend/src/core/tracker.js) et [`core/util.js`](../frontend/src/core/util.js). `bytemap.js` est un bon exemple complet en Canvas 2D, `horizon.js` en WebGL2.

## Étapes

1. Copier `visualizers/_modele.js` en `visualizers/<id>.js`, changer `id`, `label`, `description`, `preview`.
2. Ajouter une ligne d'import dans `visualizers/index.js` et l'ajouter au tableau `VISUALIZERS`.
3. Tester sans compiler : `make ui`, puis `http://localhost:5173` (backend simulé, avec coupures et partages) ; Réglages → Visualiseur.

Rien à changer côté Go : `settings.json` accepte tout identifiant de la forme `^[a-z0-9][a-z0-9-]{0,31}$`. Un identifiant enregistré qui n'existe plus (visualiseur retiré) retombe sur le premier du registre.

## Contrat

```js
export default {
  id: 'monviz',                    // unique, enregistré dans settings.json
  label: { fr: 'Mon visualiseur', en: 'My visualizer' },     // Réglages → Visualiseur (une chaîne simple marche aussi)
  description: { fr: 'Une phrase.', en: 'One sentence.' },
  strings: {                       // facultatif : textes affichés ou dessinés, lus avec t('viz.monviz.…')
    fr: { 'viz.monviz.conn': 'connexion {n}' },
    en: { 'viz.monviz.conn': 'connection {n}' },
  },
  preview: () => '<svg viewBox="0 0 120 60">…</svg>', // vignette ; couleurs en var(--c0)…var(--c15), var(--accent)…
  create(host, { theme, reduceMotion }) {
    // host : <div> vide qui occupe la scène (sa taille change : ResizeObserver)
    return {
      ingest(snapshot) {},         // ≈10 fois/s ; null = rien de sélectionné
      setTheme(theme) {},
      setReduceMotion(bool) {},
      destroy() {},                // changement de visualiseur : tout libérer (rAF, observers, contexte WebGL…)
    };
  },
};
```

La scène affiche déjà, **par-dessus** le visualiseur : nom, état, débit, reçu, restant, cartes d'état (en pause, erreur, terminé…), colonne de droite. Le visualiseur n'a pas à les redessiner ; il peut afficher un grand pourcentage (`.vz-bigpct`, voir `bytemap.js`). Quand la colonne de droite s'ouvre, `host` rétrécit : le `ResizeObserver` s'en charge.

## Données : l'instantané et le Tracker

`ingest` reçoit l'instantané d'**un** téléchargement, en octets (format complet dans [moteur.md](moteur.md#instantanés)) : `size`, `received`, `state`, `conns[]` (`id`, `state`, `speed`, `retryIn`), `segments[]` (`start`, `pos`, `end`, `conn`, `done`)…

Plutôt que de le lire directement, passe-le au **Tracker**, qui découpe le fichier en N cellules et extrapole entre deux instantanés pour une animation fluide à 60 images/s :

| Membre | Rôle |
|---|---|
| `new Tracker(cells)` | Résolution : 400 à 1 200 cellules suffisent |
| `ingest(snap)` | À appeler dans `ingest` ; change de téléchargement tout seul si l'id change |
| `frame(now)` | Une fois par image, avant de dessiner : marque les cellules reçues depuis le dernier instantané |
| `owner[i]`, `at[i]` | Connexion qui a apporté la cellule (-1 : pas encore) et instant de réception (effet « chaud ») |
| `drainFresh()` | Cellules reçues depuis le dernier appel (à peindre une fois dans un calque, sans tout redessiner) |
| `heads(now)` | Têtes de lecture actives : `{ id, state, speed, retryIn, cell, startCell, endCell }` |
| `territories(now)` | Parties réservées pas encore reçues |
| `drainEvents()` | `{ type: 'steal' | 'drop' | 'reconnect' | 'state', … }` : pour les effets ponctuels |
| `pct(now)`, `progress(now)`, `verifyFrac()` | Avancement extrapolé ; avancement du calcul d'empreinte |
| `snap`, `state`, `active`, `gen` | Dernier instantané, son état, « en cours ? », compteur incrémenté à chaque changement de téléchargement |

Un téléchargement déjà avancé quand on le sélectionne ne « flashe » pas : ses cellules sont datées dans le passé. Les animations de fin ne se jouent que sur une vraie transition `verifying → done` (événement `state`).

## Thème

`theme` est complet, couleurs prêtes pour un canvas :

- `rgb[i]` : couleur de la connexion `i` en `[r, g, b]` (16, à réutiliser modulo 16). **Chaque connexion garde sa couleur partout** : utilise `theme.rgb[id % 16]`.
- `bg`, `tx`, `mut`, `dim`, `accent`, `ok`, `err` (chaînes `#rrggbb`) ; `okRgb`, `errRgb`, `warmRgb`, `diskInRgb`, `diskOutRgb` (tableaux) ; `light` (fond clair).
- Utilitaires dans `core/util.js` : `rgba(c, a)`, `mix(a, b, m)`, `hexRgb`, `glowSprite(c)` (sprite lumineux pré-rendu), `fmtBytes`, `ease`…

`setTheme` est appelé à chaque changement (y compris pendant le choix d'une couleur personnalisée) : ne recrée que ce qui dépend des couleurs.

## Performances : règles

Le téléchargement tourne dans un autre processus et n'attend jamais l'interface, mais le rendu consomme le processeur ou la carte graphique de la machine.

- **Boucle économe** : `requestAnimationFrame` seulement s'il y a quelque chose qui bouge ; une seule image quand rien ne tourne (voir `wake()` dans le modèle). Fenêtre réduite ou cachée : le visualiseur est détruit (`destroy()`), puis recréé au retour ; `destroy()` doit donc tout libérer (boucle, `ResizeObserver`, écouteurs, contexte WebGL). Ne pas compter sur le navigateur : avec Wails v2, WebView2 croit la page toujours visible (voir docs/interface.md, « Veille de l'interface »).
- **Aucune allocation par image** : tableaux typés et objets créés une fois, réutilisés. Pas de `getComputedStyle` ni de chaîne de police reconstruite à chaque image.
- **Peindre l'incrémental** dans un calque hors écran (`drainFresh()`), puis copier le calque.
- **Densité d'écran plafonnée à 2** (`devicePixelRatio`).
- **`reduceMotion`** : pas d'animation continue, pas de particules ni d'éclats.
- **WebGL** : prévoir la perte de contexte et un rendu de repli ; tout libérer dans `destroy()` (`WEBGL_lose_context`).

## Vérifier avant de livrer

- [ ] Rien de sélectionné (`ingest(null)`) : la scène est propre.
- [ ] Changer de téléchargement en cours de route : pas de reste de l'ancien (`gen`).
- [ ] En pause, en erreur, terminé : image fixe, la boucle s'arrête.
- [ ] Coupure (`drop`), reprise, partage (`steal`) visibles avec le backend simulé.
- [ ] 1, 8 et 32 connexions ; fichier de quelques Ko et de plusieurs Go.
- [ ] Thème clair (Personnalisé avec fond blanc) lisible ; animations réduites respectées.
- [ ] Colonne de droite ouverte et fermée, fenêtre redimensionnée.
- [ ] Changer de visualiseur dix fois : pas de fuite (`destroy`).
- [ ] La vignette `preview` s'affiche dans Réglages → Visualiseur.
- [ ] En français et en anglais : aucun texte en dur (`t()` et `strings`), nombres avec `fmtRate`, `fmtPct`, `fracPct` de `core/util.js`. Le visualiseur est recréé au changement de langue.

## Piège : `t` dans un visualiseur

Dans les boucles d'animation, `t` désigne souvent le temps. Importe la traduction sous un autre nom (`import { t as tl } from '../i18n/index.js'`), sinon un `t('clé')` écrit là où `t` est le temps lève une exception à chaque image et tout ce qui se dessine après disparaît. `make viz-check` le détecte.
