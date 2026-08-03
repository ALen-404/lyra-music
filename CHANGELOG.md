# Changelog

What changed between versions, so "should I upgrade" has an answer.

Dates are the tag date. Every entry names what was wrong, not what was added —
a self-hoster deciding whether to take an upgrade needs to know which of these
they are currently living with.

## Unreleased

### Fixed — the shipped stack did not match its own documentation

- **The exposure guard was off in every Compose deployment.** README, SECURITY.md
  and `docker-compose.yml`'s own header all said the API refuses to start
  exposed without a password. A hardcoded `LYRA_ALLOW_UNAUTHENTICATED: "true"`
  meant it never did — so `LYRA_BIND=0.0.0.0` plus a forgotten password put an
  unauthenticated, token-holding API on the public internet. **If you have ever
  set `LYRA_BIND`, check that `LYRA_ACCESS_PASSWORD` is actually set.**
- **`LYRA_BIND` also published Postgres**, whose password defaults to the example
  value. Opening the UI to your laptop opened your database to the internet.
  Postgres and MinIO now have their own binds and stay on loopback regardless.
- **`LYRA_ACESTEP_URL` was never passed into the container**, so the local
  provider could not be configured through the documented install at all.
- `LYRA_API_URL` could not follow `LYRA_API_PORT`, so the README's own advice for
  a busy 8080 left the browser pointed at the wrong port.

### Fixed — takes could be paid for twice and could resurrect

- **A generation slower than fifteen minutes was requeued mid-run** and the
  provider called a second time, because the lease was stamped once at claim and
  never refreshed. On a metered provider that is a second charge for one click.
  It now heartbeats, and a worker that has lost its lease cannot write a
  terminal state over the attempt that replaced it.
- **A hung provider owned a worker slot forever.** No deadline anywhere on the
  path and no timeout on the audio downloads, so four stuck tasks retired the
  worker permanently while `/api/health` still said ok.
- **A provider error over ~8 KB was never recorded.** The NOTIFY trigger embedded
  it in a payload Postgres caps at 8000 bytes, so the write raised and the take
  hung until the reaper — losing the provider's own words, which is the thing
  this project exists to keep.
- A full disk was retried three times, paying the provider each time, and then
  blamed the provider in the error hint.

### Fixed — the record could be false

- **ACE-Step accepted `extend`/`repaint`/`cover` without ever sending the source
  audio.** The result was generated from the prompt alone and stored as derived
  from a take it had never seen. It now refuses; the offline model still
  implements all three. If you set `LYRA_ACESTEP_TASKS`, **the takes it produced
  are not derivations** and their lineage is wrong.
- **`params` could override the fields it is validated against** — `{"durationSec":
  15, "params": {"duration": 100000}}` passed the cap and asked for 28 hours of
  audio. Reserved keys are refused at the boundary.
- The run page read a `meta` key no provider writes, so the row showing the model
  rewriting your prompt could never render.
- The export sidecar dropped `task`, `sourceId` and the repaint range, so a
  repaint exported as an ordinary generation and could not be reproduced.

### Fixed — the library ended at 200 takes

- No cursor and no offset: take 201 could not be opened, searched, played, or
  exported, and "Export all" exported the newest 200 while the header reported
  the true total. `lyra list -n 500` returned 50.
- Every link to a take or run older than the loaded window rendered "not in this
  library" — the same words as a deleted take.

### Added

- **Start from this.** The recipe back in the form so one field can be changed —
  described in the README as shipped for two releases while `recipeOf()` sat
  exported with zero callers. It carries the provider knobs across and records
  where the new take came from.
- **A name for a take, and a library grouped by run.** One press makes up to
  eight takes sharing a prompt exactly, so a library was one string printed
  once per take with the differences in a small grey line. The prompt is
  printed once per press now, the takes under it lead with what differs, and any
  take can be named in place.
- **Compare a run's takes without losing your place.** Click or press 1–8 and
  the playhead is kept, so comparing four takes is hearing the same eight
  seconds four times rather than auditioning four times and remembering.
- **Stop a run.** `canceled` had been a legal status since the first migration
  and nothing ever set it, so there was no way to stop eight takes you had just
  realised were wrong.
- **Redo a part** actually works: the range is dragged on the waveform. It used
  to be a button that could not succeed, because nothing in the UI could supply
  the range the API requires.
- Delete a single take.
- A first-run screen that says where the music comes from.
- `/api/health` reports the version, the queue depth and how long the oldest
  waiting take has waited.

### Changed

- **The audio route supports range requests.** It sent `Accept-Ranges: none`,
  which means a browser cannot seek into a file it has not finished
  downloading — so scrubbing a long take did nothing until it fully arrived.
  Also `Cache-Control` is `private` on a password-protected instance rather than
  `public`, which invited a shared cache to serve audio to a request carrying no
  cookie.
- **Contrast.** The seed on every row was 1.87:1 against its background. The one
  piece of information this product exists to preserve was the least legible
  thing on the screen. Every informational colour now clears WCAG AA, and CI
  checks it.
- The browser recovers on its own from a dropped stream or a restarted API
  instead of showing "queued · 0%" forever.
