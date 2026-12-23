# NgBlays - Downloader : gestionnaire de téléchargements Windows

NgBlays - Downloader (nom interne : `ngblays-downloader`) télécharge des fichiers en **plusieurs connexions HTTP en parallèle** et montre la progression avec des visualisations animées. Depuis la v2.0, il télécharge aussi les **torrents**, dans un onglet à part. C'est une application Windows (Go + [Wails v2](https://wails.io) + WebView2), entièrement développée et compilée dans Docker sous WSL : rien n'est installé ni sur WSL ni sur Windows.

- **Moteur** : le fichier est découpé en N parties ; C connexions les prennent dans l'ordre puis s'entraident à la fin (vol de travail). Reprises automatiques, écriture directe à la bonne position, empreinte SHA-256, file d'attente (téléchargements simultanés limités).
- **Reprise après fermeture** : la liste est enregistrée dans un fichier JSON. Au redémarrage, les fichiers inachevés sont « en pause » ; **Continuer** vérifie d'abord le lien (404, page HTML, taille, ETag) et le raccord des données déjà reçues, puis reprend exactement au bon endroit. Lien mort : on colle un nouveau lien vers le même fichier.
- **Interface** : on colle **un ou plusieurs liens** d'un coup (un par ligne, ou Ctrl+V n'importe où), fenêtre sans cadre, cinq visualiseurs (Carte des octets, Horizon, Orbite, Désert, Désert étendu), une couleur par connexion, colonne de droite avec les débits par connexion et le **journal** du téléchargement, thèmes prédéfinis ou personnalisé, notifications dans l'appli et Windows (réglables par événement).
- **Torrents** (onglet à part, indépendant des téléchargements HTTP) : magnets et fichiers `.torrent`, choix des fichiers, file d'attente, seed jusqu'à un ratio, reprise après fermeture, trackers ajoutés (liste, ou pages lues chaque jour), panneaux déplaçables (liste, général avec graphe, pairs, pairs perdus, fichiers, trackers), tableaux triables aux colonnes réglables, ouverture des `.torrent` et liens `magnet:` depuis Windows (en option). Moteur [anacrolix/torrent](https://github.com/anacrolix/torrent), réglé d'après des essais comparés à qBittorrent ; voir [torrent.md](docs/torrent.md).
- **Français et anglais**, au choix dans Réglages → Affichage (ou automatique, selon Windows). Ajouter une langue = un fichier, comme pour les thèmes et les visualiseurs.
- **Robustesse** : écriture tamponnée et passage sur le disque réglable (seuil et délai), fichiers disparus signalés, données dans `data.db` (SQLite), journaux dans `logs/`.
- **Plafond de débit** global (un bouton à côté des chiffres l'active ou le retire) et par téléchargement (panneau Détails, API).
- **Intégration Windows** (Réglages → Système) : icône dans la zone de notification (ouvrir, tout mettre en pause, tout reprendre, quitter, progression au survol), × ou — qui cachent la fenêtre au lieu de fermer, lancement avec Windows (caché ou non), reprise automatique des téléchargements interrompus par la fermeture, mise en veille empêchée pendant un téléchargement.
- **API HTTP** : les mêmes actions qu'à l'écran, protégées par un jeton, flux d'événements (SSE), **documentation Swagger générée à partir du code** sur `/docs`.
- **Tout se règle dans l'appli** (écran Réglages, en onglets). `settings.json` à côté de l'exe se corrige aussi à la main, appli fermée, pour dépanner (par exemple si le port de l'API est pris).

## Démarrage rapide

Depuis WSL, dans ce dossier :

```bash
cp exemple.env .env                  # config du conteneur de build : vérifier HOST_UID / HOST_GID (id -u ; id -g)
docker compose build                 # image Go + Wails (une fois, puis après un changement du Dockerfile ou de .env)
make test                            # tests : moteur, reprise, liens morts, file d'attente, torrents, API
make installer                       # → build/dist/ngblays-downloader-setup-<version>.exe (exe sans devtools)
```

Les commandes `make` se lancent depuis WSL et s'exécutent dans le conteneur `dev` : utilisé s'il tourne déjà, sinon démarré puis arrêté à la fin de la commande.

Lancer `build/dist/ngblays-downloader-setup-<version>.exe` sous Windows : il installe NgBlays - Downloader pour l'utilisateur courant, sans droits d'administrateur, dans `%LOCALAPPDATA%\Programs\ngblays-downloader`. Pour mettre à jour, relancer simplement un setup plus récent : les réglages et la liste sont conservés (voir [developpement.md](docs/developpement.md#installateur-windows)). L'exe seul (`make build`) reste utilisable en version portable ; c'est une version de développement, avec les devtools (clic droit → Inspecter).

Au premier lancement, l'appli crée à côté de l'exe `settings.json` (dossier Téléchargements de l'utilisateur, jeton aléatoire…), modifiable ensuite dans **Réglages**, `data.db` (listes, journaux des téléchargements, torrents), le dossier `logs/` et le profil WebView2 `EBWebView`. Les données d'une version 2.1 ou antérieure y sont importées au premier démarrage. Toutes ses données sont dans ce dossier : le supprimer suffit à tout effacer (voir [configuration.md](docs/configuration.md#notifications-windows-et-registre) pour les notifications Windows).

Avec `"dev": { "enabled": true }` dans `settings.json` (appli fermée), le bouton **Fichier de test** télécharge un fichier virtuel de 2,4 Go servi par l'appli elle-même, lent et instable exprès : on voit les partages de partie, les coupures et les reprises sans dépendre d'internet.

Pour travailler l'interface sans compiler : `make ui` (Ctrl+C pour arrêter), puis `http://localhost:5173` dans le navigateur Windows (backend simulé).

## Arborescence

```
main.go              assemble réglages, bus, modules, API, fenêtre ; relie les changements de réglages aux modules
internal/
  desktop/           tout ce qui touche à Wails : fenêtre, cycle de vie, pont événements → JS, dialogues (aucun appel système)
  platform/          tout ce qui parle au système (Win32, COM, registre, Explorateur), un sous-paquet par sujet :
                     assoc, autostart, backdrop, dialog, keepawake, mainwin, netpath, proc, shell, shellicon, toast, tray, webview
  core/              contrats (Module, Emitter, HTTP), bus d'événements, journal technique
  settings/          toute la configuration (settings.json)
  store/             data.db (SQLite en Go pur) : ouverture, schéma, migrations
  legacy/            import des fichiers des versions 2.1 et antérieures (config.ini, downloads.json, torrents\)
  notify/            notifications : dans l'appli et/ou Windows, selon les réglages
  icons/             icônes et miniatures des fichiers (shell Windows)
  api/               serveur HTTP (huma) : jeton, SSE, spec OpenAPI, Swagger UI embarqué
  downloader/        moteur, file d'attente, plafond de débit, persistance/reprise, journal, vérification des fichiers, fichier de test
  torrent/           module torrent : file, seed, persistance, moteur anacrolix, pairs perdus, listes de trackers, journal détaillé
  power/             empêche la mise en veille pendant un téléchargement (demande d'alimentation Windows)
frontend/            HTML/CSS/JS sans étape de build (modules ES natifs)
  src/core/          passerelle Wails/simulation, tracker, thème, notifications, infobulles, mise en page à zones, tableaux, utilitaires
  src/i18n/          un fichier par langue (fr = référence, en)
  src/themes/        un fichier par thème
  src/visualizers/   un fichier par visualiseur : bytemap (Carte des octets), horizon, orbit, desert, desert-extended
  src/views/         écrans Téléchargements, Torrents et Réglages
_overlay/            correctifs d'anacrolix/torrent, posés par `make overlay` (voir torrent.md)
packaging/windows/   installateur NSIS (ngblays-downloader.nsi), construit par `make installer`
tools/uiserve/       mini serveur statique pour `make ui`
tools/appicon/       dessine l'icône de l'appli d'après le logo (`make icons`)
docs/                documentation détaillée
```

## Documentation

| Document | Contenu |
|---|---|
| [docs/architecture.md](docs/architecture.md) | Modules, sens des dépendances, réglages à chaud, choix techniques et leurs raisons |
| [docs/developpement.md](docs/developpement.md) | Docker, commandes `make`, boucle de dev, déploiement sur Windows |
| [docs/configuration.md](docs/configuration.md) | Fichiers de l'appli, réglages (`settings.json`), données (`data.db`), journaux, registre, mises à jour, `.env` du build |
| [docs/moteur.md](docs/moteur.md) | Parties, connexions, vol de travail, file d'attente, écriture sur le disque, journal, persistance, reprise vérifiée, liens morts |
| [docs/torrent.md](docs/torrent.md) | Module torrent : moteur anacrolix et réglages validés, file d'attente, reprise, pairs perdus, journal détaillé, correctifs d'anacrolix (overlay) |
| [docs/api.md](docs/api.md) | Routes HTTP, jeton, Swagger (`/docs`), événements |
| [docs/interface.md](docs/interface.md) | Frontend, tracker, colonne de droite, journal, notifications, onglet Torrents, mise en page à zones, tableaux, réglages en onglets |
| [docs/visualiseurs.md](docs/visualiseurs.md) | Ajouter un visualiseur : contrat, données, thème, performances, liste de vérification |
| [docs/themes.md](docs/themes.md) | Ajouter un thème |
| [docs/langues.md](docs/langues.md) | Ajouter une langue, traduire un visualiseur ou un thème |
| [docs/limites.md](docs/limites.md) | Ce que l'appli ne fait pas encore, et ce qui n'a pas été vérifié |
