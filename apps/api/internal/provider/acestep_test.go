package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// fakeACEStep stands in for a local ACE-Step server. It follows the documented
// request and response shapes, including the one that catches people out: the
// per-task result arrives as a JSON string nested inside the envelope.
type fakeACEStep struct {
	pollsBeforeDone int
	polls           int
	lastInput       map[string]any
	failTask        bool
	nestAsString    bool
	models          []string
}

func (f *fakeACEStep) server(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"models": f.models})
	})

	mux.HandleFunc("/release_task", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&f.lastInput)
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"task_id": "task-1", "status": "queued", "queue_position": 1},
		})
	})

	mux.HandleFunc("/query_result", func(w http.ResponseWriter, r *http.Request) {
		f.polls++

		result := map[string]any{"status": 0}
		if f.polls >= f.pollsBeforeDone {
			if f.failTask {
				result = map[string]any{"status": 2, "error": "CUDA out of memory"}
			} else {
				result = map[string]any{
					"status":     1,
					"file":       "/outputs/take.wav",
					"seed_value": "4242",
					"prompt":     "a caption the planner rewrote",
					"dit_model":  "acestep-v15-turbo",
					"lm_model":   "acestep-5Hz-lm-0.6B",
					"metas": map[string]any{
						"bpm": 128, "keyscale": "C Major",
						"timesignature": "4/4", "duration": 30,
					},
				}
			}
		}

		var entry any = result
		if f.nestAsString {
			encoded, _ := json.Marshal(result)
			entry = string(encoded)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"task-1": entry},
		})
	})

	mux.HandleFunc("/v1/audio", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") != "/outputs/take.wav" {
			http.Error(w, "wrong path", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write([]byte("RIFF----WAVEfake"))
	})

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestACEStepGenerate(t *testing.T) {
	// Both envelope shapes, because the server has used each across releases.
	for _, nested := range []bool{false, true} {
		fake := &fakeACEStep{pollsBeforeDone: 2, nestAsString: nested}
		srv := fake.server(t)
		p := NewACEStep(srv.URL, "", nil)

		seed := int64(4242)
		res, err := p.Generate(context.Background(), Request{
			Prompt: "warm pad", Lyrics: "[verse]\nhello", DurationSec: 30,
			Model: "acestep-v15-turbo", Seed: &seed,
			Extra: map[string]any{"bpm": 128, "key_scale": "C Major"},
		}, func(Progress) {})
		if err != nil {
			t.Fatalf("nested=%v: %v", nested, err)
		}
		defer res.Audio.Close()

		body, _ := io.ReadAll(res.Audio)
		if !strings.HasPrefix(string(body), "RIFF") {
			t.Errorf("nested=%v: audio not fetched, got %q", nested, body)
		}

		// The point of this provider: what the model reported, kept.
		if res.Meta["seedUsed"] != "4242" {
			t.Errorf("nested=%v: seedUsed = %v", nested, res.Meta["seedUsed"])
		}
		if res.Meta["resolvedPrompt"] != "a caption the planner rewrote" {
			t.Errorf("nested=%v: resolvedPrompt = %v", nested, res.Meta["resolvedPrompt"])
		}
		detected, ok := res.Meta["detected"].(map[string]any)
		if !ok {
			t.Fatalf("nested=%v: no detected block: %#v", nested, res.Meta)
		}
		if detected["keyScale"] != "C Major" || detected["timeSignature"] != "4/4" {
			t.Errorf("nested=%v: detected = %#v", nested, detected)
		}

		// Seed and Extra must survive into the request the server actually sees.
		if fake.lastInput["seed"] != float64(4242) {
			t.Errorf("nested=%v: seed not sent: %#v", nested, fake.lastInput["seed"])
		}
		if fake.lastInput["bpm"] != float64(128) {
			t.Errorf("nested=%v: Extra not passed through: %#v", nested, fake.lastInput)
		}
		if fake.lastInput["key_scale"] != "C Major" {
			t.Errorf("nested=%v: key_scale missing: %#v", nested, fake.lastInput)
		}
	}
}

func TestACEStepFailureKeepsTheServersWords(t *testing.T) {
	fake := &fakeACEStep{pollsBeforeDone: 1, failTask: true}
	srv := fake.server(t)

	_, err := NewACEStep(srv.URL, "", nil).Generate(context.Background(),
		Request{Prompt: "x", DurationSec: 10}, func(Progress) {})
	if err == nil {
		t.Fatal("a failed task was reported as success")
	}
	if !strings.Contains(err.Error(), "CUDA out of memory") {
		t.Errorf("the server's own message was lost: %v", err)
	}
}

func TestACEStepCatalogueComesFromTheServer(t *testing.T) {
	fake := &fakeACEStep{models: []string{"acestep-v15-base", "acestep-v15-turbo"}}
	srv := fake.server(t)

	models := NewACEStep(srv.URL, "", nil).Models()
	if len(models) != 2 || models[0].ID != "acestep-v15-base" {
		t.Fatalf("catalogue not read from the server: %#v", models)
	}
	if models[0].CostPerRunUSD == nil || *models[0].CostPerRunUSD != 0 {
		t.Error("a local model should be priced at zero, not unknown")
	}
}

func TestACEStepFallsBackWhenServerIsDown(t *testing.T) {
	// Booting must not depend on the GPU box being reachable.
	p := NewACEStep("http://127.0.0.1:1", "", nil)
	if got := p.Models(); len(got) == 0 {
		t.Fatal("an unreachable server produced an empty catalogue")
	}
	if err := p.Validate(context.Background()); err == nil {
		t.Error("Validate reported a dead server as healthy")
	}
}

func TestACEStepUnconfigured(t *testing.T) {
	p := NewACEStep("", "", nil)
	if p.Configured() {
		t.Fatal("an empty URL should not count as configured")
	}
	if _, err := p.Generate(context.Background(), Request{}, func(Progress) {}); err != ErrNotConfigured {
		t.Errorf("want ErrNotConfigured, got %v", err)
	}
}

// The registry hands one *ACEStep to every request goroutine, and Models() is
// called from listing providers and twice more while queueing a generation. An
// unsynchronised refresh here is not a wrong list — it is a torn slice header,
// which is a process-killing memory fault the Recoverer cannot catch.
func TestModelsIsSafeUnderConcurrency(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":["acestep-v15-turbo"]}`))
	}))
	defer srv.Close()

	a := NewACEStep(srv.URL, "", nil)

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := a.Models(); len(got) == 0 {
				t.Error("Models() returned nothing")
			}
		}()
	}
	wg.Wait()

	// The cache is held across the fetch, so sixteen callers ask the server
	// once. Two tabs on /settings should not be two requests to a GPU box.
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Errorf("hit the server %d times, want 1", n)
	}
}

// The provider never uploaded req.Source, so a repaint or a cover was generated
// from the prompt alone and stored as derived from a take whose bytes were
// never sent. Nothing downstream could catch it: fifteen seconds of unrelated
// audio passes every assertion Lyra makes about output.
func TestACEStepRefusesTasksItCannotHonour(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskExtend, TaskRepaint, TaskCover})

	for _, task := range []Task{TaskExtend, TaskRepaint, TaskCover} {
		t.Run(string(task), func(t *testing.T) {
			opened := false
			_, err := a.Generate(context.Background(), Request{
				Prompt: "warm pad", DurationSec: 15, Task: task,
				Source: func(context.Context) (io.ReadCloser, error) {
					opened = true
					return io.NopCloser(strings.NewReader("")), nil
				},
			}, func(Progress) {})

			if err == nil {
				t.Fatal("accepted a task whose source audio it does not send")
			}
			if !strings.Contains(err.Error(), string(task)) {
				t.Errorf("the refusal does not name the task: %v", err)
			}
			if opened {
				t.Error("opened the source without sending it")
			}
		})
	}

	// Plain generation is untouched.
	if _, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskGenerate,
	}, func(Progress) {}); err != nil {
		t.Fatalf("plain generation broke: %v", err)
	}
}
