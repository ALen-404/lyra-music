package httpapi

import "testing"

// params is the escape hatch that reaches model-specific knobs, and it is
// applied last so it wins. That also made it the way past every limit this
// endpoint applies: `{"durationSec":15,"params":{"duration":100000}}` passed the
// 300s cap and the model's own MaxSec and then asked a metered provider for
// twenty-eight hours of audio.
func TestReservedParamsAreRefused(t *testing.T) {
	refused := []string{
		"duration", "seed", "model", "task",
		"prompt", "lyrics", "repaint_start", "repaint_end",
		// Case is not a way around it.
		"Duration", "TASK",
	}
	for _, k := range refused {
		if got := reservedParam(map[string]any{k: 1}); got == "" {
			t.Errorf("params[%q] was allowed through", k)
		}
	}

	// The knobs the escape hatch exists for must still work — and so must
	// durationSec, which Lyra writes into every take's params itself and which
	// "roll again" and the audio verbs therefore hand straight back.
	allowed := map[string]any{
		"bpm": 92, "key_scale": "A minor", "time_signature": "4/4",
		"inference_steps": 8, "guidance_scale": 3.5,
		"durationSec": 15,
	}
	if got := reservedParam(allowed); got != "" {
		t.Errorf("params[%q] was refused, but it is exactly what params is for", got)
	}
	if got := reservedParam(nil); got != "" {
		t.Errorf("empty params returned %q", got)
	}
}
