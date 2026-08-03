package events

import (
	"testing"
	"time"
)

// One browser on a bad connection must not stop every other tab from seeing
// progress: there is a single listener for the whole process, so a blocking
// send would stall everyone.
func TestASlowSubscriberDoesNotStallTheOthers(t *testing.T) {
	h := NewHub()

	slow, releaseSlow := h.Subscribe("take")
	fast, releaseFast := h.Subscribe("take")
	defer releaseSlow()
	defer releaseFast()

	// The fast subscriber drains as events arrive, which is what a healthy
	// browser does. The slow one never reads at all.
	terminal := make(chan Event, 1)
	go func() {
		for e := range fast {
			if e.Terminal() {
				terminal <- e
				return
			}
		}
	}()

	// Far more than one buffer's worth. A blocking send would deadlock here,
	// which is the failure this guards against.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 200; i++ {
			h.Publish(Event{ID: "take", Status: "running", Progress: float64(i)})
		}
		h.Publish(Event{ID: "take", Status: "succeeded"})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a subscriber that was not reading")
	}

	select {
	case e := <-terminal:
		if e.Status != "succeeded" {
			t.Errorf("the reading subscriber ended on %q", e.Status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the reading subscriber never saw the terminal event")
	}
	// And the slow one is exactly full rather than having blocked anything.
	if n := len(slow); n != cap(slow) {
		t.Errorf("the slow subscriber holds %d of %d", n, cap(slow))
	}
}

func TestUnsubscribingStopsDelivery(t *testing.T) {
	h := NewHub()
	ch, release := h.Subscribe("take")

	release()
	// Releasing twice must not panic on a closed channel: the SSE handler
	// defers it and the request context may also fire.
	release()

	h.Publish(Event{ID: "take", Status: "running"})

	select {
	case _, open := <-ch:
		if open {
			t.Error("an event arrived after unsubscribing")
		}
	case <-time.After(50 * time.Millisecond):
		t.Error("the channel was not closed")
	}
}

func TestPublishToNobodyIsFine(t *testing.T) {
	// The worker publishes for every progress write whether or not a browser is
	// watching, which is the normal case for a CLI-queued take.
	NewHub().Publish(Event{ID: "nobody", Status: "running"})
}

func TestTerminalNamesEveryEndState(t *testing.T) {
	for status, want := range map[string]bool{
		"succeeded": true, "failed": true, "canceled": true,
		"queued": false, "running": false,
	} {
		if got := (Event{Status: status}).Terminal(); got != want {
			t.Errorf("Terminal(%q) = %v, want %v", status, got, want)
		}
	}
}
