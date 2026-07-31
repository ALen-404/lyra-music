// Package provider defines the abstraction every music-generation backend
// implements. Adding a new backend (a hosted API, or local inference in a
// sidecar) means implementing Provider and registering it — nothing else in
// the codebase needs to change.
package provider

import (
	"context"
	"errors"
	"io"
)

// ErrNotConfigured is returned by a Provider whose credentials are missing.
// The registry uses it to hide unusable providers from the catalog.
var ErrNotConfigured = errors.New("provider is not configured")

// Task is what a run is being asked to do. Every provider supports Generate;
// the rest act on audio that already exists and are advertised per model, so
// the UI can hide a verb rather than render a button that cannot work.
type Task string

const (
	// TaskGenerate makes audio from a description. The baseline.
	TaskGenerate Task = "generate"
	// TaskExtend continues past the end of an existing take.
	TaskExtend Task = "extend"
	// TaskRepaint regenerates one span of an existing take, keeping the rest.
	TaskRepaint Task = "repaint"
	// TaskCover re-performs an existing take under a new description.
	TaskCover Task = "cover"
)

// ActsOnAudio reports whether a task needs source audio to work on.
func (t Task) ActsOnAudio() bool { return t != TaskGenerate && t != "" }

// Valid guards against a task arriving from a request body.
func (t Task) Valid() bool {
	switch t {
	case TaskGenerate, TaskExtend, TaskRepaint, TaskCover, "":
		return true
	}
	return false
}

// Request is the provider-agnostic description of one generation.
// Fields a provider does not understand are ignored by its input mapper.
type Request struct {
	Prompt      string         `json:"prompt"`
	Lyrics      string         `json:"lyrics,omitempty"`
	DurationSec float64        `json:"durationSec"`
	Model       string         `json:"model"`
	Seed        *int64         `json:"seed,omitempty"`
	Extra       map[string]any `json:"extra,omitempty"`

	// Task defaults to TaskGenerate when empty.
	Task Task `json:"task,omitempty"`
	// Source opens the audio this task acts on. Nil unless Task.ActsOnAudio().
	// A function rather than a reader so a provider that ignores it never pays
	// to open it, and so it can be opened once the provider is ready to send.
	Source func(ctx context.Context) (io.ReadCloser, error) `json:"-"`
	// RangeStartSec and RangeEndSec bound the span a repaint replaces.
	RangeStartSec float64 `json:"rangeStartSec,omitempty"`
	RangeEndSec   float64 `json:"rangeEndSec,omitempty"`
}

// Progress is emitted while a generation runs. Percent is best-effort: hosted
// APIs rarely report real progress, so providers may only move it at state
// transitions.
type Progress struct {
	Percent float64 `json:"percent"`
	Message string  `json:"message"`
}

// Result carries the finished audio. The caller owns Audio and must close it.
type Result struct {
	Audio       io.ReadCloser
	ContentType string
	Ext         string
	DurationSec float64

	// Meta is what the backend says it actually did, as opposed to what it was
	// asked to do: the seed it really used, a prompt its planner rewrote, the
	// tempo and key it detected, which model version ran. Shapes differ per
	// provider, so this is free-form and persisted verbatim.
	//
	// It exists because a provider that volunteers this information previously
	// had nowhere to put it, and Lyra sits at the only layer that could have
	// written it down.
	Meta map[string]any
}

// Model is one generation model exposed by a provider.
type Model struct {
	ID             string  `json:"id"`
	Label          string  `json:"label"`
	Description    string  `json:"description"`
	MaxSec         float64 `json:"maxSec"`
	SupportsLyrics bool    `json:"supportsLyrics"`

	// CostPerRunUSD is what one generation is expected to cost the operator.
	// Nil when unknown, which is the common case: provider pricing lives on a
	// web page, not in an API. A nil must never be shown as zero — "we do not
	// know" and "it is free" are different claims.
	CostPerRunUSD *float64 `json:"costPerRunUsd,omitempty"`

	// Tasks this model can perform beyond plain generation. Empty means
	// generate-only, which is the honest default: a verb should appear only
	// where it works, and a dead button is worse than an absent one.
	Tasks []Task `json:"tasks,omitempty"`
}

// Supports reports whether this model can perform a task.
func (m Model) Supports(t Task) bool {
	if t == TaskGenerate || t == "" {
		return true
	}
	for _, have := range m.Tasks {
		if have == t {
			return true
		}
	}
	return false
}

// Validator is implemented by providers that can check their own credentials
// without running a generation. Optional: a provider that cannot is simply not
// checked, which is different from failing a check.
type Validator interface {
	Validate(ctx context.Context) error
}

// Provider is a source of generated audio.
type Provider interface {
	// Name is the stable identifier persisted on each generation row.
	Name() string
	// Configured reports whether this provider has the credentials it needs.
	// Unconfigured providers stay registered but are filtered out of the catalog.
	Configured() bool
	// Models lists what this provider can generate.
	Models() []Model
	// Generate blocks until the audio is ready or ctx is canceled. onProgress
	// may be called any number of times, including zero.
	Generate(ctx context.Context, req Request, onProgress func(Progress)) (*Result, error)
}
