package downloader

// Persistance de la liste des téléchargements dans un fichier JSON (Réglages → fichier d'état).
//
// Règle de sûreté : on relève les positions, PUIS on force l'écriture du fichier partiel sur le
// disque (Sync), PUIS on enregistre les positions relevées. Une position enregistrée ne dépasse
// donc jamais des données réellement sur le disque, même après une coupure de courant.
// À la reprise, le raccord est en plus vérifié auprès du serveur (voir checkSeams).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const stateVersion = 1

type stateFile struct {
	Version   int      `json:"version"`
	Downloads []record `json:"downloads"`
}

type segRecord struct {
	Start int64 `json:"start"`
	Pos   int64 `json:"pos"`
	End   int64 `json:"end"`
	Conn  int   `json:"conn"`
	Done  bool  `json:"done"`
}

type record struct {
	ID           string      `json:"id"`
	URL          string      `json:"url"`
	Name         string      `json:"name"`
	Path         string      `json:"path"`
	Part         string      `json:"part"`
	Dir          string      `json:"dir"`
	TempDir      string      `json:"tempDir"`
	Connections  int         `json:"connections"`
	Parts        int         `json:"parts"`
	Size         int64       `json:"size"`
	Ranges       bool        `json:"ranges"`
	ETag         string      `json:"etag,omitempty"`
	LastModified string      `json:"lastModified,omitempty"`
	ContentType  string      `json:"contentType,omitempty"`
	State        State       `json:"state"`
	Error        string      `json:"error,omitempty"`
	ErrorKind    ErrKind     `json:"errorKind,omitempty"`
	Notice       string      `json:"notice,omitempty"`
	IfExists     string      `json:"ifExists,omitempty"`
	Torrent      string      `json:"torrent,omitempty"`
	TorrentID    string      `json:"torrentId,omitempty"`
	SHA256       string      `json:"sha256,omitempty"`
	Splits       int         `json:"splits"`
	Drops        int         `json:"drops"`
	Elapsed      float64     `json:"elapsed"`
	Created      time.Time   `json:"created"`
	Finished     time.Time   `json:"finished,omitzero"`
	LimitMBps    int         `json:"limitMBps,omitempty"`
	Interrupted  bool        `json:"interrupted,omitempty"`
	Segments     []segRecord `json:"segments"`
}

// record relève l'état sous verrou. Pendant un transfert, les positions sont celles de la dernière
// écriture forcée sur le disque (voir syncIfDue) : jamais au-delà de ce qui est garanti écrit.
func (d *Download) record() record {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := record{ID: d.ID, URL: d.url, Name: d.name, Path: d.path, Part: d.part, Dir: d.dir, TempDir: d.tempDir,
		Connections: d.nconn, Parts: d.nparts, Size: d.size, Ranges: d.ranges, ETag: d.etag, LastModified: d.lastMod,
		ContentType: d.ctype, State: d.state, Error: d.err, ErrorKind: d.kind, Notice: d.notice, IfExists: d.ifExists, SHA256: d.sha,
		Torrent: d.torrent, TorrentID: d.torrentID,
		Splits: d.splits, Drops: d.drops, Elapsed: d.elapsed, Created: d.created, Finished: d.finished,
		LimitMBps: d.limitMBps, Interrupted: d.interrupted}
	if !d.started.IsZero() {
		r.Elapsed += time.Since(d.started).Seconds()
	}
	if d.file != nil && d.synced != nil {
		r.Segments = append([]segRecord(nil), d.synced...)
	} else {
		r.Segments = d.segRecordsLocked()
	}
	return r
}

func fromRecord(r record) *Download {
	d := &Download{ID: r.ID, url: r.URL, name: r.Name, path: r.Path, part: r.Part, dir: r.Dir, tempDir: r.TempDir,
		nconn: r.Connections, nparts: r.Parts, size: r.Size, ranges: r.Ranges, etag: r.ETag, lastMod: r.LastModified,
		ctype: r.ContentType, state: r.State, err: r.Error, kind: r.ErrorKind, notice: r.Notice, ifExists: r.IfExists, sha: r.SHA256,
		torrent: r.Torrent, torrentID: r.TorrentID,
		splits: r.Splits, drops: r.Drops, elapsed: r.Elapsed, created: r.Created, finished: r.Finished,
		limitMBps: r.LimitMBps, interrupted: r.Interrupted}
	d.lim.set(int64(r.LimitMBps) * 1e6)
	for _, s := range r.Segments {
		g := &segment{start: s.Start, end: s.End, conn: s.Conn, done: s.Done}
		g.pos.Store(s.Pos)
		d.segs = append(d.segs, g)
	}
	switch {
	case r.State == Queued:
		d.state, d.interrupted = Paused, true // repris au démarrage si Réglages → Système le demande
	case r.State.active():
		d.state, d.interrupted = Paused, true
		d.notice = "Interrompu : l'appli s'est fermée brutalement"
	}
	return d
}

// loadState relit la liste. Si le fichier existe mais est illisible (écriture interrompue par une
// coupure de courant), la copie <fichier>.bak, écrite juste avant, prend le relais.
func loadState(path string) ([]*Download, error) {
	list, err := readState(path)
	if err == nil || os.IsNotExist(err) {
		return list, nil
	}
	if bak, berr := readState(path + ".bak"); berr == nil {
		return bak, nil
	}
	return nil, err
}

func readState(path string) ([]*Download, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sf stateFile
	if err := json.Unmarshal(b, &sf); err != nil {
		return nil, fmt.Errorf("%s illisible : %w", path, err)
	}
	out := make([]*Download, 0, len(sf.Downloads))
	for _, r := range sf.Downloads {
		out = append(out, fromRecord(r))
	}
	return out, nil
}

// writeState écrit la liste SUR PLACE, sans fichier temporaire ni renommage : un Explorateur ouvert
// sur ce dossier voit seulement deux fichiers modifiés, au lieu d'un fichier qui apparaît et
// disparaît à chaque enregistrement (liste qui se réorganise, scintillement).
// Sûreté : <fichier>.bak est écrit et forcé sur le disque d'abord, puis le fichier principal ;
// une coupure pendant l'un des deux laisse toujours l'autre complet (voir loadState).
func writeState(path string, recs []record) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(stateFile{Version: stateVersion, Downloads: recs}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeInPlace(path+".bak", b); err != nil {
		return err
	}
	return writeInPlace(path, b)
}

func writeInPlace(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteAt(b, 0)
	if err == nil {
		err = f.Truncate(int64(len(b)))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
