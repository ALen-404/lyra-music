// Command lyra drives a Lyra server from a terminal.
//
// It exists for the thing a browser is bad at: queueing fifty takes overnight,
// or exporting a library from a script. It shares a module with the server so
// it uses the same types, which is why there is no separate SDK to drift.
//
// Deliberately not a published SDK, and deliberately not stable: the endpoints
// are /api, the CLI is a thin shell over them, and both may change until the
// composition format settles.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

const usage = `lyra — drive a Lyra server from a terminal

usage:
  lyra providers                       list configured providers and models
  lyra generate [flags]                queue takes
  lyra list [-n N]                     recent takes
  lyra export -o FILE [ids...]         download a zip of audio and recipes
  lyra doctor                          check the instance and find takes whose audio is gone

environment:
  LYRA_URL     server address (default http://127.0.0.1:8080)
  LYRA_TOKEN   value of LYRA_ACCESS_PASSWORD, if the server has one

examples:
  lyra generate -p "warm analog pad" -n 4 -wait
  lyra list -n 100 | jq -r '.[] | select(.status=="succeeded") | .id' | xargs lyra export -o keep.zip
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	var err error
	switch os.Args[1] {
	case "providers":
		err = cmdProviders()
	case "generate":
		err = cmdGenerate(os.Args[2:])
	case "list":
		err = cmdList(os.Args[2:])
	case "doctor":
		err = cmdDoctor(os.Args[2:])
	case "export":
		err = cmdExport(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func baseURL() string {
	if v := os.Getenv("LYRA_URL"); v != "" {
		return strings.TrimSuffix(v, "/")
	}
	return "http://127.0.0.1:8080"
}

// probe issues a request without treating a non-2xx as a failure, because for
// doctor the status line is the answer rather than an error.
func probe(method, path string) (int, error) {
	req, err := http.NewRequest(method, baseURL()+path, nil)
	if err != nil {
		return 0, err
	}
	if token := os.Getenv("LYRA_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	// Not read: closing early aborts the transfer, which matters when the
	// alternative is downloading the whole library to check it exists.
	resp.Body.Close()
	return resp.StatusCode, nil
}

// do issues one request, attaching the shared secret when the server has one.
func do(method, path string, body any) (*http.Response, error) {
	var rdr io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, baseURL()+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token := os.Getenv("LYRA_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := (&http.Client{Timeout: 0}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("unauthorised — set LYRA_TOKEN to the server's LYRA_ACCESS_PASSWORD")
		}
		// The server's own message, unaltered. It is more use than ours.
		return nil, fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	return resp, nil
}

func getJSON(path string, out any) error {
	resp, err := do(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func cmdProviders() error {
	var catalog []struct {
		Provider string `json:"provider"`
		Models   []struct {
			ID            string   `json:"id"`
			Label         string   `json:"label"`
			MaxSec        float64  `json:"maxSec"`
			CostPerRunUSD *float64 `json:"costPerRunUsd"`
		} `json:"models"`
	}
	if err := getJSON("/api/providers", &catalog); err != nil {
		return err
	}

	for _, entry := range catalog {
		for _, m := range entry.Models {
			cost := "cost unknown"
			if m.CostPerRunUSD != nil {
				if *m.CostPerRunUSD == 0 {
					cost = "free"
				} else {
					cost = fmt.Sprintf("$%.4f/run", *m.CostPerRunUSD)
				}
			}
			fmt.Printf("%-10s %-24s up to %3.0fs  %s\n", entry.Provider, m.ID, m.MaxSec, cost)
		}
	}
	return nil
}

func cmdGenerate(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ExitOnError)
	prompt := fs.String("p", "", "prompt (required)")
	lyrics := fs.String("lyrics", "", "lyrics")
	providerName := fs.String("provider", "", "provider (default: the first configured)")
	model := fs.String("model", "", "model id")
	duration := fs.Float64("d", 15, "seconds")
	count := fs.Int("n", 1, "how many takes")
	wait := fs.Bool("wait", false, "block until every take settles")
	fs.Parse(args)

	if *prompt == "" {
		return fmt.Errorf("-p is required")
	}

	// Resolve a default provider and model rather than making the caller look
	// them up, since the common case is "whatever is configured".
	if *providerName == "" || *model == "" {
		var catalog []struct {
			Provider string `json:"provider"`
			Models   []struct {
				ID string `json:"id"`
			} `json:"models"`
		}
		if err := getJSON("/api/providers", &catalog); err != nil {
			return err
		}
		if len(catalog) == 0 || len(catalog[0].Models) == 0 {
			return fmt.Errorf("no provider is configured on %s", baseURL())
		}
		if *providerName == "" {
			*providerName = catalog[0].Provider
		}
		if *model == "" {
			for _, entry := range catalog {
				if entry.Provider == *providerName && len(entry.Models) > 0 {
					*model = entry.Models[0].ID
				}
			}
		}
	}

	resp, err := do(http.MethodPost, "/api/generations", map[string]any{
		"prompt": *prompt, "lyrics": *lyrics,
		"provider": *providerName, "model": *model,
		"durationSec": *duration, "count": *count,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var takes []store.Generation
	if err := json.NewDecoder(resp.Body).Decode(&takes); err != nil {
		return err
	}
	for _, t := range takes {
		fmt.Printf("queued %s  seed %d\n", t.ID, deref(t.Seed))
	}
	if !*wait {
		return nil
	}

	// Poll rather than stream: a shell pipeline wants a final answer, not
	// progress, and SSE would only add a dependency to reach the same place.
	pending := make(map[string]bool, len(takes))
	for _, t := range takes {
		pending[t.ID.String()] = true
	}
	for len(pending) > 0 {
		time.Sleep(2 * time.Second)
		for id := range pending {
			var g store.Generation
			if err := getJSON("/api/generations/"+id, &g); err != nil {
				return err
			}
			switch g.Status {
			case store.StatusSucceeded:
				fmt.Printf("done   %s  %s/api/generations/%s/audio\n", id, baseURL(), id)
				delete(pending, id)
			case store.StatusFailed, store.StatusCanceled:
				fmt.Printf("failed %s  %s\n", id, strings.TrimSpace(derefStr(g.Error)))
				delete(pending, id)
			}
		}
	}
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	limit := fs.Int("n", 20, "how many")
	fs.Parse(args)

	// Paged here rather than asked for in one request, because the API caps a
	// page and `lyra list -n 500` silently returning fewer is a lie that looks
	// like an answer — and this command exists to be piped into export.
	var all []json.RawMessage
	var cursor string
	for len(all) < *limit {
		want := *limit - len(all)
		if want > 200 {
			want = 200
		}

		resp, err := do(http.MethodGet,
			fmt.Sprintf("/api/generations?limit=%d%s", want, cursor), nil)
		if err != nil {
			return err
		}
		var page []json.RawMessage
		err = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return err
		}
		all = append(all, page...)
		if len(page) < want {
			break // the archive ran out before the request did
		}

		var last struct {
			ID        string `json:"id"`
			CreatedAt string `json:"createdAt"`
		}
		if err := json.Unmarshal(page[len(page)-1], &last); err != nil {
			return err
		}
		cursor = fmt.Sprintf("&before=%s&beforeId=%s",
			url.QueryEscape(last.CreatedAt), url.QueryEscape(last.ID))
	}

	// One array, so the output still composes with jq.
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(all)
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	out := fs.String("o", "", "output zip (required)")
	fs.Parse(args)

	if *out == "" {
		return fmt.Errorf("-o is required")
	}

	ids := fs.Args()
	if len(ids) == 0 {
		// Reading ids from stdin is what makes this compose with `lyra list`.
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		ids = strings.Fields(string(raw))
	}
	if len(ids) == 0 {
		return fmt.Errorf("name some take ids, as arguments or on stdin")
	}

	resp, err := do(http.MethodPost, "/api/export", map[string]any{"ids": ids})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	f, err := os.Create(*out)
	if err != nil {
		return err
	}
	defer f.Close()

	n, err := io.Copy(f, resp.Body)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d takes, %.1f MB)\n", *out, len(ids), float64(n)/(1<<20))
	return nil
}

func deref(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func derefStr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// cmdDoctor answers the question a restore leaves open.
//
// The record and the audio live in two volumes and are only valid as a matched
// pair. Restore the database alone and every row still says "succeeded" while
// every play returns 404 — a catalogue of nothing, with no way to tell which
// takes lost their audio. This is that way.
//
// It also prints what an operator would otherwise have to guess at: which build
// is running, and whether the queue is actually moving.
func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	limit := fs.Int("n", 1000, "how many takes to check")
	fs.Parse(args)

	resp, err := do(http.MethodGet, "/api/health", nil)
	if err != nil {
		return fmt.Errorf("the server is not answering at %s: %w", baseURL(), err)
	}
	var health struct {
		Status          string `json:"status"`
		Version         string `json:"version"`
		Queued          int    `json:"queued"`
		Running         int    `json:"running"`
		OldestQueuedSec int    `json:"oldestQueuedSec"`
	}
	err = json.NewDecoder(resp.Body).Decode(&health)
	resp.Body.Close()
	if err != nil {
		return err
	}

	fmt.Printf("server    %s at %s\n", health.Version, baseURL())
	fmt.Printf("queue     %d queued, %d running", health.Queued, health.Running)
	if health.OldestQueuedSec > 60 {
		// A queue of three is fine. A queue of three whose oldest has waited an
		// hour is a worker that stopped, which nothing else surfaces.
		fmt.Printf("  ⚠ the oldest has waited %dm", health.OldestQueuedSec/60)
	}
	fmt.Println()

	resp, err = do(http.MethodGet, fmt.Sprintf("/api/generations?limit=%d", *limit), nil)
	if err != nil {
		return err
	}
	var takes []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Prompt string `json:"prompt"`
		Seed   *int64 `json:"seed"`
	}
	err = json.NewDecoder(resp.Body).Decode(&takes)
	resp.Body.Close()
	if err != nil {
		return err
	}

	var checked int
	var missing []string
	for _, t := range takes {
		if t.Status != "succeeded" {
			continue
		}
		checked++
		status, err := probe(http.MethodGet, "/api/generations/"+t.ID+"/audio")
		if err != nil {
			return err
		}
		if status == http.StatusNotFound {
			seed := "—"
			if t.Seed != nil {
				seed = fmt.Sprint(*t.Seed)
			}
			missing = append(missing, fmt.Sprintf("  %s  seed %s  %s", t.ID, seed, t.Prompt))
		}
	}

	fmt.Printf("audio     %d of %d finished takes checked\n", checked-len(missing), checked)
	if len(missing) == 0 {
		fmt.Println("          every take can be played")
		return nil
	}

	fmt.Printf("\n%d take(s) have a row but no audio:\n", len(missing))
	for _, line := range missing {
		fmt.Println(line)
	}
	fmt.Println("\nTheir recipes are intact, so they can be rolled again. If this")
	fmt.Println("follows a restore, the audio volume was not restored with the database.")
	return fmt.Errorf("%d take(s) are missing their audio", len(missing))
}
