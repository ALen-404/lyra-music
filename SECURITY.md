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

## How access is controlled

**Private by default.** Every published port binds to `127.0.0.1`, so a fresh
`docker compose up` is reachable only from the machine it runs on. That is what
makes shipping without authentication defensible: there is nothing to
authenticate to.

**Exposure requires a deliberate choice, and the API enforces it.** Setting
`LYRA_BIND=0.0.0.0` alone is not enough — the API refuses to start if it is
reachable from outside the host with no `LYRA_ACCESS_PASSWORD`, and refuses
again if any credential it actually uses is still the literal value shipped in
`.env.example`. Both refusals name the variable and the fix.
`LYRA_ALLOW_UNAUTHENTICATED=true` overrides the first, and exists for the real
case of something in front already handling authentication.

The guard reads `LYRA_PUBLISHED_BIND`, which Compose sets from `LYRA_BIND`,
rather than the address the process listens on. Inside a container the API must
listen on every interface, so its own listen address says nothing about who can
reach it — and for one release that mismatch was resolved the wrong way, with a
hardcoded `LYRA_ALLOW_UNAUTHENTICATED=true` in `docker-compose.yml` that turned
this refusal off in the only deployment anybody runs. It is now asserted in CI
against the compose stack, not just against the bare binary.

**`LYRA_BIND` opens the API and the web UI, and nothing else.** Postgres and
MinIO have their own `LYRA_DB_BIND` / `LYRA_MINIO_BIND`, both defaulting to
loopback regardless. They ship with the example credentials in `.env.example`,
and "let me reach the UI from my laptop" must never also mean "let the internet
reach my database".

**`LYRA_ACCESS_PASSWORD` is one shared secret**, checked with a constant-time
comparison, gating every route except `/api/health` and `/api/session`. A
successful login sets an HttpOnly `SameSite=Lax` cookie; `Authorization: Bearer
<password>` is also accepted so scripts do not need a cookie jar. The cookie is
what lets `<audio>` and the SSE stream keep working, since neither can send a
header.

`Secure` is not set on the cookie, because a self-host on `http://localhost`
would then reject it. A deployment on a real domain belongs behind a TLS proxy,
which is where that flag should be added.

Deliberately **not** built: a user table, roles, or per-user quotas. For a
project this size an account system is the largest lasting attack surface
available, and the per-user spend cap that would justify one cannot be built
against a provider that exposes no quota or spend endpoint. Multi-user
deployments belong behind a reverse proxy, which is the standard self-hosted
answer.

### Still your responsibility

**Set a spending limit with your provider.** Lyra shows what a run costs but
cannot cap it — Replicate has no spend API — so the ceiling has to live on their
side.

**Use TLS if you expose it.** Lyra speaks plain HTTP. Terminate TLS in front of
it, or reach it over Tailscale or WireGuard.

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
**server**, whose repository is archived and AGPL-3.0. The server is no longer
part of the default stack — storage defaults to the filesystem and MinIO now
sits behind an opt-in Compose profile
([ADR 0006](docs/adr/0006-filesystem-default-storage.md)). The client library
stays, and is only used on the optional S3 path.

Container images in `docker-compose.yml` are pinned to explicit versions rather
than `latest`, so a self-host that worked yesterday still works tomorrow.
