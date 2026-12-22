package torrent

// Ce que l'interface reçoit. La liste est légère et part à 2 Hz pendant l'activité (torrent:list) ;
// fichiers, pairs et trackers ne sont envoyés qu'à la demande (Service.Files, Peers, Trackers) :
// l'interface les relit pour le torrent sélectionné, et seulement quand leur panneau est visible.

import (
	"fmt"
	"math"
	"slices"
	"time"
)

const EventList = "torrent:list"

// Row : une ligne de la liste des torrents. Débits en octets/s, moyennés sur 3 s.
type Row struct {
	ID        string  `json:"id" doc:"Empreinte (40 caractères hexadécimaux)"`
	Name      string  `json:"name" doc:"Nom du torrent (l'empreinte tant que les métadonnées manquent)"`
	State     State   `json:"state" enum:"metadata,files,checking,queued,downloading,seeding,done,paused,error"`
	Error     string  `json:"error,omitempty"`
	Size      int64   `json:"size" doc:"Taille des fichiers choisis (0 avant les métadonnées)"`
	Total     int64   `json:"total" doc:"Taille de tout le torrent"`
	Done      int64   `json:"done" doc:"Octets vérifiés des fichiers choisis"`
	Down      float64 `json:"down"`
	Up        float64 `json:"up"`
	Peers     int     `json:"peers" doc:"Pairs connectés"`
	Seeds     int     `json:"seeds" doc:"Dont pairs qui ont tout"`
	Known     int     `json:"known" doc:"Pairs connus pas encore connectés (réserve)"`
	Ratio     float64 `json:"ratio" doc:"Envoyé / taille, toutes sessions"`
	Uploaded  int64   `json:"uploaded" doc:"Envoyé, toutes sessions"`
	ETA       float64 `json:"eta" doc:"Secondes restantes au débit actuel ; -1 : inconnu"`
	Queue     int     `json:"queue" doc:"Place dans la file d'attente (1 = la prochaine), 0 hors de la file"`
	Files     int     `json:"files" doc:"Nombre de fichiers"`
	Private   bool    `json:"private"`
	Pieces    int     `json:"pieces" doc:"Nombre de pièces (0 avant les métadonnées)"`
	PieceLen  int64   `json:"pieceLen" doc:"Taille d'une pièce"`
	Dir       string  `json:"dir" doc:"Dossier des données"`
	Magnet    string  `json:"magnet"`
	Added     string  `json:"added" doc:"RFC 3339"`
	Completed string  `json:"completed,omitempty" doc:"Fin du téléchargement (RFC 3339)"`

	// Toutes sessions
	Received   int64   `json:"received" doc:"Octets utiles reçus"`
	Wasted     int64   `json:"wasted" doc:"Octets reçus inutiles (blocs en double, pièces corrompues)"`
	DownTime   float64 `json:"downTime" doc:"Secondes passées à télécharger"`
	SeedTime   float64 `json:"seedTime" doc:"Secondes passées en seed"`
	AvgDown    float64 `json:"avgDown" doc:"Réception moyenne pendant le téléchargement (reçu / downTime)"`
	AvgUp      float64 `json:"avgUp" doc:"Envoi moyen pendant l'activité (envoyé / (downTime + seedTime))"`
	MaxDown    float64 `json:"maxDown" doc:"Meilleure réception (moyenne sur 3 s)"`
	LastActive string  `json:"lastActive,omitempty" doc:"Dernier transfert (RFC 3339)"`
}

// ListEvent : la liste et l'activité du module (pastille de l'onglet, info-bulle de l'icône).
type ListEvent struct {
	Torrents    []Row   `json:"torrents"`
	Downloading int     `json:"downloading" doc:"Torrents qui téléchargent, cherchent leurs métadonnées ou vérifient leurs pièces"`
	Seeding     int     `json:"seeding"`
	Down        float64 `json:"down" doc:"Réception totale"`
	Up          float64 `json:"up" doc:"Envoi total"`
	Error       string  `json:"error,omitempty" doc:"torrents.json illisible : la liste n'est pas enregistrée tant qu'il n'est pas corrigé"`
	Warn        string  `json:"warn,omitempty" doc:"Base des pièces vérifiées impossible à ouvrir (exe dans un dossier réseau…) : progression non gardée, chaque reprise revérifie les fichiers"`
}

// FileRow : un fichier d'un torrent.
type FileRow struct {
	Path   string `json:"path" doc:"Relatif au dossier des données, séparateur /"`
	Size   int64  `json:"size"`
	Done   int64  `json:"done" doc:"Octets vérifiés"`
	Wanted bool   `json:"wanted"`
}

// PeerInfo : un pair connecté (panneau Pairs). Débits en octets/s.
type PeerInfo struct {
	Addr      string  `json:"addr" doc:"IP:port ; IPv6 entre crochets"`
	Client    string  `json:"client" doc:"Logiciel annoncé par le pair ; vide s'il ne le dit pas"`
	Src       string  `json:"src" enum:"in,tracker,dht,pex,holepunch,other" doc:"Origine du pair ; in : il s'est connecté à nous"`
	UTP       bool    `json:"utp" doc:"Connexion uTP (sinon TCP)"`
	Encrypted bool    `json:"encrypted"`
	Down      float64 `json:"down"`
	Up        float64 `json:"up"`
	Got       int64   `json:"got" doc:"Octets utiles reçus de ce pair"`
	Sent      int64   `json:"sent" doc:"Octets envoyés à ce pair"`
	Have      float64 `json:"have" doc:"Part du torrent que le pair possède (0 à 1) ; -1 : inconnue"`
	Since     float64 `json:"since" doc:"Secondes depuis la connexion"`
}

// LostPeer : une connexion fermée (panneau Pairs perdus). Seules les connexions qui ont passé la
// poignée de main y figurent ; pas celles coupées par une pause ou un retrait du torrent.
type LostPeer struct {
	Addr   string  `json:"addr" doc:"IP:port ; IPv6 entre crochets"`
	Client string  `json:"client" doc:"Logiciel annoncé par le pair ; vide s'il ne l'a pas dit"`
	Src    string  `json:"src" enum:"in,tracker,dht,pex,holepunch,other" doc:"Origine du pair ; in : il s'est connecté à nous"`
	UTP    bool    `json:"utp" doc:"Connexion uTP (sinon TCP)"`
	Got    int64   `json:"got" doc:"Octets utiles reçus de ce pair pendant la connexion"`
	Sent   int64   `json:"sent" doc:"Octets envoyés à ce pair pendant la connexion"`
	Lived  float64 `json:"lived" doc:"Durée de la connexion, en secondes"`
	Closed string  `json:"closed" doc:"Fermeture (RFC 3339)"`
	Reason string  `json:"reason,omitempty" doc:"Erreur qui a fermé la connexion, telle que donnée par le moteur ; vide si inconnue"`
	By     string  `json:"by,omitempty" enum:"peer,us" doc:"Qui a coupé, d'après la raison : peer = le pair ou le réseau ; us = notre client (pair refusé, en trop, muet…)"`
}

// LostList : les dernières connexions fermées d'un torrent, la plus récente d'abord.
type LostList struct {
	Total int        `json:"total" doc:"Connexions fermées depuis l'ajout ou le démarrage de l'appli (la liste n'en garde que les dernières)"`
	Peers []LostPeer `json:"peers"`
}

// TrackerRow : un tracker d'un torrent.
type TrackerRow struct {
	URL      string  `json:"url"`
	Tier     int     `json:"tier" doc:"Groupe (les trackers d'un même groupe sont des remplaçants)"`
	Status   string  `json:"status" enum:"idle,announcing,working,error"`
	Error    string  `json:"error,omitempty"`
	Seeds    int     `json:"seeds" doc:"Selon la dernière annonce ; -1 : inconnu"`
	Leechers int     `json:"leechers" doc:"-1 : inconnu"`
	Peers    int     `json:"peers" doc:"Pairs reçus à la dernière annonce"`
	Last     string  `json:"last,omitempty" doc:"Dernière annonce (RFC 3339)"`
	Next     float64 `json:"next" doc:"Secondes avant la prochaine annonce ; -1 : aucune prévue"`
}

// finite : v, ou def si v est NaN ou infini. Tout nombre à virgule envoyé à l'interface y passe :
// l'encodage JSON refuse NaN et l'infini, et Wails ferme alors l'appli (erreur fatale).
func finite(v, def float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	return v
}

func (it *item) row(queue int) Row {
	r := Row{ID: it.id, Name: it.name, State: it.state, Error: it.err, Size: it.st.Wanted, Done: it.st.Done,
		Down: it.down, Up: it.up, Peers: it.st.Peers, Seeds: it.st.Seeds, Known: it.st.Known,
		Ratio: it.ratio(), Uploaded: it.txBase + it.st.Tx, ETA: -1, Queue: queue, Dir: it.dir, Magnet: it.magnet,
		Added: it.added.Format(time.RFC3339)}
	if it.meta != nil {
		r.Total, r.Files, r.Private = it.meta.Size, len(it.meta.Files), it.meta.Private
		r.Pieces, r.PieceLen = it.meta.Pieces, it.meta.PieceLen
	}
	if !it.completed.IsZero() {
		r.Completed = it.completed.Format(time.RFC3339)
	}
	if it.state == StateDownloading && it.down > 0 {
		r.ETA = float64(r.Size-r.Done) / it.down
	}
	r.Received, r.Wasted = it.rxBase+it.st.Rx, it.wastedBase+it.st.Wasted
	r.DownTime, r.SeedTime, r.MaxDown = it.downTime.Seconds(), it.seedTime.Seconds(), finite(it.maxDown, 0)
	if r.DownTime > 0 {
		r.AvgDown = finite(float64(r.Received)/r.DownTime, 0)
	}
	if d := r.DownTime + r.SeedTime; d > 0 {
		r.AvgUp = finite(float64(r.Uploaded)/d, 0)
	}
	if !it.lastActive.IsZero() {
		r.LastActive = it.lastActive.Format(time.RFC3339)
	}
	r.Down, r.Up, r.Ratio, r.ETA = finite(r.Down, 0), finite(r.Up, 0), finite(r.Ratio, 0), finite(r.ETA, -1)
	return r
}

func (m *Module) rows() []Row { return m.listEvent().Torrents }

func (m *Module) listEvent() ListEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	ev := ListEvent{Torrents: make([]Row, 0, len(m.items)), Error: m.loadErr, Warn: m.engineWarn}
	q := 0
	for _, it := range m.items {
		pos := 0
		if it.state == StateQueued {
			q++
			pos = q
		}
		ev.Torrents = append(ev.Torrents, it.row(pos))
		switch it.state {
		case StateDownloading, StateMetadata, StateChecking:
			ev.Downloading++
		case StateSeeding:
			ev.Seeding++
		}
		ev.Down += finite(it.down, 0)
		ev.Up += finite(it.up, 0)
	}
	return ev
}

// files : fichiers d'un torrent (vide avant les métadonnées).
func (m *Module) files(id string) ([]FileRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return nil, err
	}
	out := []FileRow{}
	if it.meta == nil || it.h == nil {
		return out, nil
	}
	done := it.h.FileDone()
	if len(done) != len(it.meta.Files) {
		return nil, fmt.Errorf("moteur : %d fichiers, %d progressions", len(it.meta.Files), len(done))
	}
	for i, f := range it.meta.Files {
		out = append(out, FileRow{Path: f.Path, Size: f.Size, Done: done[i], Wanted: it.wanted == nil || it.wanted[i]})
	}
	return out, nil
}

// handle : le torrent chargé dans le moteur ; nil s'il ne l'est pas. Les relevés détaillés (pairs,
// trackers) se font hors du verrou du module : le moteur peut prendre son temps.
func (m *Module) handle(id string) (Handle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.find(id)
	if err != nil {
		return nil, err
	}
	return it.h, nil
}

// peers : pairs connectés d'un torrent (vide s'il n'est pas chargé).
func (m *Module) peers(id string) ([]PeerInfo, error) {
	h, err := m.handle(id)
	if err != nil || h == nil {
		return []PeerInfo{}, err
	}
	if p := h.Peers(); p != nil {
		return p, nil
	}
	return []PeerInfo{}, nil
}

// lost : dernières connexions fermées d'un torrent.
func (m *Module) lost(id string) (LostList, error) {
	h, err := m.handle(id)
	if err != nil || h == nil {
		return LostList{Peers: []LostPeer{}}, err
	}
	l := h.Lost()
	if l.Peers == nil {
		l.Peers = []LostPeer{}
	}
	return l, nil
}

// trackers : trackers d'un torrent (vide s'il n'est pas chargé).
func (m *Module) trackers(id string) ([]TrackerRow, error) {
	h, err := m.handle(id)
	if err != nil || h == nil {
		return []TrackerRow{}, err
	}
	if t := h.Trackers(); t != nil {
		return t, nil
	}
	return []TrackerRow{}, nil
}

// Activity : torrents qui téléchargent (seed exclu) : nombre, octets vérifiés, taille, débit. Pour
// l'info-bulle de l'icône, additionnée à celle du downloader.
func (m *Module) Activity() (count int, done, size int64, speed float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if !slices.Contains([]State{StateDownloading, StateMetadata, StateChecking}, it.state) {
			continue
		}
		count++
		done += it.st.Done
		size += it.st.Wanted
		speed += finite(it.down, 0)
	}
	return
}
