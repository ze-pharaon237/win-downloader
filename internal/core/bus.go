package core

import "sync"

// Event est ce qui circule sur le bus : un nom et une charge utile sérialisable en JSON.
// Lightener : charge utile d'événement qui sait produire une version allégée (sans les détails
// lourds), envoyée aux clients SSE qui la demandent (/api/events?light=true).
type Lightener interface {
	Light() any
}

type Event struct {
	Name string `json:"name"`
	Data any    `json:"data"`
}

// Bus diffuse chaque événement à tous les abonnés (pont Wails, flux SSE de l'API…).
// Les abonnés ne doivent jamais bloquer : un abonné lent perd des événements,
// il ne ralentit pas les modules (et donc pas les téléchargements).
type Bus struct {
	mu   sync.RWMutex
	next int
	subs map[int]func(Event)
}

func NewBus() *Bus { return &Bus{subs: map[int]func(Event){}} }

func (b *Bus) Emit(name string, data any) {
	b.mu.RLock()
	fns := make([]func(Event), 0, len(b.subs))
	for _, fn := range b.subs {
		fns = append(fns, fn)
	}
	b.mu.RUnlock()
	ev := Event{Name: name, Data: data}
	for _, fn := range fns {
		fn(ev)
	}
}

// Subscribe enregistre un abonné et renvoie la fonction qui le désabonne.
func (b *Bus) Subscribe(fn func(Event)) (unsubscribe func()) {
	b.mu.Lock()
	id := b.next
	b.next++
	b.subs[id] = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		delete(b.subs, id)
		b.mu.Unlock()
	}
}

// SubscribeChan est la version canal : envoi non bloquant, l'événement est perdu si le canal est plein.
func (b *Bus) SubscribeChan(size int) (<-chan Event, func()) {
	ch := make(chan Event, size)
	unsub := b.Subscribe(func(e Event) {
		select {
		case ch <- e:
		default:
		}
	})
	return ch, unsub
}
