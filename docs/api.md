# API HTTP (`internal/api`)

L'API offre les mêmes actions que l'interface, qui passent par les mêmes fonctions des modules. Adresse, jeton et documentation se règlent dans **Réglages → API**, à chaud.

## Documentation Swagger, générée à partir du code

- `GET /docs` : Swagger UI (bouton « Authorize » pour le jeton, « Try it out » sur chaque route) ;
- `GET /openapi.json` (ou `.yaml`) : la spec OpenAPI 3.1.

La spec est produite au démarrage par [huma](https://huma.rocks) à partir des **types Go** des routes : chemins, paramètres, corps, réponses, limites (`minimum`, `maximum`, `enum`), descriptions (`doc:"…"`). Il n'y a ni commentaires d'annotation à tenir à jour, ni étape de génération : la doc ne peut pas dériver du code. Les entrées sont **validées** selon ces mêmes types (erreur `422` détaillée sinon).

Swagger UI est **embarqué dans l'exe** (2 fichiers, ~1,6 Mo, copiés de `github.com/swaggo/files` par `make swagger-ui`) : la doc fonctionne sans internet. `/docs` et `/openapi.json` sont publics quand la doc est activée (ils ne contiennent aucun secret), et répondent `404` sinon.

**Pourquoi huma plutôt que swaggo/swag ?** swag génère la spec à partir de commentaires, qu'il faut écrire et maintenir à côté du code, plus une étape `swag init` à chaque build. huma lit directement les types : ajouter une route documentée, c'est déclarer sa fonction.

## Authentification

Toutes les routes `/api/*` (sauf `/api/health`) exigent le jeton de Réglages → API :

- en-tête `Authorization: Bearer <jeton>` ;
- ou paramètre `?token=<jeton>`, pour `EventSource` qui ne sait pas envoyer d'en-tête.

Erreurs au format RFC 9457 (`application/problem+json`) : `{"title":"…","status":401,"detail":"…"}`.

## Routes

| Méthode | Route | Effet |
|---|---|---|
| GET | `/api/health` | `{"status":"ok"}`, sans jeton |
| GET | `/api/events` | Flux SSE de tous les événements ; `?light=true` : instantanés sans `conns` ni `segments` |
| GET | `/api/downloads` | Liste des instantanés ; `?active=true` : seulement les actifs ; `?light=true` : sans `conns` ni `segments` |
| POST | `/api/downloads` | `{"url":"https://…","connections":8,"parts":32}` (les deux derniers facultatifs) → `202 {"id":"…"}` ; démarre ou entre dans la file |
| POST | `/api/downloads/batch` | `{"urls":["https://…","https://…"],"connections":8,"parts":32}` (1 à 1000 liens ; réglages appliqués à chacun) → `202 {"ids":[…]}` dans l'ordre des liens. Tous les liens sont vérifiés d'abord : un seul invalide → `400` qui le désigne, et rien n'est lancé |
| GET | `/api/downloads/{id}` | Un instantané (`missing: true` si le fichier a disparu du disque) |
| GET | `/api/downloads/{id}/log` | Journal du téléchargement : `[{"t":…,"l":"info","c":2,"m":"…"}]`, les dernières lignes |
| POST | `/api/downloads/{id}/resolve` | État `exists` (fichier déjà présent) : `{"action":"rename"}` ou `{"action":"replace"}`. État `torrent` (fichier `.torrent`) : `{"action":"torrent"}` (l'envoyer au module torrent) ou `{"action":"download"}` (le télécharger). → `202`. Annuler = `DELETE` |
| POST | `/api/downloads/{id}/pause` | `204` ; le `.part` est conservé |
| PUT | `/api/downloads/{id}/limit` | `{"limitMBps":5}` → `204` ; plafond propre à ce téléchargement, à chaud ; `0` le retire (le plafond global reste) |
| POST | `/api/downloads/pause-all` | `{"count":n}` ; tout ce qui tourne ou attend (pas de reprise automatique au démarrage) |
| POST | `/api/downloads/resume-all` | `{"count":n}` ; remet dans la file tout ce qui est en pause (pas les échecs ni les fichiers déjà présents) |
| POST | `/api/downloads/{id}/resume` | Corps facultatif `{"url":"nouveau lien"}` → `202` ; reprise vérifiée |
| DELETE | `/api/downloads/{id}?deleteFile=true` | `204` ; sans `deleteFile`, les fichiers restent |
| GET | `/api/torrents` | Liste des torrents, dans l'ordre de la file (même format que l'événement `torrent:list`) |
| POST | `/api/torrents` | `{"source":"magnet:?…"}` (magnet, empreinte ou chemin d'un `.torrent`), ou `{"torrent":"<base64>"}` ; `"paused":true` facultatif → `202 {"id":"<empreinte>"}`. `409` déjà dans la liste, `503` moteur torrent indisponible (port d'écoute pris, appli déjà ouverte) |
| POST | `/api/torrents/{id}/pause`, `/resume` | `202` ; `resume` relance aussi le seed d'un torrent fini, ou réessaie un torrent en erreur |
| POST | `/api/torrents/{id}/recheck` | `202` ; revérifie les fichiers (état `checking`, sans échange), puis le torrent reprend son état ; `409` avant les métadonnées |
| DELETE | `/api/torrents/{id}?deleteFiles=true` | `204` ; sans `deleteFiles`, les fichiers restent |
| GET | `/api/torrents/{id}/torrent` | Le fichier `.torrent` (`application/x-bittorrent`, nom proposé par `Content-Disposition`) ; `409` avant les métadonnées |
| GET | `/api/torrents/{id}/files` | Fichiers (chemin, taille, octets vérifiés, choisi) ; vide avant les métadonnées |
| PUT | `/api/torrents/{id}/files` | `{"wanted":[true,false,…]}` → `202` ; vaut confirmation pour un torrent qui attend le choix des fichiers |
| GET | `/api/torrents/{id}/peers` | Pairs connectés : adresse, client, origine, uTP, chiffré, débits, reçu, envoyé, part possédée, durée |
| GET | `/api/torrents/{id}/lost` | Pairs perdus : les 500 dernières connexions fermées (adresse, client, origine, reçu, envoyé, durée, heure, raison, coupée par le pair ou par nous) et leur total |
| GET | `/api/torrents/{id}/trackers` | Trackers : statut, seeds, leechers, pairs reçus, dernière et prochaine annonce, erreur |
| GET | `/api/torrents/trackerlists`, POST `…/refresh` | Listes de trackers lues sur les pages des réglages |
| GET | `/api/settings` | Tous les réglages (jeton compris) |
| PUT | `/api/settings` | Remplace les réglages : validés, appliqués à chaud ; `400` si refusés (ex. port occupé) |
| GET | `/dev/testfile` | Fichier virtuel de test, public, hors doc ; seulement avec `dev.enabled` dans `settings.json` (voir [moteur.md](moteur.md)) |

**Plafond** : `POST /api/downloads` et `/batch` acceptent aussi `"limitMBps"` (0 à 10000), le plafond propre à chaque téléchargement lancé. Le plafond global se règle dans les réglages (`downloads.limitOn`, `downloads.limitMBps`).

**Liens torrent** : `POST /api/downloads` et `/batch` acceptent aussi les liens `magnet:`, envoyés directement au module torrent (état `sent`, `torrentId` : empreinte du torrent ; sans module torrent : `400`). Un lien http(s) vers un fichier `.torrent` (nom en `.torrent` ou type `application/x-bittorrent`) suit le réglage `downloads.torrentLinks` : `ask` → état `torrent`, en attente de `/resolve` ; `torrent` → envoyé au module torrent (état `sent`, rien n'est écrit dans le dossier) ; `download` → téléchargé comme un autre fichier. C'est le chemin de l'extension du navigateur.

**Fichier déjà présent** : `POST /api/downloads` et `/batch` acceptent `"ifExists"`. Absent : le téléchargement s'arrête dans l'état `exists` et attend une décision (dans l'appli ou par `/resolve`). `"rename"` : télécharger sous « nom (2) ». `"replace"` : remplacer le fichier à la fin.

Codes : `404` id inconnu, `409` action impossible dans l'état actuel (ex. reprendre un téléchargement en cours), `400` valeur refusée.

## Événements (SSE)

```
event: downloader:snapshot
data: {"full":false,"downloads":[…]}

event: settings:changed
data: {"ui":{…},"downloads":{…},"api":{…}}

event: api:status
data: {"running":true,"addr":"127.0.0.1:8787","docs":true}

event: downloader:log
data: {"entries":{"a1b2c3d4e5f6":[{"t":"…","l":"warn","c":3,"m":"coupure : …"}]}}

event: notify
data: {"kind":"done","id":"a1b2c3d4e5f6","title":"Téléchargement terminé","body":"fichier.iso"}
```

Pour un torrent, `notify` porte aussi `"tab":"torrents"` et `id` est l'empreinte (`done` seulement pour l'instant).

`notify` est publié pour chaque événement notifiable (`done`, `error`, `linkDead`, `exists`, `torrentLink`, `missing`, `doubtful`, `queueDone`, `apiError`), quels que soient les réglages de notification : un client de l'API décide lui-même quoi en faire.

**`downloader:snapshot` est incrémental.** Avec `"full": true`, c'est la liste complète, dans l'ordre : elle remplace la précédente. Avec `"full": false` (la plupart des envois pendant un téléchargement), seuls les téléchargements actifs et ceux qui viennent de cesser de l'être sont présents : les autres n'ont pas changé, fusionne par `id`. Une liste complète part après chaque changement de la liste ou d'un téléchargement inactif, et toutes les 5 s pendant un téléchargement. Un client qui se connecte en cours de route commence donc par `GET /api/downloads`. Un client qui n'anime rien ajoute `?light=true` : sans les connexions et les plages, un instantané pèse quelques centaines d'octets.

Le schéma de chaque événement est dans la spec (route `/api/events`). Un commentaire `: ping` part toutes les 15 s. Un client trop lent perd des événements : il ne bloque jamais le moteur. Changer l'adresse de l'API coupe les flux ouverts : les clients se reconnectent sur la nouvelle.

## Exemples

```bash
TOKEN=…   # Réglages → API → Copier
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
     -d '{"url":"https://exemple.org/gros.iso","connections":12,"parts":48}' http://127.0.0.1:8787/api/downloads
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
     -d '{"urls":["https://exemple.org/a.iso","https://exemple.org/b.iso"]}' http://127.0.0.1:8787/api/downloads/batch
curl -X POST -H "Authorization: Bearer $TOKEN" -d '{"url":"https://miroir.exemple.org/gros.iso"}' \
     http://127.0.0.1:8787/api/downloads/a1b2c3d4e5f6/resume
curl -N "http://127.0.0.1:8787/api/events?token=$TOKEN"
```

## Ajouter des routes

Dans le module concerné, méthode `Routes(h core.HTTP)` :

```go
type out struct{ Body MonType }
huma.Register(h.API, huma.Operation{OperationID: "ma-route", Method: http.MethodGet,
    Path: "/api/xxx/{id}", Summary: "…", Tags: []string{"Mon module"}},
    func(ctx context.Context, in *struct{ ID string `path:"id"` }) (*out, error) { … })
```

La route apparaît aussitôt dans `/docs`. Pour une route hors documentation (comme `/dev/testfile`, qui gère elle-même les `Range`), utiliser `h.Mux`. Les événements publiés par un module se déclarent dans `Events()` pour apparaître dans la doc du flux SSE. L'API elle-même n'a pas à être modifiée.
