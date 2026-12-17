// Registre des thèmes prédéfinis. Ajouter un thème = un fichier dans ce dossier + une ligne ici
// (voir docs/themes.md). Le premier est le thème par défaut. Le thème « custom » (Personnalisé)
// n'est pas ici : ses couleurs viennent des réglages.
import braise from './braise.js';
import glacier from './glacier.js';
import graphite from './graphite.js';

export const THEMES = [braise, glacier, graphite];
export const findTheme = id => THEMES.find(t => t.id === id) || THEMES[0];
