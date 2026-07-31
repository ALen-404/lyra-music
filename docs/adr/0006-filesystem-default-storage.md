# 0006. Filesystem is the default storage backend; S3 becomes optional

- **Status:** Accepted
- **Date:** 2026-07-30

## Context

v0.1 requires MinIO. Compose runs a MinIO server, the API creates a bucket on
boot, and there is no way to run Lyra without it.

That default has decayed. As of 2026-07-30, `github.com/minio/minio` reports
`archived: true`, is licensed AGPL-3.0, and was last pushed on 2026-04-24. Our
compose pins `RELEASE.2025-04-22`, roughly a year older than the repository's
final state. Making an archived AGPL server a mandatory component of an
Apache-2.0 project is not a defensible default: it is unmaintained, its licence
is stricter than ours, and it exists in our stack only to provide an S3 API that
a single-node self-host does not need.

It is worth separating two things that share a name. The **MinIO server** is the
archived AGPL component. `minio-go/v7`, the client library used in
`internal/storage`, is Apache-2.0, is a different project, and is unaffected.

## Decision

Add a filesystem storage backend behind the existing storage interface and make
it the default. Audio is written under a configured directory.

S3-compatible storage stays fully supported as an opt-in, through the same
interface and the same `minio-go` client. Anyone pointing at AWS, R2, B2, or
their own MinIO keeps working with no code change.

## Consequences

- Default self-hosting drops to a single stateful service alongside Postgres.
  `docker compose up` gets smaller, faster, and less likely to break.
- We stop shipping an archived server as a required dependency, and the AGPL
  question disappears from the default path.
- The default becomes single-node: audio lives on one machine's disk, and
  backups become the operator's business. This is the right trade for the target
  user in [0005](0005-target-user.md), and anyone who outgrows it switches to S3
  with an environment variable.
- Storage now has two implementations to keep honest. The interface is small
  (`Put`, `Open`), which is what makes that acceptable.
- Implemented in v0.2. `LYRA_STORAGE` selects the backend (`fs` by default,
  `s3` opt-in) and the MinIO service moved behind a Compose profile, so
  `docker compose up` no longer starts it at all.
- The filesystem backend writes to a temporary file and renames it, so a crash
  mid-write cannot leave a truncated object that later looks like a successful
  generation.
