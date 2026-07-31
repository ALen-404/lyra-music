package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ALen-404/lyra-music/apps/api/internal/events"
)

// heartbeat keeps proxies from closing an idle stream. Generations can run for
// minutes with nothing to report.
const heartbeat = 25 * time.Second

// streamGeneration pushes progress for one generation as Server-Sent Events and
// closes as soon as the generation reaches a terminal state.
func (a *API) streamGeneration(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// Subscribe before reading the current row. The other order has a gap: an
	// update landing between the read and the subscribe would be lost, and a
	// generation that finished in that window would hang the client forever.
	g, found := a.load(w, r)
	if !found {
		return
	}
	id := g.ID.String()

	sub, unsubscribe := a.Hub.Subscribe(id)
	defer unsubscribe()

	// Re-read after subscribing so the snapshot cannot be older than the
	// subscription.
	g, err := a.Store.GetGeneration(r.Context(), g.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "could not load generation")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Disable proxy buffering (nginx and friends), which otherwise swallows SSE.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	snapshot := events.Event{
		ID: id, Status: g.Status, Progress: g.Progress, Message: g.Message,
		Error: g.Error, AudioKey: g.AudioKey, DurationSec: g.DurationSec,
	}
	if !writeEvent(w, flusher, snapshot) {
		return
	}
	if snapshot.Terminal() {
		return
	}

	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return

		case e := <-sub:
			if !writeEvent(w, flusher, e) {
				return
			}
			if e.Terminal() {
				return
			}

		case <-ticker.C:
			// A comment line is a valid no-op event in the SSE grammar.
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// writeEvent emits one SSE frame, reporting false once the client is gone.
func writeEvent(w http.ResponseWriter, f http.Flusher, e events.Event) bool {
	payload, err := json.Marshal(e)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(w, "event: progress\ndata: %s\n\n", payload); err != nil {
		return false
	}
	f.Flush()
	return true
}
