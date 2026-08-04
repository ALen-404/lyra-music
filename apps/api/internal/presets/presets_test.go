package presets

import (
	"os"
	"path/filepath"
	"testing"
)

// This package's own doc calls a preset "a pull request with no Go in it" —
// the explicitly encouraged low-barrier contribution — and a preset that fails
// validation is skipped with a boot-time warning nobody sees.
//
// So without this, adding presets/dnb.json with a duration of 0, or a
// duplicated id, or a second `"default": true`, passed every CI job: Go does
// not compile JSON and the compose job only parses YAML. The preset shipped,
// silently never appeared in the picker, and the contributor's first experience
// of the project was a change that merged and did nothing.
func TestTheShippedPresetsAreAllValid(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "..", "presets")

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var files int
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			files++
		}
	}
	if files == 0 {
		t.Fatalf("no presets found in %s", dir)
	}

	loaded, problems := Load(dir)
	for _, p := range problems {
		t.Errorf("shipped preset rejected at boot: %v", p)
	}
	if len(loaded) != files {
		t.Fatalf("%d preset files on disk, %d survived loading", files, len(loaded))
	}

	// Exactly one default, because the create form applies it silently on first
	// paint — two would make which one you get depend on directory order.
	var defaults []string
	for _, p := range loaded {
		if p.Default {
			defaults = append(defaults, p.ID)
		}
	}
	if len(defaults) != 1 {
		t.Errorf("presets marked default: %v — want exactly one", defaults)
	}
}

func TestLoadReportsABadPresetWithoutLosingTheGoodOnes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("good.json", `{"id":"good","label":"Good","prompt":"a prompt","durationSec":15}`)
	write("broken.json", `{ not json`)
	write("empty-duration.json", `{"id":"nope","label":"Nope","prompt":"x","durationSec":0}`)
	write("duplicate.json", `{"id":"good","label":"Again","prompt":"y","durationSec":15}`)

	loaded, problems := Load(dir)

	if len(loaded) != 1 || loaded[0].ID != "good" {
		t.Fatalf("loaded %+v, want only the valid one", loaded)
	}
	// Each bad file reported, so a contributor is told rather than left guessing.
	if len(problems) != 3 {
		t.Fatalf("reported %d problems, want one per bad file: %v", len(problems), problems)
	}
}

func TestStylesLoadGroupedAndOrdered(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("b.json", `{"id":"mood","label":"Mood","order":2,"styles":[{"label":"Wistful"}]}`)
	write("a.json", `{"id":"genre","label":"Genre","order":1,"styles":[
		{"label":"House"},
		{"label":"1980s","phrase":"1980s production, gated reverb"}
	]}`)
	// Each of these is a file one contributor could plausibly write, and none
	// of them may stop the API from booting.
	write("broken.json", `{"id":"x",`)
	write("nameless.json", `{"label":"No id","styles":[{"label":"x"}]}`)
	write("empty.json", `{"id":"empty","label":"Empty","styles":[{"label":"  "}]}`)
	write("dupe.json", `{"id":"genre","label":"Genre again","styles":[{"label":"y"}]}`)
	write("notes.txt", `ignored`)

	groups, problems := LoadStyles(dir)
	if len(groups) != 2 {
		t.Fatalf("loaded %d groups, want 2: %+v", len(groups), groups)
	}
	if len(problems) != 4 {
		t.Errorf("reported %d problems, want 4 (malformed, no id, empty, duplicate): %v", len(problems), problems)
	}
	if groups[0].ID != "genre" || groups[1].ID != "mood" {
		t.Errorf("order is %q then %q, want genre then mood", groups[0].ID, groups[1].ID)
	}

	// Phrase is what joins the prompt; label is only what the chip says. A chip
	// reading "1980s" that pasted "1980s" into the prompt would be a worse
	// prompt than the one the person would have typed themselves.
	if got := groups[0].Styles[0].Text(); got != "House" {
		t.Errorf("Text() with no phrase = %q, want the label", got)
	}
	if got := groups[0].Styles[1].Text(); got != "1980s production, gated reverb" {
		t.Errorf("Text() with a phrase = %q, want the phrase", got)
	}
}

// A palette is a convenience. An instance without one must still generate music.
func TestNoStylesDirectoryIsNotAnError(t *testing.T) {
	groups, problems := LoadStyles(filepath.Join(t.TempDir(), "nope"))
	if len(groups) != 0 || len(problems) != 0 {
		t.Errorf("missing dir gave groups=%v problems=%v", groups, problems)
	}
}
