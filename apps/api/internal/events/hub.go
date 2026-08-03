// Package events fans generation progress out to connected browsers.
//
// The trigger in 0001_init.sql turns every status/progress write into a
// NOTIFY. One process-wide listener holds a single Postgres connection and
// distributes to in-memory subscribers, so a hundred open tabs still cost one
// connection rather than a hundred.
package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Channel must match the pg_notify channel used by the trigger.
const Channel = "lyra_generation"

// Event is one progress update for a single generation.
type Event struct {
	ID          string   `json:"id"`
	Status      string   `json:"status"`
	Progress    float64  `json:"progress"`
	Message     string   `json:"message"`
	Error       *string  `json:"error,omitempty"`
	AudioKey    *string  `json:"audioKey,omitempty"`
	DurationSec *float64 `json:"durationSec,omitempty"`
}

// Terminal reports whether no further events will arrive for this generation.
func (e Event) Terminal() bool {
	return e.Status == "succeeded" || e.Status == "failed" || e.Status == "canceled"
}

type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{subs: make(map[string]map[chan Event]struct{})}
}

// Subscribe returns a channel of events for one generation and a function that
// must be called to release it. The channel is buffered so a slow reader delays
// only itself.
func (h *Hub) Subscribe(id string) (<-chan Event, func()) {
	ch := make(chan Event, 16)

	h.mu.Lock()
	if h.subs[id] == nil {
		h.subs[id] = make(map[chan Event]struct{})
	}
	h.subs[id][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if set, ok := h.subs[id]; ok {
				delete(set, ch)
				if len(set) == 0 {
					delete(h.subs, id)
				}
			}
			h.mu.Unlock()
			close(ch)
		})
	}
}

// Publish delivers an event to every subscriber of that generation.
//
// A subscriber whose buffer is full is skipped rather than blocking the
// listener: one browser on a bad connection must not stop every other tab from
// seeing progress, and there is only one listener for the whole process.
//
// Dropping is safe because it is not the only path. The browser polls anything
// unfinished on its own, so a client that misses even the terminal frame
// converges within seconds — which is what makes skipping a legitimate choice
// rather than a silent hole. This comment used to claim the SSE handler
// re-read the row on close; it does not, and for a while nothing did.
func (h *Hub) Publish(e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs[e.ID] {
		select {
		case ch <- e:
		default:
		}
	}
}

// Listen holds one Postgres connection open on the notify channel and pumps
// every payload into Publish. It blocks until ctx is canceled, reconnecting
// with backoff if the connection drops.
func (h *Hub) Listen(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) {
	backoff := time.Second
	for ctx.Err() == nil {
		if err := h.listenOnce(ctx, pool); err != nil && ctx.Err() == nil {
			log.Error("notify listener dropped, reconnecting",
				"err", err, "in", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
	}
}

func (h *Hub) listenOnce(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// The connection is dedicated to LISTEN for as long as it lives, so it must
	// not go back into the general rotation.
	defer conn.Release()

	if _, err := conn.Exec(ctx, "listen "+Channel); err != nil {
		return err
	}

	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var e Event
		if err := json.Unmarshal([]byte(n.Payload), &e); err != nil {
			continue // A malformed payload is not worth dropping the listener for.
		}
		h.Publish(e)
	}
}
