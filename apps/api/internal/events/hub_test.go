package events

import (
	"testing"
	"time"
)

// One browser on a bad connection must not stop every other tab from seeing
// progress: there is a single listener for the whole process, so a blocking
// send would stall everyone.
func TestPublishNeverBlocksOnASubscriberThatIsNotReading(t *testing.T) {
	h := NewHub()
	_, release := h.Subscribe("take")
	defer release()

	// Far more than one buffer's worth, at a subscriber that never reads.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 500; i++ {
			h.Publish(Event{ID: "take", Status: "running", Progress: float64(i)})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish blocked on a subscriber that was not reading")
	}
}

// And a subscriber that is reading gets the events, including the terminal one.
//
// Paced, because that is what actually happens: progress writes are throttled
// to nine hundred milliseconds apart. A tight loop can outrun any reader, and
// the design says so — a dropped frame is why the browser also polls. Asserting
// that no frame is ever dropped would be asserting something untrue.
func TestAReadingSubscriberSeesTheTerminalEvent(t *testing.T) {
	h := NewHub()
	ch, release := h.Subscribe("take")
	defer release()

	terminal := make(chan Event, 1)
	go func() {
		for e := range ch {
			if e.Terminal() {
				terminal <- e
				return
			}
		}
	}()

	for i := 0; i < 20; i++ {
		h.Publish(Event{ID: "take", Status: "running", Progress: float64(i)})
		time.Sleep(time.Millisecond)
	}
	h.Publish(Event{ID: "take", Status: "succeeded"})

	select {
	case e := <-terminal:
		if e.Status != "succeeded" {
			t.Errorf("the subscriber ended on %q", e.Status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a subscriber that was keeping up never saw the terminal event")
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
