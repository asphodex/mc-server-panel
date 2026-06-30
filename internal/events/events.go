package events

import (
	"sync"
	"time"
)

// Event is a single realtime message broadcast to connected clients.
type Event struct {
	Type string `json:"type"` // status, notification, metric, console, audit
	TS   int64  `json:"ts"`
	Data any    `json:"data"`
}

// Bus is an in-process publish/subscribe hub used to fan events out to SSE
// connections.
type Bus struct {
	mu   sync.RWMutex
	subs map[int]chan Event
	next int
}

func NewBus() *Bus {
	return &Bus{subs: make(map[int]chan Event)}
}

// Subscribe returns a channel of events plus a cancel function.
func (b *Bus) Subscribe() (<-chan Event, func()) {
	b.mu.Lock()
	id := b.next
	b.next++
	ch := make(chan Event, 64)
	b.subs[id] = ch
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		if c, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(c)
		}
		b.mu.Unlock()
	}
	return ch, cancel
}

// Publish broadcasts an event to all subscribers (non-blocking).
func (b *Bus) Publish(typ string, data any) {
	ev := Event{Type: typ, TS: time.Now().UnixMilli(), Data: data}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
			// Drop for slow consumers rather than block the publisher.
		}
	}
}
