# Module torrent (`internal/torrent`)

Onglet **Torrents** : magnets et fichiers `.torrent`, choix des fichiers, file d'attente, seed, reprise après fermeture. Le module est **indépendant du downloader HTTP** : il a son propre onglet, son propre dossier (`Téléchargements\Torrents` par défaut), sa propre liste, et ne partage aucun code avec lui. Les deux pourront être désactivés séparément.

L'interface est décrite dans [interface.md](interface.md#écran-torrents), les réglages dans [configuration.md](configuration.md), les routes dans [api.md](api.md).

## Fichiers

| Fichier | Rôle |
|---|---|
| `module.go` | Module « torrents » : liste, routes `/api/torrents`, méthodes de l'interface (`window.go.torrent.Service`), création et recréation du moteur |
| `engine.go` | Interface `Engine` / `Handle` : le reste du module ne connaît pas anacrolix (les tests utilisent un faux moteur, `fake_test.go`) |
| `queue.go` | États, file d'attente, fin du seed, relevé à 2 Hz |
| `state.go` | Liste (`torrents`) et `.torrent` (`torrent_meta`) dans `data.db` |
| `pieces.go` | Pièces vérifiées dans `data.db` (`storage.PieceCompletion` d'anacrolix) |
| `legacy.go` | Import des fichiers de `torrents\` laissés par les versions 2.1 et antérieures |
| `snapshot.go` | Lignes de la liste (événement `torrent:list`), activité (pastille de l'onglet, info-bulle de l'icône) |
| `engine_anacrolix.go`, `handle.go`, `engstatus.go` | Moteur réel : un client anacrolix pour tous les torrents ; pairs et trackers lus dans `Client.WriteStatus` (gardé 1,5 s) |
| `peers.go` | Relance des pairs (`peerBook`) |
| `lost.go` | Pairs perdus : connexions fermées, avec ce qu'elles ont apporté et la raison |
| `selfaddr.go` | Notre adresse publique, écartée des pairs à contacter |
| `trackerlist.go` | Listes de trackers lues sur des pages web (Réglages → Torrents), gardées dans `data.db` |
| `open.go` | `.torrent` et liens `magnet:` passés par Windows |
| `journal.go`, `engjournal.go`, `status.go` | Journal détaillé (mode Dev) |

## Moteur : anacrolix/torrent

[anacrolix/torrent](https://github.com/anacrolix/torrent) v1.66.2, en Go pur : pas de CGO, donc la compilation croisée depuis Linux reste possible. Avant d'écrire le module, un banc d'essai l'a comparé à qBittorrent sous Windows, en wifi :

- petit torrent (1,2 Gio) : environ 37 Mio/s après 30 s, comme qBittorrent ;
- gros torrent très partagé (11,5 Gio, beaucoup de leechers) : 17,1 Mio/s de moyenne sur tout le téléchargement, contre environ 10 Mo/s pour qBittorrent, avec les réglages ci-dessous et les correctifs de l'overlay. Les réglages par défaut d'anacrolix plafonnaient vers 1,4 Mio/s.

Ce que ces essais ont fixé, et pourquoi :

| Réglage | Valeur | Raison |
|---|---|---|
| Seed | toujours actif dans le client | Sans lui, anacrolix fait du donnant-donnant strict (100 Kio d'avance au plus) et la réception s'effondre. L'envoi suit le plafond des réglages, jamais « aucun envoi » |
| Pièces en cours (`MaxUnverifiedBytes`) | 512 Mio | 64 Mio par défaut, soit 16 pièces de 4 Mio pour tous les pairs : 26 % de requêtes annulées, 8 % de blocs en double. À 512 Mio, environ +20 % de débit et presque plus de doublons |
| Connexions rapides | 30 tentatives/s, 150 ouvertures par torrent, 300 au total, pair muet abandonné après 7 s | Proche de libtorrent (anacrolix : 10/s, 50, 20 s) : c'est ce qui accélère la découverte des pairs |
| Relance des pairs | réessai après 1 min × nombre d'échecs, oubli au 3ᵉ ; annonce forcée sous 50 pairs en réserve | anacrolix n'essaie chaque pair qu'une fois et ne réannonce qu'à l'intervalle du tracker (souvent 30 min) |
| `DropDuplicatePeerIds` | activé | libtorrent n'accepte qu'une connexion par IP : on garde nous-mêmes la meilleure des deux |

Tous sont réglables dans Réglages → Torrents → Connexions et pièces (bouton « Valeurs recommandées »).

**Création paresseuse** : le moteur n'est créé qu'au démarrage si la liste n'est pas vide, sinon au premier ajout. Qui n'utilise pas les torrents n'a ni port ouvert, ni DHT, ni invite du pare-feu Windows. Il est recréé quand le réseau, les connexions et pièces ou le journal détaillé changent, et ses torrents y sont rechargés. S'il ne démarre pas (port pris), les torrents passent en erreur ; « Reprendre » et l'ajout suivant réessaient.

## États et file d'attente

anacrolix n'a pas de file : un torrent chargé télécharge dès qu'on le lui demande. Le module décide donc du mode de chaque torrent à chaque relevé, dans l'ordre de la liste :

- erreur, pause : arrêté ;
- sans métadonnées : il les cherche (sans prendre de place dans la file) ;
- fichiers pas encore choisis (réglage « choisir les fichiers ») : arrêté, il attend le choix ;
- vérification des pièces : faite par le moteur ;
- fini : seed tant que la règle de fin du seed le veut (fin du téléchargement, ratio, toujours), sinon fini ;
- sinon : téléchargement s'il reste une place (`maxActive`), file d'attente sinon.

Un torrent arrêté **n'est pas dans le client anacrolix** : il n'annonce rien, n'accepte aucun pair et ne garde aucune connexion. Sa progression vient de la base des pièces.

## Persistance et reprise

Dans `data.db` (voir [configuration.md](configuration.md#données--datadb)) :

- `torrents` : la liste dans l'ordre de la file (fichiers choisis, pause, cumuls envoyé / reçu, durées) ; seules les lignes modifiées sont réécrites ;
- `torrent_meta` : le `.torrent` de chaque torrent, pour qu'un magnet repris ne recherche pas ses métadonnées. Menu ⋯ → « Enregistrer le .torrent… » l'écrit où l'on veut (`GET /api/torrents/{id}/torrent` dans l'API) ;
- `pieces` : les pièces vérifiées de tous les torrents, pour ne pas tout relire au démarrage (`pieces.go`, qui remplace la base bbolt d'anacrolix) ;
- `tracker_lists` : copie des listes de trackers lues sur les pages réglées, un tracker par ligne.

Pas de fichiers `.part` : avec eux, anacrolix revérifie à chaque chargement (reprise, rotation de la file) toutes les pièces d'un fichier incomplet.

Les pièces suivent la règle d'anacrolix pour son propre stockage : une pièce vérifiée est notée en mémoire, puis écrite par lots (`Checkpoint`), après que ses données ont été forcées sur le disque. Une pièce invalidée est écrite tout de suite. Une coupure de courant fait donc au pire revérifier des pièces, jamais croire complète une pièce absente.

## Pairs perdus et notre adresse

- **Pairs perdus** : les 500 dernières connexions fermées par torrent. Les rappels d'anacrolix arrivent sous son verrou : ils ne notent que la connexion et l'heure ; la boucle du moteur lit les compteurs une seconde plus tard. Les coupures dues à une pause ne sont pas gardées.
- **Notre adresse** : trackers et PEX nous renvoient notre propre adresse (IP publique + port d'écoute). anacrolix tentait alors en boucle un hole punching vers nous-mêmes. L'IP est reconnue quand deux pairs d'IP différentes la donnent dans la poignée de main étendue (`yourip`), puis l'adresse exacte est écartée (`Client.MarkSelfAddr`, ajouté par l'overlay).

## Liens reçus par le downloader

Un lien `magnet:` collé dans l'onglet Téléchargements ou envoyé à `POST /api/downloads` (extension du navigateur) va au module torrent ; un lien http(s) vers un fichier `.torrent` aussi, selon Réglages → Téléchargements → « Liens vers un fichier .torrent » (`downloads.torrentLinks` : demander, envoyer, télécharger). Le downloader lit le `.torrent` en mémoire et appelle `Module.Add` (sans changer d'onglet) ; la ligne reste dans sa liste, marquée « → Torrents » (état `sent`, `torrentId`), avec un bouton vers le torrent. Branchement dans `main.go` (`downloader.SetTorrent`), logique dans `internal/downloader/torrent.go`.

## Ouverture par Windows

Réglages → Torrents → « Ouvrir les .torrent et les liens magnet » écrit l'association sous `HKCU\Software\Classes` (`internal/platform/assoc`, détail dans [configuration.md](configuration.md)). L'exe lancé avec des liens ou des chemins en arguments les ajoute ; si l'appli tourne déjà, la nouvelle instance les lui passe et s'arrête. Le désinstalleur retire ces clés.

## Journal détaillé (mode Dev)

Avec `dev.enabled` et Réglages → Dev → « Journal détaillé des torrents » : un fichier JSON Lines par vie du moteur dans `logs\` à côté de l'exe (`torrents-AAAAMMJJ-HHMMSS.jsonl`, 10 gardés, 256 Mio au plus chacun ; emplacement non réglable), avec son rapport d'état `-etat.txt`. On y trouve les réglages, une ligne par seconde (débits, pairs, compteurs du client), les ouvertures et fermetures de connexions (raison, auteur), les réponses des trackers, l'état choke / interest des pairs toutes les 10 s, les messages ut_holepunch bruts. Le format est décrit en tête de `journal.go`. Activer ou couper le journal recrée le moteur.

## Correctifs d'anacrolix (overlay)

Seuls les fichiers corrigés sont dans le dépôt, sous `_overlay/anacrolix-torrent/`, avec l'arborescence du module. `make overlay` (appelé par build, release, test et vet) copie le module dans `build/patched/`, y pose ces fichiers et écrit un `go.work` passé à Go. Il s'arrête si la version d'anacrolix change dans `go.mod` (`ANACROLIX_V` du Makefile) : le correctif doit alors être revu. Un `go build` lancé à la main compile anacrolix d'origine.

| Fichier | Correctif |
|---|---|
| `peer_protocol/ut-holepunch/ut-holepunch.go` | `err_code` facultatif. libtorrent, qBittorrent, µTorrent, Deluge envoient connect / rendezvous sans lui (8 octets), et anacrolix coupait le pair relais : 80 % des fermetures sur un gros essaim, et le hole punching ne marchait pas |
| `pexconn.go` | Un message PEX trop rapproché (moins de 45 s) est ignoré au lieu de couper un pair qui envoie des données |
| `selfaddr_ngblays.go` | Ajout de `Client.MarkSelfAddr` (voir « Notre adresse ») |
| `client.go` | Une IP bannie (pièce corrompue) reste bannie. anacrolix range l'IPv4 sur 4 octets mais la cherche sous sa forme IPv6 (`::ffff:a.b.c.d`) dans `badPeerIPPort` : seules les connexions entrantes étaient filtrées, et un pair banni revenait par les connexions sortantes, le hole punching, les trackers, le DHT et le PEX. Test : `ban_ngblays_test.go`, lancé par `make test` |

Deux tickets sont ouverts chez anacrolix : le décodeur ut_holepunch, et l'IP bannie qui reste joignable. Les deux sont corrigés dans l'overlay ; quand une version d'anacrolix corrige l'un d'eux, retirer le fichier correspondant de l'overlay.

## Pièges

- **Jamais de NaN ni d'Inf vers Wails** : la sérialisation échoue et Wails ferme l'appli (erreur fatale). Tous les flottants envoyés passent par `finite()` (test `TestNoNaN`). Les débits par pair d'anacrolix (`DownloadRate`…) valent NaN quand la durée est nulle : ils ne sont pas utilisés.
- **Jamais le verrou d'un torrent (`anHandle.mu`) dans un rappel d'anacrolix** : le retrait d'un torrent appelle anacrolix sous ce verrou, d'où un blocage.
- `go test -race` signale une concurrence **dans** anacrolix (`WriteStatus` lit un minuteur sans verrou), pas dans le module.
- Deux connexions vers le même pair local (IPv4 et IPv6) avec `DropDuplicatePeerIds` : chaque côté peut garder une connexion différente, et les deux meurent. Les tests n'en donnent qu'une adresse.

## Tests

`make test` couvre le module avec un faux moteur (file, seed, persistance, choix des fichiers, recréation du moteur, échec du port) et le moteur réel en local (deux moteurs : seed puis téléchargement par magnet, journal, pairs perdus). Pour un essai réel sur internet, dans le conteneur `dev` :

```bash
TORRENT_LIVE='magnet:?xt=…' TORRENT_LIVE_SECS=120 TORRENT_LIVE_DIR=/workspace/build/live \
  GOWORK=/workspace/build/patched/go.work go test ./internal/torrent -run TestLive -v
```

Le journal détaillé de l'essai est dans `TORRENT_LIVE_DIR/journaux`.
