package torrent

// Pièces vérifiées, pour anacrolix : table pieces de data.db (une ligne par pièce dont l'état est
// connu), à la place de la base bolt qu'anacrolix ouvrirait dans son propre fichier.
//
// Comme le tampon qu'anacrolix met autour de sa base bolt (storage/buffered-piece-completion.go),
// une pièce complète n'est pas écrite tout de suite : le stockage de fichiers force d'abord ses
// données sur le disque, puis appelle Checkpoint avec un lot de pièces (une transaction). Le
// téléchargement n'attend donc jamais la base. Après un arrêt brutal, les pièces du dernier lot
// non écrit sont simplement revérifiées. Une pièce incomplète ou inconnue est écrite tout de suite
// (rare : vérification ratée, revérification).

import (
	"database/sql"
	"iter"
	"sync"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/anacrolix/torrent/types/infohash"

	"ngblays-downloader/internal/store"
)

type pieceStore struct {
	db *store.DB

	// sérialise Checkpoint et DeleteTorrent : un lot ne réécrit pas un torrent qu'on vient d'oublier.
	// Pris avant mu.
	persistMu sync.Mutex

	mu      sync.RWMutex
	overlay map[metainfo.PieceKey]g.Option[bool] // état connu, pas encore (ou pas encore relu) en base
	dirty   map[metainfo.PieceKey]struct{}       // pièces complètes à écrire au prochain Checkpoint
}

var _ interface {
	storage.PieceCompletion
	storage.PieceCompletionCheckpointer
	storage.PieceCompletionPersistenter
	storage.PieceCompletionTorrentDeleter
	storage.PieceCompletionGetRanger
} = (*pieceStore)(nil)

func newPieceStore(db *store.DB) *pieceStore {
	return &pieceStore{db: db, overlay: map[metainfo.PieceKey]g.Option[bool]{}, dirty: map[metainfo.PieceKey]struct{}{}}
}

func (p *pieceStore) Persistent() bool { return true }

func (p *pieceStore) Get(pk metainfo.PieceKey) (c storage.Completion, err error) {
	p.mu.RLock()
	v, ok := p.overlay[pk]
	p.mu.RUnlock()
	if ok {
		return storage.Completion{Ok: v.Ok, Complete: v.Value}, nil
	}
	var complete bool
	err = p.db.QueryRow("SELECT complete FROM pieces WHERE infohash = ? AND piece = ?", pk.InfoHash.HexString(), pk.Index).Scan(&complete)
	switch err {
	case nil:
		return storage.Completion{Ok: true, Complete: complete}, nil
	case sql.ErrNoRows:
		return storage.Completion{}, nil
	}
	return storage.Completion{Err: err}, err
}

// GetRange : état d'une suite de pièces en une seule requête (chargement d'un torrent).
func (p *pieceStore) GetRange(ih infohash.T, begin, end int) iter.Seq[storage.Completion] {
	return func(yield func(storage.Completion) bool) {
		known := make(map[int]bool, end-begin)
		rows, err := p.db.Query("SELECT piece, complete FROM pieces WHERE infohash = ? AND piece >= ? AND piece < ?", ih.HexString(), begin, end)
		if err == nil {
			for rows.Next() {
				var i int
				var c bool
				if rows.Scan(&i, &c) == nil {
					known[i] = c
				}
			}
			err = rows.Err()
			rows.Close()
		}
		p.mu.RLock()
		defer p.mu.RUnlock()
		for i := begin; i < end; i++ {
			var c storage.Completion
			if v, ok := p.overlay[metainfo.PieceKey{InfoHash: ih, Index: i}]; ok {
				c = storage.Completion{Ok: v.Ok, Complete: v.Value}
			} else if err != nil {
				c.Err = err
			} else if v, ok := known[i]; ok {
				c = storage.Completion{Ok: true, Complete: v}
			}
			if !yield(c) {
				return
			}
		}
	}
}

func (p *pieceStore) Set(pk metainfo.PieceKey, complete g.Option[bool]) error {
	p.mu.Lock()
	p.overlay[pk] = complete
	if complete.Ok && complete.Value {
		p.dirty[pk] = struct{}{} // écrite au prochain Checkpoint, après ses données
		p.mu.Unlock()
		return nil
	}
	delete(p.dirty, pk)
	p.mu.Unlock()

	var err error
	if complete.Ok {
		_, err = p.db.Exec(`INSERT INTO pieces(infohash, piece, complete) VALUES (?, ?, 0)
			ON CONFLICT(infohash, piece) DO UPDATE SET complete = 0`, pk.InfoHash.HexString(), pk.Index)
	} else {
		_, err = p.db.Exec("DELETE FROM pieces WHERE infohash = ? AND piece = ?", pk.InfoHash.HexString(), pk.Index)
	}
	if err != nil {
		return err
	}
	p.mu.Lock()
	if cur, ok := p.overlay[pk]; ok && cur == complete { // la base dit maintenant la même chose
		delete(p.overlay, pk)
	}
	p.mu.Unlock()
	return nil
}

// Checkpoint écrit, en une transaction, les pièces complètes de keys dont les données sont sur le disque.
func (p *pieceStore) Checkpoint(keys []metainfo.PieceKey) error {
	p.persistMu.Lock()
	defer p.persistMu.Unlock()
	p.mu.RLock()
	var todo []metainfo.PieceKey
	for _, k := range keys {
		if _, ok := p.dirty[k]; ok {
			if v := p.overlay[k]; v.Ok && v.Value {
				todo = append(todo, k)
			}
		}
	}
	p.mu.RUnlock()
	if len(todo) == 0 {
		return nil
	}
	err := p.db.Tx(func(tx *sql.Tx) error {
		st, err := tx.Prepare(`INSERT INTO pieces(infohash, piece, complete) VALUES (?, ?, 1)
			ON CONFLICT(infohash, piece) DO UPDATE SET complete = 1`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, k := range todo {
			if _, err := st.Exec(k.InfoHash.HexString(), k.Index); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.mu.Lock()
	for _, k := range todo {
		delete(p.dirty, k)
		if cur, ok := p.overlay[k]; ok && cur == g.Some(true) {
			delete(p.overlay, k)
		}
	}
	p.mu.Unlock()
	return nil
}

// Close écrit les pièces encore en attente. La base reste ouverte (elle appartient à l'appli).
func (p *pieceStore) Close() error {
	p.mu.RLock()
	keys := make([]metainfo.PieceKey, 0, len(p.dirty))
	for k := range p.dirty {
		keys = append(keys, k)
	}
	p.mu.RUnlock()
	return p.Checkpoint(keys)
}

// DeleteTorrent oublie toutes les pièces d'un torrent (torrent retiré de la liste).
func (p *pieceStore) DeleteTorrent(ih metainfo.Hash) error {
	p.persistMu.Lock()
	defer p.persistMu.Unlock()
	p.mu.Lock()
	for k := range p.overlay {
		if k.InfoHash == ih {
			delete(p.overlay, k)
		}
	}
	for k := range p.dirty {
		if k.InfoHash == ih {
			delete(p.dirty, k)
		}
	}
	p.mu.Unlock()
	_, err := p.db.Exec("DELETE FROM pieces WHERE infohash = ?", ih.HexString())
	return err
}
