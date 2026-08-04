package provider

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

// The mock is the only way anyone without a GPU can tell the dial is wired up
// at all, so it has to genuinely read it rather than accept it politely.
func TestTheMockActuallyMovesWhenTheDialDoes(t *testing.T) {
	src := func(context.Context) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("source audio")), nil
	}
	seed := int64(7)
	run := func(task Task, s *float64) ([]byte, map[string]any) {
		t.Helper()
		m := &Mock{Speed: 1000}
		res, err := m.Generate(context.Background(), Request{
			Prompt: "warm pad", DurationSec: 10, Task: task, Seed: &seed,
			RangeStartSec: 1, RangeEndSec: 5, Strength: s, Source: src,
		}, func(Progress) {})
		if err != nil {
			t.Fatalf("%s refused: %v", task, err)
		}
		defer res.Audio.Close()
		body, err := io.ReadAll(res.Audio)
		if err != nil {
			t.Fatalf("read audio: %v", err)
		}
		return body, res.Meta
	}

	for _, task := range []Task{TaskRepaint, TaskCover} {
		near, nearMeta := run(task, ptr(0.0))
		far, _ := run(task, ptr(1.0))
		if bytes.Equal(near, far) {
			t.Errorf("%s: strength 0 and strength 1 rendered identical audio — "+
				"the dial is accepted and ignored", task)
		}
		if nearMeta["strength"] != 0.0 {
			t.Errorf("%s: meta.strength = %v, want 0", task, nearMeta["strength"])
		}
		// Same dial, same seed, same bytes. A knob that is read but not
		// deterministic is not a knob anyone can use twice.
		again, _ := run(task, ptr(0.0))
		if !bytes.Equal(near, again) {
			t.Errorf("%s: the same strength rendered different audio twice", task)
		}
	}

	// Omitting it is a third thing, not a synonym for either end.
	body, meta := run(TaskCover, nil)
	if _, said := meta["strength"]; said {
		t.Error("meta claims a strength was set when none was")
	}
	if zero, _ := run(TaskCover, ptr(0.0)); bytes.Equal(body, zero) {
		t.Error("no dial rendered the same as strength 0 — nil and zero must not collapse")
	}
}

// A sine chord cannot avoid anything, and the mock must not imply that it did.
// Recording that the value arrived is the honest half, and it is what makes a
// provider that drops the field detectable.
func TestTheMockSaysWhatItWasToldToAvoidWithoutClaimingItDid(t *testing.T) {
	m := &Mock{Speed: 1000}
	res, err := m.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 5, Avoid: "drums",
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	if res.Meta["avoidReceived"] != "drums" {
		t.Errorf("meta.avoidReceived = %v", res.Meta["avoidReceived"])
	}
	if _, overclaims := res.Meta["avoided"]; overclaims {
		t.Error("the mock claims it avoided something, which it cannot do")
	}
}

func ptr(f float64) *float64 { return &f }
