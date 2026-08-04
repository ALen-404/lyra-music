package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ACEStep talks to a local ACE-Step 1.5 server over its own REST API.
//
// Not a Python sidecar in this repository: ACE-Step ships a headless server
// (`uv run acestep-api`), so a local model is a provider that speaks HTTP, the
// same shape as a hosted one. Everything else in Lyra is unchanged by its
// existence — which is what the provider abstraction was for.
//
// Two properties make this path worth having beyond "free":
//
//   - It accepts bpm, key_scale and time_signature, which the hosted wrappers
//     mostly do not expose. The precise control lives here, not in the cloud.
//   - /query_result reports what the model actually did — the seed it used, the
//     prompt its planner rewrote, and the tempo and key it detected. No other
//     frontend in this ecosystem stores any of it.
//
// On macOS the server must run on the host: Docker cannot pass through the
// Apple GPU, so a containerised ACE-Step silently degrades to CPU.
type ACEStep struct {
	BaseURL string
	Token   string
	Client  *http.Client
	// Tasks beyond plain generation that this server is known to support.
	//
	// Opt-in rather than assumed: ACE-Step documents repaint, cover and extend
	// as task types, but whether a given build exposes an audio input over the
	// REST API — and under which field name — is not something Lyra can find
	// out without trying it and spending someone's time. Advertising a verb we
	// have not confirmed would put a dead button in front of the people this
	// product is for. Set LYRA_ACESTEP_TASKS once your server is known to
	// handle them.
	Tasks []Task

	// catalog is refreshed from the server, because a hardcoded model list goes
	// stale and only the server knows what is actually loaded on this machine.
	//
	// Guarded because Models() is called from every request goroutine — listing
	// providers, and twice more while queueing a generation — against the one
	// shared instance the registry holds. Two concurrent refreshes assigning
	// this slice unsynchronised is a data race the race detector flags, and a
	// torn slice header is a process-killing memory fault rather than a wrong
	// list.
	mu        sync.Mutex
	catalog   []Model
	fetchedAt time.Time
}

// streamClient downloads a finished take.
//
// No Client.Timeout, because that clock covers the whole body and generated
// audio can be tens of megabytes on a slow link. ResponseHeaderTimeout and
// IdleConnTimeout bound the two things that actually hang — a peer that accepts
// the connection and never replies, and one that stops mid-stream — so a
// stalled download fails instead of pinning a worker goroutine for the life of
// the process.
var streamClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
	},
}

// free is defined in mock.go; a local model costs nothing per run either.
func NewACEStep(baseURL, token string, tasks []Task) *ACEStep {
	return &ACEStep{
		BaseURL: strings.TrimSuffix(baseURL, "/"),
		Token:   token,
		Tasks:   tasks,
		// Generous: a first request can block behind model weights loading.
		Client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (a *ACEStep) Name() string     { return "acestep" }
func (a *ACEStep) Configured() bool { return a.BaseURL != "" }

// defaultACEStepModels is the fallback when the server cannot be reached at the
// moment the catalogue is asked for. Booting must not depend on the GPU box
// being up.
var defaultACEStepModels = []Model{{
	ID:    "acestep-v15-turbo",
	Label: "ACE-Step 1.5 turbo (local)",
	Description: "Runs on your own machine. Free, private, and the only path " +
		"that takes tempo and key as real inputs.",
	MaxSec:         240,
	SupportsLyrics: true,
	CostPerRunUSD:  &free,
}}

// withTasks stamps the operator-declared capabilities onto a model.
//
// The knobs are not operator-declared: every ACE-Step build reads a negative
// prompt, and how far from the source only means anything where there is a
// source, which is what Tasks already says.
func (a *ACEStep) withTasks(m Model) Model {
	m.Tasks = a.Tasks
	m.Knobs = []Knob{KnobAvoid}
	for _, t := range a.Tasks {
		if t == TaskRepaint || t == TaskCover {
			m.Knobs = append(m.Knobs, KnobStrength)
			break
		}
	}
	return m
}

func (a *ACEStep) Models() []Model {
	// Held across the fetch as well as the assignment: two tabs opening
	// /settings at once should make one request, not two, and the second should
	// see the first one's answer.
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.catalog) > 0 && time.Since(a.fetchedAt) < 5*time.Minute {
		return a.catalog
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	models, err := a.fetchModels(ctx)
	if err != nil || len(models) == 0 {
		if len(a.catalog) > 0 {
			return a.catalog // a stale list beats an empty one
		}
		out := make([]Model, 0, len(defaultACEStepModels))
		for _, m := range defaultACEStepModels {
			out = append(out, a.withTasks(m))
		}
		return out
	}

	a.catalog = models
	a.fetchedAt = time.Now()
	return models
}

// aceModelNames reads the model list out of whichever shape the server sends:
// objects under data.models, bare strings under data, or bare strings under
// models.
func aceModelNames(raw []byte) ([]string, error) {
	var body struct {
		Data   json.RawMessage `json:"data"`
		Models json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}

	for _, candidate := range []json.RawMessage{body.Models, body.Data} {
		if len(candidate) == 0 {
			continue
		}
		if names := aceNamesFrom(candidate); len(names) > 0 {
			return names, nil
		}
		// data may be an object wrapping the list.
		var wrapper struct {
			Models json.RawMessage `json:"models"`
		}
		if json.Unmarshal(candidate, &wrapper) == nil && len(wrapper.Models) > 0 {
			if names := aceNamesFrom(wrapper.Models); len(names) > 0 {
				return names, nil
			}
		}
	}
	return nil, nil
}

// aceNamesFrom accepts ["a","b"] or [{"name":"a"},{"name":"b"}].
func aceNamesFrom(raw json.RawMessage) []string {
	var strs []string
	if json.Unmarshal(raw, &strs) == nil {
		return strs
	}
	var objs []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &objs) != nil {
		return nil
	}
	out := make([]string, 0, len(objs))
	for _, o := range objs {
		if o.Name != "" {
			out = append(out, o.Name)
		}
	}
	return out
}

func (a *ACEStep) fetchModels(ctx context.Context) ([]Model, error) {
	raw, err := a.get(ctx, "/v1/models")
	if err != nil {
		return nil, err
	}

	/*
	 * Three shapes, because getting this wrong is silent.
	 *
	 * The published API returns `data.models` as objects with a `name`. This
	 * client decoded `data` as an array of strings — so against that server the
	 * unmarshal errors, Models() falls back to the single hardcoded turbo
	 * entry, and the operator sees a catalogue with no relationship to what is
	 * loaded on their machine while everything appears to work.
	 */
	names, err := aceModelNames(raw)
	if err != nil {
		return nil, err
	}

	out := make([]Model, 0, len(names))
	for _, name := range names {
		out = append(out, a.withTasks(Model{
			ID:             name,
			Label:          name + " (local)",
			Description:    "Loaded on your ACE-Step server.",
			MaxSec:         240,
			SupportsLyrics: true,
			CostPerRunUSD:  &free,
		}))
	}
	return out, nil
}

// Validate confirms the server is actually there, so a misconfigured URL shows
// up as a failed check rather than as a generation that never starts.
func (a *ACEStep) Validate(ctx context.Context) error {
	if !a.Configured() {
		return ErrNotConfigured
	}
	if _, err := a.get(ctx, "/health"); err != nil {
		return fmt.Errorf("could not reach the ACE-Step server at %s: %w", a.BaseURL, err)
	}
	return nil
}

type aceTaskResp struct {
	Data struct {
		TaskID        string `json:"task_id"`
		Status        string `json:"status"`
		QueuePosition int    `json:"queue_position"`
	} `json:"data"`
}

// aceResult mirrors the object /query_result returns per task. Status is
// numeric: 0 queued or running, 1 succeeded, 2 failed.
type aceResult struct {
	Status int    `json:"status"`
	File   string `json:"file"`
	Error  string `json:"error"`
	Prompt string `json:"prompt"`
	Lyrics string `json:"lyrics"`
	// SeedValue is comma-separated, one per batch item.
	SeedValue string `json:"seed_value"`
	DiTModel  string `json:"dit_model"`
	LMModel   string `json:"lm_model"`
	Metas     struct {
		BPM           any `json:"bpm"`
		Duration      any `json:"duration"`
		KeyScale      any `json:"keyscale"`
		TimeSignature any `json:"timesignature"`
		Genres        any `json:"genres"`
	} `json:"metas"`
}

func (a *ACEStep) Generate(ctx context.Context, req Request, onProgress func(Progress)) (*Result, error) {
	if !a.Configured() {
		return nil, ErrNotConfigured
	}

	input := map[string]any{
		"prompt":       req.Prompt,
		"lyrics":       req.Lyrics,
		"duration":     req.DurationSec,
		"audio_format": "wav",
	}
	/*
	 * No singing, in the one form this model was trained on.
	 *
	 * There is no `instrumental` field on /release_task — the request builder
	 * drops unknown keys without complaint, so sending one would produce a
	 * vocal track and no error. The pair below is what the project's own
	 * training pipeline writes for every instrumental sample:
	 *
	 *   lyrics         "[Instrumental]"   (not "[inst]", a different token
	 *                                      sequence that appears in a doc line
	 *                                      and nowhere in training)
	 *   vocal_language "unknown"
	 *
	 * Empty lyrics is not the same thing: it feeds the encoder a string that
	 * appears nowhere in training either.
	 */
	if req.Instrumental {
		input["lyrics"] = "[Instrumental]"
		input["vocal_language"] = "unknown"
	} else if req.VocalLanguage != "" {
		input["vocal_language"] = req.VocalLanguage
	}
	if req.Model != "" {
		input["model"] = req.Model
	}
	/*
	 * Everything but plain generation acts on a take's audio, and ACE-Step's
	 * vocabulary is not Lyra's.
	 *
	 * Its task types are text2music, cover, repaint, lego, extract and complete.
	 * There is no "extend" — this client was sending one, which is not a value
	 * the server accepts. Continuation is `complete`, and the range fields are
	 * `repainting_start` / `repainting_end`, not the `repaint_start` /
	 * `repaint_end` that was being sent.
	 */
	if req.Task.ActsOnAudio() {
		if req.Source == nil {
			return nil, &APIError{Provider: "acestep", Phase: "submitting",
				Raw: fmt.Sprintf("acestep: %s needs the source take's audio and none was given", req.Task)}
		}
		switch req.Task {
		case TaskRepaint:
			input["task_type"] = "repaint"
			input["repainting_start"] = req.RangeStartSec
			input["repainting_end"] = req.RangeEndSec
		case TaskExtend:
			/*
			 * Continuing past the end is a repaint of the span after the end.
			 *
			 * This used to send task_type "complete", on the authority of
			 * docs/en/Openrouter_API_DOC.md, which tabulates it as "Audio
			 * continuation". The project's executable code says otherwise, and
			 * so does its own UI string ("Fill in missing tracks from source
			 * audio... the AI generates the missing parts"):
			 *
			 *   padding_utils.py — only repaint and lego reach the padding
			 *     branch; every other task, complete included, is
			 *     "Use src_audio directly without padding". No padding, no
			 *     room to grow into.
			 *   batch_prep.py — with source audio present, the duration
			 *     conditioning is taken from the source waveform and the
			 *     caller's audio_duration is discarded.
			 *   constants.py — TASK_INSTRUCTIONS["complete"] is
			 *     "Complete the input track with {TRACK_CLASSES}:", and
			 *     TRACK_CLASSES is the instrument vocabulary.
			 *
			 * So every "Make it longer" this product has run asked for the take
			 * to be re-orchestrated at its existing length — and, because Lyra
			 * sends no track_classes, with no instruments named. It came back
			 * the same length, differently arranged.
			 *
			 * The real mechanism is in repaint_waveform_splice.py: the result is
			 * the whole track, blended — predicted inside the mask, source
			 * outside — and when the prediction runs longer than the source, the
			 * tail past the source's end is concatenated on. Repainting the span
			 * from the end to a later point is therefore literally outpainting.
			 *
			 * The window starts exactly at the source's end rather than a few
			 * seconds before it. Overlap would give the model more context to
			 * rhyme with, at the price of re-performing audio the person already
			 * has and did not ask to change — and the splice blends by mask, so
			 * with zero overlap every original sample survives untouched.
			 */
			input["task_type"] = "repaint"
			input["repainting_start"] = req.SourceDurationSec
			input["repainting_end"] = req.DurationSec
		case TaskCover:
			input["task_type"] = "cover"
		default:
			return nil, &APIError{Provider: "acestep", Phase: "submitting",
				Raw: fmt.Sprintf("acestep: no task type for %q", req.Task)}
		}
	} else {
		input["task_type"] = "text2music"
	}

	/*
	 * How far from the source, in ACE-Step's two opposing dials.
	 *
	 * Repaint counts up from the source and cover counts down to it. From the
	 * project's own source, not its prose — the two disagree, and the prose
	 * loses:
	 *
	 *   _resolve_repaint_config: injection_ratio = 1.0 - repaint_strength
	 *
	 * Injection is how much of the source is put back, so repaint_strength 0 is
	 * maximum preservation and 1 is pure diffusion. `audio_cover_strength` is
	 * documented as the strength of the source's influence, defaulting to 1.0
	 * with "set smaller (0.2) for style transfer" — the same axis, reversed.
	 *
	 * One comment in inference.py says repaint_strength runs the other way. Its
	 * own Gradio slider, its request model and the arithmetic above all agree it
	 * does not. Arithmetic wins.
	 *
	 * Extend gets nothing: continuation has no span to preserve, and sending a
	 * number the task does not read would record a request that never happened.
	 */
	if req.Strength != nil {
		switch req.Task {
		case TaskRepaint:
			input["repaint_strength"] = *req.Strength
			// The default mode is the only one that reads the number at all;
			// conservative and aggressive pin it to the ends. Sent explicitly
			// so an operator's server-side default cannot silently ignore it.
			input["repaint_mode"] = "balanced"
		case TaskCover:
			input["audio_cover_strength"] = 1 - *req.Strength
		}
	}
	if req.Avoid != "" {
		input["lm_negative_prompt"] = req.Avoid
	}

	if req.Seed != nil {
		input["seed"] = *req.Seed
		// Without this the seed is ignored. ACE-Step's own parameter table says
		// use_random_seed defaults to true and documents seed as "Specify seed
		// (when use_random_seed=false)" — so every take Lyra has produced on
		// this provider recorded a seed the model did not use, while the seed
		// it actually used was sitting in the response the whole time and
		// nothing compared them.
		input["use_random_seed"] = false
	}
	// batch_size defaults to 2 upstream, and Lyra reads one file. Every run has
	// been generating two and paying for both.
	input["batch_size"] = 1
	// Extra reaches the model untouched, which is where bpm, key_scale,
	// time_signature and inference_steps arrive from the caller.
	for k, v := range req.Extra {
		input[k] = v
	}

	onProgress(Progress{Percent: 5, Message: "submitting to acestep"})

	// Multipart when there is audio to send, JSON otherwise. The server takes
	// a server-side path as an alternative, but that is a trap for the shape
	// this product actually runs in: Lyra is in a container and the GPU box is
	// somewhere else, so there is no path they both agree on.
	var raw []byte
	var sentBytes int64
	var err error
	if req.Task.ActsOnAudio() {
		raw, sentBytes, err = a.postAudio(ctx, "/release_task", input, req.Source, "submitting")
	} else {
		raw, err = a.post(ctx, "/release_task", input, "submitting")
	}
	if err != nil {
		return nil, err
	}
	var task aceTaskResp
	if err := json.Unmarshal(raw, &task); err != nil {
		return nil, fmt.Errorf("decode acestep task: %w", err)
	}
	if task.Data.TaskID == "" {
		return nil, &APIError{Provider: "acestep", Phase: "submitting",
			Raw: "server returned no task id: " + truncate(string(raw))}
	}

	pct := 10.0
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}

		res, err := a.poll(ctx, task.Data.TaskID)
		if err != nil {
			return nil, err
		}

		switch res.Status {
		case 1:
			onProgress(Progress{Percent: 92, Message: "downloading audio"})
			return a.download(ctx, res, req, wire{input: input, sourceBytes: sentBytes})
		case 2:
			return nil, &APIError{Provider: "acestep", Phase: "generating",
				Raw: firstNonEmpty(res.Error, "the server reported a failed task")}
		}

		if pct < 90 {
			pct += 4
		}
		onProgress(Progress{Percent: pct, Message: "generating"})
	}
}

func (a *ACEStep) poll(ctx context.Context, taskID string) (*aceResult, error) {
	raw, err := a.post(ctx, "/query_result",
		map[string]any{"task_id_list": []string{taskID}}, "polling")
	if err != nil {
		return nil, err
	}

	/*
	 * Both envelope shapes, because the documentation and this client disagree
	 * and neither can be settled from here.
	 *
	 * ACE-Step's published API returns `data` as an array of {task_id, status,
	 * result}, where `result` is a JSON-encoded *string* holding an array of
	 * result objects. This client was written against a map keyed by task id.
	 * One of them is a version the other has not seen, and telling which needs
	 * a GPU box rather than a document — so this accepts either. Whichever an
	 * operator's build actually speaks, it works, and no upgrade breaks it.
	 */
	entry, err := aceEntry(raw, taskID)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return &aceResult{Status: 0}, nil // not visible yet; keep waiting
	}
	return decodeAceResult(entry)
}

// aceEntry finds this task's payload in either envelope shape, returning nil
// when the task is not in the response yet.
func aceEntry(raw []byte, taskID string) (json.RawMessage, error) {
	var asArray struct {
		Data []struct {
			TaskID string          `json:"task_id"`
			Status int             `json:"status"`
			Result json.RawMessage `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &asArray); err == nil && asArray.Data != nil {
		for _, e := range asArray.Data {
			if e.TaskID != taskID {
				continue
			}
			if len(e.Result) == 0 || string(e.Result) == "null" {
				// Accepted but not finished: the envelope carries the status
				// even when there is no result to decode yet.
				return json.RawMessage(fmt.Sprintf(`{"status":%d}`, e.Status)), nil
			}
			return e.Result, nil
		}
		return nil, nil
	}

	var asMap struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &asMap); err != nil {
		return nil, fmt.Errorf("decode acestep result envelope: %w", err)
	}
	entry, ok := asMap.Data[taskID]
	if !ok {
		return nil, nil
	}
	return entry, nil
}

// decodeAceResult unwraps a result that may be an object, a JSON string holding
// an object, or a JSON string holding an array of them.
func decodeAceResult(entry json.RawMessage) (*aceResult, error) {
	body := entry
	var nested string
	if json.Unmarshal(entry, &nested) == nil {
		body = json.RawMessage(nested)
	}

	var res aceResult
	if err := json.Unmarshal(body, &res); err == nil {
		return &res, nil
	}

	var many []aceResult
	if err := json.Unmarshal(body, &many); err != nil {
		return nil, fmt.Errorf("decode acestep result: %w", err)
	}
	if len(many) == 0 {
		return &aceResult{Status: 0}, nil
	}
	// batch_size is pinned to 1 on the way out, so a longer list means the
	// server ignored it; the first entry is the one whose file gets downloaded.
	return &many[0], nil
}

// asked is the generation request, carried here so the seed the server reports
// can be checked against the one Lyra sent rather than merely recorded.
// wire is what actually went over the connection, kept so the stored row is a
// description of the request rather than of the intent behind it. A take whose
// meta names the task type, the coordinates and the number of source bytes sent
// can be re-issued by hand with curl and checked; one that only names Lyra's own
// verb cannot.
type wire struct {
	input       map[string]any
	sourceBytes int64
}

func (a *ACEStep) download(ctx context.Context, res *aceResult, asked Request, sent wire) (*Result, error) {
	requestedSec := asked.DurationSec
	if res.File == "" {
		return nil, &APIError{Provider: "acestep", Phase: "downloading",
			Raw: "task succeeded but reported no file"}
	}

	path := "/v1/audio?path=" + url.QueryEscape(res.File)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	a.authorise(req)

	resp, err := streamClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		return nil, &APIError{Provider: "acestep", Phase: "downloading",
			Status: resp.StatusCode, Raw: strings.TrimSpace(string(body))}
	}

	// This is the payload no other frontend keeps: what the model says it did,
	// as opposed to what it was asked to do.
	meta := map[string]any{"provider": "acestep"}
	if res.SeedValue != "" {
		meta["seedUsed"] = res.SeedValue
	}
	if asked.Seed != nil {
		meta["requestedSeed"] = *asked.Seed
	}
	if t, ok := sent.input["task_type"]; ok {
		meta["taskType"] = t
	}
	if sent.sourceBytes > 0 {
		// The one fact that distinguishes a real derivation from a generation
		// wearing its label: audio was sent, and this much of it.
		meta["sourceBytesSent"] = sent.sourceBytes
		for _, k := range []string{"repainting_start", "repainting_end"} {
			if v, ok := sent.input[k]; ok {
				meta[k] = v
			}
		}
	}
	// The knobs, under the names they were sent with rather than Lyra's. One
	// number leaves here as two fields pointing opposite ways, and the record of
	// a run should say what actually crossed the wire.
	// An extend is a repaint under the hood, so its window is the only record of
	// what was actually asked for. Without it the row would say "extend" and
	// carry no evidence of where the new audio was supposed to begin.
	if asked.Task == TaskExtend {
		meta["continuedFrom"] = asked.SourceDurationSec
		meta["continuedTo"] = asked.DurationSec
	}
	for _, k := range []string{"repaint_strength", "audio_cover_strength", "lm_negative_prompt"} {
		if v, ok := sent.input[k]; ok {
			meta[k] = v
		}
	}

	/*
	 * The reconciliation, which is the actual deliverable.
	 *
	 * The flag above is a fix based on reading someone else's documentation,
	 * and this project has been burned once by trusting exactly that. So the
	 * claim checks itself on every call: the server reports the seed it used,
	 * Lyra knows the one it asked for, and a take whose seed is not the seed it
	 * recorded is not a take this product can honestly keep.
	 *
	 * Failing is the right outcome rather than storing it with a warning. A
	 * seed that did not produce the audio is worse than no take, because the
	 * whole product is the promise that the row is true.
	 */
	if asked.Seed != nil && res.SeedValue != "" {
		used := strings.TrimSpace(strings.Split(res.SeedValue, ",")[0])
		if used != strconv.FormatInt(*asked.Seed, 10) {
			return nil, &APIError{
				Provider: "acestep", Phase: "generating",
				Raw: fmt.Sprintf(
					"the server used seed %s, not the %d Lyra asked for — this take "+
						"would not be reproducible from its own record. The server may "+
						"be ignoring use_random_seed; check its version.",
					used, *asked.Seed),
			}
		}
	}
	if res.Prompt != "" {
		// The planner rewrites the caption by default, so this is frequently
		// not the prompt the user typed.
		meta["resolvedPrompt"] = res.Prompt
	}
	if res.DiTModel != "" {
		meta["ditModel"] = res.DiTModel
	}
	if res.LMModel != "" {
		meta["lmModel"] = res.LMModel
	}
	detected := map[string]any{}
	putIfSet(detected, "bpm", res.Metas.BPM)
	putIfSet(detected, "keyScale", res.Metas.KeyScale)
	putIfSet(detected, "timeSignature", res.Metas.TimeSignature)
	putIfSet(detected, "durationSec", res.Metas.Duration)
	putIfSet(detected, "genres", res.Metas.Genres)
	if len(detected) > 0 {
		meta["detected"] = detected
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "audio/wav"
	}
	ext := "wav"
	if dot := strings.LastIndex(res.File, "."); dot >= 0 && len(res.File)-dot <= 6 {
		ext = strings.TrimPrefix(res.File[dot:], ".")
	}

	return &Result{
		Audio: resp.Body, ContentType: ct, Ext: ext,
		DurationSec: requestedSec, Meta: meta,
	}, nil
}

func (a *ACEStep) authorise(req *http.Request) {
	if a.Token != "" {
		req.Header.Set("Authorization", "Bearer "+a.Token)
	}
}

func (a *ACEStep) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	a.authorise(req)
	return a.send(req, "reading "+path)
}

// postAudio sends the same parameters as post, plus the source take's bytes as
// the file part the server calls `src_audio`. Every other value goes in the
// same request as an ordinary form field.
func (a *ACEStep) postAudio(
	ctx context.Context, path string, body map[string]any,
	source func(context.Context) (io.ReadCloser, error), phase string,
) ([]byte, int64, error) {
	audio, err := source(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("open the source take's audio: %w", err)
	}
	defer audio.Close()

	// Buffered rather than streamed with an io.Pipe: a take is tens of
	// megabytes, the server is on the local network, and a pipe would trade
	// that memory for a second goroutine and a harder failure path.
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)

	for k, v := range body {
		if err := form.WriteField(k, fmt.Sprint(v)); err != nil {
			return nil, 0, err
		}
	}
	part, err := form.CreateFormFile("src_audio", "source.wav")
	if err != nil {
		return nil, 0, err
	}
	sent, err := io.Copy(part, audio)
	if err != nil {
		return nil, 0, fmt.Errorf("read the source take's audio: %w", err)
	}
	// Nothing arrived. Sending an empty part would let the server generate from
	// the prompt alone and return something the length check would accept — the
	// exact shape of the fabricated derivation this provider used to produce.
	if sent == 0 {
		return nil, 0, &APIError{Provider: "acestep", Phase: phase,
			Raw: "the source take's audio was empty, so nothing would have been derived from it"}
	}
	if err := form.Close(); err != nil {
		return nil, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+path, &buf)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	a.authorise(req)
	raw, err := a.send(req, phase)
	return raw, sent, err
}

func (a *ACEStep) post(ctx context.Context, path string, body any, phase string) ([]byte, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	a.authorise(req)
	return a.send(req, phase)
}

func (a *ACEStep) send(req *http.Request, phase string) ([]byte, error) {
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, &APIError{
			Provider: "acestep", Status: resp.StatusCode, Phase: phase,
			Raw: strings.TrimSpace(string(raw)),
		}
	}
	return raw, nil
}

// putIfSet skips nulls and empty strings so an absent field does not become a
// chip claiming the model detected nothing.
/*
 * putIfSet records a reported value, and refuses to record a non-answer as one.
 *
 * ACE-Step's normalize_metas fills every field it could not determine with the
 * literal string "N/A" — never null, never empty. So a take whose key the model
 * never worked out came back with keyScale set, and everything downstream
 * treated that as a fact: the library row printed "N/A" where the key goes, and
 * "Ask for these next time" offered to send `key_scale: "N/A"` back, which
 * poisons the metadata header rather than leaving the field open.
 *
 * "The model did not say" and "the model said N/A" are the same thing, and the
 * honest representation of both is an absent key.
 */
func putIfSet(m map[string]any, key string, v any) {
	switch t := v.(type) {
	case nil:
		return
	case string:
		blank := strings.TrimSpace(t)
		if blank == "" || strings.EqualFold(blank, "n/a") {
			return
		}
	}
	m[key] = v
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func truncate(s string) string {
	if len(s) > 400 {
		return s[:400] + "…"
	}
	return s
}
