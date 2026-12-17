// Registre des visualiseurs. Ajouter un visualiseur = un fichier autonome dans ce dossier
// (voir _modele.js et docs/visualiseurs.md) + une ligne d'import ici. Rien à changer côté Go.
// Le premier est le visualiseur par défaut, utilisé aussi si l'identifiant enregistré est inconnu.
import bytemap from './bytemap.js';
import horizon from './horizon.js';
import orbit from './orbit.js';
import desert from './desert.js';
import desertExtended from './desert-extended.js';
import { addStrings } from '../i18n/index.js';

export const VISUALIZERS = [bytemap, horizon, orbit, desert, desertExtended];
// textes propres à chaque visualiseur (champ strings : { fr: {…}, en: {…} })
for (const v of VISUALIZERS) addStrings(v.strings);
export const getVisualizer = id => VISUALIZERS.find(v => v.id === id) || bytemap;
