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
	// seedValue is what the server says it actually used. Empty means the
	// existing fixtures' 4242, which matches what those tests ask for.
	seedValue string

	// What arrived on a multipart request: every form field as a string, and
	// how many bytes of source audio the file part actually carried.
	lastFields      map[string]string
	lastSourceBytes int
}

// readMultipart records the form the way the server sees it, so a test can
// assert that the audio arrived rather than that Lyra meant to send it.
func (f *fakeACEStep) readMultipart(t *testing.T, r *http.Request) {
	t.Helper()
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		t.Fatalf("the request was not readable as multipart: %v", err)
	}

	f.lastFields = map[string]string{}
	f.lastInput = map[string]any{}
	for k, v := range r.MultipartForm.Value {
		if len(v) > 0 {
			f.lastFields[k] = v[0]
			f.lastInput[k] = v[0]
		}
	}

	f.lastSourceBytes = 0
	if files := r.MultipartForm.File["src_audio"]; len(files) > 0 {
		file, err := files[0].Open()
		if err != nil {
			t.Fatalf("open the uploaded part: %v", err)
		}
		defer file.Close()
		body, _ := io.ReadAll(file)
		f.lastSourceBytes = len(body)
	}
}

// seedOrDefault lets a test say "the server used a different seed than you
// asked for", which is the case the reconciliation exists to catch.
func (f *fakeACEStep) seedOrDefault() string {
	if f.seedValue != "" {
		return f.seedValue
	}
	return "4242"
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
		// Multipart when audio is being sent, JSON otherwise — both, because a
		// fake that only reads one of them cannot tell whether the file part
		// arrived, which is the whole assertion.
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			f.readMultipart(t, r)
		} else {
			json.NewDecoder(r.Body).Decode(&f.lastInput)
		}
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
					"seed_value": f.seedOrDefault(),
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

// The verbs this provider spent a release refusing.
//
// It refused because it never uploaded req.Source: the server generated from
// the prompt alone and Lyra stored the result as derived from a take whose
// bytes it had never seen. The blocking unknown — which field, which transport
// — is answered by ACE-Step's own API reference: multipart, file part
// `src_audio`, every other parameter as an ordinary form field beside it.
func TestAudioTasksSendTheSourceAndTheRightTaskType(t *testing.T) {
	for _, tc := range []struct {
		task     Task
		wantType string
		check    func(*testing.T, map[string]string)
	}{
		{task: TaskRepaint, wantType: "repaint", check: func(t *testing.T, f map[string]string) {
			// The API's names, not the repaint_start/repaint_end this client
			// used to send, which the server does not accept.
			if f["repainting_start"] != "2" || f["repainting_end"] != "6" {
				t.Errorf("range sent as %q–%q", f["repainting_start"], f["repainting_end"])
			}
			if _, wrong := f["repaint_start"]; wrong {
				t.Error("still sending repaint_start, which is not a parameter")
			}
		}},
		// This case asserted "complete" and was wrong, which is why the bug
		// survived a test suite at all: the fixture encoded the same
		// documentation error the client did. Continuation is a repaint of the
		// span past the end — see the comment in Generate for the consuming
		// code that settles it — so an extend carries a window like any other
		// repaint.
		{task: TaskExtend, wantType: "repaint", check: func(t *testing.T, f map[string]string) {
			if f["repainting_start"] != "15" || f["repainting_end"] != "30" {
				t.Errorf("extend window sent as %q–%q, want 15–30",
					f["repainting_start"], f["repainting_end"])
			}
		}},
		{task: TaskCover, wantType: "cover"},
	} {
		t.Run(string(tc.task), func(t *testing.T) {
			f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
			srv := f.server(t)
			defer srv.Close()

			a := NewACEStep(srv.URL, "", []Task{TaskExtend, TaskRepaint, TaskCover})
			const body = "not really audio, but bytes"

			res, err := a.Generate(context.Background(), Request{
				Prompt: "warm pad", DurationSec: 30, Task: tc.task,
				RangeStartSec: 2, RangeEndSec: 6, SourceDurationSec: 15,
				Source: func(context.Context) (io.ReadCloser, error) {
					return io.NopCloser(strings.NewReader(body)), nil
				},
			}, func(Progress) {})
			if err != nil {
				t.Fatalf("%s was refused: %v", tc.task, err)
			}
			defer res.Audio.Close()

			if f.lastFields["task_type"] != tc.wantType {
				t.Errorf("task_type = %q, want %q", f.lastFields["task_type"], tc.wantType)
			}
			if f.lastSourceBytes != len(body) {
				t.Errorf("sent %d source bytes, want %d — the audio did not reach the server",
					f.lastSourceBytes, len(body))
			}
			// The row says what went over the wire, so it can be re-issued and
			// checked rather than taken on trust.
			if res.Meta["sourceBytesSent"] != int64(len(body)) {
				t.Errorf("meta.sourceBytesSent = %v", res.Meta["sourceBytesSent"])
			}
			if res.Meta["taskType"] != tc.wantType {
				t.Errorf("meta.taskType = %v", res.Meta["taskType"])
			}
			if tc.check != nil {
				tc.check(t, f.lastFields)
			}
		})
	}
}

// An empty source would let the server generate from the prompt alone and
// return something the length check accepts — the exact shape of the
// fabricated derivation this provider used to produce.
func TestAnEmptySourceIsRefusedRatherThanSent(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskCover})
	_, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskCover,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("")), nil
		},
	}, func(Progress) {})

	if err == nil {
		t.Fatal("an empty source was accepted, so nothing was derived from anything")
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Errorf("the failure does not say what was wrong: %v", err)
	}
}

func TestAnAudioTaskWithNoSourceIsRefused(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskRepaint})
	_, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskRepaint,
	}, func(Progress) {})
	if err == nil {
		t.Fatal("a repaint with no source audio was accepted")
	}
}

// The published API returns data.models as objects with a name; this client
// decoded data as an array of strings. Against that server the unmarshal
// errored, Models() fell back to the single hardcoded entry, and the operator
// saw a catalogue with no relationship to what was loaded on their machine —
// silently, which is the worst way for a fact to be wrong.
//
// The fixtures here are the shapes the *documentation* describes, not the ones
// this client happened to assume. The concurrency test above uses the latter,
// which is exactly why the suite could not catch this.
func TestModelListIsReadFromEveryShapeTheServerSends(t *testing.T) {
	for name, body := range map[string]string{
		"documented: objects under data.models": `{"data":{"models":[
			{"name":"acestep-v15-turbo","is_default":true},
			{"name":"acestep-v15-turbo-shift3","is_default":false}],
			"default_model":"acestep-v15-turbo"},"code":200}`,
		"bare strings under models": `{"models":["acestep-v15-turbo","acestep-v15-turbo-shift3"]}`,
		"bare strings under data":   `{"data":["acestep-v15-turbo","acestep-v15-turbo-shift3"]}`,
		"objects under data":        `{"data":[{"name":"acestep-v15-turbo"},{"name":"acestep-v15-turbo-shift3"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			names, err := aceModelNames([]byte(body))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if len(names) != 2 || names[0] != "acestep-v15-turbo" {
				t.Fatalf("got %v, want the two loaded models", names)
			}
		})
	}
}

// Same argument for the result envelope: the documentation says data is an
// array of {task_id, status, result} where result is a JSON-encoded string
// holding an array; this client was written against a map keyed by task id.
// One is a version the other has not seen, and settling it needs a GPU box
// rather than a document — so both have to work.
func TestResultIsReadFromEitherEnvelope(t *testing.T) {
	const id = "550e8400-e29b-41d4-a716-446655440000"
	inner := `{"file":"/v1/audio?path=x.wav","status":1,"prompt":"a rewrite",` +
		`"seed_value":"12345,67890","dit_model":"acestep-v15-turbo",` +
		`"metas":{"bpm":120,"keyscale":"C Major"}}`

	for name, body := range map[string]string{
		"documented: array envelope, result is a JSON string holding an array": `{"data":[
			{"task_id":"` + id + `","status":1,"result":"[` +
			`{\"file\":\"/v1/audio?path=x.wav\",\"status\":1,\"prompt\":\"a rewrite\",` +
			`\"seed_value\":\"12345,67890\",\"dit_model\":\"acestep-v15-turbo\",` +
			`\"metas\":{\"bpm\":120,\"keyscale\":\"C Major\"}}]"}],"code":200}`,
		"map envelope, result is an object":     `{"data":{"` + id + `":` + inner + `}}`,
		"map envelope, result is a JSON string": `{"data":{"` + id + `":` + strconvQuote(inner) + `}}`,
	} {
		t.Run(name, func(t *testing.T) {
			entry, err := aceEntry([]byte(body), id)
			if err != nil {
				t.Fatalf("envelope: %v", err)
			}
			if entry == nil {
				t.Fatal("the task was not found in an envelope that contains it")
			}
			res, err := decodeAceResult(entry)
			if err != nil {
				t.Fatalf("result: %v", err)
			}
			if res.File != "/v1/audio?path=x.wav" {
				t.Errorf("file = %q", res.File)
			}
			if res.SeedValue != "12345,67890" {
				t.Errorf("seed_value = %q — the seed the model used was not read", res.SeedValue)
			}
			if res.DiTModel != "acestep-v15-turbo" {
				t.Errorf("dit_model = %q", res.DiTModel)
			}
		})
	}
}

func TestAnUnfinishedTaskIsNotAnError(t *testing.T) {
	const id = "t-1"
	// The array envelope carries a status even when there is no result yet.
	entry, err := aceEntry([]byte(`{"data":[{"task_id":"t-1","status":0,"result":null}]}`), id)
	if err != nil {
		t.Fatal(err)
	}
	res, err := decodeAceResult(entry)
	if err != nil {
		t.Fatalf("an accepted-but-unfinished task read as an error: %v", err)
	}
	if res.Status != 0 {
		t.Errorf("status = %d, want 0 (still running)", res.Status)
	}

	// A task the server has not acknowledged yet is simply absent.
	missing, err := aceEntry([]byte(`{"data":[]}`), id)
	if err != nil || missing != nil {
		t.Errorf("an absent task returned (%v, %v), want (nil, nil)", missing, err)
	}
}

func strconvQuote(s string) string {
	out, _ := json.Marshal(s)
	return string(out)
}

// The seed reconciliation, which is the point of the whole change.
//
// ACE-Step's parameter table documents use_random_seed as defaulting to true
// and seed as taking effect only when it is false. This client sent the seed
// and not the flag — so on that reading every take it produced recorded a seed
// the model never used, while the seed it did use sat in seed_value and nothing
// compared them.
//
// The flag is a fix based on someone else's document. This is the part that
// checks it on every call.
func TestASeedTheServerDidNotUseFailsTheTake(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}, seedValue: "999999"}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", nil)
	seed := int64(4242)

	_, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Seed: &seed,
	}, func(Progress) {})

	if err == nil {
		t.Fatal("a take whose seed is not the seed it recorded was accepted")
	}
	if !strings.Contains(err.Error(), "999999") || !strings.Contains(err.Error(), "4242") {
		t.Errorf("the failure does not name both seeds: %v", err)
	}
}

func TestAMatchingSeedIsRecordedOnBothSides(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}, seedValue: "4242,777"}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", nil)
	seed := int64(4242)

	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Seed: &seed,
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("a matching seed was rejected: %v", err)
	}
	defer res.Audio.Close()

	// Both sides of the comparison are kept, so a reader can see it was made
	// rather than assumed.
	if res.Meta["requestedSeed"] != seed {
		t.Errorf("requestedSeed = %v", res.Meta["requestedSeed"])
	}
	if res.Meta["seedUsed"] != "4242,777" {
		t.Errorf("seedUsed = %v", res.Meta["seedUsed"])
	}

	// And the request said so: without this flag the server ignores the seed.
	if f.lastInput["use_random_seed"] != false {
		t.Errorf("use_random_seed = %v, so the seed was sent and ignored", f.lastInput["use_random_seed"])
	}
	if f.lastInput["batch_size"] != float64(1) {
		t.Errorf("batch_size = %v — the default is 2, so every run paid for two takes and read one",
			f.lastInput["batch_size"])
	}
}

// One dial in Lyra is two fields upstream, and they point opposite ways.
//
// The direction is settled by ACE-Step's own arithmetic — repaint resolves to
// `injection_ratio = 1 - repaint_strength`, and injection is how much source is
// put back — rather than by its prose, which contradicts itself. Getting this
// backwards would be silent: every run would still succeed, and every result
// would be the opposite of what was asked for.
func TestOneDialBecomesTwoOpposingFields(t *testing.T) {
	far := 0.8
	for _, tc := range []struct {
		task      Task
		field     string
		want      string
		absent    string
		wantLabel string
	}{
		{task: TaskRepaint, field: "repaint_strength", want: "0.8",
			absent: "audio_cover_strength", wantLabel: "counts up from the source"},
		{task: TaskCover, field: "audio_cover_strength", want: "0.19999999999999996",
			absent: "repaint_strength", wantLabel: "counts down to the source"},
	} {
		t.Run(string(tc.task), func(t *testing.T) {
			f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
			srv := f.server(t)
			defer srv.Close()

			a := NewACEStep(srv.URL, "", []Task{TaskRepaint, TaskCover})
			res, err := a.Generate(context.Background(), Request{
				Prompt: "warm pad", DurationSec: 15, Task: tc.task,
				RangeStartSec: 2, RangeEndSec: 6, Strength: &far,
				Source: func(context.Context) (io.ReadCloser, error) {
					return io.NopCloser(strings.NewReader("bytes")), nil
				},
			}, func(Progress) {})
			if err != nil {
				t.Fatalf("refused: %v", err)
			}
			defer res.Audio.Close()

			if got := f.lastFields[tc.field]; got != tc.want {
				t.Errorf("%s = %q, want %q (%s)", tc.field, got, tc.want, tc.wantLabel)
			}
			if _, sent := f.lastFields[tc.absent]; sent {
				t.Errorf("sent %s on a %s, which reads it as the other end of the dial",
					tc.absent, tc.task)
			}
			// Recorded under the name that crossed the wire, so the row can be
			// checked against the server rather than against Lyra's vocabulary.
			if res.Meta[tc.field] == nil {
				t.Errorf("meta did not record %s", tc.field)
			}
		})
	}
}

// Repaint's number is only read in balanced mode; the other two modes pin it to
// an end. Sent explicitly so a server-side default cannot discard the request.
func TestRepaintStrengthIsSentWithTheModeThatReadsIt(t *testing.T) {
	mid := 0.5
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskRepaint})
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskRepaint,
		RangeStartSec: 2, RangeEndSec: 6, Strength: &mid,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("bytes")), nil
		},
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	if f.lastFields["repaint_mode"] != "balanced" {
		t.Errorf("repaint_mode = %q, want balanced — the only mode that reads the strength",
			f.lastFields["repaint_mode"])
	}
}

// Nil is not zero. Zero says "stay as close to the source as you can", which is
// a request; nil says nothing at all and must leave the model's default alone.
func TestAnAbsentDialSendsNothing(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskRepaint})
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskRepaint,
		RangeStartSec: 2, RangeEndSec: 6,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("bytes")), nil
		},
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	for _, k := range []string{"repaint_strength", "repaint_mode", "audio_cover_strength"} {
		if v, sent := f.lastFields[k]; sent {
			t.Errorf("sent %s=%q with no dial set", k, v)
		}
	}

	zero := 0.0
	res2, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskRepaint,
		RangeStartSec: 2, RangeEndSec: 6, Strength: &zero,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("bytes")), nil
		},
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res2.Audio.Close()
	if f.lastFields["repaint_strength"] != "0" {
		t.Errorf("strength 0 sent as %q — asking to stay put must not look like not asking",
			f.lastFields["repaint_strength"])
	}
}

// Extending has no span to hold on to, so a dial sent with one would be a
// number the server reads for a different purpose or ignores. Either way the
// row would claim something that did not happen.
func TestExtendCarriesNoDial(t *testing.T) {
	far := 0.9
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskExtend})
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Task: TaskExtend, Strength: &far,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("bytes")), nil
		},
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	for _, k := range []string{"repaint_strength", "audio_cover_strength"} {
		if v, sent := f.lastFields[k]; sent {
			t.Errorf("extend sent %s=%q", k, v)
		}
	}
}

func TestWhatToAvoidReachesTheModel(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", nil)
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Avoid: "drums, spoken word",
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	// lastInput rather than lastFields: with no source there is nothing to
	// upload, so this one goes as JSON.
	if f.lastInput["lm_negative_prompt"] != "drums, spoken word" {
		t.Errorf("lm_negative_prompt = %v", f.lastInput["lm_negative_prompt"])
	}
	if res.Meta["lm_negative_prompt"] != "drums, spoken word" {
		t.Errorf("meta did not record what it was told to avoid: %v", res.Meta["lm_negative_prompt"])
	}
}

// The dial only means something where there is a source. A build with no audio
// verbs enabled must not advertise it, or the UI renders a control that cannot
// be used on anything.
func TestTheDialIsAdvertisedOnlyWhereThereIsAudioToHoldOnTo(t *testing.T) {
	for _, tc := range []struct {
		tasks []Task
		want  bool
	}{
		{tasks: nil, want: false},
		{tasks: []Task{TaskExtend}, want: false},
		{tasks: []Task{TaskRepaint}, want: true},
		{tasks: []Task{TaskCover}, want: true},
	} {
		a := NewACEStep("http://example.invalid", "", tc.tasks)
		m := a.withTasks(Model{ID: "x"})
		if got := m.Honours(KnobStrength); got != tc.want {
			t.Errorf("tasks %v: honours strength = %v, want %v", tc.tasks, got, tc.want)
		}
		// Every build reads a negative prompt, source or no source.
		if !m.Honours(KnobAvoid) {
			t.Errorf("tasks %v: does not advertise avoid", tc.tasks)
		}
	}
}

// Continuing past the end is a repaint of the span after the end, and the whole
// fix is that arithmetic. Getting the window wrong is silent: the request
// succeeds and returns audio, it is just not the audio anyone asked for.
func TestExtendPaintsTheSpanPastTheEnd(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskExtend})
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", Task: TaskExtend,
		SourceDurationSec: 45, DurationSec: 75,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("bytes")), nil
		},
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	if f.lastFields["task_type"] != "repaint" {
		t.Errorf("task_type = %q — extend is a repaint of the span past the end",
			f.lastFields["task_type"])
	}
	// Starting exactly at the source's end, not before it: the splice keeps
	// every sample outside the window, so zero overlap is the only setting that
	// leaves audio the person already has completely untouched.
	if f.lastFields["repainting_start"] != "45" {
		t.Errorf("repainting_start = %q, want the source's end (45)",
			f.lastFields["repainting_start"])
	}
	if f.lastFields["repainting_end"] != "75" {
		t.Errorf("repainting_end = %q, want the requested total (75)",
			f.lastFields["repainting_end"])
	}
	// The window is the only record of what an extend actually asked for, since
	// the row just says "extend".
	if res.Meta["continuedFrom"] != 45.0 || res.Meta["continuedTo"] != 75.0 {
		t.Errorf("meta did not record the window: from=%v to=%v",
			res.Meta["continuedFrom"], res.Meta["continuedTo"])
	}
}

// The task type that used to be sent. Named so that anyone who reads the docs
// and reaches for it again finds out why it is wrong before shipping it.
func TestExtendNeverSendsCompleteAgain(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", []Task{TaskExtend})
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", Task: TaskExtend,
		SourceDurationSec: 10, DurationSec: 20,
		Source: func(context.Context) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("bytes")), nil
		},
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	if f.lastFields["task_type"] == "complete" {
		t.Fatal(`sending task_type "complete" again. It is instrument fill, not ` +
			`continuation: padding_utils gives it no room to grow, batch_prep ` +
			`discards the caller's duration when source audio is present, and its ` +
			`instruction template names instruments. The take comes back the same ` +
			`length, differently arranged.`)
	}
	if _, sent := f.lastFields["track_classes"]; sent {
		t.Error("sent track_classes, which belongs to the instrument-fill task")
	}
}

// There is no `instrumental` field on /release_task, and the request builder
// drops unknown keys without complaining — so a client that invents one gets a
// vocal track and no error. The only expression with training behind it is the
// pair the project's own pipeline writes.
func TestInstrumentalIsSaidTheWayTheModelWasTrained(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	a := NewACEStep(srv.URL, "", nil)
	res, err := a.Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15,
		Lyrics: "[verse]\nwords the user typed", Instrumental: true,
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	if f.lastInput["lyrics"] != "[Instrumental]" {
		t.Errorf("lyrics = %v, want the literal [Instrumental]", f.lastInput["lyrics"])
	}
	if f.lastInput["vocal_language"] != "unknown" {
		t.Errorf("vocal_language = %v, want unknown", f.lastInput["vocal_language"])
	}
	if _, invented := f.lastInput["instrumental"]; invented {
		t.Error("sent an `instrumental` field, which /release_task does not have — " +
			"the builder drops it silently and the take comes back sung")
	}
	if f.lastInput["lyrics"] == "[inst]" {
		t.Error("[inst] is a different token sequence and appears in no training code")
	}
}

func TestAVocalLanguageReachesTheModelUntouched(t *testing.T) {
	f := &fakeACEStep{models: []string{"acestep-v15-turbo"}}
	srv := f.server(t)
	defer srv.Close()

	res, err := NewACEStep(srv.URL, "", nil).Generate(context.Background(), Request{
		Prompt: "warm pad", DurationSec: 15, Lyrics: "[verse]\n…", VocalLanguage: "yue",
	}, func(Progress) {})
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	defer res.Audio.Close()

	if f.lastInput["vocal_language"] != "yue" {
		t.Errorf("vocal_language = %v", f.lastInput["vocal_language"])
	}
	// Cantonese and Mandarin are separate entries upstream and separate
	// languages; collapsing them would sing the wrong one.
	if f.lastInput["vocal_language"] == "zh" {
		t.Error("yue was collapsed to zh")
	}
}

// ACE-Step fills every meta it could not determine with the literal "N/A".
// Recording that as a detected value turned "the model did not say" into a
// fact: the library row printed N/A where the key goes, and "ask for these
// next time" offered to send key_scale="N/A" back.
func TestAReportedNonAnswerIsNotRecordedAsAFact(t *testing.T) {
	for _, unknown := range []string{"N/A", "n/a", "  N/A  ", ""} {
		got := map[string]any{}
		putIfSet(got, "keyScale", unknown)
		if len(got) != 0 {
			t.Errorf("%q was recorded as a detected key: %v", unknown, got)
		}
	}
	real := map[string]any{}
	putIfSet(real, "keyScale", "E minor")
	putIfSet(real, "bpm", 128)
	if real["keyScale"] != "E minor" || real["bpm"] != 128 {
		t.Errorf("a real answer was dropped: %v", real)
	}
}

func TestOnlyLanguagesTheModelKnowsAreAccepted(t *testing.T) {
	for _, ok := range []string{"", "en", "JA", " yue ", "zh", "unknown"} {
		if !ValidVocalLanguage(ok) {
			t.Errorf("%q was refused", ok)
		}
	}
	for _, bad := range []string{"english", "en-US", "cantonese", "xx", "en "} {
		if bad == "en " {
			continue // trimmed, so it is fine
		}
		if ValidVocalLanguage(bad) {
			t.Errorf("%q was accepted — upstream does not validate, so this is the only gate", bad)
		}
	}
}
