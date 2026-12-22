# Limites

## Vérifié (`make test`, `make vet`, `make build`, `make installer`, `make i18n-check`)

- **Téléchargement** réel en 4 connexions et 8 parties contre le fichier virtuel avec coupures : contenu identique octet pour octet, partages et reprises observés. Le journal du téléchargement contient bien les partages et est supprimé avec la ligne.
- **Reprise après fermeture** : module arrêté en plein téléchargement, 32 Kio mis à zéro juste avant un point d'arrêt, module rouvert depuis le fichier d'état. Le raccord abîmé est détecté (« 4,2 Mo douteux seront re-téléchargés ») et le fichier final est exact. Ce test passe aussi avec le tampon par connexion et le passage sur le disque par seuil et délai.
- **Liens morts** : 404, page HTML, nouveau lien vers un fichier de taille différente (refusé), bon nouveau lien (terminé, exact).
- **File d'attente** (un seul simultané : le second attend) et **suppression** avec ou sans le fichier.
- **Valeurs forcées** de `config.ini` : appliquées au démarrage sans être écrites, remplacées par une modification dans l'appli.
- **API** : jeton, doc activable à chaud, routes des modules et événements présents dans la spec générée.
- Le setup NSIS compile sans avertissement (`makensis` 3.08).
- **Langues** : mêmes clés en français et en anglais, aucune clé utilisée qui manque ; formatage des nombres et unités (`2,10 Go` / `2.10 GB`, `42 %` / `42%`) et extraction des liens d'un texte collé, essayés dans Node.
- **Plafond de débit** : 6 Mo à 3 Mo/s prennent bien environ 2 s, avec un plafond propre au téléchargement puis avec le plafond global.
- **Reprise automatique au démarrage** : fermeture avec un téléchargement en cours, un en attente et un mis en pause ; au redémarrage, les deux premiers repartent, le troisième reste en pause.
- **Fichier d'état écrit sur place** : fichier principal tronqué en plein JSON → relu depuis `downloads.json.bak` ; réécriture plus courte correcte.
- **Icône de l'appli** : les 9 tailles de `icon.ico` sont bien embarquées dans l'exe (fini le « W » de Wails).
- Compilation Windows, `go vet` Linux et Windows, syntaxe et imports de tous les fichiers JavaScript.
- **Torrents (v2.0)** : file d'attente, seed et sa fin, persistance, choix des fichiers, recréation du moteur et échec du port avec un faux moteur ; de bout en bout avec deux moteurs anacrolix en local (seed, magnet, métadonnées, un seul fichier choisi, contenu exact, pairs, pairs perdus, journal détaillé) ; décodeur ut_holepunch corrigé avec les octets réels de qBittorrent, libtorrent et µTorrent ; aucun NaN envoyé à l'interface. Essayé sous Windows sur de vrais torrents (jusqu'à 11,5 Gio).

## Pas encore vérifié

- **Rien de la v0.7 n'a été lancé sous Windows** : icône de la zone de notification (appels Win32 écrits sans pouvoir les exécuter : clic, menu, menu sombre, retour après redémarrage de l'Explorateur), × et — qui cachent la fenêtre, démarrage caché, valeur `Run` du registre, demande d'alimentation (vérifiable avec `powercfg /requests` pendant un téléchargement), bouton du plafond et plafond dans le panneau Détails, nouvel onglet Système, fermeture par l'installateur quand × ne fait que cacher la fenêtre.
- **Rien de la v0.6 n'a été affiché** : champ multi-liens (agrandissement, compteur, Ctrl+V), changement de langue à chaud (textes de la liste, des cartes, du panneau Détails, des visualiseurs), nouveau nom dans la barre de titre, l'installateur, les notifications et « Applications installées ». Le nom affiché par les notifications Windows dépend de Wails et n'a pas été vérifié.
- **L'installateur n'a jamais été lancé** : installation, mise à jour par-dessus avec l'appli ouverte (fermeture automatique), installation de WebView2, désinstallation avec et sans suppression des données.
- **Le visualiseur Désert (étendu)** n'a jamais été affiché (chemin, lanternes, rayons, lasso, nuages, parchemin).
- **Rien de la v0.4 n'a été lancé sous Windows** : icônes et miniatures du shell Windows (appels COM écrits sans pouvoir les exécuter), matériaux de fenêtre (acrylique, Mica, verre net) et leur changement à chaud, icônes des notifications Windows et clic dessus. **Rien de la v0.3 non plus** : onglets des Réglages, colonne de droite (connexions + journal, poignée), bouton à trois barres, notifications dans l'appli et Windows (clic, nettoyage du registre), infobulles, champs − / +, icône « fichier disparu », lecture de `config.ini` avec un fichier édité sous Windows.
- Le journal technique de Wails : niveau réel de ce que Wails envoie au démarrage.
- Débits réels sur une vraie connexion internet et sur de très gros fichiers ; durée d'un `Sync` de 1 ou 2 Gio sur un disque dur mécanique.

- **Torrents** : l'installateur n'a pas été recompilé ni lancé avec le nettoyage des associations `.torrent` / `magnet:` à la désinstallation ; la reprise avec la base des pièces n'est vérifiable qu'avec l'exe sur un disque Windows (depuis `\\wsl.localhost`, base en mémoire).

## Pas encore fait

- Taille inconnue (pas de `Content-Length`) : refusée.
- Empreinte calculée mais **pas comparée** à une valeur de référence (ni champ pour la saisir, ni en-tête `Digest`).
- Pas de recyclage des connexions lentes. Le plafond de débit ne connaît pas de plages horaires.
- Seule l'interface est traduite : les messages du moteur Go (erreurs, journal, notifications Windows, mentions comme « Raccord vérifié ») restent en français.
- Pas d'historique des notifications.
- Pas d'intégration au navigateur.
- Exécutable et setup non signés (avertissement SmartScreen).
- Pas de mise à jour automatique : on relance un setup plus récent.
- Le `.part` d'un téléchargement retiré de la liste **sans** supprimer le fichier reste sur le disque (c'est voulu, mais rien ne le signale ensuite).
- **Torrents** :
  - l'uTP d'anacrolix est en Go pur (pas de CGO) et rend moins que libutp : le débit dépend beaucoup des seeds joignables en TCP ;
  - l'UPnP d'anacrolix n'a trouvé aucun appareil lors des essais (port d'écoute fermé derrière la box) ;
  - une IP bannie par anacrolix (pièce corrompue) peut encore être appelée (bug signalé, pas corrigé dans l'overlay) ;
  - pas de budget de débit commun avec les téléchargements HTTP, pas de liaison à une interface réseau (VPN) ;
  - le débit affiché n'est pas lissé ;
  - l'exe contient du P2P : certains antivirus s'en méfient, et le pare-feu Windows pose la question au premier torrent.
