// Package presets loads starting points from disk.
//
// Read at runtime from a directory rather than compiled in, so adding one is a
// pull request with no Go in it and an operator can add their own without a
// rebuild. That is the lesson of Fooocus, whose whole "good output from a lazy
// prompt" claim was a defaults file — and whose defaults were welded to one
// model, which is what dated it.
package presets

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Preset is one starting point. Fields mirror what the create form needs, so
// applying one is assignment rather than translation.
type Preset struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Prompt      string         `json:"prompt"`
	Lyrics      string         `json:"lyrics,omitempty"`
	DurationSec float64        `json:"durationSec"`
	Default     bool           `json:"default,omitempty"`
	Params      map[string]any `json:"params,omitempty"`
}

// Load reads every .json file in dir. A missing directory is not an error:
// presets are a convenience, and a deployment without them should still run.
//
// A malformed file is skipped rather than fatal, and reported, so one bad
// contribution cannot stop the API from booting.
func Load(dir string) ([]Preset, []error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []error{fmt.Errorf("read presets from %q: %w", dir, err)}
	}

	var out []Preset
	var problems []error
	seen := make(map[string]bool)

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())

		raw, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}

		var p Preset
		if err := json.Unmarshal(raw, &p); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		if err := p.validate(); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		if seen[p.ID] {
			problems = append(problems, fmt.Errorf("%s: duplicate preset id %q", e.Name(), p.ID))
			continue
		}

		seen[p.ID] = true
		out = append(out, p)
	}

	// Default first, then alphabetical, so the picker order does not depend on
	// how the filesystem happened to enumerate.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Default != out[j].Default {
			return out[i].Default
		}
		return out[i].Label < out[j].Label
	})

	// More than one default is a contradiction; keep the first and say so.
	defaults := 0
	for i := range out {
		if out[i].Default {
			defaults++
			if defaults > 1 {
				out[i].Default = false
			}
		}
	}
	if defaults > 1 {
		problems = append(problems,
			fmt.Errorf("%d presets claim to be the default; kept %q", defaults, out[0].ID))
	}

	return out, problems
}

func (p Preset) validate() error {
	switch {
	case p.ID == "":
		return fmt.Errorf("id is required")
	case p.Label == "":
		return fmt.Errorf("label is required")
	case p.Prompt == "":
		return fmt.Errorf("prompt is required")
	case p.DurationSec <= 0:
		return fmt.Errorf("durationSec must be positive")
	}
	return nil
}
