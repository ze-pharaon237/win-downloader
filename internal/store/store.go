// Package store : data.db, la base SQLite de l'appli, à côté de l'exe. Elle garde toutes les données
// que l'appli gère elle-même : liste des téléchargements et leurs segments, journal de chaque
// téléchargement, torrents et leur .torrent, listes de trackers, pièces vérifiées. Les réglages
// restent dans settings.json (modifiable à la main), les logs dans logs\.
//
// SQLite en Go pur (modernc.org/sqlite) : pas de CGO, la compilation croisée depuis Linux reste
// possible. Le schéma est créé et mis à jour ici (PRAGMA user_version) ; chaque module écrit ses
// propres requêtes sur ses tables.
//
// Disque local : mode WAL et synchronous=NORMAL. Une transaction est atomique, et une coupure de
// courant peut perdre les dernières transactions mais n'abîme jamais la base. data.db-wal et
// data.db-shm existent tant que l'appli tourne.
//
// Partage réseau (exe lancé depuis \\wsl.localhost\… pendant les essais) : le verrouillage et la
// mémoire partagée du WAL n'y fonctionnent pas. La base est alors ouverte sur place sans verrou
// (nolock=1) et en journal classique (data.db-journal, le temps d'une écriture), avec un
// avertissement (Warning). Sans verrou, deux instances écriraient en même temps : l'appli est à
// instance unique (Wails).
package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	_ "modernc.org/sqlite"

	"ngblays-downloader/internal/platform/netpath"
)

// FileName : nom de la base, dans le dossier de l'exe.
const FileName = "data.db"

type DB struct {
	*sql.DB
	path    string
	network bool
}

// Open ouvre (ou crée) la base et met son schéma à jour.
func Open(path string) (*DB, error) {
	network := netpath.IsNetwork(path)
	db, err := sql.Open("sqlite", dsn(path, network))
	if err != nil {
		return nil, err
	}
	// Une seule connexion : les écritures de SQLite sont de toute façon une à la fois, et sans verrou
	// (partage réseau) deux connexions pourraient se marcher dessus.
	db.SetMaxOpenConns(1)
	s := &DB{DB: db, path: path, network: network}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s : %w", path, err)
	}
	return s, nil
}

// dsn : adresse URI de la base (file:), pour pouvoir passer nolock à SQLite.
func dsn(path string, network bool) string {
	p := strings.ReplaceAll(path, `\`, "/") // pas filepath.ToSlash : les tests tournent sous Linux
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x → file:///C:/x ; //serveur/partage → file:////serveur/partage
	}
	p = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(p)
	q := "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if network {
		q += "&nolock=1&_pragma=journal_mode(DELETE)&_pragma=synchronous(FULL)"
	} else {
		q += "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	}
	return "file://" + p + q
}

func (s *DB) Path() string { return s.path }

// Network : base sur un partage réseau, ouverte sans verrou.
func (s *DB) Network() bool { return s != nil && s.network }

// Warning : avertissement à afficher dans l'appli ("" : aucun).
func (s *DB) Warning() string {
	if s == nil || !s.network {
		return ""
	}
	return "data.db est sur un partage réseau (" + s.path + ") : ouverte sans verrou, pour des essais seulement"
}

// Tx exécute f dans une transaction (validée si f ne renvoie pas d'erreur).
func (s *DB) Tx(f func(*sql.Tx) error) error {
	tx, err := s.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// schema : une entrée par version (PRAGMA user_version). Ne jamais modifier une version publiée :
// en ajouter une.
var schema = []string{
	// 1 : passage des fichiers JSON à data.db (v2.2)
	`
	-- Téléchargements HTTP, dans l'ordre de la liste. record : tout l'état en JSON, sauf les segments.
	-- url, name et state ne servent qu'à lire la base avec un outil (colonnes calculées).
	CREATE TABLE downloads (
		id     TEXT PRIMARY KEY,
		pos    INTEGER NOT NULL,
		record TEXT NOT NULL,
		url    TEXT GENERATED ALWAYS AS (json_extract(record, '$.url')) VIRTUAL,
		name   TEXT GENERATED ALWAYS AS (json_extract(record, '$.name')) VIRTUAL,
		state  TEXT GENERATED ALWAYS AS (json_extract(record, '$.state')) VIRTUAL
	);
	-- Segments d'un téléchargement : pos ne dépasse jamais ce qui est écrit sur le disque.
	CREATE TABLE segments (
		download_id TEXT NOT NULL REFERENCES downloads(id) ON DELETE CASCADE,
		n           INTEGER NOT NULL,
		start       INTEGER NOT NULL,
		pos         INTEGER NOT NULL,
		"end"       INTEGER NOT NULL,
		conn        INTEGER NOT NULL,
		done        INTEGER NOT NULL,
		PRIMARY KEY (download_id, n)
	) WITHOUT ROWID;
	-- Journal de chaque téléchargement (affiché dans l'appli), 5 000 lignes au plus par téléchargement.
	-- Pas de clé étrangère : une ligne du journal peut arriver avant le premier enregistrement de la liste.
	CREATE TABLE download_log (
		id          INTEGER PRIMARY KEY,
		download_id TEXT NOT NULL,
		t           TEXT NOT NULL,
		level       TEXT NOT NULL,
		conn        INTEGER NOT NULL DEFAULT 0,
		msg         TEXT NOT NULL
	);
	CREATE INDEX download_log_by_download ON download_log(download_id, id);

	-- Torrents, dans l'ordre de la liste. record : l'état en JSON.
	CREATE TABLE torrents (
		id     TEXT PRIMARY KEY,
		pos    INTEGER NOT NULL,
		record TEXT NOT NULL,
		name   TEXT GENERATED ALWAYS AS (json_extract(record, '$.name')) VIRTUAL,
		magnet TEXT GENERATED ALWAYS AS (json_extract(record, '$.magnet')) VIRTUAL
	);
	-- Le .torrent de chaque torrent (métadonnées), écrit une fois, dès qu'il arrive. Pas de clé
	-- étrangère : il peut arriver avant le premier enregistrement de la liste.
	CREATE TABLE torrent_meta (
		id      TEXT PRIMARY KEY,
		torrent BLOB NOT NULL
	);
	-- Pièces vérifiées (anacrolix), par empreinte du torrent (hexadécimal, comme torrents.id).
	CREATE TABLE pieces (
		infohash TEXT NOT NULL,
		piece    INTEGER NOT NULL,
		complete INTEGER NOT NULL,
		PRIMARY KEY (infohash, piece)
	) WITHOUT ROWID;
	-- Listes de trackers lues sur les adresses des réglages. trackers : un par ligne.
	CREATE TABLE tracker_lists (
		url        TEXT PRIMARY KEY,
		trackers   TEXT NOT NULL DEFAULT '',
		fetched_at TEXT NOT NULL DEFAULT '',
		tried_at   TEXT NOT NULL DEFAULT '',
		error      TEXT NOT NULL DEFAULT ''
	);
	`,
}

func (s *DB) migrate() error {
	var v int
	if err := s.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(schema) {
		return fmt.Errorf("base créée par une version plus récente de l'appli (schéma %d, connu : %d)", v, len(schema))
	}
	for ; v < len(schema); v++ {
		err := s.Tx(func(tx *sql.Tx) error {
			if _, err := tx.Exec(schema[v]); err != nil {
				return fmt.Errorf("schéma %d : %w", v+1, err)
			}
			_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}
