# 0002. Postgres is the store, the queue, and the pub/sub bus

- **Status:** Accepted
- **Date:** 2026-07-30

## Context

Generation is a long task — tens of seconds to several minutes. That rules out
doing the work inside the request, and it means the browser needs a live
progress channel. The obvious shape is a job queue plus a message bus, which in
most stacks means adding Redis.

Two things argued against it.

The first is that Lyra has exactly one job type. A broker earns its keep when
there are many job types with different retry policies, priorities, and
concurrency limits. With one, it is infrastructure that every self-hoster
installs, runs, monitors, and backs up in exchange for a feature we are not
using.

The second is cross-language. An early sketch used BullMQ, which is Node-only —
unreadable from a Go worker. Any queue we picked had to be one both halves of
the system could speak, which in practice meant the database we already had.

## Decision

Postgres does three jobs.

**Relational store.** Projects, tracks, clips, generations.

**Job queue.** Workers claim the oldest queued row with `FOR UPDATE SKIP
LOCKED`, so concurrent workers step over each other's in-flight claims instead
of blocking. Queue bookkeeping (`status`, `attempt`, `locked_at`) lives on the
`generations` row rather than a separate jobs table, which keeps the claim a
single statement. A reaper recovers rows whose worker died mid-run, using a
lease and an attempt budget. The whole thing is roughly eighty lines in
[`internal/worker`](../../apps/api/internal/worker/worker.go).

**Progress pub/sub.** A trigger turns every status or progress write into
`pg_notify`. One process-wide listener holds a single connection on that channel
and fans out to in-memory subscribers, so a hundred open browser tabs cost one
Postgres connection rather than a hundred.

## Consequences

- Self-hosting needs two stateful services, not four. Combined with
  [0006](0006-filesystem-default-storage.md) it becomes one.
- The queue is short enough to read in a sitting, which matters more for a
  project seeking contributors than the feature set of a real queue library.
- Progress delivery is best-effort by design: a subscriber whose buffer is full
  is skipped rather than allowed to block the listener. Clients converge because
  the SSE handler re-reads the row when it attaches.
- If Lyra grows several job types with genuinely different retry semantics, this
  is the piece to replace. `internal/worker` is deliberately the only place that
  knows how claiming works, so that swap stays local.
- Very high job throughput would eventually make polling-based claiming a poor
  fit. We are nowhere near that, and saying so now is cheaper than pretending
  otherwise later.
