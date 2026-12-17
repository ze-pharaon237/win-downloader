# Ajouter un thème

Un thème prédéfini est **un seul fichier** dans `frontend/src/themes/`. Le thème **Personnalisé** n'en a pas : ses couleurs sont dans `settings.json` (`ui.custom`) et se règlent dans l'appli.

## Étapes

1. Copier `themes/braise.js` en `themes/<id>.js` et changer les valeurs.
2. Ajouter une ligne d'import dans `themes/index.js` et l'ajouter au tableau `THEMES`. Le premier du tableau est le thème par défaut.
3. Tester avec `make ui` (backend simulé), Réglages → Thème, sur les trois visualiseurs.

Rien à changer côté Go : `settings.json` accepte tout identifiant de la forme `^[a-z0-9][a-z0-9-]{0,31}$`. Un identifiant inconnu retombe sur le premier thème.

## Format

```js
export default {
  id: 'ardoise',                  // unique, enregistré dans settings.json (« custom » est réservé)
  label: { fr: 'Ardoise', en: 'Slate' },                               // une entrée par langue, ou une chaîne simple
  hint: { fr: 'gris bleuté, accent cuivre', en: 'bluish grey, copper accent' }, // sous le nom, dans Réglages
  bg: '#101214',                  // fond ; clair (luminance > 0,5) → interface en mode clair
  accent: '#d8894a',              // boutons, pourcentage, avertissements
  ok: '#4fd18b', err: '#ff5f56',  // terminé / empreinte ; erreurs et coupures
  palette: [/* 16 couleurs #rrggbb, une par connexion */],
  // facultatifs :
  fg: [240, 244, 248],            // base des textes sur fond sombre (défaut : blanc neutre)
  glow: 'rgba(216,137,74,.14)',   // lueur en bas de la fenêtre (défaut : accent à 13 %)
  diskIn: '#ffe2c4', diskOut: '#a3521c', // disque d'Horizon et d'Orbite
};
```

Tout le reste est **déduit** dans `core/theme.js` (`derive`) : textes (`tx`, `mut`, `dim`), bordures, panneaux, couleur du texte sur l'accent, versions RVB pour les canvas. Les variables CSS (`--bg`, `--accent`, `--c0`…`--c15`…) sont posées sur `:root` ; l'interface et les visualiseurs n'utilisent que celles-là.

## Choisir la palette

- **16 teintes nettement différentes** : c'est une palette catégorielle, pas un dégradé. Les 8 premières doivent être les plus éloignées entre elles (la plupart des téléchargements ont 8 connexions ou moins).
- Lisibles sur le fond, y compris en petit (bande de la liste, numéro de connexion dans le journal).
- Le rouge est déjà pris par les erreurs et les coupures : éviter une connexion de la même teinte que `err`.
- L'ambiance du thème vient du fond, de l'accent et du disque, pas de la palette.
