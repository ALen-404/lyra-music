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
