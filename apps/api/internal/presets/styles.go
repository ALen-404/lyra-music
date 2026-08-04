package presets

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

/*
 * The words you can say, offered rather than remembered.
 *
 * A preset replaces the prompt; a style adds one phrase to it. Those are
 * different acts, and the product only had the first — which meant the only way
 * to reach for "add a rhodes piano" was to already know that "rhodes piano" is
 * a phrase this kind of model responds to. Every commercial tool in this field
 * offers a palette of clickable tags for exactly that reason: the hard part of
 * prompting is vocabulary, not typing.
 *
 * Loaded from disk for the same reason presets are — adding a genre should be a
 * pull request with no Go in it, and an operator whose taste runs to gamelan or
 * to Hungarian folk should not have to wait for us.
 */

// Style is one phrase a person can add to a prompt with a click.
type Style struct {
	// Label is what the chip says. Kept short enough to read in a row of them.
	Label string `json:"label"`
	// Phrase is what actually joins the prompt. Usually the same as Label, but
	// not always: "80s" is a good chip and a poor prompt, where
	// "1980s production, gated reverb" is the reverse.
	Phrase string `json:"phrase,omitempty"`
}

// Text is what gets appended to a prompt.
func (s Style) Text() string {
	if strings.TrimSpace(s.Phrase) != "" {
		return strings.TrimSpace(s.Phrase)
	}
	return strings.TrimSpace(s.Label)
}

// StyleGroup is one heading in the palette — genre, mood, instrument, era.
//
// Grouped rather than one flat list because forty ungrouped chips is a wall of
// words: a person scanning for a feeling should not have to read past every
// drum machine ever made to find "wistful".
type StyleGroup struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Order  int     `json:"order,omitempty"`
	Styles []Style `json:"styles"`
}

// LoadStyles reads every .json file in dir, each one a group.
//
// Same contract as Load: a missing directory is not an error, and one malformed
// file is skipped and reported rather than fatal. A palette is a convenience,
// and an instance without one must still generate music.
func LoadStyles(dir string) ([]StyleGroup, []error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []error{fmt.Errorf("read styles from %q: %w", dir, err)}
	}

	var out []StyleGroup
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

		var g StyleGroup
		if err := json.Unmarshal(raw, &g); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		if g.ID == "" || g.Label == "" {
			problems = append(problems, fmt.Errorf("%s: needs an id and a label", e.Name()))
			continue
		}
		if seen[g.ID] {
			problems = append(problems, fmt.Errorf("%s: duplicate id %q", e.Name(), g.ID))
			continue
		}

		// A group whose chips are all blank would render as a heading over
		// nothing, which reads as a bug in the app rather than a gap in a file.
		kept := g.Styles[:0]
		for _, s := range g.Styles {
			if s.Text() != "" {
				kept = append(kept, s)
			}
		}
		g.Styles = kept
		if len(g.Styles) == 0 {
			problems = append(problems, fmt.Errorf("%s: no usable styles", e.Name()))
			continue
		}

		seen[g.ID] = true
		out = append(out, g)
	}

	// Order first, then label, so a file can place itself without every other
	// file having to agree on a number.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Label < out[j].Label
	})
	return out, problems
}
