package downloader

import (
	"context"
	"os"
	"slices"
	"time"

	"ngblays-downloader/internal/core"
)

// watcher vérifie au démarrage puis à intervalle réglable que les fichiers existent encore :
// le fichier final d'un téléchargement terminé, le fichier partiel d'un téléchargement en pause
// ou en erreur. Un fichier disparu est seulement signalé (icône, notification) : rien n'est supprimé.
// Un fichier à la fois avec une courte pause : coût négligeable, jamais en concurrence avec un transfert.
func (m *Module) watcher(ctx context.Context) {
	first := time.NewTimer(2 * time.Second) // laisse l'interface démarrer
	defer first.Stop()
	select {
	case <-ctx.Done():
		return
	case <-first.C:
	}
	for {
		m.checkFiles(ctx)
		every := m.conf().CheckEvery
		var wait <-chan time.Time
		if every > 0 {
			wait = time.After(every)
		}
		select {
		case <-ctx.Done():
			return
		case <-wait:
		case <-m.checkCh: // réglage modifié
		}
	}
}

func (m *Module) checkFiles(ctx context.Context) {
	if m.conf().CheckEvery <= 0 {
		return
	}
	m.mu.Lock()
	list := slices.Clone(m.list)
	m.mu.Unlock()
	changed := false
	for _, d := range list {
		if ctx.Err() != nil {
			return
		}
		d.mu.Lock()
		target := ""
		switch {
		case d.running:
		case d.state == Done:
			target = d.path
		case (d.state == Paused || d.state == Failed) && d.size > 0:
			target = d.part
		}
		was := d.missing
		d.mu.Unlock()
		if target == "" {
			continue
		}
		_, err := os.Stat(target)
		missing := os.IsNotExist(err)
		if missing == was {
			continue
		}
		d.mu.Lock()
		if d.running { // relancé entre-temps
			d.mu.Unlock()
			continue
		}
		d.missing = missing
		name := d.name
		d.mu.Unlock()
		changed = true
		if missing {
			d.logf(lvWarn, 0, "Fichier introuvable sur le disque : %s", target)
			m.notify("missing", d.ID, "Fichier introuvable", name+" n'existe plus à son emplacement")
		} else {
			d.logf(lvInfo, 0, "Fichier de nouveau présent : %s", target)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if changed {
		m.markDirty()
	}
}

// notify publie un événement de notification ; le module notify décide quoi en faire
// (rien, dans l'appli, notification Windows) selon les réglages.
func (m *Module) notify(kind, id, title, body string) {
	m.notifyNote(core.Note{Kind: kind, ID: id, Title: title, Body: body})
}

func (m *Module) notifyNote(n core.Note) {
	if m.emit != nil {
		m.emit.Emit(core.EventNotify, n)
	}
}
