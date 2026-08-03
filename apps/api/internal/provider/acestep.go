package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
func (a *ACEStep) withTasks(m Model) Model {
	m.Tasks = a.Tasks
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

func (a *ACEStep) fetchModels(ctx context.Context) ([]Model, error) {
	raw, err := a.get(ctx, "/v1/models")
	if err != nil {
		return nil, err
	}

	// The server has reported this under a couple of shapes across releases;
	// accept either rather than break on an upgrade.
	var body struct {
		Data   []string `json:"data"`
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	names := body.Models
	if len(names) == 0 {
		names = body.Data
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
	if req.Model != "" {
		input["model"] = req.Model
	}
	if req.Task.ActsOnAudio() {
		// Refused rather than attempted, because attempting it silently lies.
		//
		// This provider has never uploaded req.Source — it posts the task name
		// and, for a repaint, two offsets, and the server generates from the
		// prompt alone. Lyra then stored the result with task='repaint' and
		// source_id pointing at a take whose bytes were never sent, and the
		// audio assertions could not tell: fifteen seconds of unrelated audio
		// is fifteen seconds of audio. A refused verb is recoverable. A
		// fabricated lineage row is not, and this product's whole claim is that
		// the record says what the model actually did.
		//
		// LYRA_ACESTEP_TASKS is what turns these on, and its own documentation
		// invites an operator to set it "once your server handles them" — which
		// is true of their server and false of this client.
		return nil, &APIError{
			Provider: "acestep",
			Phase:    "submitting",
			Raw: fmt.Sprintf("acestep: %s needs the source audio and Lyra does not "+
				"upload it yet, so the result would not be derived from the take you "+
				"picked. Unset %s from LYRA_ACESTEP_TASKS, or use the offline model, "+
				"which does implement this.", req.Task, req.Task),
		}
	}
	if req.Seed != nil {
		input["seed"] = *req.Seed
	}
	// Extra reaches the model untouched, which is where bpm, key_scale,
	// time_signature and inference_steps arrive from the caller.
	for k, v := range req.Extra {
		input[k] = v
	}

	onProgress(Progress{Percent: 5, Message: "submitting to acestep"})
	raw, err := a.post(ctx, "/release_task", input, "submitting")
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
			return a.download(ctx, res, req.DurationSec)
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

	// The result object arrives as a JSON string inside the envelope, keyed by
	// task id, which is why this is decoded in two steps rather than one.
	var env struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode acestep result envelope: %w", err)
	}

	entry, ok := env.Data[taskID]
	if !ok {
		return &aceResult{Status: 0}, nil // not visible yet; keep waiting
	}

	var res aceResult
	if err := json.Unmarshal(entry, &res); err != nil {
		var nested string
		if json.Unmarshal(entry, &nested) != nil {
			return nil, fmt.Errorf("decode acestep result: %w", err)
		}
		if err := json.Unmarshal([]byte(nested), &res); err != nil {
			return nil, fmt.Errorf("decode nested acestep result: %w", err)
		}
	}
	return &res, nil
}

func (a *ACEStep) download(ctx context.Context, res *aceResult, requestedSec float64) (*Result, error) {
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
func putIfSet(m map[string]any, key string, v any) {
	switch t := v.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(t) == "" {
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
