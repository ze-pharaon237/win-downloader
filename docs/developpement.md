# Développement

Tout se passe dans un conteneur Docker sous WSL. Rien n'est installé sur WSL ni sur Windows.

## Le conteneur `dev`

- `Dockerfile` : image `golang` (version dans `.env`) + CLI Wails installé avec `go install`, et un utilisateur aux mêmes UID et GID que toi, pour que les fichiers générés t'appartiennent.
- `docker-compose.yml` : un service `dev` qui reste allumé (`sleep infinity`). Il monte le projet sur `/workspace` et met en cache les modules et la compilation Go dans deux volumes nommés.
- Toutes les valeurs viennent de `.env` (modèle : `exemple.env`). `docker compose` s'arrête si l'une manque. Ce `.env` ne concerne que le build : l'appli, elle, se configure dans son écran Réglages.

```bash
docker compose build             # construire l'image (après un changement du Dockerfile ou de .env)
docker compose up -d             # garder le conteneur allumé (facultatif : commandes make plus rapides)
docker compose exec dev bash     # shell dans le conteneur
docker compose down              # arrêter (les volumes de cache restent)
```

## Commandes (`make`, à lancer depuis WSL)

Le `Makefile` se lance depuis WSL et passe par `docker compose exec` pour tout ce qui demande Go ou Wails :

- conteneur `dev` déjà allumé : il est utilisé tel quel et reste allumé ;
- conteneur arrêté : il est démarré, la commande s'exécute, puis il est arrêté, même après Ctrl+C ou une erreur. Le code de sortie est celui de la commande.

`make ui` reste au premier plan jusqu'à Ctrl+C. `make clean`, `make i18n-check` et `make viz-check` ne passent pas par le conteneur. Depuis un shell dans le conteneur (`docker compose exec dev bash`), les mêmes cibles s'exécutent directement.

| Commande | Effet |
|---|---|
| `make test` | Tests Go : téléchargement réel avec coupures, reprise après fermeture avec raccord abîmé, lien mort puis nouveau lien, file d'attente et suppression, plafonds de débit, reprise automatique au démarrage, copie de sûreté du fichier d'état, module torrent (faux moteur, puis deux moteurs anacrolix en local), API (jeton, doc générée). Essai torrent réel sur internet : `TestLive`, voir [torrent.md](torrent.md#tests) |
| `make vet` | `go vet` pour Linux et pour Windows |
| `make overlay` | Copie anacrolix/torrent dans `build/patched/` avec les correctifs de `_overlay/` et écrit le `go.work` utilisé par build, release, test et vet (lancé par eux, inutile à la main). S'arrête si la version d'anacrolix de `go.mod` n'est pas celle prévue : voir [torrent.md](torrent.md#correctifs-danacrolix-overlay) |
| `make build` | `wails build -platform windows/amd64 -skipbindings -devtools` → `build/bin/ngblays-downloader.exe` (version lue dans `wails.json`). Exe de **développement** : devtools de WebView2 actives (clic droit → Inspecter : console, erreurs JS) |
| `make installer` | Exe **sans devtools** (`make release` → `build/bin/ngblays-downloader-release.exe`), puis `makensis` → `build/dist/ngblays-downloader-setup-<version>.exe`. Le setup l'installe sous le nom `ngblays-downloader.exe` |
| `make portable` / `make dist` | Exe sans devtools copié en `build/dist/ngblays-downloader-portable-<version>.exe` / setup + portable + `build/dist/SHA256SUMS.txt` : ce que publie la release GitHub |
| `make icons` | Redessine l'icône de l'appli (`build/appicon.png`, `build/windows/icon.ico`) d'après le logo de la barre de titre (`tools/appicon`) ; seulement si le logo change |
| `make i18n-check` | **Depuis WSL** (Node dans un conteneur jetable) : contrôle des fichiers de langue, voir [langues.md](langues.md) |
| `make viz-check` | **Depuis WSL** (idem) : fait tourner chaque visualiseur Canvas 2D dans un faux DOM, à trois tailles, à travers tous les états d'un téléchargement ; échoue sur une exception ou un tracé avec une valeur non finie. Horizon (WebGL) n'est pas couvert |
| `make ui` | Sert `frontend/` sur `UI_DEV_PORT` : interface dans un navigateur, backend simulé |
| `make swagger-ui` | Recopie les 2 fichiers de Swagger UI dans `internal/api/swaggerui/` (après une mise à jour de version) |
| `make fmt` / `make tidy` | `gofmt` / `go mod tidy` |

## Boucle de développement

`wails dev` ne sert à rien ici : sous Linux, il ouvrirait une fenêtre GTK et demanderait d'installer webkit2gtk. On travaille en deux boucles :

1. **Interface** : `make ui`, puis `http://localhost:5173` dans le navigateur Windows. `frontend/src/core/bridge.js` détecte l'absence de Wails et branche `mock.js`, un backend simulé **au même format** que le vrai moteur : parties, partages, coupures, file d'attente, pause/reprise, empreinte. La liste est gardée dans le navigateur : **recharger la page simule une fermeture de l'appli** (les téléchargements reviennent « en pause »). Pour tester les liens morts : un lien contenant `404` échoue tout de suite, un lien contenant `expire` meurt en cours de route (puis coller un autre lien). Rechargement simple avec F5, puisqu'il n'y a pas d'étape de build.
2. **Moteur** : `make test`. Les tests téléchargent depuis le fichier virtuel (contenu déterministe) et vérifient le résultat octet par octet.

Puis `make build` et un essai réel sous Windows.

## Installateur Windows

`make installer` produit `build/dist/ngblays-downloader-setup-<version>.exe` à partir de [packaging/windows/ngblays-downloader.nsi](../packaging/windows/ngblays-downloader.nsi). NSIS (`makensis`) est installé dans l'image Docker ; rien n'est installé sous Windows ni dans WSL.

- **Version** : une seule source, `info.productVersion` dans `wails.json`, de la forme `X.Y.Z.W` (W = numéro de build ; Windows exige 4 nombres, chacun ≤ 65535). `main.go` la lit à la compilation (`go:embed`), Wails la met dans les propriétés de l'exe et `make installer` dans le nom et les propriétés du setup. Chaque `make build` augmente W de 1 dans `wails.json` avant de compiler ; `make release`, `make installer`, `make portable` et `make dist` ne la changent pas (la CI construit ainsi exactement la version de `wails.json`). Pour publier : l'augmenter dans une PR (voir [Releases GitHub](#releases-github)) ; une PR `sans-release` doit garder la version de `main`, donc ne pas commiter le numéro augmenté par `make build`.
- **Installation par utilisateur**, sans droits d'administrateur ni UAC : `%LOCALAPPDATA%\Programs\ngblays-downloader` par défaut (modifiable dans l'assistant ; le dossier doit rester accessible en écriture puisque les données sont à côté de l'exe). Raccourci dans le menu Démarrer, raccourci sur le bureau en option, entrée dans « Applications installées » (clés sous `HKCU`).
- **Mise à jour** : relancer un setup plus récent. Il retrouve le dossier d'installation précédent, ferme l'appli si elle tourne (fermeture normale, comme le bouton ×, puis attente jusqu'à 20 s) et remplace l'exe. `settings.json`, `data.db`, `logs/` et `EBWebView/` ne sont jamais touchés (les fichiers d'une version 2.1 ou antérieure non plus : l'appli les importe à son démarrage). Les téléchargements en cours sont donc retrouvés en pause, comme après une fermeture.
- **WebView2** : s'il manque (anciens Windows 10), le setup lance l'installateur Microsoft qu'il embarque (celui fourni avec Wails, environ 1,7 Mo, qui télécharge le runtime).
- **Désinstallation** (Applications installées, ou `uninstall.exe`) : retire l'exe, les raccourcis, les clés `HKCU` de l'appli, l'enregistrement des notifications Windows et l'ouverture des `.torrent` et liens `magnet:` (les clés partagées seulement si elles sont à nous), puis **demande** s'il faut aussi supprimer les données : `settings.json`, `data.db` (et ses fichiers `-wal`, `-shm`, `-journal`), `logs\`, `EBWebView\`, plus les fichiers d'une version 2.1 ou antérieure jamais importés (`config.ini`, `downloads.json`, `torrents\`, `cache\`). Les fichiers téléchargés ne sont jamais supprimés. En mode silencieux (`/S`), les données sont gardées.
- Le dossier portable (`build/bin`) n'est pas repris par le setup : pour garder la liste et les réglages, copier `settings.json` et `data.db` dans le dossier d'installation, NgBlays - Downloader fermé.

## Releases GitHub

Tout passe par une PR vers `main` ; trois workflows dans `.github/workflows/`, qui construisent avec le même `Dockerfile` qu'en local (`.github/actions/dev-image` : image mise en cache par GitHub, `.env` tiré de `exemple.env`) :

| Workflow | Quand | Rôle |
|---|---|---|
| `version.yml` (vérification `version`) | PR ouverte, nouveau commit, label posé ou retiré | La version de `wails.json` doit être **plus grande** que celle de `main` (et pas déjà publiée). Avec le label **`sans-release`**, elle doit au contraire rester **identique** : pas de release au merge |
| `tests.yml` (vérification `tests`) | PR ouverte, nouveau commit | `make vet` et `make test` |
| `release.yml` | Merge sur `main` (ou à la main) | Si le tag `vX.Y.Z.W` n'existe pas : `make dist`, attestation de provenance des deux exe, release GitHub `vX.Y.Z.W` (tag créé sur le commit fusionné, notes générées à partir des PR) avec le setup, la version portable et `SHA256SUMS.txt`. Sinon (PR `sans-release`) : rien |

Pour vérifier qu'un exe téléchargé vient bien de ce dépôt : `gh attestation verify <exe> --repo <propriétaire>/<dépôt>`.

Réglages du dépôt sur GitHub (à faire une fois) :

- **Label** `sans-release` (Issues → Labels).
- **Règle de branche** (Settings → Rules → Rulesets, cible : branche par défaut) : *Require a pull request before merging* (0 approbation), *Require status checks to pass* avec `version` et `tests` et l'option *Require branches to be up to date before merging*, *Block force pushes*, *Restrict deletions*. Les vérifications n'apparaissent dans la liste qu'après avoir tourné une fois (ouvrir une première PR).
- **Settings → Actions → General** : rien à changer, chaque workflow déclare les droits dont il a besoin.

## Version portable

`make build` produit `build/bin/ngblays-downloader.exe`, **seul fichier à copier** (depuis l'explorateur Windows, `\\wsl$\…\ngblays-downloader\build\bin`). Au premier lancement, l'appli crée à côté de l'exe `settings.json`, `data.db`, `logs/` et `EBWebView/` ; le reste se règle dans l'écran Réglages. Lancer l'exe directement depuis `\\wsl$` peut poser problème au profil WebView2 (dossier réseau) : en cas de fenêtre vide, copier l'exe sur un disque Windows. Sur ce dossier réseau, `data.db` est ouverte sans verrou ni WAL, ce que l'appli signale (essais seulement).

L'exécutable et le setup ne sont pas signés : SmartScreen peut afficher un avertissement au premier lancement (« Informations complémentaires » → « Exécuter quand même »).
