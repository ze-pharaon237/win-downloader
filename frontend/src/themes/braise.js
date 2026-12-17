// Thème « Braise » : fond noir chaud, accent ambre. Modèle pour ajouter un thème : voir docs/themes.md.
export default {
  id: 'braise',
  // textes affichés : une entrée par langue (voir docs/langues.md) ; une chaîne simple marche aussi
  label: { fr: 'Braise', en: 'Ember' },
  hint: { fr: 'fond chaud, accent ambre', en: 'warm background, amber accent' },
  bg: '#0b0908', accent: '#ffb347', ok: '#3ddc97', err: '#ff5a4e',
  // facultatifs (sinon déduits du fond et de l'accent) :
  fg: [255, 248, 240],                 // base des textes et bordures sur fond sombre (blanc chaud)
  glow: 'rgba(255,122,40,.16)',         // lueur en bas de la fenêtre
  diskIn: '#ffe2b8', diskOut: '#ff5c1a', // disque d'Horizon et d'Orbite (intérieur → extérieur)
  // 16 couleurs de connexion, nettement différentes (les 8 premières les plus éloignées entre elles)
  palette: ['#ffb347', '#3dd6c8', '#ff6b5b', '#c5e663', '#5bbcff', '#ff7eb6', '#5fdc8b', '#f2e3c6',
    '#ffd38a', '#8fe9de', '#ff9e8f', '#e2f59e', '#9dd6ff', '#ffb3d4', '#9cebb6', '#c9b79c'],
};
