package torrent

// Engine : le moteur torrent vu par le module. Le module ne connaît pas anacrolix : l'Engine réel
// (engine_anacrolix.go, un seul client anacrolix pour tous les torrents) le cache derrière cette interface ; les tests utilisent un faux moteur (fake_test.go).
//
// Les réglages réseau et les réglages fins (port, uTP, connexions, pièces en cours…) sont fixés à la
// création du moteur : quand ils changent, le module le recrée et y recharge les torrents.
type Engine interface {
	// Add charge un torrent, arrêté (ModeStopped). isNew = false : il était déjà chargé, h est
	// celui qui existe (le module refuse alors l'ajout, sans le retirer).
	Add(src Source) (h Handle, isNew bool, err error)
	// SetUpLimit : plafond d'envoi de tous les torrents, en octets/s (0 = illimité).
	SetUpLimit(bps int64)
	// Close arrête tout (annonces « stopped » aux trackers comprises).
	Close() error
}

// Source : ce qu'il faut pour charger un torrent.
type Source struct {
	Magnet string // lien magnet (ou empreinte) ; ignoré si Meta est fourni
	Meta   []byte // contenu d'un fichier .torrent
	Dir    string // dossier où ranger les données
}

// Mode : ce que le module demande au moteur pour un torrent.
type Mode int

const (
	ModeStopped  Mode = iota // ni réception ni envoi : pause, file d'attente, choix des fichiers, fini
	ModeDownload             // téléchargement des fichiers choisis (avec envoi) ; avant les métadonnées : leur recherche
	ModeSeed                 // envoi seulement
	ModeCheck                // vérification des fichiers demandée (Handle.Recheck) : ni réception ni envoi
)

// Handle : un torrent chargé dans le moteur.
type Handle interface {
	InfoHash() string         // empreinte v1 : 40 caractères hexadécimaux, minuscules
	Magnet() string           // lien magnet (pour copier, et pour recharger un torrent sans .torrent)
	GotInfo() <-chan struct{} // fermé à l'arrivée des métadonnées (tout de suite avec un .torrent)
	Meta() *Meta              // nil avant les métadonnées
	MetaBytes() []byte        // .torrent complet, gardé pour la reprise ; nil avant les métadonnées
	AddTrackers(urls []string)
	SetFiles(wanted []bool) // fichiers à télécharger, dans l'ordre de Meta().Files
	SetMode(Mode)
	// Recheck revérifie toutes les pièces sur le disque (le torrent doit être chargé : ModeCheck ou un
	// autre mode actif, et avoir ses métadonnées). HandleStats.Rechecking jusqu'à la fin.
	Recheck() error
	Stats() HandleStats
	FileDone() []int64 // octets vérifiés de chaque fichier ; nil avant les métadonnées
	Peers() []PeerInfo // pairs connectés (panneau Pairs, à la demande)
	Lost() LostList    // dernières connexions fermées (panneau Pairs perdus)
	Trackers() []TrackerRow
	// Drop retire le torrent du moteur. deleteData : efface aussi ses fichiers et ce que le moteur
	// sait de ses pièces (sinon un nouvel ajout croirait les pièces encore là).
	Drop(deleteData bool) error
}

// Meta : métadonnées d'un torrent.
type Meta struct {
	Name     string
	Size     int64
	PieceLen int64
	Pieces   int
	Private  bool // torrent privé : jamais de trackers ajoutés, ni DHT ni PEX
	Files    []MetaFile
}

// MetaFile : un fichier du torrent. Path est relatif au dossier des données (dossier racine du
// torrent compris), séparateur « / ».
type MetaFile struct {
	Path string
	Size int64
}

// HandleStats : relevé d'un torrent. Les cumuls repartent de zéro à chaque chargement.
type HandleStats struct {
	Checking   bool  // vérification des pièces déjà présentes (reprise, ajout sur des fichiers existants)
	Rechecking bool  // vérification demandée (Recheck) en cours
	Wasted     int64 // octets reçus inutiles (blocs en double, pièces corrompues) (cumul)
	Done       int64 // octets vérifiés des fichiers choisis
	Wanted     int64 // taille des fichiers choisis
	Rx         int64 // octets utiles reçus (cumul)
	Tx         int64 // octets envoyés (cumul)
	Peers      int   // pairs connectés
	Seeds      int   // dont pairs qui ont tout
	Known      int   // pairs connus pas encore connectés (réserve)
}
