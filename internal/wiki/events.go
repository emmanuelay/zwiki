package wiki

import "sync"

// Event types sent to subscribers (the browser, over SSE).
const (
	// EventTreeChanged: notes or folders changed. Paths lists changed notes.
	EventTreeChanged = "tree-changed"
	// EventAssetsChanged: other files (images, diagrams, ...) changed.
	EventAssetsChanged = "assets-changed"
)

// Event paths are API paths with a leading slash ("/adr/adr.md").
type Event struct {
	Type  string   `json:"-"`
	Paths []string `json:"paths"`
}

// Hub fans events out to subscribers. Slow subscribers miss events rather
// than block the wiki.
type Hub struct {
	mu      sync.RWMutex
	clients map[chan Event]struct{}
}

func NewHub() *Hub { return &Hub{clients: map[chan Event]struct{}{}} }

func (h *Hub) Subscribe() chan Event {
	ch := make(chan Event, 16)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsubscribe(ch chan Event) {
	h.mu.Lock()
	if _, ok := h.clients[ch]; ok {
		delete(h.clients, ch)
		close(ch)
	}
	h.mu.Unlock()
}

func (h *Hub) Broadcast(e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- e:
		default:
		}
	}
}
