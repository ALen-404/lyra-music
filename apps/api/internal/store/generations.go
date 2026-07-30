package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrNotFound = errors.New("not found")

// Generation status values. These mirror the CHECK constraint in 0001_init.sql.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCanceled  = "canceled"
)

type Generation struct {
	ID          uuid.UUID       `json:"id"`
	ProjectID   *uuid.UUID      `json:"projectId,omitempty"`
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
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

const generationCols = `id, project_id, prompt, lyrics, provider, model, params,
	status, progress, message, error, audio_key, duration_sec, attempt,
	created_at, updated_at`

func scanGeneration(row pgx.Row) (*Generation, error) {
	var g Generation
	err := row.Scan(&g.ID, &g.ProjectID, &g.Prompt, &g.Lyrics, &g.Provider, &g.Model,
		&g.Params, &g.Status, &g.Progress, &g.Message, &g.Error, &g.AudioKey,
		&g.DurationSec, &g.Attempt, &g.CreatedAt, &g.UpdatedAt)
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
}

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

	return scanGeneration(s.Pool.QueryRow(ctx, `
		insert into generations (project_id, prompt, lyrics, provider, model, params)
		values ($1, $2, $3, $4, $5, $6)
		returning `+generationCols,
		in.ProjectID, in.Prompt, in.Lyrics, in.Provider, in.Model, raw))
}

func (s *Store) GetGeneration(ctx context.Context, id uuid.UUID) (*Generation, error) {
	return scanGeneration(s.Pool.QueryRow(ctx,
		`select `+generationCols+` from generations where id = $1`, id))
}

func (s *Store) ListGenerations(ctx context.Context, limit int) ([]*Generation, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx,
		`select `+generationCols+` from generations order by created_at desc limit $1`, limit)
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

// ReapStale recovers generations whose worker died mid-run: anything still
// "running" past the lease goes back to the queue, or to failed once it has
// burned through its attempts. Returns how many rows it touched.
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

func (s *Store) SucceedGeneration(ctx context.Context, id uuid.UUID, audioKey string, durationSec float64) error {
	_, err := s.Pool.Exec(ctx, `
		update generations
		set status = $2, progress = 100, message = 'done', error = null,
		    audio_key = $3, duration_sec = $4, locked_at = null, updated_at = now()
		where id = $1`, id, StatusSucceeded, audioKey, durationSec)
	return err
}

// FailGeneration records an error. Retryable failures go back to the queue
// until the attempt budget runs out; the worker decides which is which.
func (s *Store) FailGeneration(ctx context.Context, id uuid.UUID, cause error, retry bool, maxAttempts int) error {
	_, err := s.Pool.Exec(ctx, `
		update generations
		set status = case when $3 and attempt < $4 then $5 else $6 end,
		    error = $2, locked_at = null, updated_at = now()
		where id = $1`,
		id, fmt.Sprint(cause), retry, maxAttempts, StatusQueued, StatusFailed)
	return err
}
