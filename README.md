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

Three containers: Postgres, the Go control plane, and the Next.js frontend. Audio
goes to a volume on disk. No Redis, no Python, no object store, no GPU.

Outgrown a single disk? `LYRA_STORAGE=s3` points at AWS, R2, B2, or your own
bucket, and `docker compose --profile s3 up` starts a local MinIO if you want one.

> **Port conflicts.** If something already listens on 5432, 8080, or 3000, set
> `POSTGRES_PORT`, `LYRA_API_PORT`, or `LYRA_WEB_PORT` in `.env`. Be aware that a
> native service on `127.0.0.1` silently shadows the container: macOS resolves
> `localhost` to `::1` before Docker's bind, and the resulting errors look like
> application bugs rather than a port clash.

> **Private by default.** Every port binds to `127.0.0.1`, so this is reachable
> only from the machine it runs on. To open it up you must set both
> `LYRA_BIND=0.0.0.0` and `LYRA_ACCESS_PASSWORD` — the API refuses to start
> exposed without a password, because it holds a token that bills you per
> request. See [SECURITY.md](SECURITY.md).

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
docker compose up -d postgres
```

```bash
cd apps/api && DATABASE_URL='postgres://lyra:lyra@127.0.0.1:5432/lyra?sslmode=disable' \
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
| `GET` `POST` | `/api/session` | Whether a password is required; exchange one for a cookie |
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

There is also a CLI, for what a browser is bad at:

```bash
go build -o lyra ./apps/api/cmd/lyra
```

```bash
lyra generate -p "warm analog pad, slow filter swell" -n 4 -wait
```

It composes with the shell — `lyra list -n 100 | jq -r '.[].id' | lyra export -o keep.zip`.
Full route reference in [docs/openapi.yaml](docs/openapi.yaml).

## Model licensing — read this before you ship anything

Lyra is Apache-2.0. **The models it calls are not, and their terms differ sharply.**
MusicGen's weights are CC-BY-NC (non-commercial). Stable Audio Open carries its own
usage restrictions. ACE-Step is MIT. Whatever you generate is governed by the
license of the model that generated it plus your provider's terms — verify both
against the current upstream text before commercial use. Nothing here is legal advice.

Replicate model slugs and input schemas also drift. The built-in catalog in
[`replicate.go`](apps/api/internal/provider/replicate.go) is a starting point; pin
versions with `LYRA_REPLICATE_MODELS` when you care about reproducibility.

## Documentation

| | |
| --- | --- |
| [Architecture](docs/architecture.md) | How it fits together, the lifecycle of one generation, and a symptom-to-cause table |
| [Decision records](docs/adr/) | Why it is built this way — Go over Python, Postgres as the queue, proxying audio, who we build for |
| [Writing a provider](docs/providers.md) | The extension point: four methods and a worked example |
| [Roadmap](docs/roadmap.md) | What is next, **what we cut and on what evidence**, and the open questions |
| [API reference](docs/openapi.yaml) | Every route, as OpenAPI. Unstable by design — read the note at the top |
| [Security](SECURITY.md) | Threat model, and how access control works |
| [Contributing](CONTRIBUTING.md) | Setup, checks, conventions |

## Roadmap

The short version: v0.2 finishes the *record* of a generation rather than adding
surface. Lyra sits at the only layer that knows the full recipe, which take came
from which, and what the run actually cost — and that is exactly what the rest of
the field discards. ACE-Step's API already returns the seed it used, the prompt
its planner rewrote, and the tempo and key it detected, on every call. No
frontend in the ecosystem stores any of it.

The full plan, the cut list with reasoning, and the unresolved questions are in
[docs/roadmap.md](docs/roadmap.md). The cut list is the more useful half.

## Contributing

Adding a model backend is the best-isolated contribution: implement four methods,
register the type, and the queue, progress stream, storage, and UI pick it up
unchanged. See [docs/providers.md](docs/providers.md), then
[CONTRIBUTING.md](CONTRIBUTING.md).

You do not need an API key to develop — the bundled offline provider makes the
whole pipeline work for free.

## License

[Apache-2.0](LICENSE). Chosen over MIT for the explicit patent grant, which matters
more than usual in this space.
