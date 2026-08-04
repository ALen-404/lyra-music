package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// These run against a real Postgres, because everything they assert lives in
// SQL: a lease that only means something if `where status = 'running'` is
// there, a trigger with an 8000-byte payload cap, an advisory lock. A fake
// would assert the fake.
//
// Skipped when LYRA_TEST_DATABASE_URL is unset, so `go test ./...` still works
// on a laptop with nothing running. CI already has the service container.
func testStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("LYRA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set LYRA_TEST_DATABASE_URL to run store tests against a real Postgres")
	}

	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(s.Close)
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return s
}

func queued(t *testing.T, s *Store) *Generation {
	t.Helper()
	g, err := s.CreateGeneration(context.Background(), NewGeneration{
		Prompt:      "store test",
		Provider:    "mock",
		Model:       "sine",
		DurationSec: 5,
		Task:        "generate",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.Pool.Exec(context.Background(), `delete from generations where id = $1`, g.ID)
	})
	return g
}

// The bug this pins: locked_at was stamped once at claim and never refreshed,
// so any generation slower than the lease was requeued and run a second time on
// the operator's money.
func TestHeartbeatKeepsTheReaperAway(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	g := queued(t, s)
	claimed, err := s.ClaimGeneration(ctx)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v (got %v)", err, claimed)
	}

	// A lease of zero means "everything running is stale". Without a heartbeat
	// this row is reaped; with one it is not.
	held, err := s.Heartbeat(ctx, claimed.ID)
	if err != nil || !held {
		t.Fatalf("heartbeat: held=%v err=%v", held, err)
	}

	n, err := s.ReapStale(ctx, time.Hour, 3)
	if err != nil {
		t.Fatalf("reap: %v", err)
	}
	after, err := s.GetGeneration(ctx, claimed.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if after.Status != StatusRunning {
		t.Fatalf("a heartbeating generation was reaped after %d rows: status=%q", n, after.Status)
	}
	_ = g
}

// The fence: a worker whose lease was reaped must not be able to write a
// terminal state over the attempt that replaced it.
func TestTerminalWritesRequireTheLease(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	queued(t, s)
	g, err := s.ClaimGeneration(ctx)
	if err != nil || g == nil {
		t.Fatalf("claim: %v", err)
	}

	// Everything running is now stale, so this is the reaper taking the row.
	if _, err := s.ReapStale(ctx, 0, 3); err != nil {
		t.Fatalf("reap: %v", err)
	}

	if held, err := s.Heartbeat(ctx, g.ID); err != nil || held {
		t.Fatalf("heartbeat should report the lease lost: held=%v err=%v", held, err)
	}
	if err := s.SucceedGeneration(ctx, g.ID, "generations/x.wav", 5, nil); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("SucceedGeneration on a reaped row: want ErrLeaseLost, got %v", err)
	}
	if err := s.FailGeneration(ctx, g.ID, errors.New("boom"), false, 3); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("FailGeneration on a reaped row: want ErrLeaseLost, got %v", err)
	}

	after, err := s.GetGeneration(ctx, g.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if after.Status != StatusQueued {
		t.Fatalf("the reaped row was overwritten: status=%q", after.Status)
	}
}

// The NOTIFY trigger embeds the error column in a pg_notify payload, which
// Postgres caps at 8000 bytes. Over that the UPDATE itself raised, so the
// failure was never recorded and the take hung until the reaper.
func TestAVeryLongProviderErrorIsStillRecorded(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	queued(t, s)
	g, err := s.ClaimGeneration(ctx)
	if err != nil || g == nil {
		t.Fatalf("claim: %v", err)
	}

	huge := errors.New("acestep: " + strings.Repeat("<html>the gradio ui, not the api</html>", 500))
	if err := s.FailGeneration(ctx, g.ID, huge, false, 3); err != nil {
		t.Fatalf("FailGeneration with a %d-byte error: %v", len(huge.Error()), err)
	}

	after, err := s.GetGeneration(ctx, g.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if after.Status != StatusFailed {
		t.Fatalf("status = %q, want failed", after.Status)
	}
	if after.Error == nil {
		t.Fatal("the failure was recorded with no error text at all")
	}
	// The head carries the diagnosis, which is the part worth keeping.
	if !strings.HasPrefix(*after.Error, "acestep: ") {
		t.Errorf("the stored error lost its beginning: %.60q", *after.Error)
	}
	if len(*after.Error) > 4200 {
		t.Errorf("the stored error is %d bytes, which will not fit a NOTIFY payload", len(*after.Error))
	}
}

// Two processes booting together used to race the check-then-apply and one
// exited into a restart loop.
//
// Deliberately run on a two-connection pool with four callers. An advisory lock
// belongs to a session, so every waiter holds a connection while it blocks — and
// the first version of this fix did the migrating back on the pool, where the
// winner could find every connection taken by the waiters and deadlock against
// them. A roomy pool hides that; this does not.
func TestMigrateIsSafeToRunConcurrently(t *testing.T) {
	url := os.Getenv("LYRA_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set LYRA_TEST_DATABASE_URL to run store tests against a real Postgres")
	}
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}

	ctx := context.Background()
	s, err := Open(ctx, url+sep+"pool_max_conns=2")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// Closed in the background on purpose. Close waits for every in-flight
	// connection to come back, and if the thing under test has deadlocked they
	// never do — cleanup would inherit the hang and turn a clean failure into a
	// CI job that runs until GitHub's six-hour timeout.
	defer func() { go s.Close() }()

	done := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { done <- s.Migrate(ctx) }()
	}
	for i := 0; i < 4; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("concurrent migrate: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("concurrent Migrate deadlocked: a waiter is holding the connection the winner needs")
		}
	}
}

func TestClaimHandsOneRowToOneWorker(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	queued(t, s)

	seen := make(chan uuid.UUID, 8)
	for i := 0; i < 8; i++ {
		go func() {
			g, err := s.ClaimGeneration(ctx)
			if err != nil || g == nil {
				seen <- uuid.Nil
				return
			}
			seen <- g.ID
		}()
	}
	claims := map[uuid.UUID]int{}
	for i := 0; i < 8; i++ {
		if id := <-seen; id != uuid.Nil {
			claims[id]++
		}
	}
	for id, n := range claims {
		if n > 1 {
			t.Fatalf("%s was claimed %d times", id, n)
		}
	}
}

// Everything past the newest page used to be unreachable: no cursor, and a
// limit over 200 silently became 50. Take 201 could not be opened, searched,
// played, or exported, while the header above the list reported the true total.
//
// The boundary that matters is a batch: CreateBatch inserts in one transaction,
// so its rows share created_at to the microsecond. Ordering on time alone drops
// or repeats takes exactly there, which is why the cursor carries the id too.
func TestPagingDoesNotDropOrRepeatWithinABatch(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	const size = 5
	batch, err := s.CreateBatch(ctx, NewGeneration{
		Prompt: "paging probe", Provider: "mock", Model: "sine",
		DurationSec: 5, Task: "generate",
	}, size)
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	t.Cleanup(func() {
		for _, g := range batch {
			_, _ = s.Pool.Exec(context.Background(), `delete from generations where id = $1`, g.ID)
		}
	})

	want := map[uuid.UUID]bool{}
	for _, g := range batch {
		want[g.ID] = true
	}

	// Two at a time, straight through the batch, which forces a cursor to land
	// mid-batch on rows sharing a timestamp.
	seen := map[uuid.UUID]int{}
	var before *time.Time
	var beforeID *uuid.UUID
	for page := 0; page < 20; page++ {
		got, err := s.ListGenerations(ctx, 2, before, beforeID)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		if len(got) == 0 {
			break
		}
		for _, g := range got {
			if want[g.ID] {
				seen[g.ID]++
			}
		}
		last := got[len(got)-1]
		before, beforeID = &last.CreatedAt, &last.ID
		if len(seen) == len(want) {
			break
		}
	}

	for id := range want {
		switch seen[id] {
		case 1: // exactly once, which is the whole assertion
		case 0:
			t.Errorf("%s was never returned by paging", id)
		default:
			t.Errorf("%s was returned %d times", id, seen[id])
		}
	}
}

// `lyra list -n 500` returning 50 is a lie that looks like an answer.
func TestAnOverLargeLimitIsClampedToTheMaximum(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	batch, err := s.CreateBatch(ctx, NewGeneration{
		Prompt: "limit probe", Provider: "mock", Model: "sine",
		DurationSec: 5, Task: "generate",
	}, 3)
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	t.Cleanup(func() {
		for _, g := range batch {
			_, _ = s.Pool.Exec(context.Background(), `delete from generations where id = $1`, g.ID)
		}
	})

	got, err := s.ListGenerations(ctx, 5000, nil, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) < 3 {
		t.Fatalf("an over-large limit returned %d takes; it should clamp to %d, not shrink",
			len(got), MaxPageSize)
	}
	if len(got) > MaxPageSize {
		t.Fatalf("returned %d takes, over the %d cap", len(got), MaxPageSize)
	}
}

// A run's URL is its batch id, so a link to a run outside the loaded window can
// only be resolved by that id.
func TestListBatchReturnsTheWholeRun(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	batch, err := s.CreateBatch(ctx, NewGeneration{
		Prompt: "batch probe", Provider: "mock", Model: "sine",
		DurationSec: 5, Task: "generate",
	}, 4)
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	t.Cleanup(func() {
		for _, g := range batch {
			_, _ = s.Pool.Exec(context.Background(), `delete from generations where id = $1`, g.ID)
		}
	})
	if batch[0].BatchID == nil {
		t.Fatal("a batch was created without a batch id")
	}

	got, err := s.ListBatch(ctx, *batch[0].BatchID)
	if err != nil {
		t.Fatalf("list batch: %v", err)
	}
	if len(got) != len(batch) {
		t.Fatalf("the run has %d takes, ListBatch returned %d", len(batch), len(got))
	}
}

// `canceled` has been a legal status since the first migration and is handled
// everywhere downstream — the CLI switches on it, the hub relays it, the prune
// queries count it — and nothing ever set it. So the one moment a user can act
// on a batch of eight, between seeing the price and paying it, had nothing
// behind it.
func TestCancelStopsOnlyWhatHasNotFinished(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	batch, err := s.CreateBatch(ctx, NewGeneration{
		Prompt: "cancel probe", Provider: "mock", Model: "sine",
		DurationSec: 5, Task: "generate",
	}, 3)
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	t.Cleanup(func() {
		for _, g := range batch {
			_, _ = s.Pool.Exec(context.Background(), `delete from generations where id = $1`, g.ID)
		}
	})

	// One is already finished; cancelling must not touch it.
	claimed, err := s.ClaimGeneration(ctx)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v", err)
	}
	if err := s.SucceedGeneration(ctx, claimed.ID, "generations/x.wav", 5, nil); err != nil {
		t.Fatalf("succeed: %v", err)
	}

	stopped, err := s.CancelBatch(ctx, *batch[0].BatchID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if stopped != 2 {
		t.Fatalf("stopped %d takes, want the 2 that had not finished", stopped)
	}

	for _, g := range batch {
		after, err := s.GetGeneration(ctx, g.ID)
		if err != nil {
			t.Fatal(err)
		}
		if g.ID == claimed.ID {
			if after.Status != StatusSucceeded {
				t.Errorf("cancelling threw away a take that had already landed: %q", after.Status)
			}
			continue
		}
		if after.Status != StatusCanceled {
			t.Errorf("%s is %q, want canceled", g.ID, after.Status)
		}
	}

	// Cancelling again stops nothing, so a caller can be honest about it.
	if again, err := s.CancelBatch(ctx, *batch[0].BatchID); err != nil || again != 0 {
		t.Errorf("a second cancel reported %d stopped (err %v)", again, err)
	}
}

// A running take stops because its next heartbeat finds the row is no longer
// `running` — the same fence the reaper uses, which is why the worker needed no
// new concept for this.
func TestCancellingARunningTakeCostsItsLease(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	queued(t, s)
	g, err := s.ClaimGeneration(ctx)
	if err != nil || g == nil {
		t.Fatalf("claim: %v", err)
	}
	if held, err := s.Heartbeat(ctx, g.ID); err != nil || !held {
		t.Fatalf("a freshly claimed take should hold its lease: %v %v", held, err)
	}

	if n, err := s.CancelGenerations(ctx, []uuid.UUID{g.ID}); err != nil || n != 1 {
		t.Fatalf("cancel: %d %v", n, err)
	}

	held, err := s.Heartbeat(ctx, g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if held {
		t.Fatal("a cancelled take still holds its lease, so the worker would keep paying for it")
	}
	// And the worker cannot write over the cancellation on its way out.
	if err := s.SucceedGeneration(ctx, g.ID, "generations/x.wav", 5, nil); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("SucceedGeneration on a cancelled row: want ErrLeaseLost, got %v", err)
	}
}

// Nil and zero are different requests, and the column has to keep them apart
// all the way through Postgres. A take stored as 0 when nobody asked for 0
// re-runs as "stay as close to the source as you can", which is not what
// happened the first time.
func TestAnAbsentDialSurvivesTheRoundTripAsAbsent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()

	mk := func(t *testing.T, strength *float64, avoid string) *Generation {
		t.Helper()
		g, err := s.CreateGeneration(ctx, NewGeneration{
			Prompt: "dial test", Provider: "mock", Model: "sine",
			DurationSec: 5, Task: "repaint", Strength: strength, Avoid: avoid,
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		t.Cleanup(func() {
			_, _ = s.Pool.Exec(ctx, `delete from generations where id = $1`, g.ID)
		})
		return g
	}

	unset := mk(t, nil, "")
	if unset.Strength != nil {
		t.Errorf("strength came back as %v after being left unset", *unset.Strength)
	}
	if unset.Avoid != "" {
		t.Errorf("avoid came back as %q after being left unset", unset.Avoid)
	}

	zero := 0.0
	asked := mk(t, &zero, "drums, spoken word")
	if asked.Strength == nil || *asked.Strength != 0 {
		t.Errorf("strength 0 came back as %v — asking to stay put must not read as not asking", asked.Strength)
	}
	if asked.Avoid != "drums, spoken word" {
		t.Errorf("avoid came back as %q", asked.Avoid)
	}

	// And again on the read path, which is a different query from the insert's
	// RETURNING and has its own column list to get wrong.
	back, err := s.GetGeneration(ctx, asked.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if back.Strength == nil || *back.Strength != 0 || back.Avoid != "drums, spoken word" {
		t.Errorf("re-read gave strength=%v avoid=%q", back.Strength, back.Avoid)
	}
}
