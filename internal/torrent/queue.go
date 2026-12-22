package torrent

// États, file d'attente et fin du seed. anacrolix n'a pas de file : chaque torrent chargé télécharge
// dès qu'on le lui demande. Le module décide donc lui-même, à chaque relevé, du mode de chaque torrent
// (scheduleLocked), dans l'ordre de la liste :
//
//   - erreur, pause : arrêté ;
//   - sans métadonnées : il les cherche (ne prend pas de place dans la file) ;
//   - fichiers pas encore choisis (Réglages → choisir les fichiers) : arrêté, il attend le choix ;
//   - vérification des pièces : le moteur la fait de lui-même ;
//   - fini : seed tant que la règle de fin du seed le veut, sinon arrêté (fini) ;
//   - sinon : téléchargement s'il reste une place (MaxActive), file d'attente sinon.

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"ngblays-downloader/internal/core"
)

// State : état d'un torrent, tel que l'interface l'affiche.
type State string

const (
	StateMetadata    State = "metadata"    // recherche des métadonnées (magnet)
	StateFiles       State = "files"       // attend le choix des fichiers
	StateChecking    State = "checking"    // vérification des pièces déjà présentes
	StateQueued      State = "queued"      // attend une place (téléchargements simultanés)
	StateDownloading State = "downloading" //
	StateSeeding     State = "seeding"     // fini, envoie encore
	StateDone        State = "done"        // fini, seed terminé (ou pas de seed)
	StatePaused      State = "paused"      //
	StateError       State = "error"       // pas chargé : voir Row.Error
)

// complete : tous les fichiers choisis sont téléchargés et vérifiés.
func (it *item) complete() bool {
	return it.meta != nil && it.st.Wanted > 0 && it.st.Done >= it.st.Wanted
}

// ratio : envoyé (toutes sessions) / taille des fichiers choisis.
func (it *item) ratio() float64 {
	if it.st.Wanted <= 0 {
		return 0
	}
	return float64(it.txBase+it.st.Tx) / float64(it.st.Wanted)
}

// seedWanted : le seed continue (Réglages → fin du seed). Un ratio atteint arrête le seed pour de bon
// (seedDone) : monter le ratio ensuite ne relance pas les torrents finis ; « Reprendre » le fait.
func (it *item) seedWanted(c Config) bool {
	switch c.SeedUntil {
	case "always":
		return true
	case "ratio":
		if !it.seedDone && it.ratio() >= c.SeedRatio {
			it.seedDone = true
		}
		return !it.seedDone
	}
	return false
}

// scheduleLocked choisit l'état et le mode de chaque torrent (voir le début du fichier).
func (m *Module) scheduleLocked(c Config) {
	active := 0
	for _, it := range m.items {
		mode, st := ModeStopped, StateQueued
		switch {
		case it.h == nil:
			st = StateError
		case it.recheck: // même en pause ou fini (Module.recheck)
			mode, st = ModeCheck, StateChecking
		case it.paused:
			st = StatePaused
		case it.meta == nil:
			mode, st = ModeDownload, StateMetadata
		case !it.chosen:
			st = StateFiles
		case it.complete():
			st = StateDone
			was := it.seedDone
			if it.seedWanted(c) {
				mode, st = ModeSeed, StateSeeding
			}
			if it.seedDone != was {
				m.dirty = true
			}
		case it.st.Checking:
			mode, st = ModeDownload, StateChecking
		case active < max(1, c.MaxActive):
			active++
			mode, st = ModeDownload, StateDownloading
		}
		if it.h != nil && mode != it.mode {
			it.h.SetMode(mode)
			it.mode = mode
		}
		if st != it.state {
			it.state = st
			m.changed = true
		}
	}
}

func (m *Module) loop(ctx context.Context) {
	defer close(m.done)
	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		m.tick(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// tick : relevé de chaque torrent, métadonnées arrivées, file d'attente, publication, enregistrement.
func (m *Module) tick(now time.Time) {
	c := m.cfg()
	extra := m.list.trackers()
	m.mu.Lock()
	if m.engine != nil && c.UpLimitBps != m.upLimit {
		m.engine.SetUpLimit(c.UpLimitBps)
		m.upLimit = c.UpLimitBps
	}
	trackers := mergeTrackers(c.Trackers, extra)
	newTrackers := !slices.Equal(trackers, m.lastTrack)
	m.lastTrack = trackers
	active := false
	var notes []core.Note
	// durée depuis le relevé précédent, comptée dans l'état d'alors (bornée : veille de la machine)
	dt := now.Sub(m.lastTick)
	if m.lastTick.IsZero() || dt < 0 || dt > 4*tickEvery {
		dt = 0
	}
	m.lastTick = now
	for _, it := range m.items {
		if it.h == nil {
			continue
		}
		if !it.gotMeta {
			select {
			case <-it.h.GotInfo():
				m.gotMetaLocked(it, c, trackers)
			default:
			}
		} else if newTrackers && !it.meta.Private {
			it.h.AddTrackers(trackers)
		}
		wasComplete := it.complete()
		it.st = it.h.Stats()
		it.down, it.up = it.rate.add(now, it.st.Rx, it.st.Tx)
		switch it.state {
		case StateDownloading:
			it.downTime += dt
		case StateSeeding:
			it.seedTime += dt
		}
		if it.down > 0 || it.up > 0 {
			it.lastActive = now
		}
		it.maxDown = max(it.maxDown, it.down)
		if it.recheck && !it.st.Rechecking { // vérification finie
			it.recheck, m.changed, m.dirty = false, true, true
			if !it.complete() {
				it.completed = time.Time{} // fichiers manquants : une nouvelle fin sera signalée
			}
		}
		if it.complete() && !wasComplete && it.completed.IsZero() {
			it.completed = now
			m.dirty = true
			notes = append(notes, core.Note{Kind: "done", ID: it.id, Tab: "torrents", Title: "Torrent terminé", Body: it.name})
		}
		if it.mode != ModeStopped || it.down > 0 || it.up > 0 {
			active = true
		}
	}
	m.scheduleLocked(c)
	publish := active || m.changed
	m.changed = false
	saveDue := m.dirty || (active && now.Sub(m.savedAt) >= saveEvery)
	m.mu.Unlock()

	if m.emit != nil {
		for _, n := range notes {
			m.emit.Emit(core.EventNotify, n)
		}
	}
	if publish && m.emit != nil {
		m.emit.Emit(EventList, m.listEvent())
	}
	if saveDue {
		m.save()
	}
}

// gotMetaLocked : les métadonnées d'un torrent viennent d'arriver (ou il a été rechargé).
func (m *Module) gotMetaLocked(it *item, c Config, trackers []string) {
	it.gotMeta = true
	it.meta = it.h.Meta()
	if it.meta == nil { // moteur incohérent : on réessaiera au relevé suivant
		it.gotMeta = false
		return
	}
	it.name = it.meta.Name
	if len(it.wanted) != len(it.meta.Files) {
		it.wanted = nil
	}
	if !it.chosen && !c.AskFiles {
		it.chosen = true
	}
	it.h.SetFiles(it.wantedOrAll())
	if !it.meta.Private && len(trackers) > 0 {
		it.h.AddTrackers(trackers)
	}
	if p := m.metaPath(it.id); m.stateDir != "" {
		if _, err := os.Stat(p); err != nil {
			if b := it.h.MetaBytes(); len(b) > 0 {
				if err := writeFileAtomic(p, b); err != nil {
					core.Log.Warnf("torrent %s : copie du .torrent : %v", it.id, err)
				}
			}
		}
	}
	m.dirty, m.changed = true, true
}

// mergeTrackers : trackers des réglages puis des listes, sans doublon.
func mergeTrackers(lists ...[]string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, l := range lists {
		for _, t := range l {
			if k := strings.ToLower(t); !seen[k] {
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// rateWindow : débits moyens sur les 3 dernières secondes (un débit à la seconde près saute trop).
type rateWindow struct {
	at     []time.Time
	rx, tx []int64
}

const rateSpan = 3 * time.Second

func (w *rateWindow) add(now time.Time, rx, tx int64) (down, up float64) {
	if n := len(w.rx); n > 0 && (rx < w.rx[n-1] || tx < w.tx[n-1]) { // compteurs repartis de zéro (rechargement)
		w.at, w.rx, w.tx = nil, nil, nil
	}
	w.at, w.rx, w.tx = append(w.at, now), append(w.rx, rx), append(w.tx, tx)
	for len(w.at) > 2 && now.Sub(w.at[1]) >= rateSpan {
		w.at, w.rx, w.tx = w.at[1:], w.rx[1:], w.tx[1:]
	}
	d := now.Sub(w.at[0]).Seconds()
	if d <= 0 {
		return 0, 0
	}
	return float64(rx-w.rx[0]) / d, float64(tx-w.tx[0]) / d
}
