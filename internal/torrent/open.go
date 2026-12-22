package torrent

// Ouverture par Windows : fichiers .torrent et liens magnet: passés à l'exe en arguments
// (association, Réglages → Torrents), au lancement ou par une deuxième instance que Wails relaie à
// la première. Chaque source est ajoutée comme par le formulaire ; l'interface passe sur l'onglet
// Torrents et sélectionne le dernier.

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
)

const EventOpened = "torrent:opened"

// Opened : le résultat d'une source ouverte par Windows.
type Opened struct {
	Source string `json:"source"`
	ID     string `json:"id,omitempty" doc:"Empreinte, aussi quand le torrent était déjà dans la liste"`
	Exists bool   `json:"exists,omitempty" doc:"Déjà dans la liste : pas ajouté une deuxième fois"`
	Error  string `json:"error,omitempty"`
}

// opened : résultats que l'interface n'a pas encore pris. Au lancement, elle n'écoute pas encore
// EventOpened : elle les prend en arrivant (TakeOpened).
type openedQueue struct {
	mu   sync.Mutex
	list []Opened
}

// OpenArgs : parmi les arguments de la ligne de commande, les liens magnet et les fichiers .torrent.
// Un chemin relatif est résolu depuis dir.
func OpenArgs(args []string, dir string) []string {
	var out []string
	for _, a := range args {
		a = strings.Trim(strings.TrimSpace(a), `"`)
		switch {
		case strings.HasPrefix(strings.ToLower(a), "magnet:"):
			out = append(out, a)
		case strings.EqualFold(filepath.Ext(a), ".torrent"):
			if !filepath.IsAbs(a) && dir != "" {
				a = filepath.Join(dir, a)
			}
			out = append(out, a)
		}
	}
	return out
}

// Open ajoute les sources et prévient l'interface (EventOpened, résultats à prendre par TakeOpened).
func (m *Module) Open(sources []string) {
	if len(sources) == 0 {
		return
	}
	for _, src := range sources {
		r := Opened{Source: src}
		id, err := m.add(AddIn{Source: src})
		r.ID = id
		switch {
		case errors.Is(err, errExists):
			r.Exists = true
		case err != nil:
			r.Error = err.Error()
		}
		m.opened.mu.Lock()
		m.opened.list = append(m.opened.list, r)
		m.opened.mu.Unlock()
	}
	if m.emit != nil {
		m.emit.Emit(EventOpened, struct{}{})
	}
}

// takeOpened : les résultats en attente, retirés.
func (m *Module) takeOpened() []Opened {
	m.opened.mu.Lock()
	defer m.opened.mu.Unlock()
	out := m.opened.list
	m.opened.list = nil
	if out == nil {
		out = []Opened{}
	}
	return out
}

// Add ajoute un torrent (lien magnet, empreinte, chemin ou contenu d'un .torrent) sans changer
// d'onglet : liens reçus par le module downloader (Réglages → Téléchargements → Liens torrent).
func (m *Module) Add(in AddIn) (string, error) { return m.add(in) }

// IsExists : l'erreur de Add dit que le torrent est déjà dans la liste (l'empreinte est renvoyée).
func IsExists(err error) bool { return errors.Is(err, errExists) }
