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
	// SourceDurationSec is how long the audio this task acts on actually is.
	//
	// Not derivable from anything else here: DurationSec is what the caller
	// wants out, and the source stream is opened lazily by a provider that may
	// never read it. Continuing past the end of a take is arithmetic on the
	// end, so without this it cannot be expressed at all.
	SourceDurationSec float64 `json:"sourceDurationSec,omitempty"`

	// Strength is how far the result may travel from the audio it is made
	// from: 0 keeps as much of the source as the model can, 1 gives it a free
	// hand. Nil means "whatever the model does by default", which is not the
	// same as 0 and must not be sent as one.
	//
	// One number, because the user's question is one question. Backends do not
	// agree on which end of their own dial is which — ACE-Step's repaint
	// strength counts up from the source and its cover strength counts down to
	// it — and that disagreement is the provider's problem to absorb, not
	// something to make a person hold in their head.
	Strength *float64 `json:"strength,omitempty"`

	// Avoid is what the result should not contain. Empty means no opinion.
	Avoid string `json:"avoid,omitempty"`

	// Instrumental asks for no singing.
	//
	// A flag here rather than a convention about Lyrics, because how a backend
	// expresses "no vocals" is the backend's business — ACE-Step wants the
	// literal string "[Instrumental]" in the lyrics field paired with an
	// "unknown" vocal language, which is the pair its own training data uses,
	// and nothing about that belongs in a caller.
	Instrumental bool `json:"instrumental,omitempty"`

	// VocalLanguage is what the singing should be in, as a short code. Empty
	// leaves it to the model. Meaningless when Instrumental is set.
	VocalLanguage string `json:"vocalLanguage,omitempty"`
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

// Knob is a control a model honours beyond the prompt and the seed. Declared
// per model for the same reason Tasks is: a control that does nothing is worse
// than one that is absent, because the user believes they said something.
type Knob string

const (
	// KnobStrength is Request.Strength — how far from the source.
	KnobStrength Knob = "strength"
	// KnobAvoid is Request.Avoid — a negative prompt.
	KnobAvoid Knob = "avoid"
)

// Valid guards against a knob arriving from a request body.
func (k Knob) Valid() bool { return k == KnobStrength || k == KnobAvoid }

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

	// Knobs this model honours. Empty means the prompt and the seed are the
	// only things a caller can move.
	Knobs []Knob `json:"knobs,omitempty"`
}

// Honours reports whether this model reads a knob.
func (m Model) Honours(k Knob) bool {
	for _, have := range m.Knobs {
		if have == k {
			return true
		}
	}
	return false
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
