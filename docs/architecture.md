# Architecture

How Lyra fits together, and where to look when something is wrong. The reasoning
behind each choice lives in the [decision records](adr/); this page is the map.

## The shape

```
browser ─────────── SSE progress ───────────────┐
   │                                            │
   │ REST                                       │
   ▼                                            │
Go control plane · apps/api ────────────────────┘
   ├── Postgres ─── relational store + job queue + pub/sub
   ├── Object store ─ generated audio (filesystem by default, S3 when a single disk is not enough)
   └── Provider registry
         ├── replicate  — hosted, bring your own key
         ├── mock       — offline synthesis, no key, for first run and tests
         └── acestep    — local inference over its REST server
```

The browser talks to the Go API directly rather than proxying through Next.js.
One hop fewer, and no framework sitting between the client and an SSE stream
deciding when to flush.

## Request lifecycle

Following one generation from click to playback touches nearly every component:

1. **`POST /api/generations`** validates the request and resolves the provider
   and model *now*, so a typo fails immediately with a useful message instead of
   surfacing as a dead job a minute later. It inserts a row with status `queued`
   and returns `202` — [`httpapi/api.go`](../apps/api/internal/httpapi/api.go).

2. **The insert fires a trigger** that publishes the row over `pg_notify` on the
   `lyra_generation` channel — [`0001_init.sql`](../apps/api/internal/store/migrations/0001_init.sql).

3. **A worker claims it** with `UPDATE ... WHERE id = (SELECT ... FOR UPDATE SKIP
   LOCKED LIMIT 1)`, which hands the row to exactly one worker without blocking
   the others — [`store/generations.go`](../apps/api/internal/store/generations.go).

4. **The provider generates.** Progress callbacks become throttled `UPDATE`s,
   each firing the trigger again — [`worker/worker.go`](../apps/api/internal/worker/worker.go).

5. **A single process-wide listener** holds one Postgres connection on the notify
   channel and fans out to in-memory subscribers, so N connected tabs cost one
   connection — [`events/hub.go`](../apps/api/internal/events/hub.go).

6. **The SSE handler** subscribes *before* reading the row, then sends a
   snapshot. The other order has a gap: an update landing between the read and
   the subscribe would be lost, and a generation that finished in that window
   would hang the client forever — [`httpapi/sse.go`](../apps/api/internal/httpapi/sse.go).

7. **Audio is stored** under `generations/{id}.{ext}` — on disk by default, in a
   bucket when `LYRA_STORAGE=s3` — and the row flips to `succeeded`.

8. **The browser fetches** `GET /api/generations/{id}/audio`, which streams from
   object storage through the API — see [ADR 0003](adr/0003-proxy-audio-not-presigned-urls.md)
   for why it is not a presigned URL.

## Failure handling

- **Retryable vs not.** A missing provider or absent API key will not fix itself,
  so those fail permanently. Everything else retries against an attempt budget.
- **Orphaned jobs.** A running generation renews its lease every twenty seconds.
  A reaper ticks once a minute and returns anything that has stopped renewing for
  three minutes to the queue, or fails it once attempts are exhausted. The
  heartbeat is what makes that assumption true: before it existed the lease was
  stamped once at claim, so any generation slower than the lease was requeued
  mid-run and paid for twice.
- **A worker that loses its lease cannot write.** The terminal writes carry
  `and status = 'running'`, so a reaped attempt that finishes anyway discards its
  audio rather than overwriting the attempt that replaced it. Cancelling a take
  uses the same fence.
- **Shutdown is not failure.** When the process is stopping, an interrupted
  generation is left `running` rather than marked failed, so the reaper hands it
  to whoever comes back up.
- **Bucket creation retries.** MinIO reports healthy before its IAM subsystem
  accepts calls, so a first-ever `docker compose up` would otherwise kill the API
  on a start-up race.

## Data model

```
Project ─┬─ bpm, key, duration
         └─ Track[] ─┬─ name, volume, pan, muted, soloed
                     └─ Clip[] ── startSec, offsetSec, durationSec, audioUrl, generationId

Generation ── prompt, lyrics, provider, model, params, status, progress, error,
              audioKey, durationSec, attempt, lockedAt
```

A **clip references audio rather than owning it**. One generation can sit on a
timeline many times with different trims. That indirection is one column now and
a migration plus an editor rewrite later.

Note that `projects`, `tracks`, and `clips` exist in the schema but no current
feature touches them — the timeline was demoted from the entry point by
[ADR 0005](adr/0005-target-user.md). Carrying the schema is free; letting code
accrete around it is not.

## Frontend

Next.js 15 App Router, TypeScript, Tailwind v4.

Seven routes, all of them real URLs rather than tabs in one page:

| Route | What it is |
| --- | --- |
| `/connect` | First run only: where the music comes from. Shown once, to a browser that has never chosen and an instance with nothing but the mock configured. |
| `/` | Create. One prompt, one press. |
| `/sessions/[id]` | One press of Generate: the takes, beside the recipe that produced them and whatever the provider reported. |
| `/takes/[id]` | One take: what it sounds like, what was asked, what the model said it did, and what has been rolled from it. |
| `/library` | Everything, searchable by prompt **or seed**, filterable down to roots and leaves. |
| `/history` | The archive as the forest it already is. |
| `/settings` | What is configured, and whether the credentials actually work. |

`/runs/[id]` and `/lineage` were the addresses of the last two for the product's
whole life, so both still resolve and redirect. The words on the screen are the
listener's — session, history — while the API keeps every field name it has
published; a client that renames `provider` to `engine` on the wire breaks every
script anyone wrote, and a client that renames it on screen breaks nothing.

They are routes and not view state for one reason that matters: the root layout
persists across client-side navigation, so the audio element is never
unmounted. Playback survives moving around, and every screen is still a link
you can send someone.

The pieces worth knowing:

- [`lib/api.ts`](../apps/web/src/lib/api.ts) — the typed client. Its types mirror
  the Go structs by hand; there is no generated contract yet, so changing one
  side means changing the other.
- [`lib/store.tsx`](../apps/web/src/lib/store.tsx) — one fetch of the library,
  shared by every route, mounted in the root layout. It also owns the SSE
  streams: at most three, opened here rather than in the row that shows it, so a
  take finishes whether or not anything is currently rendering it. Three because
  the browser allows six connections per origin and a stream holds one for the
  whole generation; a slower poll covers everything else, and is what makes the
  UI recover from a restarted API rather than sitting on "queued" forever.
- [`lib/player.tsx`](../apps/web/src/lib/player.tsx) — the single audio element.
  It lives above the router outlet, which is why playback survives navigating
  between Create, a run, a take and the library.
- [`lib/signature.ts`](../apps/web/src/lib/signature.ts) — a take's signature
  mark, drawn from its seed. Deterministic on purpose: the same seed must give
  the same mark, because the mark is a picture of the recipe rather than
  decoration. Cached per (seed, size) as a data URI, so a library of hundreds
  puts no canvases in the document.
- [`components/shell/`](../apps/web/src/components/shell) — the rail, the
  transport, and the command palette. Rendered once in the root layout and
  never remounted.
- [`components/Waveform.tsx`](../apps/web/src/components/Waveform.tsx) —
  wavesurfer.js, imported dynamically inside the effect because it touches the
  DOM and `AudioContext` on construction. A static import breaks the server
  render. It renders into a **shadow root**, so `document.querySelector('canvas')`
  finds nothing — worth knowing before debugging a "missing" waveform.

## Configuration

Every knob is an environment variable, read once at boot in
[`internal/config`](../apps/api/internal/config/config.go). Two deserve special
mention:

- **`LYRA_ROLE`** — `all`, `api`, or `worker`. One binary, so a single-box
  self-host runs one container and a scaled deployment runs the same image twice
  with different values.
- **`LYRA_API_URL`** — the URL the *browser* uses to reach the API, not the
  Compose-internal hostname. Read per request by the root layout and injected
  into the page, so changing it needs a restart rather than a rebuild.
- **`LYRA_BIND` / `LYRA_ACCESS_PASSWORD`** — exposure is opt-in and the API
  enforces it. See [SECURITY.md](../SECURITY.md).

## Where to look when it breaks

| Symptom | Look at |
| --- | --- |
| Generation stuck in `queued` | Is a worker running? `LYRA_ROLE` must be `all` or `worker` |
| Generation stuck in `running` | Worker died; the reaper recovers it within a minute plus the lease |
| Progress bar never moves | The notify listener — check for "notify listener dropped" in logs |
| Audio 404s after success | Object store credentials, or a bucket that was recreated under the API |
| API cannot reach Postgres | Port conflicts. Prefer `127.0.0.1` over `localhost`: macOS resolves `localhost` to `::1` first, so a native service can shadow the container |
| API refuses to start | Read the message: it is either an off-loopback bind with no password, or a credential still set to the `.env.example` literal |
| Everything returns 401 | `LYRA_ACCESS_PASSWORD` is set; the browser needs to log in, scripts need `Authorization: Bearer` |
| Waveform appears blank | It is probably rendering — wavesurfer draws inside a shadow root |
