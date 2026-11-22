package node

import (
	"sync"
	"time"
)

// Event is one local API event (spec/local-api.md, Events).
type Event map[string]any

const eventBuffer = 256

type broker struct {
	mu   sync.Mutex
	subs map[chan Event]struct{} // guarded by mu
}

func (b *broker) emit(kind string, fields Event) {
	ev := Event{"type": kind, "at_ms": time.Now().UnixMilli()}
	for k, v := range fields {
		ev[k] = v
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default: // a slow subscriber loses events instead of blocking the node
		}
	}
}

func (b *broker) subscribe() (<-chan Event, func()) {
	ch := make(chan Event, eventBuffer)
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[chan Event]struct{}{}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, ch)
			b.mu.Unlock()
		})
	}
}
