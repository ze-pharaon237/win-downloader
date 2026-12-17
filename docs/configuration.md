# Configuration

| Fichier (à côté de `ngblays-downloader.exe`) | Lu par | Contenu | Qui le modifie |
|---|---|---|---|
| `config.ini` | `ngblays-downloader.exe`, au démarrage | Déploiement : onglet Dev, valeurs **forcées** | Toi, à la main (créé commenté au premier lancement) |
| `settings.json` | `ngblays-downloader.exe` | **Toutes** les préférences de l'appli | L'écran **Réglages** (ou l'API `PUT /api/settings`) |
| `downloads.json` (fichier d'état, déplaçable) | `ngblays-downloader.exe` | Liste des téléchargements, pour les reprendre après une fermeture | Le moteur |
| `logs/ngblays-downloader.log` (déplaçable) | toi | Journal technique : Wails + backend | L'appli |
| `logs/telechargements/<id>.jsonl` (dossier déplaçable) | l'écran, toi | Journal de chaque téléchargement | Le moteur |
| `cache/notifications/` | Windows | Icônes des notifications Windows (une par type d'événement), recréées au besoin | L'appli |
| `EBWebView/` | WebView2 | Profil du navigateur intégré : cache, stockage de la page | WebView2 |
| `.env` du dépôt (modèle `exemple.env`) | `docker compose` | Construction de l'image de **build** uniquement | Toi, une fois |

**Tout est dans le dossier de l'exe** : rien dans `%APPDATA%` ni `%LOCALAPPDATA%`. Supprimer ce dossier efface toute trace de l'appli, sauf les éventuelles clés de notification Windows (voir plus bas). Ce dossier doit donc être accessible en écriture (pas `C:\Program Files`). Seuls les fichiers téléchargés vont ailleurs : le dossier Téléchargements de l'utilisateur, sauf si un autre dossier est réglé.

**`EBWebView`** est indispensable : c'est le dossier de données de WebView2 (cache, stockage local, état du moteur de rendu). Sans lui, WebView2 en créerait un dans `%LOCALAPPDATA%`. Il est recréé s'il est supprimé.

## Déploiement : `config.ini`

Créé au premier lancement, entièrement commenté. Lu **au démarrage seulement**, jamais réécrit par l'appli. Une clé ou une section inconnue empêche le démarrage avec un message qui donne la ligne.

```ini
[interface]
; true : onglet « Dev » des Réglages visible ET ses réglages appliqués
onglet_dev = false

[forcer]
; chemin du réglage dans settings.json = valeur imposée au démarrage
api.addr = 127.0.0.1:8788
api.enabled = false
downloads.maxActive = 1
```

**`onglet_dev`.** Faux par défaut. Les réglages de l'onglet Dev (fichier de test, fichier et niveau du journal technique) restent dans `settings.json` dans tous les cas : passer `onglet_dev` à `false` les met en sommeil sans les effacer, et les remettre à `true` les retrouve tels quels. Dev désactivé :
- le bouton « Fichier de test » et la route `/dev/testfile` disparaissent ;
- le journal technique ne garde que les **avertissements et erreurs**, dans `logs/ngblays-downloader.log` (chemin par défaut).

**`[forcer]`.** Pour dépanner une appli qui ne démarre plus correctement (port de l'API pris par une autre application, par exemple) sans toucher à `settings.json` :
- la clé est le chemin du réglage dans `settings.json` (majuscules indifférentes) : `api.addr`, `downloads.connections`, `ui.theme`… ; la valeur est convertie selon le type du réglage (`true`/`false`, nombre, texte). Un chemin inconnu ou une valeur invalide empêche le démarrage ;
- au démarrage, les valeurs forcées remplacent celles de `settings.json` **en mémoire seulement** ; le fichier garde ses valeurs ;
- l'écran Réglages marque ces champs d'un badge **forcé** ;
- si tu modifies un réglage forcé dans l'appli, c'est ta nouvelle valeur qui s'applique **et** qui est enregistrée, jusqu'au prochain démarrage, où `config.ini` reprend la main. Les autres réglages forcés restent forcés, et ne sont jamais écrits dans `settings.json` à ta place.

## Préférences : `settings.json`

Créé au premier lancement avec un état initial, puis modifié depuis l'écran Réglages. Chaque changement est validé, appliqué **à chaud** puis enregistré (écriture atomique). Une valeur refusée n'est pas enregistrée et l'erreur s'affiche en haut de l'écran. Chaque champ texte, nombre ou chemin a un bouton **Par défaut**.

```jsonc
{
  "ui": {
    "lang": "auto",                   // "auto" (langue de Windows) ou id d'un fichier de frontend/src/i18n : "fr", "en"
    "visualizer": "bytemap",          // id d'un fichier de frontend/src/visualizers
    "theme": "braise",                // id d'un fichier de frontend/src/themes, ou "custom"
    "custom": { "bg": "#0b0908", "accent": "#ffb347", "ok": "#3ddc97", "err": "#ff5a4e",
                "palette": ["#ffb347", "#3dd6c8", "… 16 couleurs, une par connexion"] },
    "reduceMotion": false,
    "connPanel": true,                // panneau des débits par connexion
    "sidePanel": true,                // colonne de droite ouverte
    "glass": {                        // transparence de la fenêtre, indépendante du thème
      "enabled": false,
      "effect": "acrylic",            // acrylic (flou) | mica | tabbed (Mica alternatif) | clear (verre net, sans flou)
      "opacity": 72,                  // 10 à 100 : opacité du fond de l'appli par-dessus l'effet
      "panels": true,                 // liste, colonne de droite, détails translucides eux aussi
      "grain": true,                  // grain de verre dépoli
      "rim": true                     // reflet sur le bord de la fenêtre
    }
  },
  "downloads": {
    "dir": "C:\\Users\\moi\\Downloads",
    "tempDir": "",                    // fichiers .part ; vide = à côté du fichier final
    "connections": 8,                 // 1 à 32
    "parts": 16,                      // 1 à 256
    "maxActive": 3,                   // 1 à 16
    "stateFile": "C:\\Outils\\ngblays-downloader\\downloads.json",
    "bufferKiB": 1024,                // 64 … 4096, tampon par connexion
    "syncMiB": 256,                   // 64 … 2048, données écrites avant de forcer le disque
    "syncDelaySec": 5,                // 1 à 60
    "checkEverySec": 60,              // 0 (jamais), 30, 60, 300, 600
    "limitOn": false,                 // plafond de débit global activé (bouton à côté des chiffres)
    "limitMBps": 20,                  // 1 à 10000 Mo/s, gardé quand le plafond est désactivé
    "userAgent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) … Chrome/131.0.0.0 Safari/537.36"  // une ligne, 512 caractères max.
  },
  "system": {
    "tray": true,                     // icône dans la zone de notification
    "closeToTray": false,             // × et Alt+F4 cachent la fenêtre au lieu de quitter
    "minimizeToTray": false,          // — cache la fenêtre au lieu de la réduire
    "autostart": false,               // lancer avec Windows (registre HKCU …\Run)
    "startHidden": true,              // lancé avec Windows : sans fenêtre, seulement l'icône
    "resumeOnStart": true,            // reprendre ce que la fermeture a interrompu
    "preventSleep": true,             // pas de mise en veille pendant un téléchargement
    "keepScreenOn": false             // … et écran allumé
  },
  "journal": {
    "enabled": true,                  // journal de chaque téléchargement
    "level": "info",                  // error | warn | info | debug
    "dir": "C:\\Outils\\ngblays-downloader\\logs\\telechargements"
  },
  "notify": {
    "durationSec": 6,                 // 2 à 60, notifications dans l'appli
    "events": {                       // done, error, linkDead, exists, missing, doubtful, queueDone, apiError
      "done": { "app": true, "system": true }
    }
  },
  "api": {
    "enabled": true,
    "addr": "127.0.0.1:8787",
    "token": "… 32 caractères aléatoires …",
    "docs": true                      // /docs (Swagger UI) et /openapi.json
  },
  "dev": {                            // appliqué seulement si config.ini : onglet_dev = true
    "testFile": true,                 // /dev/testfile et le bouton « Fichier de test »
    "logFile": "C:\\Outils\\ngblays-downloader\\logs\\ngblays-downloader.log",
    "logLevel": "info"                // error | warn | info | debug | trace
  }
}
```

| Réglage | Effet d'un changement |
|---|---|
| Dossier de destination, dossier temporaire | Pour les **nouveaux** téléchargements (les autres gardent leurs chemins). Le dossier est créé ; impossible → refusé. |
| Dossier temporaire sur un autre disque | Le `.part` y est écrit, puis **copié** vers la destination à la fin (état « Déplacement… »). Sur le même disque, simple renommage. |
| Connexions, parties | Valeurs proposées dans le formulaire ; chaque téléchargement peut avoir les siennes. |
| Téléchargements simultanés | Immédiat : une valeur plus haute lance la file d'attente, une plus basse laisse finir ceux en cours. |
| Fichier d'état | La liste est écrite tout de suite au nouvel endroit ; l'ancien fichier reste où il était. |
| Tampon par connexion | Pour les téléchargements **lancés ensuite**. Mémoire ≈ tampon × connexions × téléchargements actifs (1 Mio × 8 × 3 = 24 Mio). |
| Écriture sur le disque (Mio, délai) | Immédiat. Voir [moteur.md](moteur.md#écriture-sur-le-disque). |
| Vérification des fichiers | Immédiat ; un changement déclenche aussi une vérification. |
| Plafond de débit global | Immédiat, pour toutes les connexions en cours. |
| Système : icône, × et — | Immédiat. Icône retirée alors que la fenêtre est cachée : la fenêtre revient. |
| Système : lancement avec Windows | Immédiat (valeur du registre écrite ou retirée). |
| Système : reprise au démarrage | Au prochain démarrage. |
| Système : mise en veille, écran | Immédiat (vérifié toutes les 2 s pendant un téléchargement). |
| Journal : activé, niveau, dossier | Immédiat. Un nouveau dossier vaut pour les écritures suivantes ; les anciens journaux restent où ils étaient. |
| Notifications | Immédiat. |
| API : activée, adresse | Le nouveau port est ouvert **avant** de fermer l'ancien : port occupé → refusé, rien ne change. |
| API : jeton, docs | Immédiat, sans redémarrer le serveur. |
| Dev : fichier et niveau du journal technique | Immédiat (le fichier est rouvert). |

## Notifications Windows et registre

Une notification Windows exige que l'appli soit **enregistrée** auprès de Windows. Wails le fait, au premier envoi seulement, dans la partie utilisateur du registre (`HKEY_CURRENT_USER`, donc **sans droits administrateur**) : `Software\Classes\AppUserModelId\ngblays-downloader.exe`, un identifiant COM sous `Software\Classes\CLSID`, et `Software\ngblays-downloader.exe`. Il dépose aussi l'icône dans `%TEMP%`.

Tant qu'aucun événement n'a la case « Windows » cochée, rien n'est écrit. L'appli y ajoute ses icônes d'événement dans `cache/notifications/` à côté de l'exe. Le bouton **Retirer l'enregistrement Windows** (Réglages → Notifications) efface ces clés et ces icônes ; elles seront recréées à la prochaine notification Windows si une case reste cochée. `%TEMP%` n'est pas vidé au redémarrage de Windows (seul l'Assistant Stockage le nettoie, s'il est activé).

**Pourquoi un état initial ici, alors que le reste du projet n'a pas de valeurs par défaut ?** Le principe « pas de valeur par défaut » concerne la configuration des scripts et du build (`.env` du dépôt) : rien ne doit être rempli en silence. Une appli de bureau, elle, doit démarrer sans qu'on écrive de fichier : l'état initial est écrit **en clair** dans `settings.json` au premier lancement, visible et modifiable dans l'écran Réglages. Un fichier invalide (JSON cassé, valeur hors limites) empêche le démarrage avec un message qui donne le chemin : il n'est jamais écrasé en silence.

Le fichier est créé avec les droits `0600` : il contient le jeton.

**Joindre l'API depuis Docker ou WSL** : mets `0.0.0.0:8787` dans Réglages → API (ou `api.addr` dans `[forcer]` si l'appli ne démarre plus) et autorise le port dans le pare-feu Windows au premier lancement. Le jeton devient alors indispensable.

- **WSL en mode NAT** (par défaut ; `wslinfo --networking-mode` affiche `nat`) : depuis WSL, `127.0.0.1` désigne WSL lui-même. Windows est joignable à l'adresse de la passerelle, qui change à chaque redémarrage de WSL :
  ```sh
  WIN=$(ip route show default | awk '{print $3}')
  curl -H "Authorization: Bearer $JETON" http://$WIN:8787/api/downloads
  ```
  Les conteneurs Docker lancés dans WSL passent par la même adresse ; passe-la-leur en variable d'environnement au lancement.
- **WSL en mode « mirrored »** (`networkingMode=mirrored` dans `%USERPROFILE%\.wslconfig`) : `127.0.0.1:8787` fonctionne depuis WSL, même avec l'adresse d'écoute `127.0.0.1`.
- **Docker Desktop** : `host.docker.internal` désigne Windows.

## Lancement avec Windows et registre

**Réglages → Système → Lancer avec Windows** écrit la valeur `ngblays-downloader` sous `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run` (sans droits administrateur) : `"<chemin de l'exe>" --autostart`. Elle est réécrite à chaque démarrage tant que le réglage est actif (l'exe a pu être déplacé). Désactiver le réglage retire la valeur seulement si elle désigne **cet** exe : une autre copie de l'appli garde son propre réglage. Le désinstalleur la retire. Avec `--autostart` et « Démarrer caché », la fenêtre ne s'ouvre pas : seule l'icône de la zone de notification apparaît (sans icône, la fenêtre démarre simplement réduite).

C'est, avec l'enregistrement des notifications Windows, la seule chose que l'appli range hors de son dossier.

## Fichier d'état : `downloads.json`

Écrit par le moteur, à ne pas modifier à la main (format dans [moteur.md](moteur.md#persistance)), avec sa copie de sûreté `downloads.json.bak` à côté. S'il est illisible au démarrage, la copie est relue ; si elle l'est aussi, le fichier est renommé `downloads.json.illisible-<horodatage>` et l'appli démarre avec une liste vide (message en haut de l'écran Téléchargements).

## Build : `.env`

Sert **uniquement** au conteneur de développement et de build. Aucune valeur par défaut : `docker compose` s'arrête si une variable manque.

| Variable | Rôle |
|---|---|
| `GO_IMAGE` | Image Go de base, ex. `golang:1.26-bookworm` |
| `WAILS_VERSION` | Version du CLI Wails, doit correspondre à `go.mod` (ex. `v2.17.2`) |
| `HOST_UID`, `HOST_GID` | Ton UID et ton GID WSL (`id -u`, `id -g`) |
| `UI_DEV_PORT` | Port de `make ui` (exposé sur `127.0.0.1` uniquement) |
