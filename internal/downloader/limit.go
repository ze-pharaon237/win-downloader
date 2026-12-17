package downloader

// Plafond de débit : seau à jetons partagé par toutes les connexions qu'il concerne.
//
// Deux niveaux : un plafond global (Réglages → Téléchargements, toutes les connexions de tous
// les téléchargements) et un plafond facultatif par téléchargement. Une connexion attend les deux.
//
// Chaque connexion « emprunte » ce qu'elle vient de lire (le seau peut passer en négatif), puis
// attend le temps de rembourser : simple, juste entre connexions, sans goroutine en plus.
// Pour que le débit reste régulier, une connexion limitée lit par petits morceaux (voir chunk).

import (
	"context"
	"sync"
	"time"
)

type limiter struct {
	mu     sync.Mutex
	rate   float64 // octets par seconde ; 0 = pas de plafond
	tokens float64
	last   time.Time
}

// set change le plafond (octets/s, 0 = aucun). Le seau repart vide : pas de rafale au changement.
func (l *limiter) set(bps int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if float64(bps) == l.rate {
		return
	}
	l.rate, l.tokens, l.last = float64(max(bps, 0)), 0, time.Now()
}

func (l *limiter) bps() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return int64(l.rate)
}

// chunk : taille de lecture conseillée sous ce plafond (0 = pas de contrainte). Environ 1/16 s de
// débit, entre 4 Kio et 256 Kio : l'attente de chaque connexion reste courte même à 48 connexions.
func (l *limiter) chunk() int {
	l.mu.Lock()
	r := l.rate
	l.mu.Unlock()
	if r <= 0 {
		return 0
	}
	return int(min(max(r/16, 4<<10), 256<<10))
}

// wait compte n octets reçus et attend si le plafond est dépassé. Erreur seulement si ctx s'arrête.
func (l *limiter) wait(ctx context.Context, n int) error {
	l.mu.Lock()
	if l.rate <= 0 {
		l.mu.Unlock()
		return nil
	}
	now := time.Now()
	burst := l.rate / 4 // au plus 250 ms d'avance : pas de pic après une pause
	l.tokens = min(l.tokens+now.Sub(l.last).Seconds()*l.rate, burst) - float64(n)
	l.last = now
	var d time.Duration
	if l.tokens < 0 {
		d = time.Duration(-l.tokens / l.rate * float64(time.Second))
	}
	l.mu.Unlock()
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// readCap : taille de lecture pour une connexion soumise aux plafonds donnés (0 = sans limite).
func readCap(ls ...*limiter) int {
	c := 0
	for _, l := range ls {
		if k := l.chunk(); k > 0 && (c == 0 || k < c) {
			c = k
		}
	}
	return c
}
