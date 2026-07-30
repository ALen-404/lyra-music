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

// Request is the provider-agnostic description of one generation.
// Fields a provider does not understand are ignored by its input mapper.
type Request struct {
	Prompt      string         `json:"prompt"`
	Lyrics      string         `json:"lyrics,omitempty"`
	DurationSec float64        `json:"durationSec"`
	Model       string         `json:"model"`
	Seed        *int64         `json:"seed,omitempty"`
	Extra       map[string]any `json:"extra,omitempty"`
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
}

// Model is one generation model exposed by a provider.
type Model struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description string  `json:"description"`
	MaxSec      float64 `json:"maxSec"`
	SupportsLyrics bool `json:"supportsLyrics"`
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
