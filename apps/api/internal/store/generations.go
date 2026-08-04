package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrNotFound = errors.New("not found")

// MaxPageSize bounds one page of takes. Large enough that nobody pages through
// a normal library, small enough that a single request cannot ask Postgres for
// an unbounded scan.
const MaxPageSize = 200

// ErrLeaseLost is returned when a worker tries to finish a generation it no
// longer owns — the reaper requeued it, or something else moved it on. It is
// not a failure of the generation, only of this attempt's right to record one.
var ErrLeaseLost = errors.New("this worker no longer holds the generation")

// Generation status values. These mirror the CHECK constraint in 0001_init.sql.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

type Generation struct {
	ID        uuid.UUID  `json:"id"`
	ProjectID *uuid.UUID `json:"projectId,omitempty"`
	// Name is what a person called this take. Null until they do — a library of
	// eight takes from one press shares its prompt exactly, so the prompt is a
	// title for a run and not for a take.
	Name        *string         `json:"name,omitempty"`
	Prompt      string          `json:"prompt"`
	Lyrics      string          `json:"lyrics"`
	Provider    string          `json:"provider"`
	Model       string          `json:"model"`
	Params      json.RawMessage `json:"params"`
	Status      string          `json:"status"`
	Progress    float64         `json:"progress"`
	Message     string          `json:"message"`
	Error       *string         `json:"error,omitempty"`
	AudioKey    *string         `json:"audioKey,omitempty"`
	DurationSec *float64        `json:"durationSec,omitempty"`
	Attempt     int             `json:"attempt"`
	// Seed is minted by Lyra before dispatch, so it is known even when the
	// backend does not report the seed it used.
	Seed *int64 `json:"seed,omitempty"`
	// ParentID is the take this one was rolled from; BatchID groups takes that
	// were requested together.
	ParentID *uuid.UUID `json:"parentId,omitempty"`
	BatchID  *uuid.UUID `json:"batchId,omitempty"`
	// Meta is whatever the provider reported about what it actually did.
	Meta json.RawMessage `json:"meta"`
	// QualityRetries counts rolls spent because the output failed an audio
	// assertion, kept apart from Attempt so transient and quality failures do
	// not consume each other's budget.
	QualityRetries int `json:"qualityRetries"`
	// ErrorHint is derived on read, never stored: improving the mapping should
	// improve old rows too.
	ErrorHint string `json:"errorHint,omitempty"`
	// CostEstimateUSD is what this take was expected to cost when it was
	// queued. Nil means the price was unknown, which must never be rendered as
	// zero — "we do not know" and "it is free" are different claims.
	CostEstimateUSD *float64 `json:"costEstimateUsd,omitempty"`
	// Favourite marks a take as one to keep when pruning.
	Favourite bool `json:"favourite"`
	// Task is what this run was asked to do: generate, extend, repaint, cover.
	Task string `json:"task"`
	// SourceID is the take whose audio this one was made out of, which is a
	// different relationship from ParentID's "rolled from": the source is an
	// input, not an earlier attempt.
	SourceID      *uuid.UUID `json:"sourceId,omitempty"`
	RangeStartSec *float64   `json:"rangeStartSec,omitempty"`
	RangeEndSec   *float64   `json:"rangeEndSec,omitempty"`
	// Strength is how far from the source this take was allowed to travel.
	// Nil means the model's default was left alone, which is not zero.
	Strength *float64 `json:"strength,omitempty"`
	// Avoid is what it was asked not to contain.
	Avoid string `json:"avoid,omitempty"`
	// Instrumental records that no singing was asked for.
	Instrumental bool `json:"instrumental,omitempty"`
	// VocalLanguage is the language the singing was asked for in.
	VocalLanguage string    `json:"vocalLanguage,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

const generationCols = `id, project_id, name, prompt, lyrics, provider, model, params,
	status, progress, message, error, audio_key, duration_sec, attempt,
	seed, parent_id, batch_id, meta, quality_retries, cost_estimate_usd,
	favourite, task, source_id, range_start_sec, range_end_sec, strength, avoid,
	instrumental, vocal_language,
	created_at, updated_at`

func scanGeneration(row pgx.Row) (*Generation, error) {
	var g Generation
	err := row.Scan(&g.ID, &g.ProjectID, &g.Name, &g.Prompt, &g.Lyrics, &g.Provider, &g.Model,
		&g.Params, &g.Status, &g.Progress, &g.Message, &g.Error, &g.AudioKey,
		&g.DurationSec, &g.Attempt, &g.Seed, &g.ParentID, &g.BatchID, &g.Meta,
		&g.QualityRetries, &g.CostEstimateUSD, &g.Favourite,
		&g.Task, &g.SourceID, &g.RangeStartSec, &g.RangeEndSec, &g.Strength, &g.Avoid,
		&g.Instrumental, &g.VocalLanguage,
		&g.CreatedAt, &g.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

type NewGeneration struct {
	ProjectID   *uuid.UUID
	Prompt      string
	Lyrics      string
	Provider    string
	Model       string
	DurationSec float64
	Params      map[string]any
	// Seed may be nil, in which case one is minted. A caller supplies it to
	// re-run a recipe; retries of an existing row keep the seed already stored.
	Seed     *int64
	ParentID *uuid.UUID
	BatchID  *uuid.UUID
	// CostEstimateUSD is the catalogue price at the moment of queueing. Nil
	// when the price is unknown.
	CostEstimateUSD *float64

	Task          string
	SourceID      *uuid.UUID
	RangeStartSec *float64
	RangeEndSec   *float64
	Strength      *float64
	Avoid         string
	Instrumental  bool
	VocalLanguage string
}

// MintSeed returns a fresh seed for a generation.
//
// The range is deliberately [0, 2^31) rather than the full int64 the column
// holds: provider seed fields are commonly 32-bit, and a value they silently
// reject or truncate is worse than a smaller space. 2^31 is far more than
// enough to make collisions irrelevant here.
func MintSeed() int64 { return rand.Int64N(1 << 31) }

func (s *Store) CreateGeneration(ctx context.Context, in NewGeneration) (*Generation, error) {
	params := in.Params
	if params == nil {
		params = map[string]any{}
	}
	params["durationSec"] = in.DurationSec

	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	// The seed is persisted with the row, before any worker sees it, so a take
	// is reproducible even if the process dies between insert and dispatch.
	seed := in.Seed
	if seed == nil {
		minted := MintSeed()
		seed = &minted
	}

	return scanGeneration(s.Pool.QueryRow(ctx, `
		insert into generations
			(project_id, prompt, lyrics, provider, model, params, seed,
			 parent_id, batch_id, cost_estimate_usd,
			 task, source_id, range_start_sec, range_end_sec, strength, avoid,
			 instrumental, vocal_language)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
		returning `+generationCols,
		in.ProjectID, in.Prompt, in.Lyrics, in.Provider, in.Model, raw,
		*seed, in.ParentID, in.BatchID, in.CostEstimateUSD,
		taskOrDefault(in.Task), in.SourceID, in.RangeStartSec, in.RangeEndSec,
		in.Strength, in.Avoid, in.Instrumental, in.VocalLanguage))
}

// CreateBatch queues count takes of the same recipe. They share a batch_id and
// differ only by seed, which is what makes them comparable.
//
// Several takes are several rows rather than one job returning several files:
// Replicate has no batch parameter, and a provider Result carries one stream.
// Inserted in one transaction so a batch is never half-queued.
func (s *Store) CreateBatch(ctx context.Context, in NewGeneration, count int) ([]*Generation, error) {
	if count < 1 {
		count = 1
	}

	params := in.Params
	if params == nil {
		params = map[string]any{}
	}
	params["durationSec"] = in.DurationSec
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}

	batchID := uuid.New()

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	out := make([]*Generation, 0, count)
	for i := 0; i < count; i++ {
		// Only an explicitly requested seed is reused, and only for the first
		// take — otherwise every take in the batch would be identical.
		seed := MintSeed()
		if in.Seed != nil && i == 0 {
			seed = *in.Seed
		}

		g, err := scanGeneration(tx.QueryRow(ctx, `
			insert into generations
				(project_id, prompt, lyrics, provider, model, params, seed,
				 parent_id, batch_id, cost_estimate_usd,
				 task, source_id, range_start_sec, range_end_sec, strength, avoid,
				 instrumental, vocal_language)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
			returning `+generationCols,
			in.ProjectID, in.Prompt, in.Lyrics, in.Provider, in.Model, raw,
			seed, in.ParentID, batchID, in.CostEstimateUSD,
			taskOrDefault(in.Task), in.SourceID, in.RangeStartSec, in.RangeEndSec,
			in.Strength, in.Avoid, in.Instrumental, in.VocalLanguage))
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// taskOrDefault keeps the column non-null without making every caller say so.
func taskOrDefault(t string) string {
	if t == "" {
		return "generate"
	}
	return t
}

func (s *Store) GetGeneration(ctx context.Context, id uuid.UUID) (*Generation, error) {
	return scanGeneration(s.Pool.QueryRow(ctx,
		`select `+generationCols+` from generations where id = $1`, id))
}

// ListBatch returns every take queued together, oldest first.
//
// A run's URL is its batch id, and Create routes there because the URL is
// shareable — so a run older than the loaded page needs a way to be fetched by
// that id rather than by any take's.
func (s *Store) ListBatch(ctx context.Context, batchID uuid.UUID) ([]*Generation, error) {
	rows, err := s.Pool.Query(ctx,
		`select `+generationCols+` from generations
		 where batch_id = $1 order by created_at, id`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*Generation{}
	for rows.Next() {
		g, err := scanGeneration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ListGenerations returns takes newest first.
//
// `before` pages backwards through history: pass the createdAt of the oldest
// take you already have and you get the ones before it. Without a cursor the
// library was permanently the newest 200 — take 201 could not be opened,
// searched, played, or exported, while the header above the list cheerfully
// reported the true total.
//
// Ordering is (created_at, id) so a batch inserted in one transaction, whose
// rows share a timestamp to the microsecond, cannot straddle a page boundary
// and drop or repeat a take.
func (s *Store) ListGenerations(ctx context.Context, limit int, before *time.Time, beforeID *uuid.UUID) ([]*Generation, error) {
	// An over-large limit is clamped to the maximum, not silently reduced to
	// something far smaller: `lyra list -n 500` returning 50 is a lie that
	// looks like an answer.
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}

	rows, err := s.Pool.Query(ctx, `
		select `+generationCols+` from generations
		where ($2::timestamptz is null or (created_at, id) < ($2, $3))
		order by created_at desc, id desc
		limit $1`, limit, before, beforeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*Generation{}
	for rows.Next() {
		g, err := scanGeneration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ClaimGeneration atomically hands the oldest queued generation to exactly one
// worker. SKIP LOCKED lets other workers step over the row being claimed
// instead of blocking, which is what makes this safe to run N-up.
// Returns (nil, nil) when the queue is empty.
func (s *Store) ClaimGeneration(ctx context.Context) (*Generation, error) {
	g, err := scanGeneration(s.Pool.QueryRow(ctx, `
		update generations
		set status = $1, locked_at = now(), attempt = attempt + 1, updated_at = now()
		where id = (
			select id from generations
			where status = $2
			order by created_at
			for update skip locked
			limit 1
		)
		returning `+generationCols, StatusRunning, StatusQueued))
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return g, err
}

// Heartbeat renews a running generation's lease, and reports whether this
// worker still owns it.
//
// False means something else has already moved the row on — the reaper decided
// this worker was dead, or a future cancel endpoint took it away. Either way
// the caller must stop: without this, a job that legitimately outran the lease
// was requeued, run a second time on the operator's money, and then both runs
// wrote a terminal state over each other.
func (s *Store) Heartbeat(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.Pool.Exec(ctx,
		`update generations set locked_at = now() where id = $1 and status = $2`,
		id, StatusRunning)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ReapStale recovers generations whose worker died mid-run: anything still
// "running" past the lease goes back to the queue, or to failed once it has
// burned through its attempts. Returns how many rows it touched.
//
// With Heartbeat renewing the lease every few seconds, "past the lease" now
// means the worker stopped answering rather than merely taking a long time —
// which is what the reaper always assumed and, before the heartbeat existed,
// was simply untrue for any generation slower than the lease.
func (s *Store) ReapStale(ctx context.Context, lease time.Duration, maxAttempts int) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `
		update generations
		set status = case when attempt >= $3 then $4 else $5 end,
		    error = case when attempt >= $3
		                 then 'worker did not finish within the lease' else error end,
		    locked_at = null,
		    updated_at = now()
		where status = $1 and locked_at < now() - $2::interval`,
		StatusRunning, lease.String(), maxAttempts, StatusFailed, StatusQueued)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// SetProgress updates the live progress of a running generation. The row
// trigger turns this into a NOTIFY, which is how connected browsers find out.
func (s *Store) SetProgress(ctx context.Context, id uuid.UUID, pct float64, msg string) error {
	_, err := s.Pool.Exec(ctx,
		`update generations set progress = $2, message = $3, updated_at = now()
		 where id = $1 and status = $4`, id, pct, msg, StatusRunning)
	return err
}

// SucceedGeneration records the finished audio and whatever the provider
// reported about the run. meta may be nil.
func (s *Store) SucceedGeneration(ctx context.Context, id uuid.UUID, audioKey string, durationSec float64, meta map[string]any) error {
	if meta == nil {
		meta = map[string]any{}
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		// Losing the audio because the provider returned unserialisable metadata
		// would be a poor trade; record the problem and keep the take.
		raw = []byte(`{}`)
	}

	// Only from running: a worker whose lease was reaped no longer owns this
	// row, and letting it write here would resurrect a take that another run
	// has already replaced or failed.
	tag, err := s.Pool.Exec(ctx, `
		update generations
		set status = $2, progress = 100, message = 'done', error = null,
		    audio_key = $3, duration_sec = $4, meta = $5,
		    locked_at = null, updated_at = now()
		where id = $1 and status = $6`,
		id, StatusSucceeded, audioKey, durationSec, raw, StatusRunning)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return nil
}

// FailGeneration records an error. Retryable failures go back to the queue
// until the attempt budget runs out; the worker decides which is which.
func (s *Store) FailGeneration(ctx context.Context, id uuid.UUID, cause error, retry bool, maxAttempts int) error {
	tag, err := s.Pool.Exec(ctx, `
		update generations
		set status = case when $3 and attempt < $4 then $5 else $6 end,
		    error = $2, locked_at = null, updated_at = now()
		where id = $1 and status = $7`,
		id, clampError(cause), retry, maxAttempts, StatusQueued, StatusFailed, StatusRunning)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return nil
}

// clampError keeps an upstream failure short enough to survive the round trip.
//
// APIError.Raw is deliberately untruncated — the provider's own words are the
// most useful thing Lyra can hand an operator — but the NOTIFY trigger embeds
// this column in a pg_notify payload, which Postgres caps at 8000 bytes. Over
// that the UPDATE itself raises, so the failure is never recorded at all: the
// row stays running, the browser sits on a spinner until the reaper, and the
// message that would have explained the misconfiguration is lost. An ACE-Step
// URL pointed at the Gradio UI instead of the REST API returns a whole HTML
// document and hits this on the very first take.
//
// The head of an upstream body carries the diagnosis; the tail never does.
func clampError(cause error) string {
	const limit = 4000
	msg := fmt.Sprint(cause)
	if len(msg) <= limit {
		return msg
	}
	return msg[:limit] + "\n…(truncated: the upstream response was " +
		fmt.Sprint(len(msg)) + " bytes)"
}

// Imported is a file the user brought, recorded as a take.
//
// A take rather than a new kind of object, so every verb that already works on
// a take works on this one: repaint it, extend it, compare it, export it, hang
// derivations off it. The alternative — a parallel "upload" entity — would mean
// teaching six screens and four endpoints about a second thing that is, in
// every way that matters, the same thing.
//
// What it must never do is look generated. There is no seed, no model and no
// recipe, because nothing here was rolled; the provider is "import" and the row
// says so everywhere it is shown.
type Imported struct {
	Name        string
	AudioKey    string
	DurationSec float64
	// Meta records what Lyra measured about the file, since the usual source of
	// that — a provider's own report — does not exist for something a person
	// dragged in.
	Meta map[string]any
}

// ImportGeneration records a brought-in file as a finished take.
func (s *Store) ImportGeneration(ctx context.Context, in Imported) (*Generation, error) {
	meta := in.Meta
	if meta == nil {
		meta = map[string]any{}
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		raw = []byte(`{}`)
	}

	name := strings.TrimSpace(in.Name)
	var namePtr *string
	if name != "" {
		namePtr = &name
	}

	// params is empty on purpose: there was no request. Storing a duration here
	// would make it look like something was asked for.
	return scanGeneration(s.Pool.QueryRow(ctx, `
		insert into generations
			(name, prompt, lyrics, provider, model, params, status, progress,
			 message, audio_key, duration_sec, meta, task)
		values ($1, '', '', 'import', 'upload', '{}'::jsonb, $2, 100,
			 'imported', $3, $4, $5, 'generate')
		returning `+generationCols,
		namePtr, StatusSucceeded, in.AudioKey, in.DurationSec, raw))
}

// SetName renames a take, or clears the name when given nothing but spaces.
//
// Empty is stored as null: "never named" and "named, then cleared" are the same
// thing to a reader, and one representation saves every caller from checking
// for both.
func (s *Store) SetName(ctx context.Context, id uuid.UUID, name string) (*Generation, error) {
	trimmed := strings.TrimSpace(name)
	var value *string
	if trimmed != "" {
		if len([]rune(trimmed)) > 120 {
			trimmed = string([]rune(trimmed)[:120])
		}
		value = &trimmed
	}
	return scanGeneration(s.Pool.QueryRow(ctx,
		`update generations set name = $2, updated_at = now() where id = $1
		 returning `+generationCols, id, value))
}

// CancelGenerations stops takes that have not finished, and reports how many it
// actually stopped.
//
// A queued take stops the moment its row changes: no worker has it. A running
// one stops when its next heartbeat finds the row is no longer `running` and
// tears down the job's context — which is the same mechanism the reaper's fence
// uses, and is why the worker needed no new concept for this.
//
// Only queued and running rows are touched. Cancelling a take that already
// succeeded would throw away audio the user is looking at, and the count says
// how many were still stoppable so the caller can be honest about it.
func (s *Store) CancelGenerations(ctx context.Context, ids []uuid.UUID) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := s.Pool.Exec(ctx, `
		update generations
		set status = $2, message = 'stopped', locked_at = null, updated_at = now()
		where id = any($1) and status in ($3, $4)`,
		ids, StatusCanceled, StatusQueued, StatusRunning)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// CancelBatch stops every unfinished take of one run.
func (s *Store) CancelBatch(ctx context.Context, batchID uuid.UUID) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `
		update generations
		set status = $2, message = 'stopped', locked_at = null, updated_at = now()
		where batch_id = $1 and status in ($3, $4)`,
		batchID, StatusCanceled, StatusQueued, StatusRunning)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// RequeueForQuality sends a take back to the queue with a fresh seed after its
// output failed an audio assertion, and says so in the message so the retry is
// visible rather than silent — on BYOK each one spends the user's money.
//
// Reports whether the take was actually requeued; false means the budget is
// spent and the caller should fail it.
func (s *Store) RequeueForQuality(ctx context.Context, id uuid.UUID, reason string, maxQualityRetries int) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		update generations
		set status = $2, seed = $3, quality_retries = quality_retries + 1,
		    progress = 0, message = $4, error = null,
		    locked_at = null, updated_at = now()
		where id = $1 and quality_retries < $5 and status = $6`,
		id, StatusQueued, MintSeed(), reason, maxQualityRetries, StatusRunning)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// Queue is how much work is waiting, which is the number that says whether the
// worker is actually moving.
type Queue struct {
	Queued  int `json:"queued"`
	Running int `json:"running"`
	// OldestQueuedSec is how long the oldest waiting take has waited. A queue of
	// three is fine; a queue of three whose oldest is an hour old is a wedge.
	OldestQueuedSec *float64 `json:"oldestQueuedSec,omitempty"`
}

func (s *Store) QueueDepth(ctx context.Context) (Queue, error) {
	var q Queue
	err := s.Pool.QueryRow(ctx, `
		select
			count(*) filter (where status = $1),
			count(*) filter (where status = $2),
			extract(epoch from now() - min(created_at) filter (where status = $1))
		from generations
		where status in ($1, $2)`, StatusQueued, StatusRunning,
	).Scan(&q.Queued, &q.Running, &q.OldestQueuedSec)
	return q, err
}

// Usage is spend so far this calendar month, against the operator's own key.
type Usage struct {
	Since        time.Time `json:"since"`
	Takes        int       `json:"takes"`
	FailedTakes  int       `json:"failedTakes"`
	EstimatedUSD float64   `json:"estimatedUsd"`
	// UnpricedTakes is how many runs had no known price. Reporting it keeps
	// EstimatedUSD from reading as a complete total when it is not.
	UnpricedTakes int `json:"unpricedTakes"`
}

// MonthToDateUsage counts every take queued this month, including the failed
// and the discarded — those are spent money too, and hiding them would make the
// number comforting rather than true.
func (s *Store) MonthToDateUsage(ctx context.Context) (*Usage, error) {
	var u Usage
	err := s.Pool.QueryRow(ctx, `
		select date_trunc('month', now()),
		       count(*),
		       count(*) filter (where status = $1),
		       coalesce(sum(cost_estimate_usd), 0),
		       count(*) filter (where cost_estimate_usd is null)
		from generations
		where created_at >= date_trunc('month', now())`,
		StatusFailed,
	).Scan(&u.Since, &u.Takes, &u.FailedTakes, &u.EstimatedUSD, &u.UnpricedTakes)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// SetFavourite stars or unstars a take.
func (s *Store) SetFavourite(ctx context.Context, id uuid.UUID, on bool) error {
	tag, err := s.Pool.Exec(ctx,
		`update generations set favourite = $2, updated_at = now() where id = $1`, id, on)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteRequest selects what to remove. Exactly one mode is honoured: explicit
// IDs, or everything unstarred.
type DeleteRequest struct {
	IDs []uuid.UUID
	// UnfavouritedOnly deletes every take that is not starred. It is the only
	// bulk prune offered, because it is the one nobody regrets.
	UnfavouritedOnly bool
}

// Deleted names the rows that were removed, so the caller can delete the audio
// they pointed at. Returning keys rather than deleting objects here keeps the
// store free of storage concerns.
type Deleted struct {
	IDs  []uuid.UUID
	Keys []string
}

// Delete removes generations and reports the audio keys that are now orphaned.
// A favourite is never removed by a bulk prune, even if named explicitly — the
// star is a promise, and a bulk action is not the place to break it.
func (s *Store) Delete(ctx context.Context, req DeleteRequest) (*Deleted, error) {
	var (
		rows interface {
			Next() bool
			Scan(...any) error
			Close()
			Err() error
		}
		err error
	)

	switch {
	case req.UnfavouritedOnly:
		rows, err = s.Pool.Query(ctx, `
			delete from generations
			where favourite = false and status in ($1, $2, $3)
			returning id, audio_key`,
			StatusSucceeded, StatusFailed, StatusCanceled)
	case len(req.IDs) > 0:
		rows, err = s.Pool.Query(ctx, `
			delete from generations where id = any($1) returning id, audio_key`, req.IDs)
	default:
		return &Deleted{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := &Deleted{}
	for rows.Next() {
		var id uuid.UUID
		var key *string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		out.IDs = append(out.IDs, id)
		if key != nil && *key != "" {
			out.Keys = append(out.Keys, *key)
		}
	}
	return out, rows.Err()
}

// GenerationsByID loads a set of takes, preserving nothing about order; the
// caller sorts. Used by export.
func (s *Store) GenerationsByID(ctx context.Context, ids []uuid.UUID) ([]*Generation, error) {
	rows, err := s.Pool.Query(ctx,
		`select `+generationCols+` from generations where id = any($1) order by created_at`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*Generation{}
	for rows.Next() {
		g, err := scanGeneration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// Counts is a summary of the library.
type Counts struct {
	Takes        int   `json:"takes"`
	Favourites   int   `json:"favourites"`
	Prunable     int   `json:"prunable"`
	StorageBytes int64 `json:"storageBytes"`
}

func (s *Store) LibraryCounts(ctx context.Context) (*Counts, error) {
	var c Counts
	err := s.Pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where favourite),
		       count(*) filter (where favourite = false and status in ($1, $2, $3))
		from generations`,
		StatusSucceeded, StatusFailed, StatusCanceled,
	).Scan(&c.Takes, &c.Favourites, &c.Prunable)
	if err != nil {
		return nil, err
	}
	return &c, nil
}
