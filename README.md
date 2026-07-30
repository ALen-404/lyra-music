# Lyra

Self-hosted AI music generation. Bring your own model provider, keep every take.

Lyra is not another model. It is the **workstation and orchestration layer** around
whatever model you want to use — hosted APIs today, local inference later — with a
clean REST API, real job handling, and your audio in your own bucket.

> The repository is `lyra-music` to keep it distinct from
> [google/lyra](https://github.com/google/lyra), an unrelated speech codec. The
> project itself is just **Lyra**.

> **Status: v0.1.** Prompt → generate → waveform playback → download → history.
> The multi-track timeline that makes this a workstation lands in v0.2; the data
> model for it is already in the schema. See [Roadmap](#roadmap).

## Why this exists

Closed products already win on raw generation quality, and they will keep winning —
they have the compute and the data. What they do not give you:

- **Your keys, your storage.** Nothing round-trips through a service you do not run.
- **Model portability.** One interface over many backends. When a better model ships,
  you add a provider, not a rewrite.
- **Editing, not slot-machine pulls.** Regenerating until you get lucky is not a
  workflow. Trimming, layering, and re-rolling a section is.
- **An API you can build on.**

## Quickstart

```bash
cp .env.example .env
docker compose up --build
```

Open <http://localhost:3000> and hit **Generate**. It works with **no API key at
all** — the bundled `mock` provider synthesises a chord locally, so you can see
the whole pipeline (queue, live progress, waveform, download) before deciding
whether to spend anything.

For real music, put a [Replicate token](https://replicate.com/account/api-tokens)
in `.env` and restart. Generation is billed to *your* provider account; Lyra
never proxies credentials or takes a cut.

Four containers: Postgres, MinIO, the Go control plane, and the Next.js frontend.
No Redis, no Python, no GPU.

> **Port conflicts.** If you already run Postgres or MinIO locally, set
> `POSTGRES_PORT` / `MINIO_PORT` in `.env`. A native MinIO on `127.0.0.1:9000` is
> especially nasty: macOS resolves `localhost` to `::1` before Docker's wildcard
> bind, so the container gets silently shadowed and every S3 call fails with a
> confusing IAM error.

## Architecture

```
browser ──── SSE progress ──────────────┐
   │                                    │
   │ REST                               │
   ▼                                    │
Go control plane (apps/api) ────────────┘
   ├── Postgres ── relational store + job queue + pub/sub
   ├── MinIO/S3 ── generated audio
   └── provider registry
         ├── replicate     (v0.1, BYOK)
         ├── mock          (offline, no key — demo and tests)
         └── local sidecar (v0.3, optional, Python + GPU)
```

**Postgres does three jobs.** Relational store, job queue (`FOR UPDATE SKIP LOCKED`),
and progress pub/sub (`LISTEN`/`NOTIFY`). One job type does not justify a queue
broker, and this keeps the self-host footprint at two stateful services instead of
four. If Lyra grows several job types with different retry policies,
[`internal/worker`](apps/api/internal/worker/worker.go) is the piece to swap.

**Go for the control plane, Python only where it earns its place.** v0.1 and v0.2 do
pure I/O orchestration — call an API, poll, download, upload, notify — with no ML
code at all. A distroless Go image is tens of megabytes; a Torch image is gigabytes.
Local inference arrives in v0.3 as an *optional* Python sidecar behind its own
Compose profile, so anyone using hosted models never pulls it.

**Providers are the core abstraction.** Implement four methods in
[`internal/provider`](apps/api/internal/provider/provider.go) and register it. Nothing
else in the codebase changes.

## Local development

Infrastructure in Docker, apps on the host:

```bash
docker compose up -d postgres minio
```

```bash
cd apps/api && DATABASE_URL='postgres://lyra:lyra@127.0.0.1:5432/lyra?sslmode=disable' \
  S3_ENDPOINT=127.0.0.1:9000 S3_ACCESS_KEY=lyraminio S3_SECRET_KEY=lyraminio \
  REPLICATE_API_TOKEN=... go run ./cmd/lyra-api
```

Prefer `127.0.0.1` over `localhost` in these URLs — see the port-conflict note above.

```bash
pnpm install && pnpm dev
```

Migrations run automatically on API startup — there is no separate migrate step.

## API

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/health` | Liveness plus a database ping |
| `GET` | `/api/providers` | Configured providers and their models |
| `POST` | `/api/generations` | Queue a generation |
| `GET` | `/api/generations` | History |
| `GET` | `/api/generations/{id}` | One generation |
| `GET` | `/api/generations/{id}/events` | SSE progress stream |
| `GET` | `/api/generations/{id}/audio` | Audio bytes |

```bash
curl -X POST localhost:8080/api/generations \
  -H 'content-type: application/json' \
  -d '{"prompt":"dreamy lo-fi, warm rhodes, 80bpm","provider":"replicate","model":"musicgen","durationSec":15}'
```

Swap `"provider":"mock","model":"sine"` to exercise the pipeline without a key.

## Model licensing — read this before you ship anything

Lyra is Apache-2.0. **The models it calls are not, and their terms differ sharply.**
MusicGen's weights are CC-BY-NC (non-commercial). Stable Audio Open carries its own
usage restrictions. ACE-Step is Apache-2.0. Whatever you generate is governed by the
license of the model that generated it plus your provider's terms — verify both
against the current upstream text before commercial use. Nothing here is legal advice.

Replicate model slugs and input schemas also drift. The built-in catalog in
[`replicate.go`](apps/api/internal/provider/replicate.go) is a starting point; pin
versions with `LYRA_REPLICATE_MODELS` when you care about reproducibility.

## Roadmap

| | Scope |
| --- | --- |
| **v0.1** | Provider abstraction, Replicate, single-track generate/play/download, one-command self-host |
| **v0.2** | Multi-track timeline: drag, trim, per-track mixing, `OfflineAudioContext` bounce to WAV. The `projects`/`tracks`/`clips` tables are already in the schema and wait on this. |
| **v0.3** | Continuation and section inpainting; optional local ACE-Step sidecar |

## Contributing

Issues and PRs welcome. Go code should pass `go vet ./...`; web code should pass
`pnpm typecheck`.

## License

[Apache-2.0](LICENSE). Chosen over MIT for the explicit patent grant, which matters
more than usual in this space.
