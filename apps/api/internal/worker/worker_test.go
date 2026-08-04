package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/storage"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

// fakeJobs records what the worker decided, which is the whole point: these
// tests are about the decisions, not about SQL. The store's own behaviour is
// covered against a real Postgres in internal/store.
type fakeJobs struct {
	mu sync.Mutex

	take *store.Generation

	succeeded  []string
	failed     []error
	failRetry  []bool
	requeued   int
	requeueOK  bool
	heartbeats int
	held       bool
}

func (f *fakeJobs) ClaimGeneration(context.Context) (*store.Generation, error) { return nil, nil }
func (f *fakeJobs) ReapStale(context.Context, time.Duration, int) (int64, error) {
	return 0, nil
}
func (f *fakeJobs) GetGeneration(_ context.Context, _ uuid.UUID) (*store.Generation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.take, nil
}
func (f *fakeJobs) Heartbeat(context.Context, uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.heartbeats++
	return f.held, nil
}
func (f *fakeJobs) SetProgress(context.Context, uuid.UUID, float64, string) error { return nil }

func (f *fakeJobs) SucceedGeneration(_ context.Context, _ uuid.UUID, key string, _ float64, _ map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.succeeded = append(f.succeeded, key)
	return nil
}

func (f *fakeJobs) FailGeneration(_ context.Context, _ uuid.UUID, cause error, retry bool, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = append(f.failed, cause)
	f.failRetry = append(f.failRetry, retry)
	return nil
}

func (f *fakeJobs) RequeueForQuality(context.Context, uuid.UUID, string, int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requeued++
	return f.requeueOK, nil
}

// memStorage is a Backend in a map, so a test can assert that a rejected take's
// audio was actually removed rather than orphaned.
type memStorage struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newMemStorage() *memStorage { return &memStorage{objects: map[string][]byte{}} }

func (m *memStorage) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	body, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = body
	return nil
}

func (m *memStorage) Open(_ context.Context, key string) (*storage.Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	body, ok := m.objects[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{
		Body: io.NopCloser(bytes.NewReader(body)), Size: int64(len(body)),
		ContentType: "audio/wav",
	}, nil
}

func (m *memStorage) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *memStorage) UsedBytes(context.Context) (int64, error) { return 0, nil }
func (m *memStorage) Describe() string                         { return "memory" }

func (m *memStorage) keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.objects))
	for k := range m.objects {
		out = append(out, k)
	}
	return out
}

func newTake(t *testing.T, params map[string]any) *store.Generation {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	seed := int64(4242)
	return &store.Generation{
		ID: uuid.New(), Prompt: "a take", Provider: "mock", Model: "sine",
		Status: store.StatusRunning, Seed: &seed, Params: raw,
		Task: "generate", Attempt: 1,
	}
}

func newWorker(jobs *fakeJobs, blobs *memStorage) *Worker {
	return &Worker{
		Store:    jobs,
		Storage:  blobs,
		Registry: provider.NewRegistry(&provider.Mock{Speed: 200}),
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		// The heartbeat must not fire during a sub-second test.
		Concurrency: 1, MaxAttempts: 3, JobTimeout: time.Minute,
	}
}

// The assertion that stops a model returning silence from being recorded as a
// successful take — the specific failure internal/audio was written to prevent.
func TestSilentAudioIsRolledAgainOnceAndThenFailed(t *testing.T) {
	blobs := newMemStorage()
	jobs := &fakeJobs{held: true, requeueOK: true}
	w := newWorker(jobs, blobs)

	take := newTake(t, map[string]any{"durationSec": 5, "mockFailure": "silence"})
	jobs.take = take
	w.process(context.Background(), take)

	if jobs.requeued != 1 {
		t.Fatalf("a silent take was requeued %d times, want exactly one more roll", jobs.requeued)
	}
	if len(jobs.succeeded) != 0 {
		t.Fatalf("silence was recorded as a successful take: %v", jobs.succeeded)
	}
	// And the object it wrote before the check ran must not survive: nothing
	// references it, so nothing could ever clean it up.
	if keys := blobs.keys(); len(keys) != 0 {
		t.Fatalf("the rejected audio was orphaned in storage: %v", keys)
	}

	// Second time round the budget is spent, and the failure carries the
	// assertion's own words rather than a retry nobody asked for.
	jobs.requeueOK = false
	w.process(context.Background(), take)

	if len(jobs.failed) != 1 {
		t.Fatalf("after the reroll budget the take failed %d times, want 1", len(jobs.failed))
	}
	if msg := jobs.failed[0].Error(); !strings.Contains(msg, "silent") {
		t.Errorf("the failure does not say what was wrong: %q", msg)
	}
}

// A repaint returns only the span it replaced, so comparing it against the
// requested duration failed every repaint as "truncated".
func TestARepaintIsMeasuredAgainstItsRangeNotTheRequestedLength(t *testing.T) {
	blobs := newMemStorage()
	jobs := &fakeJobs{held: true, requeueOK: true}
	w := newWorker(jobs, blobs)

	source := newTake(t, map[string]any{"durationSec": 30})
	key := "generations/source.wav"
	source.AudioKey = &key
	source.Status = store.StatusSucceeded
	if err := blobs.Put(context.Background(), key, bytes.NewReader(make([]byte, 64)), -1, "audio/wav"); err != nil {
		t.Fatal(err)
	}

	start, end := 2.0, 6.0
	take := newTake(t, map[string]any{"durationSec": 30})
	take.Task = "repaint"
	take.SourceID = &source.ID
	take.RangeStartSec, take.RangeEndSec = &start, &end
	jobs.take = source

	w.process(context.Background(), take)

	if len(jobs.failed) > 0 {
		t.Fatalf("a four-second repaint of a thirty-second take failed: %v", jobs.failed[0])
	}
	if len(jobs.succeeded) != 1 {
		t.Fatalf("the repaint did not succeed: requeued=%d failed=%v", jobs.requeued, jobs.failed)
	}
}

// A full disk will not empty itself between attempts, and every retry downloads
// from the provider again — three paid calls to fail three times.
func TestAStorageFailureIsNotRetried(t *testing.T) {
	blobs := newMemStorage()
	jobs := &fakeJobs{held: true, requeueOK: true}
	w := newWorker(jobs, blobs)
	w.Storage = fullDisk{newMemStorage()}

	take := newTake(t, map[string]any{"durationSec": 5})
	jobs.take = take
	w.process(context.Background(), take)

	if len(jobs.failRetry) != 1 {
		t.Fatalf("failed %d times, want 1", len(jobs.failRetry))
	}
	if jobs.failRetry[0] {
		t.Error("a full disk was classified retryable, so the provider is paid again to fail again")
	}
}

// fullDisk is ENOSPC, which is the realistic version of "storage said no".
type fullDisk struct{ *memStorage }

func (fullDisk) Put(context.Context, string, io.Reader, int64, string) error {
	return syscall.ENOSPC
}

/*
 * The length assertion has to know what the provider actually returns.
 *
 * It expected a repaint to be as long as the span it replaced. ACE-Step returns
 * the whole track — predicted inside the window, source outside, plus any tail
 * that ran past the end. The check downstream is a floor, so the old number
 * never failed a good take; it failed the other way, silently. Expecting four
 * seconds of a forty-five second track meant a repaint that came back as four
 * seconds of garbage passed the truncation check with room to spare.
 */
func TestWhatWeExpectBackMatchesWhatTheProviderReturns(t *testing.T) {
	for _, tc := range []struct {
		name string
		req  provider.Request
		want float64
	}{
		{
			name: "a repaint returns the whole track, not the span",
			req: provider.Request{
				Task: provider.TaskRepaint, DurationSec: 45,
				SourceDurationSec: 45, RangeStartSec: 12, RangeEndSec: 16,
			},
			want: 45,
		},
		{
			name: "a repaint whose window runs past the end grows the track",
			req: provider.Request{
				Task: provider.TaskRepaint, DurationSec: 45,
				SourceDurationSec: 45, RangeStartSec: 40, RangeEndSec: 60,
			},
			want: 60,
		},
		{
			name: "an extend is exactly its target, because it is a repaint past the end",
			req: provider.Request{
				Task: provider.TaskExtend, SourceDurationSec: 45, DurationSec: 75,
			},
			want: 75,
		},
		{
			name: "nothing known means no expectation rather than an invented one",
			req:  provider.Request{Task: provider.TaskRepaint},
			want: 0,
		},
		{
			name: "a plain generation is what was asked for",
			req:  provider.Request{Task: provider.TaskGenerate, DurationSec: 30},
			want: 30,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := expectedSeconds(tc.req); got != tc.want {
				t.Errorf("expectedSeconds = %v, want %v", got, tc.want)
			}
		})
	}
}
