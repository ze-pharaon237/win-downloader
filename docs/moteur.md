# Moteur de téléchargement (`internal/downloader`)

## Vocabulaire

- **Partie** : une plage d'octets `[début, fin)` du fichier. Le fichier est découpé en **N parties** au départ (réglage « parties », 1 à 256).
- **Connexion** : une requête HTTP `Range` en cours. Il y en a **C** par téléchargement (réglage « connexions », 1 à 32).
- Les deux sont réglables par défaut dans Réglages, et pour chaque téléchargement dans le formulaire.

C et N sont indépendants : avec 8 connexions et 32 parties, chaque connexion enchaîne environ 4 parties ; avec 8 connexions et 4 parties, 4 connexions démarrent et les 4 autres viennent couper les parties en cours.

## Déroulement

```
queued ─▶ probing ─▶ downloading ─▶ verifying ─▶ (moving) ─▶ done
   ▲         │            │              │
   │         ▼            ▼              ▼
   │       error  ◀──── error         paused ◀── pause / fermeture de l'appli
   │         │            │              │
   └─────────┴── resume ──┴──────────────┘  (reprise : checking ─▶ downloading)
```

1. **File d'attente** (`queued`) : au plus « téléchargements simultanés » tournent en même temps ; les autres attendent, dans l'ordre d'arrivée.
2. **Sondage** (`probing`) : `GET` avec `Range: bytes=0-0`.
   - `206` + `Content-Range: bytes 0-0/N` → taille connue, plages acceptées ;
   - `200` → une seule connexion, une seule partie ;
   - `404`/`410`, `401`/`403`, ou une page **HTML** → échec « lien » (voir plus bas) ; taille inconnue → refus.
   Le nom vient de `Content-Disposition`, sinon de l'URL, nettoyé des caractères interdits sous Windows ; « (2) » est ajouté s'il existe déjà. On retient aussi `ETag`, `Last-Modified` et `Content-Type` pour la reprise.
3. **Préallocation** : le fichier partiel est créé à la taille finale (`Truncate`), à côté du fichier final (`nom.part`) ou dans le dossier temporaire (`nom.<id>.part`).
4. **Découpage** en N parties égales (au moins 1 Mio chacune), toutes libres.
5. **Transfert** : C goroutines. Chacune prend la **prochaine partie libre** dans l'ordre du fichier, fait `GET Range: bytes=pos-(fin-1)`, lit par blocs de 256 Kio et écrit avec `WriteAt` à la bonne position. Pas de morceaux à recoller.
6. **Empreinte** (`verifying`) : relecture du fichier pour son SHA-256.
7. **Mise en place** : renommage du `.part` en nom final ; si le dossier temporaire est sur un autre disque, copie (`moving`) puis suppression du `.part`.

## Vol de travail

Quand il n'y a plus de partie libre, une connexion qui a fini prend la **seconde moitié de la plus grosse partie restante** d'une autre connexion :

```
avant :  C1 [████████░░░░░░░░░░░░]      C2 : plus rien à faire
après :  C1 [████████░░░░]  C2 → [░░░░░░░░]   (C1 s'arrêtera à la coupe)
```

- La coupe est alignée sur 64 Kio et n'a lieu que s'il reste au moins 4 Mio.
- La fin d'une partie peut reculer pendant qu'une connexion lit : le lecteur relit la fin sous verrou avant chaque bloc et s'arrête à la coupe.
- Marge : la coupe est toujours au moins un bloc (256 Kio) après la position lue, donc une écriture en cours ne la dépasse jamais.

Sans ce mécanisme, la fin d'un téléchargement ne dépend plus que de la connexion la plus lente.

## Coupures, reprises automatiques et types d'échec

- Erreur réseau, réponse autre que `206`, fin de flux prématurée, ou **aucune donnée pendant 20 s** (chien de garde) : la connexion passe en `retry`, attend 0,5 s, 1 s, 2 s… (plafond 8 s, plus un aléa), puis reprend **à sa position**.
- Au-delà de 8 échecs d'affilée sur une connexion, le téléchargement passe en `error` (reprenable).

Chaque échec a un **type** (`errorKind`), qui décide de ce que propose l'interface :

| Type | Causes | Proposé |
|---|---|---|
| `link` | `404`/`410` ; `401`/`403` (2 tentatives) ; page **HTML** au lieu des données ; à la reprise : taille, `ETag`, `Last-Modified` ou contenu différents | Coller un **nouveau lien** vers le même fichier ; ou réessayer l'ancien |
| `network` | serveur injoignable, coupures répétées | Réessayer, ou un autre lien |
| `disk` | écriture, préallocation (espace disque), déplacement | Arrêt immédiat, sans nouvelle tentative |

## Persistance

La liste complète (terminés compris) est enregistrée dans le **fichier d'état** (Réglages → Téléchargements) : à chaque changement d'état, après chaque passage sur le disque (voir ci-dessous), et au plus tard toutes les 30 s. L'écriture se fait hors du chemin des données (goroutine à part) : elle ne ralentit pas les connexions.

Elle se fait **sur place**, sans fichier temporaire ni renommage : une copie `<fichier>.bak` est d'abord écrite et forcée sur le disque, puis le fichier principal. Une coupure de courant pendant l'une des deux écritures laisse toujours l'autre complète, et un fichier principal illisible est relu depuis la copie. Sur place plutôt que « temporaire + renommage » : un Explorateur ouvert sur ce dossier ne voit que deux fichiers modifiés, au lieu d'un fichier qui apparaît et disparaît toutes les quelques secondes (la liste se réorganisait, ce qui faisait scintiller la fenêtre).

```json
{ "version": 1, "downloads": [ {
  "id": "a1b2c3d4e5f6", "url": "https://…", "name": "fichier.iso", "path": "D:\\Téléchargements\\fichier.iso",
  "part": "D:\\Téléchargements\\fichier.iso.part", "size": 2400000000, "ranges": true,
  "etag": "\"5f2c-…\"", "lastModified": "…", "contentType": "application/octet-stream",
  "connections": 8, "parts": 16, "state": "paused", "splits": 3, "drops": 1, "elapsed": 52.4,
  "segments": [ { "start": 0, "pos": 150000000, "end": 150000000, "conn": 0, "done": true }, … ]
} ] }
```

**Règle de sûreté** : on relève les positions, **puis** on force les données du `.part` sur le disque (`Sync`), **puis** on enregistre les positions relevées. Entre deux passages, le fichier d'état garde les positions du **dernier** `Sync`, jamais les positions courantes. Une position enregistrée ne dépasse donc jamais des données réellement écrites, même après une coupure de courant. À la fermeture normale de l'appli, tout est mis en pause, synchronisé et enregistré.

Au démarrage, chaque téléchargement inachevé réapparaît `paused`, avec la mention « Interrompu à la fermeture de l'appli » (ou « fermeture brutale » si l'appli a planté). Ceux qui tournaient ou attendaient à la fermeture sont marqués `interrupted` : avec **Réglages → Système → Reprendre les téléchargements interrompus** (activé par défaut), ils repartent tout seuls 2 s après le démarrage, dans l'ordre de la liste, par la reprise vérifiée habituelle. Un téléchargement mis en pause par l'utilisateur n'est jamais repris automatiquement.

## User-Agent

Toutes les requêtes (sonde, parties, reprises) portent le `User-Agent` réglé dans Réglages → Téléchargements → Requêtes HTTP, appliqué à chaud. Par défaut, celui de Chrome sous Windows : sans en-tête, Go envoie `Go-http-client/1.1`, que des hébergeurs derrière Cloudflare refusent avec un **403** alors que le même lien marche dans un navigateur (constaté sur un lien `dlproxy.uk`). L'en-tête est ajouté par un `RoundTripper` (`uaTransport`) autour du transport HTTP du module.

## Plafond de débit

Seau à jetons (`limit.go`) à deux niveaux : un plafond **global**, partagé par toutes les connexions de tous les téléchargements (Réglages → Téléchargements, ou le bouton à côté des chiffres), et un plafond **propre** à un téléchargement (panneau Détails, `PUT /api/downloads/{id}/limit`, ou `limitMBps` au lancement), conservé dans le fichier d'état. Une connexion respecte les deux.

- Chaque connexion « emprunte » ce qu'elle vient de lire, puis attend le temps de rembourser : juste entre connexions, sans goroutine en plus, sans coût quand aucun plafond n'est actif.
- Sous plafond, une connexion lit par petits morceaux (environ 1/16 s de débit, entre 4 Kio et 256 Kio) : le débit reste régulier et aucune attente n'approche le délai d'inactivité de 20 s, même à 48 connexions.
- Changement à chaud : le seau repart vide, sans rafale.
- Unité : Mo/s (10⁶ octets), comme l'affichage.

## Écriture sur le disque

Trois étages, tous réglables dans Réglages → Téléchargements :

1. **Tampon par connexion** (64 Kio à 4 Mio, 1 Mio par défaut). Une connexion lit le réseau dans son tampon et n'écrit dans le `.part` (`WriteAt`) que lorsqu'il est plein, à la fin de sa partie, sur erreur, ou après 250 ms sans écriture. Moins d'appels système, des écritures plus grosses. Plus de 4 Mio n'apporte rien et coûte de la mémoire (tampon × connexions × téléchargements actifs) ; moins de 256 Kio multiplie les appels sur un débit élevé.
2. **Cache de Windows.** Une écriture terminée est dans la mémoire de Windows, pas encore forcément sur le disque. Windows l'y pousse seul, rapidement : la donnée n'est en danger qu'en cas de **coupure de courant** ou de plantage du système, pas si l'appli se ferme ou plante.
3. **Passage forcé (`Sync`)**, déclenché par un seuil de données écrites **ou** un délai, le premier atteint : 256 Mio ou 5 s par défaut. Le seuil se choisit entre 64 Mio et 2 Gio, le délai entre 1 et 60 s. Une goroutine vérifie toutes les 200 ms, hors du chemin des données ; `Sync` bloque seulement les écritures de ce fichier le temps du vidage.

Pourquoi un seuil **et** un délai : un téléchargement de 2 Go en 20 s passe par le seuil (8 passages à 256 Mio), un téléchargement lent par le délai. Un seuil de 1 ou 2 Gio n'occupe pas de mémoire de NgBlays - Downloader : ce sont des données déjà confiées à Windows. Il rend chaque `Sync` plus long (plusieurs secondes sur un disque dur) et, après une coupure de courant, la reprise vérifiée re-télécharge davantage. 256 Mio est un bon compromis ; sur un SSD, 512 Mio à 1 Gio ne posent pas de problème.

## Journal de chaque téléchargement

Un fichier par téléchargement, `<dossier du journal>/<id>.jsonl`, une ligne JSON par événement : `{"t": horodatage, "l": "info", "c": connexion ou -1, "m": "message"}`. Niveaux : `error`, `warn`, `info` (sonde, reprise, partages, coupures, empreinte, fin), `debug` (prise de partie, connexion ouverte, chaque `Sync`).

**Il ne ralentit jamais le téléchargement** :
- le niveau est vérifié **avant** de mettre en forme le message : un événement filtré ne coûte qu'une comparaison ;
- les connexions déposent l'événement dans une file en mémoire (8 192 places) sans attendre. File pleine → l'événement est perdu et compté, la connexion continue ;
- une goroutine écrit par lots toutes les 300 ms (fichier ouvert en ajout, puis refermé), et publie les nouvelles lignes à l'interface (`downloader:log`).

Un journal est plafonné à 2 Mio (il garde alors le dernier Mio) et supprimé avec la ligne du téléchargement. Pourquoi pas dans `downloads.json` : ce fichier est réécrit en entier à chaque enregistrement ; y mettre les journaux alourdirait chaque écriture, alors qu'un `.jsonl` ne fait qu'ajouter des lignes.

## Vérification des fichiers

Une goroutine vérifie, 2 s après le démarrage puis à l'intervalle réglé (30 s à 10 min, ou jamais), que le fichier de chaque téléchargement terminé (le `.part` pour les autres) existe encore. Un fichier disparu est marqué `missing` : icône d'avertissement sur la ligne, notification « Fichier disparu ». Rien n'est supprimé de la liste. La vérification est aussi faite quand on ouvre un fichier ou son dossier : le message « le fichier n'existe plus » remplace l'ouverture.

## Reprise vérifiée (`checking`)

Avant d'écrire le moindre octet, **Continuer** vérifie :

1. **Le lien** : sondage `Range: bytes=0-0`. Échec « lien » si `404`/`403`…, si le serveur renvoie maintenant du HTML, si la **taille** a changé, ou si l'`ETag` (à défaut `Last-Modified`) a changé.
2. **Le fichier partiel** : présent et à la bonne taille. Sinon, ou si le serveur n'accepte plus les plages, le téléchargement repart de zéro, avec une mention explicite.
3. **Le contenu** : les 64 premiers Kio du fichier sont comparés à ceux du serveur. S'ils diffèrent, ce n'est plus le même fichier → échec « lien ».
4. **Chaque raccord** : pour chaque partie entamée, les 64 Kio juste avant le point d'arrêt sont comparés au serveur. S'ils diffèrent (données jamais arrivées sur le disque…), la partie recule de 4 Mio et on recompare, jusqu'à un endroit sûr.

Le résultat est affiché sous le nom du fichier : « Raccord vérifié sur 6 partie(s) : reprise exacte », ou « … : 4,2 Mo douteux seront re-téléchargés ». Les parties non terminées redeviennent libres et les connexions repartent.

Avec un **nouveau lien**, les mêmes contrôles s'appliquent : il doit mener au même fichier (même taille, même début, raccords identiques). Le test `TestDeadLinkThenNewLink` couvre : lien 404, page HTML, nouveau lien vers un fichier de taille différente (refusé), bon nouveau lien (terminé, empreinte exacte).

## Pause et suppression

- **Pause** : arrête les connexions ; le `.part` et la progression restent. Un téléchargement en attente sort simplement de la file.
- **Supprimer** (avec confirmation dans l'interface) : « Retirer de la liste » ne touche à aucun fichier ; « Retirer et supprimer le fichier » supprime le fichier final s'il est terminé, sinon le fichier partiel. Un téléchargement en cours est d'abord arrêté, et on attend la fermeture du fichier (Windows refuse de supprimer un fichier ouvert).

## Instantanés

Toutes les 100 ms tant que quelque chose tourne (puis une fois après chaque changement), le module publie `downloader:snapshot` :

```json
{ "full": false, "downloads": [ {
  "id": "a1b2c3d4e5f6", "url": "…", "name": "fichier.iso", "path": "…", "part": "…",
  "size": 2400000000, "received": 1490000000, "verified": 0, "speed": 118000000,
  "state": "downloading", "errorKind": "", "notice": "Raccord vérifié sur 6 partie(s) : reprise exacte",
  "connections": 8, "parts": 16, "splits": 5, "drops": 1, "elapsed": 12.6, "missing": false,
  "conns":    [ { "id": 0, "state": "active", "speed": 15200000, "bytes": 190000000, "retryIn": 0 } ],
  "segments": [ { "start": 0, "pos": 190000000, "end": 300000000, "conn": 0, "done": false } ]
} ] }
```

**Envoi incrémental.** Pour que l'historique ne pèse rien, un envoi ordinaire (`full: false`) ne contient que les téléchargements actifs (préparation, vérification, téléchargement, empreinte, déplacement) et ceux qui viennent de cesser de l'être, pour leur état final. La liste complète (`full: true`) part quand la liste ou un téléchargement inactif change (ajout, suppression, pause d'un téléchargement en attente, plafond, fichier disparu…) et toutes les 5 s pendant un téléchargement, par sécurité. L'interface fusionne par `id`. Les clients de l'API peuvent demander `light=true` (sans `conns` ni `segments`).

`conn: -1` : partie encore libre. États d'une connexion : `connecting`, `active`, `retry`, `idle`. Débits en octets/s, moyennes glissantes sur environ 0,6 s.

## Fichier de test virtuel

`GET /dev/testfile?size=2400MB&rate=15MB&fail=0.03` (si `onglet_dev = true` dans `config.ini` et Réglages → Dev → « Fichier de test ») :

- contenu déterministe généré à la volée (les tests vérifient octet par octet, et la reprise peut comparer les raccords) ;
- débit par connexion qui dérive autour de `rate` ; coupure aléatoire avec une probabilité `fail` par seconde et par connexion ;
- servi par `http.ServeContent`, qui gère `Range`, `HEAD` et les `206`.

Les trois paramètres sont obligatoires. Le fichier est servi par l'API : elle doit être activée.
