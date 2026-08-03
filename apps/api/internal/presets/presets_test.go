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
