// Package broadcast fans a snapshot out to SSE subscribers.
//
// Publish never blocks. A browser tab that stopped reading — closed laptop,
// suspended process, dead connection not yet reaped — must not be able to stall
// the goroutine that ingests events. When a subscriber's buffer is full its
// pending message is replaced with the newer one: for a state snapshot, the
// latest is the only one that matters.
package broadcast

import "sync"

const bufSize = 1

type Hub struct {
	mu     sync.Mutex
	subs   map[int]chan []byte
	nextID int
}

func New() *Hub { return &Hub{subs: map[int]chan []byte{}} }

// Subscribe returns a channel of snapshots and a func to unsubscribe. cancel is
// safe to call more than once.
func (h *Hub) Subscribe() (<-chan []byte, func()) {
	h.mu.Lock()
	id := h.nextID
	h.nextID++
	ch := make(chan []byte, bufSize)
	h.subs[id] = ch
	h.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if c, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(c)
			}
			h.mu.Unlock()
		})
	}
}

// Publish delivers msg to every subscriber without blocking.
func (h *Hub) Publish(msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.subs {
		select {
		case ch <- msg:
		default:
			// Full: drop the stale pending snapshot and leave the fresh one.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- msg:
			default:
			}
		}
	}
}

func (h *Hub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
