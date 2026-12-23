# Limites

## Vérifié (`make test`, `make vet`, `make build`, `make installer`, `make i18n-check`)

- **Téléchargement** réel en 4 connexions et 8 parties contre le fichier virtuel avec coupures : contenu identique octet pour octet, partages et reprises observés. Le journal du téléchargement contient bien les partages et est supprimé avec la ligne.
- **Reprise après fermeture** : module arrêté en plein téléchargement, 32 Kio mis à zéro juste avant un point d'arrêt, module rouvert depuis `data.db`. Le raccord abîmé est détecté (« 4,2 Mo douteux seront re-téléchargés ») et le fichier final est exact. Ce test passe aussi avec le tampon par connexion et le passage sur le disque par seuil et délai.
- **Liens morts** : 404, page HTML, nouveau lien vers un fichier de taille différente (refusé), bon nouveau lien (terminé, exact).
- **File d'attente** (un seul simultané : le second attend) et **suppression** avec ou sans le fichier.
- **`data.db`** (sous Linux, `make test`) : schéma créé et migré, base d'une version plus récente refusée ; seules les lignes modifiées réécrites ; journal d'un téléchargement plafonné à 5 000 lignes ; pièces des torrents notées par lots, invalidées tout de suite, retrouvées après réouverture ; import des fichiers d'une version 2.1 (`downloads.json` ou sa copie `.bak`, journaux `.jsonl`, `torrents.json`, `.torrent`, listes de trackers aux deux formats, pièces de `.torrent.bolt.db`, `config.ini`), fichiers supprimés ensuite.
- **Journal technique** : un fichier par jour, anciens fichiers retirés après 60 jours.
- **API** : jeton, doc activable à chaud, routes des modules et événements présents dans la spec générée.
- Le setup NSIS compile sans avertissement (`makensis` 3.08).
- **Langues** : mêmes clés en français et en anglais, aucune clé utilisée qui manque ; formatage des nombres et unités (`2,10 Go` / `2.10 GB`, `42 %` / `42%`) et extraction des liens d'un texte collé, essayés dans Node.
- **Plafond de débit** : 6 Mo à 3 Mo/s prennent bien environ 2 s, avec un plafond propre au téléchargement puis avec le plafond global.
- **Reprise automatique au démarrage** : fermeture avec un téléchargement en cours, un en attente et un mis en pause ; au redémarrage, les deux premiers repartent, le troisième reste en pause.
- **Icône de l'appli** : les 9 tailles de `icon.ico` sont bien embarquées dans l'exe (fini le « W » de Wails).
- Compilation Windows, `go vet` Linux et Windows, syntaxe et imports de tous les fichiers JavaScript.
- **Torrents (v2.0)** : file d'attente, seed et sa fin, persistance dans `data.db`, choix des fichiers, recréation du moteur et échec du port avec un faux moteur ; de bout en bout avec deux moteurs anacrolix en local (seed, magnet, métadonnées, un seul fichier choisi, contenu exact, pairs, pairs perdus, journal détaillé) ; décodeur ut_holepunch corrigé avec les octets réels de qBittorrent, libtorrent et µTorrent ; IPv4 bannie reconnue sous ses deux formes (overlay) ; aucun NaN envoyé à l'interface. Essayé sous Windows sur de vrais torrents (jusqu'à 11,5 Gio).

## Pas encore vérifié

- **Rien de la v0.7 n'a été lancé sous Windows** : icône de la zone de notification (appels Win32 écrits sans pouvoir les exécuter : clic, menu, menu sombre, retour après redémarrage de l'Explorateur), × et — qui cachent la fenêtre, démarrage caché, valeur `Run` du registre, demande d'alimentation (vérifiable avec `powercfg /requests` pendant un téléchargement), bouton du plafond et plafond dans le panneau Détails, nouvel onglet Système, fermeture par l'installateur quand × ne fait que cacher la fenêtre.
- **Rien de la v0.6 n'a été affiché** : champ multi-liens (agrandissement, compteur, Ctrl+V), changement de langue à chaud (textes de la liste, des cartes, du panneau Détails, des visualiseurs), nouveau nom dans la barre de titre, l'installateur, les notifications et « Applications installées ». Le nom affiché par les notifications Windows dépend de Wails et n'a pas été vérifié.
- **L'installateur n'a jamais été lancé** : installation, mise à jour par-dessus avec l'appli ouverte (fermeture automatique), installation de WebView2, désinstallation avec et sans suppression des données.
- **Le visualiseur Désert (étendu)** n'a jamais été affiché (chemin, lanternes, rayons, lasso, nuages, parchemin).
- **Rien de la v0.4 n'a été lancé sous Windows** : icônes et miniatures du shell Windows (appels COM écrits sans pouvoir les exécuter), matériaux de fenêtre (acrylique, Mica, verre net) et leur changement à chaud, icônes des notifications Windows et clic dessus. **Rien de la v0.3 non plus** : onglets des Réglages, colonne de droite (connexions + journal, poignée), bouton à trois barres, notifications dans l'appli et Windows (clic, nettoyage du registre), infobulles, champs − / +, icône « fichier disparu », lecture d'un fichier de réglages édité sous Windows.
- Le journal technique de Wails : niveau réel de ce que Wails envoie au démarrage.
- Débits réels sur une vraie connexion internet et sur de très gros fichiers ; durée d'un `Sync` de 1 ou 2 Gio sur un disque dur mécanique.

- **Torrents** : l'installateur n'a pas été recompilé ni lancé avec le nettoyage des associations `.torrent` / `magnet:` à la désinstallation.
- **Rien de la v2.2 (`data.db`) n'a été lancé sous Windows** : SQLite sur un disque Windows (WAL), puis sans verrou ni WAL depuis `\\wsl.localhost` ; import des données d'une vraie installation 2.1 au premier démarrage (notifications « import en cours » et « terminé », torrents repris sans revérification) ; bouton « Enregistrer le .torrent… » ; journal technique par jour ; icônes des notifications dans `%TEMP%` ; désinstallation avec la nouvelle liste de fichiers.

## Pas encore fait

- Taille inconnue (pas de `Content-Length`) : refusée.
- Empreinte calculée mais **pas comparée** à une valeur de référence (ni champ pour la saisir, ni en-tête `Digest`).
- Pas de recyclage des connexions lentes. Le plafond de débit ne connaît pas de plages horaires.
- Seule l'interface est traduite : les messages du moteur Go (erreurs, journal, notifications Windows, mentions comme « Raccord vérifié ») restent en français.
- Pas d'historique des notifications.
- `settings.json` modifié à la main pendant que l'appli tourne : ignoré, puis écrasé au prochain enregistrement d'un réglage. Le modifier appli fermée.
- Pas d'intégration au navigateur.
- Exécutable et setup non signés (avertissement SmartScreen).
- Mises à jour : jamais installées sans clic, et seulement depuis les releases GitHub. Les versions antérieures à la 2.1 ne savent pas se mettre à jour : leur première mise à jour se fait à la main.
- Le `.part` d'un téléchargement retiré de la liste **sans** supprimer le fichier reste sur le disque (c'est voulu, mais rien ne le signale ensuite).
- **Torrents** :
  - l'uTP d'anacrolix est en Go pur (pas de CGO) et rend moins que libutp : le débit dépend beaucoup des seeds joignables en TCP ;
  - l'UPnP d'anacrolix n'a trouvé aucun appareil lors des essais (port d'écoute fermé derrière la box) ;
  - pas de budget de débit commun avec les téléchargements HTTP, pas de liaison à une interface réseau (VPN) ;
  - le débit affiché n'est pas lissé (choix : on voit le débit réel) ;
  - l'exe contient du P2P : certains antivirus s'en méfient, et le pare-feu Windows pose la question au premier torrent.
