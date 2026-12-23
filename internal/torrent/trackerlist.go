package torrent

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/store"
)

// Listes de trackers lues sur des pages web (Réglages → Torrents → Trackers, « adresses de listes »),
// par exemple des listes publiques tenues à jour. Une page peut être du texte (une adresse par ligne)
// ou du HTML : toutes les adresses udp://, http(s):// et wss:// qu'elle contient sont gardées.
//
// - Chaque liste est relue au démarrage si elle a plus d'un jour, puis chaque jour, tout de suite
//   quand on ajoute son adresse, et quand on clique « Actualiser ».
// - Une copie est gardée dans data.db (table tracker_lists, un tracker par ligne) : les listes servent
//   même hors ligne. Un échec garde la liste précédente et réessaie une heure après.
// - Les trackers de toutes les listes réglées sont ajoutés aux torrents publics, sans doublon ; jamais
//   à un torrent privé (voir le module).

const (
	EventTrackerLists = "torrent:trackerlists"
	listMaxAge        = 24 * time.Hour
	listRetryAfter    = time.Hour
	listCheckEvery    = 10 * time.Minute
	listTimeout       = 20 * time.Second
	listMaxBytes      = 2 << 20
	listMaxTrackers   = 1000
)

// TrackerList : état d'une liste.
type TrackerList struct {
	URL       string   `json:"url" doc:"Adresse de la page lue"`
	Trackers  []string `json:"trackers" doc:"Trackers trouvés"`
	FetchedAt string   `json:"fetchedAt,omitempty" doc:"Dernière lecture réussie (RFC 3339)"`
	TriedAt   string   `json:"triedAt,omitempty" doc:"Dernière tentative (RFC 3339)"`
	Error     string   `json:"error,omitempty" doc:"Erreur de la dernière tentative"`
	Busy      bool     `json:"busy" doc:"Lecture en cours"`
}

// TrackerLists : les listes réglées, dans l'ordre des réglages (événement torrent:trackerlists).
type TrackerLists struct {
	Lists []TrackerList `json:"lists"`
	Total int           `json:"total" doc:"Trackers distincts, toutes listes confondues"`
}

var trackerRe = regexp.MustCompile(`(?i)\b(?:udp|https?|wss)://[^\s"'<>,;|\\` + "`" + `]+`)

// parseTrackers extrait les adresses de trackers d'une page, sans doublon, dans l'ordre.
func parseTrackers(body string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range trackerRe.FindAllString(body, -1) {
		m = strings.TrimRight(m, ".)]}")
		u, err := url.Parse(m)
		if err != nil || u.Host == "" || len(m) > 512 {
			continue
		}
		if !seen[strings.ToLower(m)] {
			seen[strings.ToLower(m)] = true
			out = append(out, m)
			if len(out) == listMaxTrackers {
				break
			}
		}
	}
	return out
}

type trackerLister struct {
	db     *store.DB       // copie locale ; nil : pas de copie (tests)
	addrs  func() []string // adresses réglées, relues à chaque fois
	client *http.Client
	emit   func(TrackerLists)

	mu     sync.Mutex
	st     map[string]*TrackerList // par adresse ; seules les adresses réglées comptent
	kick   chan struct{}
	saveMu sync.Mutex // deux lectures qui finissent ensemble : une écriture après l'autre
}

func newTrackerLister(db *store.DB, addrs func() []string) *trackerLister {
	l := &trackerLister{db: db, addrs: addrs, client: &http.Client{Timeout: listTimeout},
		kick: make(chan struct{}, 1), st: map[string]*TrackerList{}}
	if db == nil {
		return l
	}
	saved, err := readTrackerLists(db)
	if err != nil {
		core.Log.Warnf("listes de trackers : %v", err)
	}
	for _, st := range saved {
		l.st[st.URL] = &st
	}
	return l
}

func readTrackerLists(db *store.DB) ([]TrackerList, error) {
	rows, err := db.Query("SELECT url, trackers, fetched_at, tried_at, error FROM tracker_lists")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrackerList
	for rows.Next() {
		var st TrackerList
		var trackers string
		if err := rows.Scan(&st.URL, &trackers, &st.FetchedAt, &st.TriedAt, &st.Error); err != nil {
			return nil, err
		}
		st.Trackers = []string{}
		for _, t := range strings.Split(trackers, "\n") {
			if t = strings.TrimSpace(t); t != "" {
				st.Trackers = append(st.Trackers, t)
			}
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// get : état des listes réglées, dans l'ordre des réglages (une liste jamais lue apparaît vide).
func (l *trackerLister) get() TrackerLists {
	addrs := l.addrs()
	l.mu.Lock()
	defer l.mu.Unlock()
	out := TrackerLists{Lists: make([]TrackerList, 0, len(addrs))}
	seen := map[string]bool{}
	for _, a := range addrs {
		st := TrackerList{URL: a, Trackers: []string{}}
		if p := l.st[a]; p != nil {
			st = *p
			st.Trackers = slices.Clone(p.Trackers)
		}
		for _, t := range st.Trackers {
			if k := strings.ToLower(t); !seen[k] {
				seen[k] = true
				out.Total++
			}
		}
		out.Lists = append(out.Lists, st)
	}
	return out
}

// trackers : trackers de toutes les listes réglées, sans doublon, dans l'ordre.
func (l *trackerLister) trackers() []string {
	var out []string
	seen := map[string]bool{}
	for _, st := range l.get().Lists {
		for _, t := range st.Trackers {
			if k := strings.ToLower(t); !seen[k] {
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// due : la liste de cette adresse est à relire.
func (l *trackerLister) due(addr string, now time.Time) bool {
	if addr == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.st[addr]
	switch {
	case st == nil:
		return true
	case st.Busy:
		return false
	case st.Error != "" && now.Sub(parseTime(st.TriedAt)) < listRetryAfter:
		return false
	}
	return now.Sub(parseTime(st.FetchedAt)) >= listMaxAge
}

// refresh lit une page maintenant (appel bloquant) et renvoie son nouvel état.
func (l *trackerLister) refresh(ctx context.Context, addr string) (TrackerList, error) {
	if addr == "" {
		return TrackerList{}, errors.New("adresse de liste de trackers vide")
	}
	l.mu.Lock()
	st := l.st[addr]
	if st == nil {
		st = &TrackerList{URL: addr, Trackers: []string{}}
		l.st[addr] = st
	}
	if st.Busy {
		l.mu.Unlock()
		return TrackerList{}, errors.New("lecture déjà en cours")
	}
	st.Busy = true
	l.mu.Unlock()
	l.publish()

	list, err := l.fetch(ctx, addr)
	now := time.Now().Format(time.RFC3339)
	l.mu.Lock()
	st.Busy, st.TriedAt = false, now
	if err != nil {
		st.Error = err.Error()
	} else {
		st.Trackers, st.FetchedAt, st.Error = list, now, ""
	}
	out := *st
	out.Trackers = slices.Clone(st.Trackers)
	l.mu.Unlock()
	l.save()
	l.publish()
	if err != nil {
		core.Log.Warnf("liste de trackers %s : %v", addr, err)
	} else {
		core.Log.Infof("liste de trackers %s : %d trackers", addr, len(list))
	}
	return out, err
}

// refreshAll relit toutes les listes réglées en même temps. Erreur : celles des listes en échec
// (les listes précédentes sont gardées).
func (l *trackerLister) refreshAll(ctx context.Context) (TrackerLists, error) {
	addrs := l.addrs()
	if len(addrs) == 0 {
		return l.get(), errors.New("aucune adresse de liste de trackers")
	}
	errs := make([]error, len(addrs))
	var wg sync.WaitGroup
	for i, a := range addrs {
		wg.Go(func() {
			if _, err := l.refresh(ctx, a); err != nil {
				errs[i] = fmt.Errorf("%s : %w", a, err)
			}
		})
	}
	wg.Wait()
	return l.get(), errors.Join(errs...)
}

func (l *trackerLister) fetch(ctx context.Context, addr string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("réponse %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, listMaxBytes))
	if err != nil {
		return nil, err
	}
	list := parseTrackers(string(b))
	if len(list) == 0 {
		return nil, errors.New("aucun tracker trouvé sur cette page")
	}
	return list, nil
}

// prune oublie les listes dont l'adresse n'est plus réglée (sauf pendant leur lecture).
func (l *trackerLister) prune() {
	addrs := l.addrs()
	l.mu.Lock()
	n := len(l.st)
	for a, st := range l.st {
		if !st.Busy && !slices.Contains(addrs, a) {
			delete(l.st, a)
		}
	}
	changed := len(l.st) != n
	l.mu.Unlock()
	if changed {
		l.save()
	}
}

func (l *trackerLister) save() {
	if l.db == nil {
		return
	}
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.mu.Lock()
	saved := make([]TrackerList, 0, len(l.st))
	for _, st := range l.st {
		saved = append(saved, *st)
	}
	l.mu.Unlock()
	err := l.db.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM tracker_lists"); err != nil {
			return err
		}
		for _, st := range saved {
			if _, err := tx.Exec("INSERT INTO tracker_lists(url, trackers, fetched_at, tried_at, error) VALUES (?, ?, ?, ?, ?)",
				st.URL, strings.Join(st.Trackers, "\n"), st.FetchedAt, st.TriedAt, st.Error); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		core.Log.Warnf("listes de trackers : %v", err)
	}
}

func (l *trackerLister) publish() {
	if l.emit != nil {
		l.emit(l.get())
	}
}

// changed : les adresses ont peut-être changé dans les réglages, vérifier tout de suite.
func (l *trackerLister) changed() {
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// run relit les listes quand elles sont dues, jusqu'à la fermeture de l'appli. onChange est appelé
// quand une lecture a changé les trackers (pour les ajouter aux torrents).
func (l *trackerLister) run(ctx context.Context, onChange func()) {
	t := time.NewTicker(listCheckEvery)
	defer t.Stop()
	for {
		l.prune()
		l.publish() // adresses ajoutées ou retirées : l'écran Réglages suit
		before := l.trackers()
		var wg sync.WaitGroup
		for _, a := range l.addrs() {
			if l.due(a, time.Now()) {
				wg.Go(func() { l.refresh(ctx, a) })
			}
		}
		wg.Wait()
		if onChange != nil && !slices.Equal(before, l.trackers()) {
			onChange()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-l.kick:
		}
	}
}
