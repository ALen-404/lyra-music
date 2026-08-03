package httpapi

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

// The API contract is written by hand in three places: the Go structs, the
// TypeScript in apps/web/src/lib/api.ts, and docs/openapi.yaml. Nothing has
// ever compared them, and they drifted in exactly the direction you would
// expect — Go grew the whole task feature and neither of the other two heard
// about it, so a contributor reading the spec could not discover repaint at
// all, and the web client could not reach costEstimateUsd because its type did
// not declare it.
//
// This checks the direction that actually drifts: a field exists in Go and is
// missing from the documents. It cannot check the reverse, and does not try.
func TestTheDocumentsKnowAboutEveryField(t *testing.T) {
	spec := readSpec(t)
	types := readTypeScript(t)

	for _, c := range []struct {
		schema string
		value  any
		// Fields the wire format has that the documents deliberately do not.
		except []string
	}{
		{schema: "Generation", value: store.Generation{}},
		{schema: "Model", value: provider.Model{}},
	} {
		for _, field := range jsonFields(c.value) {
			if contains(c.except, field) {
				continue
			}
			if !hasProperty(spec, c.schema, field) {
				t.Errorf("docs/openapi.yaml: schema %s is missing %q", c.schema, field)
			}
			if !strings.Contains(types, field) {
				t.Errorf("apps/web/src/lib/api.ts never mentions %q, so no page can read it", field)
			}
		}
	}
}

// jsonFields lists the wire names a struct serialises to, following embedded
// structs and skipping anything explicitly excluded with `json:"-"`.
func jsonFields(v any) []string {
	var out []string
	t := reflect.TypeOf(v)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = f.Name
		}
		out = append(out, name)
	}
	return out
}

func readSpec(t *testing.T) string {
	t.Helper()
	// Relative to the package, which is where `go test ./...` runs from.
	body, err := os.ReadFile("../../../../docs/openapi.yaml")
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	return string(body)
}

func readTypeScript(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile("../../../../apps/web/src/lib/api.ts")
	if err != nil {
		t.Fatalf("read api.ts: %v", err)
	}
	return string(body)
}

// hasProperty looks for `field:` inside the named schema's block. Deliberately
// textual: pulling in a YAML parser to assert that a string appears under a
// heading would be more machinery than the check is worth.
func hasProperty(spec, schema, field string) bool {
	start := strings.Index(spec, "\n    "+schema+":\n")
	if start < 0 {
		return false
	}
	rest := spec[start+1:]
	// The next schema starts at the same indentation.
	if next := regexp.MustCompile(`\n    \w+:\n`).FindStringIndex(rest[1:]); next != nil {
		rest = rest[:next[0]+1]
	}
	return strings.Contains(rest, "\n        "+field+":")
}

func contains(all []string, want string) bool {
	for _, v := range all {
		if v == want {
			return true
		}
	}
	return false
}
