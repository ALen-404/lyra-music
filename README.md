# Lyra

Self-hosted AI music generation. Your keys, your storage, your takes.

Lyra is not a model. It is the layer around whatever model you want to use —
hosted APIs, a local GPU, or both in the same project — that **remembers what
actually happened**: the seed, the recipe, which take came from which, what the
run cost, and what the model reported back about its own output.

That last part is the whole idea. ACE-Step tells you the seed it used, the prompt
its planner rewrote, and the tempo and key it detected, on every single call.
Roughly forty frontends exist for it and none of them write any of that down.

![Lyra: navigation and running totals on the left, the composer on the right — presets, a pre-filled prompt, model, length, take count, and the cost stated before you click](docs/media/first-screen.png)

> The repository is `lyra-music` to keep it distinct from
> [google/lyra](https://github.com/google/lyra), an unrelated speech codec. The
> project itself is just **Lyra**.

## Quickstart

```bash
cp .env.example .env
docker compose up --build
```

Open <http://localhost:3000> and press **Generate**.

It works with **no API key and no GPU**. The bundled offline provider
synthesises a chord locally, so the whole pipeline — queue, live progress,
waveform, takes, export — runs before you decide whether to spend anything. It
is not music; it is proof the thing works.

For music, put a [Replicate token](https://replicate.com/account/api-tokens) in
`.env` and restart, or point `LYRA_ACESTEP_URL` at a local
[ACE-Step 1.5](https://github.com/ace-step/ACE-Step-1.5) server. Generation is
billed to *your* account; Lyra never proxies credentials or takes a cut.

Three containers: Postgres, the Go control plane, the Next.js frontend. Audio
goes to a volume on disk. No Redis, no Python, no object store, no GPU required.

> **Private by default.** Every port binds to `127.0.0.1`, so this is reachable
> only from the machine it runs on. To open it up you must set **both**
> `LYRA_BIND=0.0.0.0` and `LYRA_ACCESS_PASSWORD` — the API refuses to start
> exposed without a password, because it holds a token that bills you per
> request. `LYRA_BIND` opens the API and the web UI only; Postgres stays on
> loopback whatever it says. See [SECURITY.md](SECURITY.md).

> **Ports.** Postgres publishes on **55432**, not 5432, so it cannot collide
> with one you already run. If 8080 or 3000 are taken, set `LYRA_API_PORT` or
> `LYRA_WEB_PORT` — the browser follows `LYRA_API_PORT` on its own, so there is
> only one number to change. Watch for the reverse case too: a native service bound to
> `127.0.0.1` silently *shadows* the container, because macOS resolves
> `localhost` to `::1` before Docker's bind, and the errors look like
> application bugs rather than a port clash.

## What it does

**Several takes, grouped and comparable.** One recipe, several seeds, under the
prompt that produced them. Two verbs that promise only what they deliver: *Roll
again* (same recipe, new seed) and *Start from this* (the recipe back in the
form, change one field — and the new take records where it came from, so the
change is visible in the lineage rather than looking like it appeared from
nowhere).

**A recipe you can read and re-run.** Every take carries its seed, its full
input, and what the provider reported — including the prompt an LM rewrote
behind your back. Copy it, export it, run it again.

**Verbs that act on a take** — make it longer, redo a part, same song new style
— shown only for models that can actually do them. A button that cannot work is
worse than an absent one.

**Musical vocabulary as output, not homework.** Tempo, key and time signature
appear as glossed chips on a take you already chose to listen to, with one
button to ask for the same values next time. You never have to know what 120 BPM
means to use this.

**The truth about failures.** The provider's own error text, untruncated, next
to one actionable sentence and a button that copies a ready-made bug report.
Audio is checked before a take is called successful — empty, silent, or badly
truncated output is caught and rolled again once, visibly, because on your own
key a silent retry spends your money.

**The truth about cost.** What a batch will cost, before you click. What the
month has cost, counting the failures.

**Export without conditions.** A ZIP of audio plus a JSON sidecar with the full
recipe. No tier, no cap, no watermark. Every market leader moved backwards on
ownership within a year; this is the part that must never acquire a condition.

## Architecture

```
browser ──── SSE progress ──────────────┐
   │                                    │
   │ REST                               │
   ▼                                    │
Go control plane · apps/api ────────────┘
   ├── Postgres ── relational store + job queue + pub/sub
   ├── Storage ─── filesystem by default, any S3 bucket optionally
   └── Provider registry
         ├── acestep    local, free, reports what it did
         ├── replicate  hosted, bring your own key
         └── mock       offline, no key — first run and CI
```

**Postgres does three jobs**: relational store, job queue (`FOR UPDATE SKIP
LOCKED`), and progress pub/sub (`LISTEN`/`NOTIFY`). One job type does not justify
a broker, and this keeps the default self-host at one stateful service.

**Go for the control plane.** The work is I/O orchestration — call an API, poll,
download, store, notify — with no ML code in the process. A distroless Go image
is tens of megabytes. Local inference is not a Python sidecar here: ACE-Step
ships its own REST server, so a local model is just a provider that speaks HTTP.

**Providers are the extension point.** Four methods and a registration; nothing
else changes. See [docs/providers.md](docs/providers.md).

The reasoning behind each of these is recorded in
[docs/adr/](docs/adr/) — including the ones we reversed.

## Backup and restore

Everything you own lives in two Docker volumes, and **they are only valid as a
matched pair**:

- `lyra_pgdata` — the record. Seeds, prompts, lineage, what each run cost, and
  whatever the provider reported back.
- `lyra_audio` — the takes themselves.

Restore only the database and every row still says `succeeded` while every play
and download returns 404: a catalogue of nothing, with no way to tell which
takes lost their audio. Restore only the audio and you have WAV files under
opaque UUID names with the recipe — the entire point — gone.

```bash
docker compose exec -T postgres pg_dump -U lyra lyra | gzip > lyra-db.sql.gz
docker run --rm -v lyra_audio:/data -v "$PWD:/out" alpine   tar czf /out/lyra-audio.tar.gz -C /data .
```

To restore, bring the stack up once so the volumes exist, then:

```bash
gunzip -c lyra-db.sql.gz | docker compose exec -T postgres psql -U lyra lyra
docker run --rm -v lyra_audio:/data -v "$PWD:/in" alpine   tar xzf /in/lyra-audio.tar.gz -C /data
```

`lyra doctor` reports takes whose audio is missing from storage, which is how
you find out a restore was half a restore.

## Upgrading

```bash
docker compose pull && docker compose up -d
```

Migrations run automatically at boot and are logged as they apply. Set
`LYRA_VERSION` in `.env` to pin a release, which is also how you go back:

```bash
LYRA_VERSION=v0.3.0 docker compose up -d
```

[CHANGELOG.md](CHANGELOG.md) says what changed and, more usefully, which bugs
you are currently living with. **Back up first** — a migration is not
reversible.

## Local development

Infrastructure in Docker, apps on the host:

```bash
docker compose up -d postgres
```

```bash
cd apps/api && DATABASE_URL='postgres://lyra:lyra@127.0.0.1:55432/lyra?sslmode=disable' go run ./cmd/lyra-api
```

```bash
pnpm install && pnpm dev
```

Migrations run automatically at startup; there is no separate migrate step. You
do not need an API key to develop — the offline provider makes the whole
pipeline work for free. Prefer `127.0.0.1` over `localhost` in these URLs.

## API and CLI

Every route is documented in [docs/openapi.yaml](docs/openapi.yaml). It is
`/api`, not `/api/v1`, and deliberately unstable — the composition format is
still moving.

```bash
curl -X POST localhost:8080/api/generations \
  -H 'content-type: application/json' \
  -d '{"prompt":"dreamy lo-fi, warm rhodes, 80bpm","provider":"mock","model":"sine","durationSec":15,"count":4}'
```

There is also a CLI, for what a browser is bad at:

```bash
go build -o lyra ./apps/api/cmd/lyra
```

```bash
lyra generate -p "warm analog pad, slow filter swell" -n 4 -wait
```

It composes with the shell:
`lyra list -n 100 | jq -r '.[].id' | lyra export -o keep.zip`.

## Model licensing — read this before you ship anything

Lyra is Apache-2.0. **The models it calls are not, and their terms differ
sharply.** MusicGen's weights are CC-BY-NC (non-commercial). Stable Audio Open
carries its own restrictions. ACE-Step is MIT. Whatever you generate is governed
by the licence of the model that made it plus your provider's terms — verify
both against the current upstream text before commercial use. Nothing here is
legal advice.

Replicate slugs and input schemas also drift. The built-in catalogue in
[`replicate.go`](apps/api/internal/provider/replicate.go) is a starting point;
pin versions with `LYRA_REPLICATE_MODELS` when reproducibility matters.

## Documentation

| | |
| --- | --- |
| [Architecture](docs/architecture.md) | How it fits together, one generation traced end to end, and a symptom-to-cause table |
| [Decision records](docs/adr/) | Why it is built this way — and which decisions we reversed |
| [Writing a provider](docs/providers.md) | The extension point: four methods and a worked example |
| [Roadmap](docs/roadmap.md) | What is next, **what was cut and on what evidence**, and the open questions |
| [API reference](docs/openapi.yaml) | Every route, as OpenAPI |
| [Security](SECURITY.md) | Threat model and how access control works |
| [Contributing](CONTRIBUTING.md) | Setup, checks, conventions |

The roadmap's cut list is the more useful half: several proposals were rejected
on evidence, including some of our own.

## Contributing

Adding a model backend is the best-isolated contribution: implement four
methods, register the type, and the queue, progress stream, storage and UI pick
it up unchanged. Adding a preset is a JSON file in `presets/` with no Go at all.

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[Apache-2.0](LICENSE). Chosen over MIT for the explicit patent grant, which
matters more than usual in this space.
