# Contributing

Issues and pull requests are welcome. This page covers what you need to run the
project and the few conventions worth knowing before you write code.

## What you need

Go 1.26+, Node 22+, pnpm 10+, Docker. No Python toolchain — see
[ADR 0001](docs/adr/0001-go-control-plane.md).

## Running it

Infrastructure in Docker, apps on the host:

```bash
docker compose up -d postgres
```

```bash
cd apps/api && DATABASE_URL='postgres://lyra:lyra@127.0.0.1:55432/lyra?sslmode=disable' \
  go run ./cmd/lyra-api
```

Storage defaults to the filesystem, so there is nothing else to run. This used
to start MinIO and pass three S3 credentials without setting `LYRA_STORAGE=s3`,
so they were read into the config and then ignored — and audio went to
`./data/audio` while the contributor believed they were debugging a bucket.

```bash
pnpm install && pnpm dev
```

Migrations run automatically at API startup; there is no separate migrate step.

**You do not need an API key to develop.** The bundled `mock` provider
synthesises audio locally, so the queue, progress stream, storage path, and
player all work offline and for free.

**Use `127.0.0.1`, not `localhost`.** macOS resolves `localhost` to `::1` before
Docker's wildcard bind, so a native service on your machine can silently shadow
the container and produce errors that look like application bugs.

Postgres is published on **55432**, not 5432, so it does not collide with one you
already run. Override `POSTGRES_PORT`, `LYRA_API_PORT` or `LYRA_WEB_PORT` if you
need different ones.

## Before you open a pull request

```bash
cd apps/api && go vet ./... && go build ./...
```

```bash
pnpm --filter @lyra/web typecheck && pnpm --filter @lyra/web build
```

If you changed `docker-compose.yml`:

```bash
docker compose config -q
```

## Conventions

**Comments explain why, not what.** The code says what it does. A comment earns
its place by recording a constraint, a rejected alternative, or a trap — the sort
of thing the next person would otherwise rediscover with a debugger.

**Decisions go in an ADR.** If a change commits the project to an approach that
would be expensive to reverse, add a record in [`docs/adr/`](docs/adr/). Short is
fine. When you reverse an earlier decision, add a new record and mark the old one
superseded rather than editing it — the reasoning that turned out to be wrong is
usually the more instructive half.

**Never swallow an upstream error.** Wrap it with context and pass its own text
along. Lyra's users can read a stack trace; the failure mode we are avoiding is
the one where a tool replaces real diagnostics with "Generation failed. Please
try again."

**Do not claim what the code does not do.** If a comment or a doc describes
behaviour that is planned rather than present, say so explicitly. We have shipped
a comment promising an escape hatch that was never wired up, and it cost more
than an honest `TODO` would have.

## Where to start

**Adding a model backend** is the most useful contribution and the best-isolated
one: implement four methods and register the type. Everything else — the queue,
progress, storage, the UI — picks it up unchanged. See
[docs/providers.md](docs/providers.md).

**Adding a preset** is a JSON file in `presets/`, no Go required.

For anything larger, [docs/roadmap.md](docs/roadmap.md) lists what is planned,
what was cut and why, and the open questions. The cut list is worth reading
first: several proposals were rejected on evidence, and re-proposing one is more
persuasive with an argument against the recorded reasoning.

## Orientation

- [docs/architecture.md](docs/architecture.md) — how the system fits together,
  and a table of symptoms to causes
- [docs/adr/](docs/adr/) — why it is built this way
- [docs/providers.md](docs/providers.md) — the extension point
- [SECURITY.md](SECURITY.md) — the threat model, and a known weakness in the
  default configuration

## Licence

Contributions are made under [Apache-2.0](LICENSE), the project's licence.
