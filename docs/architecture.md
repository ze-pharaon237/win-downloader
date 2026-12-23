# Architecture

## Vue d'ensemble

```
┌──────────────────────────── ngblays-downloader.exe (processus Go) ─────────────────────────────┐
│                                                                                      │
│  main.go ── settings.json ── data.db ── Bus ── modules ── API ── réglages ── Wails   │
│                                                                                      │
│   ┌───────────┐   Emit()   ┌──────────┐  Subscribe   ┌───────────────────────────┐   │
│   │ settings  │──────────▶│          │─────────────▶│ desktop → runtime.EventsEmit│──┼──▶ WebView2
│   ├───────────┤            │   Bus    │              └───────────────────────────┘   │   (interface)
│   │  notify   │  (abonné à « notify » : notification dans l'appli et/ou Windows)          │
│   ├───────────┤                                                                      │
│   │  icons    │  (icônes et miniatures Windows des fichiers, thread dédié)               │
│   ├───────────┤                                                                      │
│   │  power    │  (demande d'alimentation Windows tant qu'un téléchargement tourne)       │
│   ├───────────┤                                                                      │
│   │ torrents  │  (onglet Torrents : file, seed, moteur anacrolix, voir torrent.md)       │
│   ├───────────┤                                                                      │
│   │downloader │──────────▶│ (core)   │─────────────▶ api : SSE /api/events ─────────┼──▶ clients HTTP
│   └───────────┘            └──────────┘                                              │
│        ▲  Bindings() : méthodes appelées par le JS (window.go.<paquet>.Service)       │
│        ├  Routes()   : routes HTTP documentées (huma → /openapi.json, /docs)          │
│        └  Events()   : événements publiés (documentés dans le flux SSE)               │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

Le téléchargement et l'interface tournent dans des processus différents. Le moteur est dans le processus Go ; le rendu est fait par les processus de WebView2 (`msedgewebview2.exe`), avec la carte graphique. Les animations ne prennent pas de temps au moteur, et le moteur n'attend jamais l'interface (voir « Événements »).

## Modules

Un **module** est une brique fonctionnelle qui implémente `core.Module` :

```go
type Module interface {
    Name() string
    Start(ctx context.Context, emit Emitter) error
    Stop(ctx context.Context) error
    Bindings() []any            // structs exposées au JS
    Routes(h HTTP)              // routes HTTP : h.API (documentées) ou h.Mux (brutes)
    Events() map[string]any     // événements publiés, pour la doc
}
```

`main.go` tient la liste des modules. Ni `desktop` ni l'API ne connaissent un module en particulier. L'interface reçoit la liste des modules démarrés (`info.modules`) et ne crée que leurs onglets (`data-module` dans `index.html`) : un module retiré de `main.go` emporte son onglet. **Ajouter un module** : créer `internal/<nom>/`, implémenter l'interface, ajouter une ligne dans `main.go`. Ses méthodes, ses routes (documentées automatiquement) et ses événements sont alors branchés.

### Sens des dépendances

```
core  ◀──  settings, downloader, torrent, notify, icons, power, api  ◀──  desktop  ◀──  main.go
                    │      store (data.db)  ◀──  downloader, torrent, legacy
                    │                                         │
                    └──────────────▶  platform/*  ◀───────────┘
```

- `core` ne dépend d'aucun paquet du projet, ni de Wails ; seulement de huma, pour le type `huma.API` des routes. Il contient aussi le journal technique (`logger.go`), qui sert de journal à Wails.
- `store` ouvre `data.db` et tient son schéma (migrations par `PRAGMA user_version`) ; `downloader` et `torrent` y gardent chacun leurs tables, sans lire celles de l'autre. `legacy` importe, une fois, les fichiers des versions 2.1 et antérieures (voir [configuration.md](configuration.md#données--datadb)).
- Les modules dépendent de `core` seulement (et de `store` pour leurs données). Ils publient via l'interface `core.Emitter`, sans jamais appeler Wails, ce qui permet de les tester avec un simple `go test` sous Linux.
- Les modules ne se connaissent pas entre eux. En particulier, `downloader` et `torrent` ne lisent pas les réglages : `main.go` leur passe une fonction `func() downloader.Config` (ou `torrent.Config`), relue à chaque usage. `downloader` et `torrent` ne partagent aucun code : les volumes de données (connexions d'un côté, centaines de pairs, de fichiers et de pièces de l'autre) sont trop différents.
- Seul `internal/desktop` importe Wails : `App` (méthodes appelées par le JS sous `window.go.desktop.App`, cycle de vie, dialogues, notifications) et `Run` (options de la fenêtre, démarrage caché). Il ne fait aucun appel système.
- Tout ce qui parle au système est dans `internal/platform/<sujet>` : `assoc` (ouverture des `.torrent` et liens `magnet:`, registre `HKCU\Software\Classes`), `autostart` (registre Run), `backdrop` (matériau DWM), `dialog` (erreur fatale), `instance` (attendre la fin de l'instance précédente après une mise à jour), `keepawake` (demande d'alimentation), `netpath` (le dossier de l'exe est-il sur un partage réseau), `mainwin` (fenêtre principale : handle, et suivi réduite / cachée par `SetWinEventHook` sur un thread dédié), `proc` (temps CPU du processus, pour le journal détaillé des torrents), `shell` (ouvrir, afficher dans l'Explorateur, lancer le setup d'une mise à jour), `shellicon` (icônes et miniatures du shell, COM), `toast` (notifications Windows et leurs icônes), `tray` (zone de notification ; Wails v2 n'en a pas : thread dédié, fenêtre invisible et boucle de messages Win32), `webview` (page WebView2 cachée puis suspendue, par go-webview2, la bibliothèque WebView2 de Wails). Chaque sous-paquet a une API commune à tous les systèmes : l'implémentation Windows est dans `*_windows.go`, une version neutre dans `*_other.go` (tests, `go vet`, `make ui`). Aucun fichier propre à un système n'existe ailleurs.
- `platform` ne connaît ni Wails ni les modules (seulement `core`, pour le journal) : `desktop` et les modules l'appellent, jamais l'inverse.

### Pourquoi pas un `App` qui expose tout ?

Avec un seul `App` exposé au JS, chaque fonctionnalité y ajoute des méthodes, et le fichier finit en fourre-tout. Ici, chaque module expose **sa propre** struct `Service` (via `Bindings()`), qui ne contient que les méthodes destinées à l'interface. Le module lui-même n'est jamais exposé, sinon `Start` et `Stop` deviendraient appelables depuis le JS. `desktop.App` se limite à la fenêtre : cycle de vie, pont événements → JS, boîtes de dialogue natives (choix de dossier, de fichier), notifications Windows (envoi, clic, nettoyage du registre).

### Une seule logique, deux accès

La méthode exposée au JS (`Service.Resume`) et la route HTTP (`POST /api/downloads/{id}/resume`) appellent la même fonction du module. L'écran et l'API ne peuvent donc pas diverger.

## Réglages à chaud

`settings` est le seul propriétaire de la configuration. `main.go` relie ses changements aux modules avec deux crochets :

```go
store.BeforeChange(func(old, new settings.Settings) error { … }) // peut refuser
store.AfterChange(func(old, new settings.Settings) { … })
```

- `BeforeChange` : `downloader.CheckConfig` et `torrent.CheckConfig` créent les dossiers (échec → refusé) ; `api.Apply` ouvre le nouveau port **avant** de fermer l'ancien (occupé → refusé, rien ne change).
- `AfterChange` : `downloader.Reconfigure` (limite de simultanés → la file repart ; tampon, passage sur le disque, journal, vérification des fichiers) ; torrents : file, choix des fichiers ou fin du seed → `tr.Reschedule`, trackers → `tr.TrackersChanged`, réseau, connexions et pièces ou journal détaillé → `tr.RestartEngine` (moteur recréé, torrents rechargés), association → `assoc.Set` ; niveau du journal technique → appliqué.

Rien ne demande de redémarrer l'appli, sauf `dev.enabled` (lu au démarrage) et une modification de `settings.json` à la main.

## Notifications

Les modules ne décident pas comment notifier : ils publient un `core.Note` (`kind`, `id`, titre, texte) sur l'événement `notify`. Le module `notify` lit les réglages et, pour chaque `kind`, émet `notify:show` (notification dans l'appli, durée comprise) et/ou appelle `SendSystem` (notification Windows, implémentée par `desktop.App` avec Wails et `platform/toast`). L'API publie aussi `notify` tel quel, pour ses clients.

## Journaux

| Journal | Fichier | Contenu | Coût pour le téléchargement |
|---|---|---|---|
| Technique | `logs/app-AAAA-MM-JJ.log` | Wails (démarrage, WebView2, erreurs du pont) et backend (API, réglages, erreurs) | Écriture asynchrone, lignes perdues plutôt qu'attendre ; un fichier par jour, gardé 60 jours, sans taille maximale |
| Par téléchargement | table `download_log` de `data.db` | Connexions, coupures, partages, reprises… | Aucun : voir [moteur.md](moteur.md#journal-de-chaque-téléchargement) |

Le journal technique remplace la sortie de Wails (`options.App.Logger`) : Wails lui envoie tout, et le filtrage se fait au niveau réglé dans l'onglet Dev (avertissements et erreurs seulement sans `dev.enabled`). Son emplacement n'est pas réglable : on sait toujours où le chercher. Le journal détaillé des torrents (mode Dev) est aussi dans `logs\`.

## Événements : instantanés à 10 Hz, jamais bloquants

- Le moteur publie un **instantané complet** de tous les téléchargements toutes les 100 ms, et seulement tant que quelque chose bouge. Il n'envoie pas un message par paquet reçu : le pont Go → JS sérialise en JSON, et des milliers de messages par seconde le satureraient.
- L'interface **extrapole** entre deux instantanés : position des têtes avec leur débit (`frontend/src/core/tracker.js`). L'animation tourne à 60 images/s avec 10 messages par seconde ; le panneau des connexions se contente de 5 mises à jour par seconde.
- Le `Bus` diffuse sans jamais attendre un abonné. Un client SSE lent perd des événements, il ne ralentit pas le moteur. Côté interface, une image perdue n'est qu'une image perdue, jamais des octets perdus.

## Choix techniques

| Choix | Raison |
|---|---|
| **Go + Wails v2** | Un `.exe` unique d'environ 33 Mo (15 Mo avant le module torrent, 29 Mo avant SQLite), sans runtime à installer. Sous Windows, Wails n'a pas besoin de CGO, donc on compile depuis Linux sans aucune bibliothèque graphique dans l'image. La v2 est stable (la v3 n'était pas finalisée au moment du choix). |
| **WebView2** | Déjà présent sur Windows 10 et 11. Donne CSS, Canvas 2D et WebGL2 : le rendu des démos se transpose tel quel. |
| **Frontend sans build** | Modules ES natifs : pas de Node ni de npm, rien à installer. Le JS appelle directement `window.go.*` (injecté par Wails), donc on compile avec `-skipbindings` sans générer de fichiers de liaison. |
| **anacrolix/torrent** | Bibliothèque BitTorrent en Go pur (pas de CGO), retenue après des essais comparés à qBittorrent, avec des réglages et trois correctifs à nous (`_overlay/`). Voir [torrent.md](torrent.md). |
| **huma pour l'API** | Spec OpenAPI 3.1 générée à partir des types Go, validation des entrées incluse ; Swagger UI embarqué (hors ligne). Voir [api.md](api.md). |
| **Réglages dans l'appli** | Pas de `.env` de déploiement : on copie l'exe seul, tout se règle à l'écran. `settings.json` (modifiable à la main, appli fermée), `data.db`, `logs\` et le profil WebView2 sont à côté de l'exe : une appli portable, qu'on efface en supprimant son dossier. Contrepartie : ce dossier doit être accessible en écriture. |
| **SQLite pour les données** (`modernc.org/sqlite`, Go pur) | Toutes les données de l'appli dans un fichier, `data.db`, lisible avec n'importe quel outil SQLite. N'écrit que les lignes qui changent (l'ancien `downloads.json` était réécrit en entier toutes les 5 s pendant un téléchargement). Pas de CGO, donc toujours compilé depuis Linux ; coût : +4 Mo d'exe. Les réglages restent dans `settings.json`, à éditer à la main pour dépanner. bbolt (déjà présent via anacrolix) ne coûtait rien, mais il n'est lisible qu'avec du code. |
| **Visualiseurs, thèmes et langues en fichiers autonomes** | Un fichier par visualiseur, thème ou langue, plus une ligne dans un registre ; le Go n'en tient pas de liste (il vérifie seulement la forme de l'identifiant). Un visualiseur ou un thème porte ses propres traductions. Voir [visualiseurs.md](visualiseurs.md), [themes.md](themes.md) et [langues.md](langues.md). |
| **Traduction de l'interface seulement** | Les messages du moteur Go (erreurs, journal, notifications) restent en français : les traduire demanderait de faire passer la langue dans tout le backend, pour peu de gain. L'interface, elle, traduit tout ce qu'elle construit, y compris nombres et unités. |
| **Un seul `.part` préalloué** | Chaque connexion écrit à sa position avec `WriteAt` : pas de morceaux à recoller, et la reprise n'a besoin que des positions. |
| **HTTP/1.1 forcé** côté client | HTTP/2 ferait passer toutes les « connexions » par un seul socket TCP, et le multi-connexion ne servirait plus à rien. |
| **Instance unique** (`SingleInstanceLock` de Wails) | Relancer l'exe remet la fenêtre existante au premier plan, au lieu de lancer deux moteurs sur le même fichier d'état. Indépendant du port de l'API, qui peut être désactivée. |
| **Fenêtre sans cadre** | La barre de titre fait partie du design. Les zones déplaçables sont marquées en CSS par `--wails-draggable: drag`. |
| **Un seul module Go, paquets `internal/`** | Les « modules » de l'appli sont des paquets privés au projet ; l'API publique de l'appli, c'est l'API HTTP. |
