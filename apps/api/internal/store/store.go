// Package store owns the Postgres schema, its migrations, and every query.
// Postgres does triple duty here: relational store, job queue (FOR UPDATE SKIP
// LOCKED), and pub/sub for progress (LISTEN/NOTIFY). That is what keeps the
// self-host footprint at two services instead of four.
package store

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type Store struct {
	Pool *pgxpool.Pool
	// Log is optional and used only by Migrate, so a slow upgrade narrates
	// itself instead of looking like a hung boot.
	Log *slog.Logger
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &Store{Pool: pool}, nil
}

func (s *Store) Close() { s.Pool.Close() }

// SetLogger lets Migrate narrate itself. Optional: the store is otherwise silent
// and every caller of it reports its own errors.
func (s *Store) SetLogger(l *slog.Logger) { s.Log = l }

// migrationLockID is arbitrary. Any two processes agreeing on the same number
// serialise against each other, which is the whole requirement.
const migrationLockID int64 = 8_675_309

// Migrate applies any embedded migration that has not run yet. Each file runs
// inside a transaction together with its bookkeeping row, so a failure part way
// through leaves nothing half-applied.
func (s *Store) Migrate(ctx context.Context) error {
	// One process at a time. The check-then-apply below is not atomic and the
	// migrations are not idempotent, so two API replicas starting together —
	// `--scale api=2`, a rolling restart, or an api+worker split, since both
	// roles call this — both saw "not applied", both opened a transaction, and
	// the loser exited with a duplicate-relation error into a restart loop.
	//
	// Everything below runs on this one connection rather than on the pool. An
	// advisory lock belongs to a session, so waiters hold a pool connection
	// each while they block; going back to the pool for the actual work means
	// the winner can find every connection taken by the waiters and deadlock
	// against them. Holding one connection start to finish cannot.
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for migrations: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `select pg_advisory_lock($1)`, migrationLockID); err != nil {
		return fmt.Errorf("take migration lock: %w", err)
	}
	defer func() {
		// Best effort: the lock is released with the session regardless.
		_, _ = conn.Exec(context.WithoutCancel(ctx), `select pg_advisory_unlock($1)`, migrationLockID)
	}()

	_, err = conn.Exec(ctx, `
		create table if not exists schema_migrations (
			version    text primary key,
			applied_at timestamptz not null default now()
		)`)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var exists bool
		err := conn.QueryRow(ctx,
			`select exists(select 1 from schema_migrations where version = $1)`, name,
		).Scan(&exists)
		if err != nil {
			return err
		}
		if exists {
			continue
		}

		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		// Logged before, not after: a migration that takes four minutes should
		// look like work in progress rather than a hung boot.
		if s.Log != nil {
			s.Log.Info("applying migration", "name", name)
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx,
			`insert into schema_migrations (version) values ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}
