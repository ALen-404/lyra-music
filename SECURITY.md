# Security

## Reporting a vulnerability

Report privately through [GitHub Security Advisories](https://github.com/ALen-404/lyra-music/security/advisories/new)
rather than a public issue. Include what you did, what happened, and what you
expected. We will acknowledge and give you an assessment; if we disagree that
something is a vulnerability we will say so and why.

## What Lyra holds that is worth stealing

Understanding the threat model here takes one sentence: **the server holds an API
token that bills the operator by the request.**

`REPLICATE_API_TOKEN` sits in the API process's environment. Anyone who can reach
`POST /api/generations` can spend the operator's money without ever seeing the
token. This is the pattern attackers already run at scale against exposed
inference endpoints, and metered generation is a good target because the cost
lands on someone else and the abuse looks like ordinary traffic.

Generated audio, prompts, and lyrics are also readable by anyone who can reach
the API.

## Known weakness in the default configuration

**This applies to the current release. It is not fixed yet.**

`docker-compose.yml` publishes the API on `8080`, the frontend on `3000`, and
Postgres and MinIO on their own ports, all bound to **all interfaces**, with **no
authentication of any kind on any endpoint**. `.env.example` ships working
credentials as literals (`POSTGRES_PASSWORD=lyra`, `S3_SECRET_KEY=lyraminio`), so
the insecure values are the ones people actually run.

On a laptop behind NAT this is mostly academic. On a VPS, a cloud VM, or any host
with a public address, `docker compose up` exposes an unauthenticated endpoint
that spends your Replicate balance.

### Protect yourself now

Until the fix ships, do one of these before running Lyra anywhere reachable:

**Bind to loopback.** In `docker-compose.yml`, prefix each published port with
`127.0.0.1:` — `"127.0.0.1:8080:8080"` instead of `"8080:8080"`. Do this for
every service. This is the single most effective step and takes a minute.

**Change the credentials.** Do not deploy the values from `.env.example`.

**Put authentication in front of it.** If you need access beyond localhost, run
Lyra behind a reverse proxy that enforces auth, or reach it over a private
network such as Tailscale or WireGuard. Do not publish it directly.

**Watch your provider spend.** Set a spending limit in your Replicate account.
Lyra cannot enforce one for you — Replicate exposes no quota or spend API — so
the limit has to live on their side.

### What we are doing about it

Roadmap item 3 for v0.2, in priority order: bind to `127.0.0.1` by default with
`LYRA_BIND=0.0.0.0` as a deliberate opt-in; refuse to boot when the example
credentials are still in use and the bind is not loopback; and add one optional
`LYRA_ACCESS_PASSWORD` gating `/api/*` behind a middleware, with an HttpOnly
SameSite cookie so SSE and audio playback keep working.

Deliberately **not** planned: a user table, roles, or per-user quotas. For a
project this size an account system is the largest lasting attack surface we
could adopt, and the per-user spend cap that would justify it cannot be built
against a provider with no spend API. Multi-user deployments should use a reverse
proxy, which is the standard self-hosted answer.

## Design notes that are load-bearing for security

- **Audio is addressed by generation ID, never by object key.** The handler reads
  `audio_key` from the row it just looked up, so a client cannot name an
  arbitrary path in the bucket. Keep it that way.
- **CORS is an allowlist**, defaulting to `http://localhost:3000`. Setting
  `LYRA_CORS_ORIGINS=*` makes any website able to drive your API from a visitor's
  browser. Do not.
- **Request bodies are size-limited** and every error response is a fixed shape;
  upstream provider errors are wrapped rather than reflected verbatim into
  structured fields.
- **The API boots without a provider key** and reports the situation instead of
  crashing. That is deliberate — a crash loop tells an operator less than a
  running service that explains what is missing.

## Supply chain

Apache-2.0. Direct dependencies are few and deliberately boring: `chi`, `pgx`,
`minio-go`, `google/uuid` on the Go side; Next.js, React, and `wavesurfer.js` on
the web side.

`minio-go/v7` is the Apache-2.0 **client** library and is unrelated to the MinIO
**server**, whose repository is archived and AGPL-3.0. The server is being
removed from the default stack ([ADR 0006](docs/adr/0006-filesystem-default-storage.md));
the client library stays.

Container images in `docker-compose.yml` are pinned to explicit versions rather
than `latest`, so a self-host that worked yesterday still works tomorrow.
