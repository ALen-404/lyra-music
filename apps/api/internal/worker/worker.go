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
	"math"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/ALen-404/lyra-music/apps/api/internal/audio"
	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/storage"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

const (
	// How long to wait before polling again when the queue came back empty.
	idleDelay = 2 * time.Second
	// A running generation whose lease has not been renewed for this long is
	// assumed orphaned by a dead worker.
	//
	// This used to be fifteen minutes and used to be a cap on how long a
	// generation could legitimately take, because the lease was stamped once at
	// claim time and never refreshed — so ACE-Step on CPU, which is the
	// documented macOS path, was requeued mid-run and paid for twice. Now that
	// heartbeat renews it, "past the lease" means the worker stopped answering,
	// and it can be short enough to recover from a real crash quickly.
	lease = 3 * time.Minute
	// How often a running generation renews its lease. Well inside it: several
	// missed beats before anything reaps.
	heartbeatInterval = 20 * time.Second
	// Floor between two progress writes, so a chatty provider cannot turn into
	// a write storm on the notify channel.
	progressInterval = 900 * time.Millisecond
	// How many times a take may be rolled again because its audio failed an
	// assertion. One: on a metered provider every retry spends the user's
	// money, and a model that returned silence twice is telling you something.
	maxQualityRetries = 1
)

// Jobs is the slice of the store this package uses.
//
// Named as an interface rather than taking *store.Store so the worker's own
// logic — the audio assertions, the one reroll, the lease heartbeat — can be
// tested without a database. That path was at zero coverage while being the
// safety net that stops a silent take being recorded as a success, and the mock
// has shipped an Extra["mockFailure"] hook for exercising it that nothing used.
type Jobs interface {
	ClaimGeneration(ctx context.Context) (*store.Generation, error)
	GetGeneration(ctx context.Context, id uuid.UUID) (*store.Generation, error)
	Heartbeat(ctx context.Context, id uuid.UUID) (bool, error)
	SetProgress(ctx context.Context, id uuid.UUID, pct float64, msg string) error
	SucceedGeneration(ctx context.Context, id uuid.UUID, audioKey string, durationSec float64, meta map[string]any) error
	FailGeneration(ctx context.Context, id uuid.UUID, cause error, retry bool, maxAttempts int) error
	RequeueForQuality(ctx context.Context, id uuid.UUID, reason string, maxQualityRetries int) (bool, error)
	ReapStale(ctx context.Context, lease time.Duration, maxAttempts int) (int64, error)
}

type Worker struct {
	Store       Jobs
	Storage     storage.Backend
	Registry    *provider.Registry
	Log         *slog.Logger
	Concurrency int
	MaxAttempts int
	// JobTimeout bounds one generation. Without it a provider that accepts a
	// task and then stops answering — an ACE-Step whose GPU worker died, a
	// prediction stuck in "processing" — polls forever and the goroutine holding
	// that slot never returns, so worker capacity ratchets down to zero while
	// /api/health still says ok. Zero means defaultJobTimeout.
	JobTimeout time.Duration
}

// Long enough for a slow local model on CPU, short enough that a wedged one is
// recovered the same day rather than at the next restart.
const defaultJobTimeout = 60 * time.Minute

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

func (w *Worker) process(parent context.Context, g *store.Generation) {
	started := time.Now()

	timeout := w.JobTimeout
	if timeout <= 0 {
		timeout = defaultJobTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	// The heartbeat renews this generation's lease while it runs, and cancels
	// the job the moment it stops owning the row — which is the same signal for
	// "the reaper decided I was dead" and, later, "the user pressed stop".
	stopBeating := w.heartbeat(ctx, cancel, g)
	defer stopBeating()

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
		// Carried as a pointer the whole way down: nil is "leave the model's
		// default alone" and 0 is "stay as close to the source as you can".
		Strength:      g.Strength,
		Avoid:         g.Avoid,
		Instrumental:  g.Instrumental,
		VocalLanguage: g.VocalLanguage,
	}

	// A task that acts on audio is handed a lazy opener rather than a reader,
	// so a provider that ignores the source never pays to open it, and the
	// object is not held open while a request queues upstream.
	if req.Task.ActsOnAudio() {
		key, sourceSec, err := w.sourceKey(ctx, g)
		if err != nil {
			// A missing source will not appear on retry.
			w.fail(ctx, g, err, false)
			return
		}
		req.SourceDurationSec = sourceSec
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
		// reaper hand it to whoever comes back up. Same for losing the lease —
		// whoever has the row now is responsible for it.
		if parent.Err() != nil {
			w.Log.Info("generation interrupted by shutdown", "id", g.ID)
			return
		}
		if errors.Is(err, context.Canceled) {
			// The heartbeat has already logged why, and whoever owns the row now
			// is responsible for it.
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			w.fail(ctx, g, fmt.Errorf(
				"the provider accepted this take and then stopped answering; "+
					"Lyra gave up after %s", timeout), true)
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
		// A full disk will not empty itself between attempts, and every retry
		// downloads from the provider again — on a metered key that is the
		// operator paying three times to fail three times.
		retry := !errors.Is(err, syscall.ENOSPC)
		w.fail(ctx, g, fmt.Errorf("could not store the audio: %w", err), retry)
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
		if errors.Is(err, store.ErrLeaseLost) {
			// Another attempt owns this row. Its audio is the one the row will
			// point at, so ours is an orphan nothing could ever clean up.
			w.Log.Warn("discarding a finished take whose lease was lost", "id", g.ID)
			if err := w.Storage.Delete(ctx, key); err != nil {
				w.Log.Warn("could not remove superseded audio", "key", key, "err", err)
			}
			return
		}
		w.Log.Error("could not mark generation succeeded", "id", g.ID, "err", err)
		return
	}
	w.Log.Info("generation succeeded",
		"id", g.ID, "key", key, "seed", g.Seed, "took", time.Since(started))
}

/*
 * expectedSeconds is how long the output should be, which is not the same as
 * what was requested once a task acts on existing audio.
 *
 * This used to expect a repaint to be only as long as the span it replaced,
 * on the belief that a repaint returns that span. It does not: ACE-Step's
 * repaint_waveform_splice returns the whole track, blended — predicted inside
 * the window, source outside — and concatenates any tail that runs past the
 * source's end.
 *
 * The check downstream is a floor, so the old number never failed a good take.
 * It failed the other way, which is worse and quieter: expecting four seconds
 * of a forty-five second track meant a repaint that came back as four seconds
 * of garbage passed the truncation check with room to spare. The assertion was
 * there and was not measuring anything.
 */
func expectedSeconds(req provider.Request) float64 {
	switch req.Task {
	case provider.TaskRepaint:
		// The whole track comes back, and it grows if the window ran past the
		// end. Whichever is longer is the honest expectation; zero when neither
		// is known, which skips the check rather than inventing a number.
		return math.Max(req.SourceDurationSec, req.RangeEndSec)
	case provider.TaskExtend:
		// An extend is a repaint of the span after the end, so its length is
		// the target exactly rather than a floor under an unknown.
		return req.DurationSec
	default:
		return req.DurationSec
	}
}

// sourceKey resolves the audio a task acts on, refusing early and clearly when
// the source has gone: a take built from audio nobody can find is not something
// to discover halfway through a paid run.
// It also returns how long that audio is, because the row is already in hand
// here and continuing past the end of a take is arithmetic on its end. A second
// lookup for a number we just read would be a round trip for nothing.
func (w *Worker) sourceKey(ctx context.Context, g *store.Generation) (string, float64, error) {
	if g.SourceID == nil {
		return "", 0, fmt.Errorf("task %q needs a source take and none was recorded", g.Task)
	}
	src, err := w.Store.GetGeneration(ctx, *g.SourceID)
	if err != nil {
		return "", 0, fmt.Errorf("source take %s is gone: %w", *g.SourceID, err)
	}
	if src.AudioKey == nil {
		return "", 0, fmt.Errorf("source take %s has no audio", src.ID)
	}
	var length float64
	if src.DurationSec != nil {
		length = *src.DurationSec
	}
	return *src.AudioKey, length, nil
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
		if errors.Is(err, store.ErrLeaseLost) {
			w.Log.Warn("not recording a failure for a generation we no longer hold", "id", g.ID)
			return
		}
		w.Log.Error("could not record failure", "id", g.ID, "err", err)
	}
}

// heartbeat renews the generation's lease until the returned function is
// called, and cancels the job if the row stops being ours.
//
// A database error is not treated as losing the lease: a brief Postgres blip
// should not throw away a generation the operator is paying for. Only a
// definite "you no longer own this row" does.
func (w *Worker) heartbeat(ctx context.Context, cancel context.CancelFunc, g *store.Generation) func() {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(heartbeatInterval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				// The parent context may already be cancelled; use a fresh one
				// so the last beat is not itself the thing that fails.
				beatCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				held, err := w.Store.Heartbeat(beatCtx, g.ID)
				if err != nil {
					stop()
					w.Log.Warn("lease heartbeat failed", "id", g.ID, "err", err)
					continue
				}
				if !held {
					// One extra read, only in the case that already went wrong,
					// so the log says which of the two things happened rather
					// than leaving an operator to guess.
					why := "the row is no longer ours"
					if cur, err := w.Store.GetGeneration(beatCtx, g.ID); err == nil {
						switch cur.Status {
						case store.StatusCanceled:
							why = "stopped by the user"
						case store.StatusQueued:
							why = "reaped and requeued: this worker stopped answering"
						default:
							why = "the row is now " + cur.Status
						}
					}
					stop()
					w.Log.Warn("abandoning a running generation", "id", g.ID, "why", why)
					cancel()
					return
				}
				stop()
			}
		}
	}()
	return func() { close(done) }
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
//
// The API refuses these on the way in now, but rows queued before it did are
// still in people's databases and are still retried, so the strip stays — and
// covers the same set, because dropping only durationSec and seed is what let a
// stored `duration` bypass the cap in the first place.
var lyraOwnedParams = map[string]bool{
	"durationSec": true, "duration": true, "seed": true,
	"model": true, "task": true, "prompt": true, "lyrics": true,
	"repaint_start": true, "repaint_end": true,
	"output_format": true, "audio_format": true,
}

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
