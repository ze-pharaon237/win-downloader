# Interface (`frontend/`)

HTML, CSS et JavaScript en modules ES natifs, **sans étape de build** : Wails embarque le dossier tel quel (`//go:embed all:frontend`).

```
index.html              barre de titre (fenêtre sans cadre) + un écran par onglet
src/main.js             démarrage : passerelle, thème, écrans, événements
src/core/bridge.js      Wails (window.go / window.runtime) ou backend simulé
src/core/mock.js        backend simulé, même format d'instantanés que le moteur Go
src/core/tracker.js     instantanés → cellules, têtes, parties, événements
src/core/theme.js       application du thème, thème personnalisé (couleurs dérivées)
src/core/util.js        formatage, couleurs, sprites lumineux
src/core/toast.js       notifications dans l'appli
src/core/tooltip.js     infobulles aux couleurs du thème (remplacent les natives)
src/core/stepper.js     champs numériques avec boutons − / +
src/core/fileicon.js    icônes de fichier : catégorie (SVG), puis icône et miniature Windows
src/core/layout.js      mise en page à zones : panneaux à onglets déplaçables (colonnes, centre, bas)
src/core/table.js       tableaux triables à défilement virtuel (pairs, fichiers…)
src/core/mock-torrents.js  module torrent simulé (torrents de démonstration, centaines de pairs)
src/views/downloads.js  formulaire, scène, colonne de droite (connexions + journal), liste, détails
src/views/torrents.js   onglet Torrents : formulaire, panneaux dans la mise en page à zones
src/views/settings.js   réglages, en onglets
src/themes/             un fichier par thème + registre index.js (voir themes.md)
src/visualizers/        un fichier par visualiseur + registre index.js (voir visualiseurs.md)
src/styles/app.css
```

## Écran Téléchargements

- **Formulaire** : **un ou plusieurs liens**, puis **connexions** et **parties** pour ces téléchargements (préremplis avec les valeurs des Réglages).
  - Le champ accepte une liste : un lien par ligne, ou séparés par des espaces, virgules, points-virgules ; du texte autour est ignoré (`extractURLs` dans `views/downloads.js`). Les doublons sont retirés, l'ordre est gardé.
  - Il grandit jusqu'à 6 lignes ; un badge et le bouton (« Télécharger (3) ») indiquent le nombre de liens trouvés. Entrée lance, Maj+Entrée ajoute une ligne.
  - Ctrl+V n'importe où dans la fenêtre (hors d'un champ) ajoute les liens copiés à la saisie.
  - Un lien : `Start`. Plusieurs : `StartMany`, **tout ou rien** (un lien invalide et rien n'est lancé, le message dit lequel) ; les téléchargements entrent dans la file dans l'ordre, le dernier est sélectionné.
- **Scène** : le visualiseur montre le téléchargement **sélectionné** ; **un clic sur une ligne** de la liste le sélectionne, quel que soit son état. Au-dessus : nom, état, mention de reprise (« Raccord vérifié… »), débit, reçu, restant. Le pourcentage affiché est toujours celui reçu, même en pause ou en erreur.
- **Carte d'état** en bas de la scène, selon l'état :
  - *en attente* : rang dans la file, « Sortir de la file » ;
  - *déjà présent* (un fichier du même nom est dans le dossier) : chemin, taille et date du fichier existant, **Télécharger quand même** (copie « nom (2) »), **Remplacer le fichier**, Afficher, Annuler (retire la ligne) ;
  - *fichier torrent* (lien vers un `.torrent`, réglage « demander ») : **Envoyer aux torrents**, **Télécharger le fichier**, Annuler ; les deux premiers aussi en boutons sur la ligne ;
  - *envoyé aux torrents* (lien magnet, ou `.torrent` envoyé) : **Voir dans Torrents** ; la ligne reste dans la liste, marquée « → Torrents », avec le même bouton ;
  - *en pause* : % reçu, **Continuer**, Supprimer… ;
  - *erreur « lien »* : message, champ **Nouveau lien vers le même fichier** + « Reprendre avec ce lien », ou « Réessayer l'ancien lien » ;
  - *autre erreur* : Réessayer, « Autre lien… » ;
  - *terminé* : seulement quand on vient de voir le téléchargement se terminer (pas à chaque clic sur une ligne terminée) ; disparaît quand on sélectionne autre chose ou avec ×. Durée, débit moyen, connexions, parties, partages, reprises, empreinte, Ouvrir / Afficher dans le dossier.
- **Colonne de droite** : le bouton à trois barres, à droite des chiffres, l'ouvre ou la ferme (état mémorisé). Elle contient le panneau des connexions en haut et le journal en dessous, séparés par une poignée qu'on déplace à la souris ; chacun s'active dans les Réglages (Affichage, Journal). Si les deux sont désactivés, le bouton est grisé. Ouverte, elle occupe toute la hauteur à droite, et le visualiseur se resserre à sa gauche.
- **Plafond de débit** : le compteur à gauche du bouton à trois barres active ou retire le plafond global sans changer sa valeur ; actif, il passe à la couleur d'accent et « max 20 » s'affiche à côté de « Débit ». Le panneau **Détails** permet un plafond propre au téléchargement (0 = aucun), appliqué à chaud.
- **Panneau des connexions** : une ligne par connexion, avec sa couleur, une barre relative à la plus rapide, son débit, ou « reprise dans N s » en rouge. En tête : connexions, parties, partages, reprises. Mis à jour 5 fois par seconde : quelques dizaines d'éléments DOM, coût négligeable.
- **Journal** : les événements du téléchargement sélectionné (connexions, coupures, partages, prises de partie, reprises, passages sur le disque…), au niveau réglé. Heure, numéro de connexion dans sa couleur, message ; avertissements dans la couleur d'accent, erreurs en rouge. Les nouvelles lignes arrivent par lots (`downloader:log`) ; le panneau ne défile tout seul que si on est déjà en bas. Bouton pour copier le journal. Il reste consultable une fois le téléchargement terminé.
- **Liste** : bande de progression colorée par connexion, débit ou état, %, puis quatre boutons : pause / continuer (ou **ouvrir le fichier** s'il est terminé), dossier, **détails**, **supprimer**. Supprimer remplace la ligne par une confirmation : « Retirer de la liste » (aucun fichier touché), « Retirer et supprimer le fichier » (ou « le fichier partiel » s'il n'est pas terminé), « Annuler ». Un fichier disparu du disque (vérification régulière) est signalé par une icône d'avertissement et un nom barré ; la ligne reste. Ouvrir un fichier ou son dossier disparu affiche un avertissement au lieu d'ouvrir un dossier quelconque. L'option de suppression du fichier n'apparaît que si le fichier existe encore (vérifié au clic, `FileExists`) ; jamais pour un téléchargement « déjà présent », dont le chemin désigne le fichier d'origine.

## Écran Torrents

- **Formulaire** : lien magnet, empreinte ou chemin d'un `.torrent` (bouton « Fichier .torrent… »), case « en pause », puis Ajouter. Le torrent ajouté est sélectionné. À droite, la réception et l'envoi de tous les torrents.
- **Panneaux** (mise en page à zones ci-dessous) : **Liste**, **Général**, **Pairs**, **Pairs perdus**, **Fichiers**, **Trackers**. Liste et Général au centre, les autres en bas par défaut.
- **Liste** : nom, taille, progression, état (rang dans la file), débits, pairs (dont seeds), ratio, restant, date d'ajout ; d'autres colonnes à afficher par le clic droit sur l'en-tête (reçu, reste, taille totale, envoyé, gâché, moyennes, meilleure réception, durées de téléchargement et de seed, fichiers, pièces, file, privé, empreinte, dossier, fin, dernière activité). Clic ou flèches : sélection. Boutons sur chaque ligne : Pause / Reprendre (Relancer le seed, Réessayer), Vérifier les fichiers, Ouvrir le dossier, Supprimer (la ligne devient la question : retirer de la liste, ou retirer et supprimer les fichiers ; touche Suppr, Échap annule), et « ⋯ » : copier le lien magnet ou l'empreinte, choisir les fichiers, détails (un clic suffit, même sur une ligne non sélectionnée ; un second clic sur « ⋯ » ferme le menu).
- **Dates** : relatives (« il y a 12 s », « il y a 5 min », « il y a 3 h », « hier, 14:32 »), la date au-delà ; la date complète au survol. Réaffichées toutes les 30 s.
- **Général** : chiffres du torrent sélectionné (réception, envoi, moyenne, pairs connectés, réserve, progression, restant), barre, graphe des 5 dernières minutes (réception en aire, envoi en ligne ; l'historique est gardé par l'interface, un point par seconde, et repart de zéro au rechargement), puis deux blocs. **Transfert** : reçu, envoyé, ratio, gâché (part du reçu), réception et envoi moyens, meilleure réception (moyenne sur 3 s), reste à recevoir, durée du téléchargement, temps en seed, dernière activité ; cumulés sur toutes les sessions. **Torrent** : empreinte, dossier, tailles, fichiers, pièces, privé, dates, place dans la file, erreur.
- **Vérifier les fichiers** : le torrent est chargé sans échange avec les pairs (état « Vérification ») même en pause ou fini, chaque pièce est relue sur le disque, puis il reprend son état ; une pièce manquante ou abîmée est retéléchargée.
- **Pairs** : adresse, client, origine (entrant, tracker, DHT, PEX, hole punching), réseau (uTP / TCP, cadenas si chiffré), débits, reçu, envoyé, part possédée, durée. Relu chaque seconde.
- **Pairs perdus** : les dernières connexions fermées (500 au plus, la plus récente en haut) : adresse, client, origine, réseau, reçu, envoyé, durée, heure de fermeture, qui a coupé (« le pair » : fin de connexion, délai, réinitialisation ; « nous » : pair en double, muet, en trop ou refusé), raison donnée par le moteur. Grisées : celles qui n'ont rien apporté. Les coupures dues à une pause ne sont pas gardées ; la liste vaut pour la session. Relu toutes les 2 s.
- **Fichiers** : cases à cocher, chemin sans le dossier du torrent (« mame/folder1/file2 » s'affiche « folder1/file2 » ; retiré seulement s'il est commun à tous les fichiers ; chemin complet au survol), taille, progression. Les cases changent sur place ; « Appliquer » (ou « Annuler ») envoie le choix. Un torrent qui attend le choix des fichiers (Réglages → Torrents) affiche « Démarrer », et le panneau Fichiers passe devant quand on le sélectionne. Relu toutes les 2 s, sans toucher aux cases modifiées.
- **Trackers** : adresse, statut, seeds, leechers, pairs reçus, dernière et prochaine annonce, message d'erreur. Relu toutes les 2 s.
- Pairs, pairs perdus, fichiers et trackers ne sont relus que pour le torrent sélectionné et **seulement si leur panneau est visible** (onglet actif de sa zone, onglet Torrents affiché, fenêtre réveillée).
- **Tableaux** (`core/table.js`) : clic sur l'en-tête d'une colonne = tri croissant, puis décroissant (flèche dans l'en-tête). Glisser un en-tête change la place de la colonne (un trait montre où elle ira ; Échap annule). Glisser le bord droit d'une colonne change sa largeur (double-clic sur le bord : largeur par défaut). Clic droit sur l'en-tête : menu des colonnes à afficher ou masquer (certaines sont masquées par défaut ; le nom, l'adresse, le fichier, le tracker et les boutons restent toujours), « Colonnes par défaut », « Ordre par défaut », « Largeurs par défaut ». Si la fenêtre est trop basse, le menu range les colonnes sur plusieurs colonnes et défile en largeur (molette comprise). Colonnes, ordre et largeurs sont mémorisés (`ui.tables`) ; le tri ne l'est pas. Seules les lignes visibles sont dans le DOM : des milliers de pairs ou de fichiers restent fluides. Les lignes à l'écran sont réutilisées et seules les cellules qui changent sont réécrites : la bulle d'aide d'un bouton ne clignote pas pendant les relevés. Un tableau plus large que sa zone défile en largeur ; l'en-tête reste en haut.
- Notification **Torrent terminé** (réglage de l'événement « Terminé ») ; un clic ouvre l'onglet Torrents sur le torrent.
- **Backend simulé** (`make ui`) : 7 torrents de démonstration au premier lancement (téléchargements, file, pause, seed, terminé, magnet qui attend le choix des fichiers), jusqu'à 320 pairs qui vont et viennent (et autant de pairs perdus). Vider le localStorage les recrée. Un magnet contenant « lent » télécharge à 1 Mo/s ; une source contenant « erreur » échoue.

## Mise en page à zones (`core/layout.js`)

Utilisée par l'onglet Torrents, réutilisable par tout onglet à panneaux. Zones à onglets : **colonne de gauche**, **centre**, **colonne de droite** et **bas**. Chaque colonne se divise en deux zones (haut et bas) ; si l'une est vide, l'autre prend toute la colonne. Une colonne s'arrête au-dessus de la zone du bas (par défaut) ou descend jusqu'en bas : petit bouton discret dans l'angle bas de la colonne (visible seulement s'il y a une zone du bas), ou clic droit sur un de ses onglets. Une colonne qui descend réduit d'autant la largeur de la zone du bas.

- **Déplacer un panneau** : faire glisser son onglet sur les onglets d'une autre zone (un repère montre la place) ou n'importe où dans la zone ; dans la même zone, ça change l'ordre. Échap annule. Pendant le glisser, les zones vides réapparaissent en pointillés (« Déposer ici »).
- **Clic droit** sur un onglet (ou touche Menu) : déplacer à gauche (haut ou bas), au centre, à droite (haut ou bas), en bas ; colonne jusqu'en bas (case à cocher, pour un onglet d'une colonne) ; **disposition par défaut**.
- Une zone vide disparaît, les autres prennent sa place. Tous les panneaux peuvent finir dans une seule zone.
- **Poignées** entre zones : glisser pour redimensionner, double-clic pour la taille par défaut, flèches du clavier quand elles ont le focus. Les tailles sont des parts de la place disponible, pas des pixels : elles suivent la taille de la fenêtre. Le centre garde au moins 15 % de la largeur.
- Flèches gauche / droite entre les onglets d'une zone.
- La disposition est enregistrée dans `ui.layouts.<onglet>` (voir configuration.md), 0,4 s après le dernier changement. Une disposition de l'ancienne version (gauche, droite, bas) est reprise : son ancienne zone de gauche devient le centre. Au chargement, un panneau inconnu est ignoré et un panneau absent (nouveau dans cette version) retourne dans sa zone par défaut : ajouter un panneau ne casse pas une disposition enregistrée.
- Chaque panneau est créé une fois (`create(body)`) et garde son élément d'une zone à l'autre (défilement, saisie). Il est prévenu par `show()` / `hide()` quand il devient visible ou non (onglet actif de sa zone, onglet de l'appli affiché, fenêtre réveillée) : il ne met à jour que ce qu'on voit.
- Chaque panneau défile dans son propre bloc ; la page, elle, ne défile jamais.

## Appels au backend

Wails injecte `window.go.<paquet>.<Struct>.<Méthode>()` (promesses) et `window.runtime` (événements, fenêtre, presse-papier, navigateur). `bridge.js` les enveloppe dans un objet `api` unique ; si Wails est absent, c'est `mock.js` qui fournit le même objet. Seul un badge « backend simulé » dans la barre de titre l'indique.

## Le tracker

Chaque visualiseur découpe le fichier en **cellules** (1 152 pour la carte, 1 024 pour les anneaux). `Tracker` reçoit les instantanés en octets et fournit :

- `owner[i]` / `at[i]` : connexion qui a apporté la cellule et instant de réception (effet « chaud ») ; une partie encore libre (`conn: -1`) n'est pas coloriée ;
- `heads(now)` : têtes de lecture, avec une **position extrapolée** grâce au débit ;
- `territories(now)` : parties réservées pas encore reçues ;
- `drainEvents()` : `steal` (partage de partie), `drop`, `reconnect`, `state` ;
- `pct()`, `progress(now)`, `verifyFrac()`.

Un téléchargement déjà avancé quand on le sélectionne ne « flashe » pas : ses cellules sont datées dans le passé. Après le contrôle de reprise (`checking`), le tracker se reconstruit à partir des positions confirmées, au cas où une partie aurait reculé. Les animations de fin ne se jouent que sur une vraie transition `verifying → done`.

## Visualiseurs

| id | Origine | Rendu | Coût |
|---|---|---|---|
| `bytemap` : Carte des octets | démo fort-3 | Canvas 2D, calque hors écran peint une fois par bloc | Le plus léger ; ne dessine plus rien à l'arrêt |
| `horizon` : Horizon | démo fort-4 | WebGL2, environ 60 000 particules calculées par la carte graphique | 4 Ko envoyés par image ; demande une vraie carte graphique |
| `orbit` : Orbite | démo **medium-2** | Canvas 2D, arcs et particules | Intermédiaire |
| `desert` : Désert | idée originale | Canvas 2D, décor calculé une fois par téléchargement | Léger ; ~14 images/s dans les scènes calmes |
| `desert-extended` : Désert (étendu) | idée originale | Désert + parties et connexions | Léger ; quelques dizaines de traits de plus par image |

**Désert.** La position du personnage est la progression (départ → drapeau), son allure suit le débit global (0 → 100 Mo/s, échelle logarithmique) : marche lente, marche, footing, puis course de ninja. Chaque connexion est une étoile de sa couleur qui l'accompagne en oscillant ; elle brille selon son débit, vacille en rouge pendant une coupure, et un partage de partie lance une étoile filante. Chaque état est une **scène** (tableau `SCENES` de `desert.js` : une pose et des accessoires) : en attente (bras croisés, pied qui tape), préparation (étirements), téléchargement (course, trébuche à chaque coupure), pause (assis sur un rocher, « z z z »), erreur (à terre, étoiles autour de la tête), déjà présent (se gratte la tête), vérification (lit une carte dont le trait vert avance avec le calcul de l'empreinte), terminé (sauts de joie et feu d'artifice des étoiles à l'arrivée, puis mains sur les hanches). Le paysage dépend du téléchargement : chacun a le sien.

**Désert (étendu)** reprend le Désert sans le modifier (`desert-extended.js` est une copie enrichie) et montre en plus les parties et les connexions. La piste y représente le **fichier** : un octet situé à x % du fichier est à x % de la piste.
- **Chemin qui se construit** : terre brute, tracée dans la couleur de la connexion là où les octets sont arrivés ; les parties avancent en parallèle, à différents endroits, souvent devant le personnage.
- **Lanternes** : une par fin de partie, allumée dans la couleur de la connexion qui a fini la partie, avec un éclat quand le personnage passe devant ; une partie en cours affiche sa jauge le long du poteau.
- **Rayons** : chaque étoile est reliée à l'endroit où sa connexion télécharge, parcouru d'impulsions dont la cadence suit son débit.
- **Lasso** : un partage de partie (une connexion libre vient aider) est un lancer de lasso vers la partie reprise.
- **Nuage** : une connexion coupée passe sous un nuage qui rétrécit jusqu'à la reprise, puis s'envole.
- **Repos** : une connexion sans partie s'éloigne, plus petite et plus pâle.
- **Survol d'une étoile** : connexion, débit, partie en cours, octets reçus, coupures vues.
- **Parchemin** en bas : tout le fichier en une bande (parties, checkpoints, chapeau du personnage, zone visible à l'écran).

> La demande mentionnait « medium3 » : ce fichier n'existe pas dans `test-ui-downloader/`. C'est la démo medium-2 (l'anneau avec particules et éclat final) qui a été intégrée, avec la palette du thème au lieu des teintes bleu-violet d'origine.

Chaque visualiseur est un fichier autonome, aperçu des Réglages compris. **En ajouter un** : voir [visualiseurs.md](visualiseurs.md).

- **Panneau « Détails »** (bouton ⓘ d'une ligne) : glisse par-dessus la droite de la vue, se ferme avec × ou Échap. État, lien, fichier final et partiel, taille, reçu, débit, durée, connexions et parties, partages et reprises, dates d'ajout et de fin, SHA-256, information de reprise, erreur ; boutons Ouvrir, Afficher dans le dossier, Copier le lien, Copier l'empreinte. Les valeurs se mettent à jour 5 fois par seconde sans recréer les lignes : on peut sélectionner et copier le texte.

## Couleurs et thèmes

**Chaque connexion a sa couleur**, la même partout : blocs de la carte, bras d'Horizon, arcs d'Orbite, bande de la liste, panneau des connexions. La palette de 16 couleurs est **catégorielle** : des teintes nettement différentes (ambre, sarcelle, corail, vert anis, bleu ciel, rose…), les 8 premières étant les plus éloignées entre elles. Au-delà de 16 connexions, les couleurs se répètent. L'ambiance du thème vient du fond, de l'accent et du disque, pas de la palette.

- **Braise** (initial), **Glacier**, **Graphite** : prédéfinis, un fichier chacun dans `src/themes/`. **En ajouter un** : voir [themes.md](themes.md).
- **Personnalisé** : sélecteurs de couleur (ceux de Windows) pour le fond, l'accent, le succès, l'erreur et les 16 connexions. L'aperçu est en direct pendant le choix ; l'enregistrement se fait à la fermeture du sélecteur. « Repartir de » copie un thème prédéfini comme point de départ. Le reste est déduit : textes et bordures (noir ou blanc neutres, teintés seulement par le fond), lueur, couleur du texte sur l'accent. Un fond clair passe l'interface en mode clair.

## Icônes de fichier

Chaque ligne et le panneau Détails montrent l'icône du fichier :

1. **Tout de suite** : une icône par catégorie (archive, vidéo, audio, image, document, programme, image disque, code), dessinée en SVG avec l'extension, dans une couleur de la palette. C'est aussi ce qu'on voit hors Windows (`make ui`).
2. **Pendant le téléchargement** : l'icône Windows du **type** (celle de l'Explorateur, selon les logiciels installés), demandée d'après l'extension seule : le fichier n'a pas besoin d'exister.
3. **Une fois terminé** : l'icône propre au **fichier** (un `.exe` a la sienne), et dans le panneau Détails la **miniature** du contenu quand Windows sait la produire (images, vidéos, PDF selon les logiciels installés).

Côté Go, le module `internal/icons` interroge le shell Windows (`SHGetFileInfoW`, `SHGetImageList`, `IShellItemImageFactory`, sans CGO) sur un thread dédié de basse priorité, et renvoie des PNG en data URL. Une seule demande par extension, et par fichier tant qu'il ne change pas (cache des deux côtés). Un fichier disparu reprend l'icône de son type, grisée.

## Transparence

Réglages → Thème → **Transparence de la fenêtre**, indépendante du thème choisi :

- **Effet** : *Acrylique* (flou de ce qui est derrière), *Mica* (teinte du fond d'écran), *Mica alternatif* (teinte plus marquée), *Verre net* (sans flou). Les trois premiers sont des matériaux de Windows 11 22H2+ ; sur un Windows plus ancien, seul le verre net est proposé.
- **Opacité du fond** (10 à 100 %) : couleur du thème par-dessus l'effet, en aperçu direct pendant le glissement.
- **Panneaux translucides**, **grain** (verre dépoli), **reflet** sur le bord de la fenêtre.

La fenêtre est créée translucide une fois pour toutes ; le matériau est changé à chaud par `DwmSetWindowAttribute` (Go, `internal/platform/backdrop`), le reste est du CSS (`--win-bg`, classes `glass*` sur `<html>`, posées par `core/theme.js`). Les visualiseurs laissent passer l'effet : Horizon rend son fond avec un alpha quand la transparence est active. Windows coupe les matériaux quand la fenêtre n'est pas au premier plan (comportement normal de Windows 11).

## Notifications Windows

Elles portent une icône par type d'événement (coche pour un téléchargement terminé, double coche pour la file terminée, croix pour une erreur, maillon cassé pour un lien mort…), dessinée par l'appli (`internal/platform/toast/icons.go`). NgBlays - Downloader construit la notification lui-même (`toast.Push`), au format de Wails, pour que le clic ramène toujours la fenêtre sur le téléchargement concerné.

## Fenêtre sans cadre

La barre de titre est en HTML. La zone déplaçable est marquée `style="--wails-draggable:drag"`, et les boutons `no-drag`. Réduire, agrandir et fermer appellent `window.runtime.WindowMinimise / WindowToggleMaximise / Quit`.

- **—** : si Réglages → Système → « Le bouton — cache la fenêtre » est actif (et l'icône affichée), `App.HideWindow` cache la fenêtre dans la zone de notification.
- **×** (et Alt+F4) : `Quit` passe par `OnBeforeClose` côté Go (`App.beforeClose`) ; si « Le bouton × garde l'appli ouverte » est actif, la fenêtre est cachée au lieu de fermer. « Quitter » dans le menu de l'icône ferme vraiment.

## Veille de l'interface (fenêtre réduite ou cachée)

Wails v2 ne prévient pas WebView2 qu'une fenêtre sans cadre est réduite ou cachée : pour le navigateur, la page reste visible (`document.hidden` faux), elle continue de dessiner et garde sa mémoire. L'appli s'en charge :

- **Suivi de la fenêtre** : `internal/platform/mainwin` suit la fenêtre Wails par `SetWinEventHook` (début et fin de réduction, fenêtre cachée ou affichée), sur un thread dédié, sans toucher à la procédure de fenêtre de Wails. `App.WindowVisible()` donne l'état au démarrage.
- **À la réduction** (`App.followWindow`) :
  1. les messages Go → page sont retenus (`pageGate` : le dernier de chaque nom) ;
  2. la page reçoit `win:visible` `false` et s'endort (voir plus bas) ;
  3. WebView2 est caché (`IsVisible = false`) : plus aucun dessin ;
  4. 5 s plus tard, la page est suspendue (`TrySuspend`) : son processus est gelé et Windows peut récupérer sa mémoire. Le délai évite de suspendre une fenêtre réduite puis aussitôt rouverte.
- **Au retour** : WebView2 est réaffiché (la page suspendue reprend d'elle-même), les messages retenus partent, puis `win:visible` `true`.
- **Fenêtre lancée cachée ou réduite** (lancement avec Windows) : la page s'endort dès qu'elle est chargée (`OnDomReady`).
- **Côté page** (`main.js`) : en veille, classe `asleep` sur `<html>` (plus d'animation CSS en boucle) et `downloads.setAsleep(true)` : le visualiseur est détruit (contexte WebGL libéré), plus rien n'est redessiné. Au réveil : la liste est relue en entier (`downloads.list`), le journal aussi, puis un seul rendu complet et le visualiseur est recréé. Dans un navigateur (`make ui`), un onglet caché (`document.hidden`) met aussi la page en veille.
- **Ce qui continue** : le moteur, les notifications Windows, l'info-bulle de l'icône (calculée en Go, voir « Zone de notification »). Les notifications de l'appli émises pendant la veille : seule la dernière s'affiche au retour.

L'accès au WebView2 de Wails passe par réflexion (`desktop/wails.go` : champs non publiés `chromium` et `mainWindow` du `Frontend` Windows de Wails v2.17). **À vérifier à chaque mise à jour de Wails** : si ces champs changent, le journal technique le dit au démarrage (« mise en pause de la page indisponible ») et seule la veille côté page reste active. Idem avec `wails dev`.

Limite : « Afficher le bureau » (Win+D) ne réduit pas les fenêtres sous Windows 10/11 ; l'interface reste alors éveillée.

## Zone de notification

Icône de l'exe à côté de l'horloge (`internal/platform/tray`). Clic : la fenêtre revient. Clic droit : Ouvrir, nouvelle version s'il y en a une (« Nouvelle version X… » ouvre Réglages → À propos ; « Installer la version X » une fois téléchargée), Tout mettre en pause, Tout reprendre, Quitter ; le menu suit le thème clair/sombre de Windows. Les libellés viennent de l'interface, dans sa langue (`App.SetTrayTexts`). L'info-bulle montre la progression (« 2 téléchargements · 45 % · 31,2 Mo/s »), et une ligne « Nouvelle version X disponible », calculée en Go chaque seconde et envoyée seulement si le texte change (`App.tipLoop`) : la page peut dormir. Ses textes viennent de l'interface, dans sa langue (`App.SetTrayTipTexts` : textes, unité, séparateur décimal).

## Écran Réglages

Onglets à gauche : **Thème · Visualiseur · Affichage (dont la langue) · Téléchargements (dont le plafond de débit) · Système (zone de notification, démarrage, mise en veille) · Journal · Notifications · API · Dev · À propos**. L'onglet Dev n'existe que si `config.ini` contient `onglet_dev = true`. **À propos** affiche le dossier de l'appli (réglages, liste, journaux, profil WebView2) avec un bouton **Ouvrir** qui l'ouvre dans l'Explorateur, puis les **mises à jour** : état (événement `update:changed`), **Vérifier maintenant**, **Voir les nouveautés**, **Installer** (avec des téléchargements en cours, une confirmation dit qu'ils seront mis en pause puis repris) et les réglages de la vérification automatique. Voir [configuration.md](configuration.md#mises-à-jour).

- Chaque champ texte, nombre et chemin a un bouton **Par défaut**, grisé quand la valeur est déjà celle par défaut (l'infobulle montre la valeur rétablie). Les valeurs par défaut viennent du backend (`settings.Service.Defaults`). Pas de bouton sur les interrupteurs oui/non, ni sur le jeton (« Régénérer »).
- Un réglage imposé par la section `[forcer]` de `config.ini` porte un badge **forcé**.
- Les listes déroulantes (tampon, seuil d'écriture, vérification des fichiers) bornent les valeurs à des choix raisonnables.
- **Notifications** : un tableau, une ligne par événement, une case « Dans l'appli » et une case « Windows ». Durée d'affichage dans l'appli, bouton « Retirer l'enregistrement Windows ».
- **Dev** : fichier de test, fichier et niveau du journal technique (`ngblays-downloader.log`).

## Langues

Interface en **français** (langue de référence) et **anglais**, au choix dans Réglages → Affichage ; « Automatique » suit la langue de Windows (celle de WebView2), à défaut le français. Le changement s'applique tout de suite, sans redémarrer.

- `frontend/src/i18n/` : un fichier par langue (`fr.js`, `en.js`) et `index.js` (`t()`, `setLang()`, `translateDom()`).
- Les textes statiques du HTML portent `data-i18n` (contenu), `data-i18n-title`, `data-i18n-ph`, `data-i18n-aria` ; le reste est construit en JS avec `t('clé', {paramètres})`.
- Nombres, dates et unités suivent la langue : `2,10 Go` / `2.10 GB`, `42 %` / `42%` (`core/util.js`).
- Les visualiseurs et les thèmes apportent leurs propres textes : ils restent autonomes.
- Les messages produits par le moteur Go (erreurs, journal, notifications Windows, mentions comme « Raccord vérifié ») restent en français.

Ajouter une langue ou traduire un module : [langues.md](langues.md).

## Petits composants

- **Notifications dans l'appli** (`toast.js`) : en bas à droite, aux couleurs du thème, une barre indique le temps restant (pause au survol). Un clic sur une notification liée à un téléchargement le sélectionne. Cinq au plus à l'écran. Les notifications Windows, elles, passent par Wails ; un clic dessus ramène la fenêtre et sélectionne le téléchargement.
- **Infobulles** (`tooltip.js`) : un seul élément partagé, déplacé au survol ; les attributs `title` sont convertis en `data-tip` pour supprimer l'infobulle native. Un écouteur délégué au niveau du document : coût négligeable.
- **Champs numériques** (`stepper.js`) : flèches natives masquées, boutons − / +, molette et flèches du clavier, valeur ramenée dans les bornes en quittant le champ.
