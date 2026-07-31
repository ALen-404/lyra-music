// Package worker drains the generation queue.
//
// The queue is the generations table itself, claimed with FOR UPDATE SKIP
// LOCKED. That is enough for one job type, adds no infrastructure, and any
// contributor can read the whole thing in one sitting. If Lyra ever grows
// several job types with different retry policies, this is the piece to swap
// for a real queue library.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/ALen-404/lyra-music/apps/api/internal/audio"
	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/storage"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

const (
	// How long to wait before polling again when the queue came back empty.
	idleDelay = 2 * time.Second
	// A claimed generation older than this is assumed orphaned by a dead worker.
	lease = 15 * time.Minute
	// Floor between two progress writes, so a chatty provider cannot turn into
	// a write storm on the notify channel.
	progressInterval = 900 * time.Millisecond
	// How many times a take may be rolled again because its audio failed an
	// assertion. One: on a metered provider every retry spends the user's
	// money, and a model that returned silence twice is telling you something.
	maxQualityRetries = 1
)

type Worker struct {
	Store       *store.Store
	Storage     storage.Backend
	Registry    *provider.Registry
	Log         *slog.Logger
	Concurrency int
	MaxAttempts int
}

// Run blocks until ctx is canceled, draining the queue with Concurrency
// goroutines plus one reaper.
func (w *Worker) Run(ctx context.Context) {
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		w.reap(ctx)
	}()

	for i := 0; i < w.Concurrency; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			w.loop(ctx, n)
		}(i)
	}

	w.Log.Info("worker started", "concurrency", w.Concurrency)
	wg.Wait()
	w.Log.Info("worker stopped")
}

func (w *Worker) loop(ctx context.Context, n int) {
	for {
		if ctx.Err() != nil {
			return
		}

		g, err := w.Store.ClaimGeneration(ctx)
		if err != nil {
			if ctx.Err() == nil {
				w.Log.Error("claim failed", "worker", n, "err", err)
			}
			if !sleep(ctx, idleDelay) {
				return
			}
			continue
		}
		if g == nil {
			if !sleep(ctx, idleDelay) {
				return
			}
			continue
		}

		w.Log.Info("generation claimed",
			"id", g.ID, "worker", n, "provider", g.Provider, "model", g.Model, "attempt", g.Attempt)
		w.process(ctx, g)
	}
}

func (w *Worker) process(ctx context.Context, g *store.Generation) {
	started := time.Now()

	p, err := w.Registry.Get(g.Provider)
	if err != nil {
		// A missing provider or missing API key will not fix itself on retry.
		w.fail(ctx, g, err, false)
		return
	}

	req := provider.Request{
		Prompt:      g.Prompt,
		Lyrics:      g.Lyrics,
		Model:       g.Model,
		DurationSec: durationFromParams(g.Params),
		// The seed was minted and persisted at insert time, so a retry re-runs
		// the same recipe rather than quietly becoming a different take.
		Seed:  g.Seed,
		Extra: extraFromParams(g.Params),
		Task:  provider.Task(g.Task),
	}

	// A task that acts on audio is handed a lazy opener rather than a reader,
	// so a provider that ignores the source never pays to open it, and the
	// object is not held open while a request queues upstream.
	if req.Task.ActsOnAudio() {
		key, err := w.sourceKey(ctx, g)
		if err != nil {
			// A missing source will not appear on retry.
			w.fail(ctx, g, err, false)
			return
		}
		req.Source = func(ctx context.Context) (io.ReadCloser, error) {
			obj, err := w.Storage.Open(ctx, key)
			if err != nil {
				return nil, err
			}
			return obj.Body, nil
		}
		if g.RangeStartSec != nil {
			req.RangeStartSec = *g.RangeStartSec
		}
		if g.RangeEndSec != nil {
			req.RangeEndSec = *g.RangeEndSec
		}
	}

	var lastWrite time.Time
	onProgress := func(pr provider.Progress) {
		if time.Since(lastWrite) < progressInterval {
			return
		}
		lastWrite = time.Now()
		if err := w.Store.SetProgress(ctx, g.ID, pr.Percent, pr.Message); err != nil {
			w.Log.Warn("progress write failed", "id", g.ID, "err", err)
		}
	}

	res, err := p.Generate(ctx, req, onProgress)
	if err != nil {
		// Shutdown is not the generation's fault: leave it running and let the
		// reaper hand it to whoever comes back up.
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			w.Log.Info("generation interrupted by shutdown", "id", g.ID)
			return
		}
		w.fail(ctx, g, err, !errors.Is(err, provider.ErrNotConfigured))
		return
	}
	defer res.Audio.Close()

	key := fmt.Sprintf("generations/%s.%s", g.ID, res.Ext)
	// The audio is analysed as it streams to storage, so nothing is buffered
	// and nothing has to be read back out.
	inspector := audio.NewInspector(res.Audio)
	// Size is unknown: providers stream the download without Content-Length.
	if err := w.Storage.Put(ctx, key, inspector, -1, res.ContentType); err != nil {
		w.fail(ctx, g, err, true)
		return
	}

	report := inspector.Report()
	if problem := report.Check(expectedSeconds(req)); problem != nil {
		// The object is already written but the row will never reference it,
		// so nothing downstream could ever clean it up. Remove it here or it
		// is orphaned for good.
		if err := w.Storage.Delete(ctx, key); err != nil {
			w.Log.Warn("could not remove rejected audio", "key", key, "err", err)
		}
		w.rerollForQuality(ctx, g, problem)
		return
	}

	// What the assertions actually measured, so a suspicious take can be
	// checked afterwards rather than argued about.
	if res.Meta == nil {
		res.Meta = map[string]any{}
	}
	if report.Analysed {
		res.Meta["measured"] = map[string]any{
			"peak":        report.Peak,
			"durationSec": report.DurationSec,
			"sampleRate":  report.SampleRate,
			"channels":    report.Channels,
		}
	}
	res.Meta["bytes"] = report.Bytes
	res.Meta["format"] = report.Format

	if err := w.Store.SucceedGeneration(ctx, g.ID, key, res.DurationSec, res.Meta); err != nil {
		w.Log.Error("could not mark generation succeeded", "id", g.ID, "err", err)
		return
	}
	w.Log.Info("generation succeeded",
		"id", g.ID, "key", key, "seed", g.Seed, "took", time.Since(started))
}

// expectedSeconds is how long the output should be, which is not the same as
// what was requested once a task acts on existing audio: a repaint returns only
// the span it replaced. Comparing that against the full requested duration
// would fail every repaint as "truncated".
func expectedSeconds(req provider.Request) float64 {
	switch req.Task {
	case provider.TaskRepaint:
		if req.RangeEndSec > req.RangeStartSec {
			return req.RangeEndSec - req.RangeStartSec
		}
		// Without a usable range there is nothing to compare against, so skip
		// the length check rather than invent an expectation.
		return 0
	case provider.TaskExtend:
		// An extension is longer than the source by an amount only the model
		// decides, so a floor is the only honest expectation.
		return req.DurationSec
	default:
		return req.DurationSec
	}
}

// sourceKey resolves the audio a task acts on, refusing early and clearly when
// the source has gone: a take built from audio nobody can find is not something
// to discover halfway through a paid run.
func (w *Worker) sourceKey(ctx context.Context, g *store.Generation) (string, error) {
	if g.SourceID == nil {
		return "", fmt.Errorf("task %q needs a source take and none was recorded", g.Task)
	}
	src, err := w.Store.GetGeneration(ctx, *g.SourceID)
	if err != nil {
		return "", fmt.Errorf("source take %s is gone: %w", *g.SourceID, err)
	}
	if src.AudioKey == nil {
		return "", fmt.Errorf("source take %s has no audio", src.ID)
	}
	return *src.AudioKey, nil
}

// rerollForQuality gives a take that came back silent or truncated exactly one
// more roll with a new seed, and says so where the user can see it. A silent
// retry would spend their money without telling them.
func (w *Worker) rerollForQuality(ctx context.Context, g *store.Generation, problem error) {
	reason := fmt.Sprintf("take came back empty (%v) — rolling again with a new seed", problem)

	requeued, err := w.Store.RequeueForQuality(ctx, g.ID, reason, maxQualityRetries)
	if err != nil {
		w.Log.Error("could not requeue for quality", "id", g.ID, "err", err)
		return
	}
	if requeued {
		w.Log.Warn("audio failed its checks, rolling again",
			"id", g.ID, "problem", problem)
		return
	}

	// Budget spent. Fail with the assertion's own words rather than a retry
	// nobody asked for.
	w.Log.Error("audio failed its checks after a retry", "id", g.ID, "problem", problem)
	if err := w.Store.FailGeneration(ctx, g.ID, problem, false, w.MaxAttempts); err != nil {
		w.Log.Error("could not record failure", "id", g.ID, "err", err)
	}
}

func (w *Worker) fail(ctx context.Context, g *store.Generation, cause error, retry bool) {
	willRetry := retry && g.Attempt < w.MaxAttempts
	w.Log.Error("generation failed",
		"id", g.ID, "err", cause, "attempt", g.Attempt, "willRetry", willRetry)

	if err := w.Store.FailGeneration(ctx, g.ID, cause, retry, w.MaxAttempts); err != nil {
		w.Log.Error("could not record failure", "id", g.ID, "err", err)
	}
}

func (w *Worker) reap(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n, err := w.Store.ReapStale(ctx, lease, w.MaxAttempts)
			if err != nil {
				w.Log.Error("reaper failed", "err", err)
				continue
			}
			if n > 0 {
				w.Log.Warn("recovered stale generations", "count", n)
			}
		}
	}
}

// durationFromParams pulls the requested length back out of the params blob.
// Anything missing or nonsensical falls back to a safe default rather than
// asking a provider to generate zero seconds of audio.
func durationFromParams(raw json.RawMessage) float64 {
	var p struct {
		DurationSec float64 `json:"durationSec"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.DurationSec <= 0 {
		return 15
	}
	return p.DurationSec
}

// lyraOwnedParams are stored in the params blob but are not provider-specific
// knobs: they already reach the provider through dedicated Request fields, and
// passing them through Extra as well would let them override the mapper.
var lyraOwnedParams = map[string]bool{"durationSec": true, "seed": true}

// extraFromParams hands the caller's provider-specific parameters to the
// provider. Without this the Extra escape hatch documented on Request does not
// exist: callers could set values that were stored and then ignored.
func extraFromParams(raw json.RawMessage) map[string]any {
	var all map[string]any
	if err := json.Unmarshal(raw, &all); err != nil || len(all) == 0 {
		return nil
	}
	for k := range lyraOwnedParams {
		delete(all, k)
	}
	if len(all) == 0 {
		return nil
	}
	return all
}

// sleep waits for d, reporting false if ctx was canceled first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
