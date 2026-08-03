# Roadmap

What we are building next, why, and — more usefully — what we decided not to
build and on what evidence.

This is a record of decisions, not a promise of dates.

## Where v0.2 came from

Lyra sits at the only layer that knows the whole story of a generation: the
complete resolved recipe, which take came from which, what the run actually
cost, and what the provider reported back. That turns out to be exactly what the
rest of the field discards. Suno exposes no seed. Udio suspended downloads of
users' own tracks after its October 2025 UMG deal. Roughly forty ACE-Step
frontends are single-user desktop apps that forget everything on restart.

The sharpest version of this: ACE-Step's `/query_result` already returns, on
every single call, the seed it used, the prompt its planner rewrote, and the
tempo, key, and time signature it detected. **No frontend in the ecosystem
stores any of it.** The model is telling the truth about what it did and nobody
is writing it down.

So v0.2 is not new surface. It is finishing the record we already almost write.

## v0.2, in build order

**1. Fix the provider contract.** ✅ **Done.**

Lyra now mints a seed per take and persists it with the row before dispatch, so
a take is reproducible even though Replicate never reports the seed it used, and
a retry re-runs the same recipe instead of quietly becoming a different take.
`Request.Extra` is populated from the `params` blob, which was previously stored
and then ignored — the escape hatch the code documented now exists. `Result.Meta`
carries back what a backend says it actually did, persisted verbatim into a new
`meta` column. `Replicate.download()` takes the first output rather than the
last and records the ones it did not use, instead of silently discarding them.

Migration `0002_take_record.sql` adds `seed`, `parent_id`, `batch_id`, and
`meta` together — the lineage columns ship with the seed column so item 2 does
not need a second migration.

`POST /api/generations` accepts `seed`, `parentId`, and `params`. The offline
mock provider now derives its output from the seed, so the same seed renders
byte-identical audio: the plumbing is verifiable without spending anything.

*It went first because every other item reads or writes the record it creates,
and because it was the only item that got more expensive by waiting — takes
generated before it landed can never be reconstructed.*

**2. The take record and two honest verbs.** ✅ **Done.**

`POST /api/generations` takes a `count` and returns an array — always an array,
even for one take, because a caller that handles a batch handles a single take
for free and the reverse is where clients grow special cases. A batch is
inserted in one transaction so it is never half-queued, and each take gets its
own seed; an explicitly requested seed applies to the first take only, since
otherwise every take in the batch would be identical.

The history groups takes by batch under the prompt that produced them. Each take
carries its seed, a re-roll marker when it has a parent, and two buttons:
**Roll again** (same recipe, new seed, `parent_id` set) and **Start from this**
(`/?from=<take>` loads the full recipe back into the form so one field can be
changed). The second was described here as shipped for two releases while
`recipeOf()` sat exported with zero callers; it exists now, carries the
provider knobs across, and sets `parent_id` like the first. A
collapsed *Recipe* disclosure lists the stored fields alongside what the provider
reported, with a copy button.

Multiple takes are multiple queued rows sharing a `batch_id`, not one job
returning several files — Replicate has no batch parameter, and our download
path returns one file.

Neither verb claims reproducibility. Replicate schedules across hardware, and on
local ACE-Step `use_cot_caption` defaults to true, meaning a planner rewrites the
caption on every run. The honest promise is "same starting point, one axis
moved".

**3. Close the exposure; un-rot storage and distribution.** ✅ **Done.**

Every published port binds to `127.0.0.1`. The API refuses to start when it is
listening off-loopback with no password, and refuses again if any credential is
still the literal from `.env.example`; both refusals name the variable and the
fix. `LYRA_ACCESS_PASSWORD` gates every route behind one shared secret compared
in constant time, with an HttpOnly `SameSite=Lax` cookie so `<audio>` and SSE
keep working and a `Bearer` header for scripts.

Storage is an interface with two backends. The filesystem is the default and
writes via a temporary file and rename, so a crash cannot leave a truncated
object that later looks like a success. S3 is opt-in, and MinIO moved behind a
Compose profile — the default stack no longer runs an archived AGPL server.

The browser's API base is read per request from `LYRA_API_URL` instead of being
baked in at build time, so one image works behind any reverse proxy.

A `release` workflow publishes multi-arch images to GHCR on a tag, and a `ci`
workflow runs gofmt, vet, build, typecheck, `docker compose config`, and a smoke
test that generates a take through the offline provider and asserts the bytes
are a real WAV — then asserts that the API refuses to boot while publicly bound
without a password.

**4. Honest failures.** ✅ **Done.**

`GET /api/providers/{name}/check` validates credentials against the provider
rather than waiting for a generation to fail, and distinguishes a rejected key
from a machine that cannot reach the internet — otherwise the same symptom.

Provider failures are now a structured `APIError` carrying the status, the
provider's own code, the phase it died in, and the **untruncated upstream body**.
The UI shows all of it, with a "copy for a bug report" button that bundles
provider, model, job id, seed, attempt count and duration. A one-sentence hint
is derived from status, code, or text, with a real default because Replicate
calls its own taxonomy incomplete — and the hint is derived on read, never
stored, so improving the map improves generations that already failed.

Audio is asserted as it streams to storage: it must be non-empty, decode, carry
finite samples, peak above a silence floor, and last at least half the requested
duration. Pure Go — the API image is distroless, and ffmpeg would be several
hundred megabytes for checks a few hundred lines can make; the cost is that
sample-level analysis covers PCM WAV, with other formats getting size checks
only. A take that fails gets exactly one more roll with a new seed, and the
message says so, because on BYOK a silent retry spends the user's money.

A visitor with only the offline provider now gets told what it is, what it is
not, and where to get a token.

**5. Starter presets as data.** ✅ **Done.**

Six JSON files in `presets/`, read from disk at boot and open to pull requests
with no Go in them. A malformed file is reported and skipped rather than fatal,
so one bad contribution cannot stop the API from booting. The default preset
loads silently, so the first screen is already filled in and immediately
generatable — nobody has to learn the word "preset" to hear a note.

**6. Tell the truth before they click.** ✅ **Done.**

A line above the button says what the batch will cost before it is clicked. A
price we do not have is reported as unknown rather than guessed at or shown as
zero — "we do not know" and "it is free" are different claims, and the offline
model genuinely is free. The estimate is stored per take at queue time, so a
later catalogue price change cannot silently rewrite history.

`GET /api/usage` totals the month against the operator's own key, counting
failed takes as the spent money they are and reporting how many runs had no
known price, so the total never reads as complete when it is not.

Lyrics are reconciled against the requested length before generating, using a
deliberately crude three-and-a-half-seconds-per-line heuristic: the point is
catching "your lyrics are twice your duration", not predicting a performance.

## Done since

**The local ACE-Step provider.** ✅ Not a Python sidecar in this repository:
ACE-Step ships a headless REST server, so a local model is a provider that
speaks HTTP — the same shape as a hosted one, and nothing else in Lyra changed
to accommodate it. That is what the provider abstraction was for.

The catalogue is read from the server's own `/v1/models` rather than hardcoded,
falling back to a static entry when the GPU box is unreachable, because booting
must not depend on it. `/health` backs the credential check.

The payoff is the metadata. `/query_result` reports the seed it used, the prompt
its planner rewrote, and the tempo, key and time signature it detected — on
every call. Lyra now stores all of it, and the UI shows tempo, key and time
signature as **glossed chips attached to a take the user already chose to listen
to**, with one button to ask for the same values next time. That is the right
home for musical vocabulary: as output that teaches, not as a form field that
demands.

**Detected chips.** ✅ Shipped with the above.

**A library that survives volume.** ✅ Stars, a prune that deletes everything
unstarred, and a storage meter. Generating several takes per click means disk
grows several times faster than anyone's mental model of "songs I made". Only
one bulk delete is offered — everything-except-what-you-kept — because it is the
one nobody regrets. Deleting a row also deletes its audio.

Fixed while building it: audio was written to storage *before* the quality
assertions ran, so a rejected take left an object no row referenced and nothing
could ever clean up. Found by counting files on disk against rows in the table —
eight against three.

**Unconditional export.** ✅ A ZIP of audio plus a JSON sidecar carrying the full
recipe, the lineage, and what the provider reported. No tier, no cap, no
watermark, and the sidecar is written even for takes that failed or whose audio
has gone missing — a recipe is worth keeping either way. Every market leader
moved backwards on ownership within a year, so this is the one thing that must
never acquire a condition.

**Act on a take.** ✅ Three verbs, named for what they do rather than what the
model calls them: *Make it longer*, *Redo a part*, *Same song, new style*.

The gating piece was capability flags. `Model.Tasks` declares what a backend can
do, and a verb renders only where it works — a dead button is worse than an
absent one, and would land hardest on the zero-GPU majority whose models are
generate-only.

ACE-Step's verbs are **opt-in** via `LYRA_ACESTEP_TASKS`, and today turning them
on gets you a refusal rather than a verb. The client never uploaded the source
take's audio: it posted the task name and, for a repaint, two offsets, so the
server generated from the prompt alone and Lyra stored the result as derived
from a take it had never seen. Nothing could catch it — fifteen seconds of
unrelated audio passes every assertion Lyra makes. The provider now returns an
explicit error naming the missing piece. A refused verb is recoverable; a
fabricated lineage row is not, and the record being true is the entire product.

The offline mock does consume the source, which is what keeps the whole path
testable with no GPU and no key — and is the only place these verbs work today.

`source_id` is deliberately separate from `parent_id`: "made out of that" is a
different relationship from "rolled from that", and only the former means the
source's audio is an input.

Found while building it: the audio assertions compared a repaint's output
against the full requested duration, so every repaint failed as "truncated".
The expected length now depends on the task.

**A documented API and a CLI.** ✅ [`docs/openapi.yaml`](openapi.yaml) covers
every route, checked against the router. It is `/api`, not `/api/v1`, and says
so: the composition format is still moving, and publishing a versioned contract
now would buy a permanent compatibility tax for no user.

`lyra` is a small CLI sharing the server's module, so it uses the same types and
there is no SDK to drift. It exists for what a browser is bad at — queueing
takes overnight, exporting a library from a script — and composes with the
shell:

```
lyra list -n 100 | jq -r '.[] | select(.status=="succeeded") | .id' | lyra export -o keep.zip
```

Cut permanently from that bundle, as planned: webhooks (the server is yours and
SSE already exists), published multi-language SDKs, a key-minting UI, and any
promise of stems.

## Later

- **Upload the source audio to ACE-Step**, so `LYRA_ACESTEP_TASKS` means
  something. Needs the field name and transport its REST server actually accepts
  for an audio input, which is the thing nobody has confirmed. Until then the
  provider refuses the verbs rather than fabricating a derivation.
- ~~**Rename and auto-titles** — deliberately not built.~~ ✅ **Renaming
  shipped.** The argument was that the prompt is a take's natural title and a
  rename field was surface without a demonstrated need. The demonstrated need is
  volume: one press makes up to eight takes sharing a prompt *exactly*, so a
  library of a hundred is one ninety-character string printed a hundred times,
  with the only differences in a small grey line underneath. Filling a library
  with real content and looking at it is what showed this; checking that a
  feature works never would have.

  A take can be named in place. The list groups by run, so the prompt is printed
  once per press and the takes under it lead with what differs. **Auto-titles
  stay cut** — that was a separate argument about asking a model to name things,
  and nothing here changes it.
- **Server-side waveform peaks.** Peaks are decoded in the browser today, so any
  environment without WebAudio decode shows an empty player rather than saying
  why — including headless Chrome, which is what stands between this repo and a
  README screenshot with waveforms in it. Precomputing at store time would also
  make them appear instantly instead of after a full download and decode.

## Cut, and why

Recording these matters more than recording the roadmap. Several were our own
earlier decisions.

| Cut | Reason |
| --- | --- |
| Automatic cover art | Six research domains, thousands of issues and discussions: not one user asked for it, and no competitor's cover art was cited as a reason to choose or leave a product. Every other decided feature had independent corroboration; this had none. |
| MinIO as required storage | Archived repository, AGPL-3.0 inside an Apache-2.0 product, and our pin was a year older than its final release. |
| User accounts and per-user quotas | A loopback bind closes most of the exposure in one line. The spend cap that justified accounts cannot be built at all — Replicate exposes no quota or spend endpoint. |
| A versioned public API, webhooks, SDKs | The demand evidence is for *Suno* specifically, which we cannot supply. Both our providers already ship documented self-serve APIs. A versioned contract at zero users is a permanent compatibility tax. |
| GPU/VRAM probing from Go | Lyra never sees the GPU — the model is behind a REST boundary. ACE-Step already computes hardware tiers in-process with information a Go worker cannot have. |
| Stem separation | No provider we can call produces stems. ACE-Step's REST server has no separation endpoint and `Result` carries one stream. Should not appear in roadmap copy until that changes. |
| Draft-to-final "upgrade" flow | Dropped by product decision. |
| The multi-track timeline as the entry point | [ADR 0005](adr/0005-target-user.md). Demoted to an optional advanced mode. |
| "~70% of first generations need 3+ regenerations" | **Unsourced.** Four independent searches failed to find a primary source; the only traceable origin is vendor marketing citing unspecified "analysis of Reddit communities". The qualitative claim — that new users regenerate repeatedly and struggle to translate an idea into descriptors — is well supported. The number is not, and must stay out of the README and any pitch. |

**Inherited without evidence:** LLM lyrics generation was on the decided list but
appeared in zero research domains — the same evidence profile as the cover art we
cut. It may well be right; it should be re-justified rather than inherited, and
sequenced behind the editor it feeds.

## Open questions

- ~~**How does audio reach a local ACE-Step server, and which task types exist?**~~
  ✅ **Answered from the project's own API reference.** `POST /release_task`,
  multipart, file part `src_audio` (alias `ctx_audio`); style reference is
  `reference_audio`. Range is `repainting_start` / `repainting_end`, not the
  `repaint_start` / `repaint_end` this client was sending. The task types are
  `text2music`, `cover`, `repaint`, `lego`, `extract`, `complete` — there is no
  `extend`, which is the value Lyra was sending; continuation is `complete`.
  Lyric correction is not a separate task type: it is `repaint` or `complete`
  with a modified `lyrics`.

  Found in the same reading, and worse: `use_random_seed` defaults to **true**,
  and `seed` is documented as taking effect only when it is false. Lyra sent the
  seed and not the flag, so every ACE-Step take recorded a seed the model did
  not use — while the seed it did use sat unread in `seed_value`. Fixed, and now
  reconciled on every call rather than assumed.

- **What is the real input schema of `lucataco/ace-step`?** Is the style field
  `prompt` or `tags`? If it is `tags`, our default cloud vocal model has been
  silently ignoring style input since day one. Is the seed field `seed` or
  `manual_seeds` (a list)? Requires an API token:
  `curl -H "Authorization: Bearer $REPLICATE_API_TOKEN" https://api.replicate.com/v1/models/lucataco/ace-step`
- **Does a fixed seed reproduce on Replicate's scheduled hardware?** Does not
  change what we build, but determines how confidently the Recipe panel can be
  worded.
- **How many takes per click?** ACE-Step's own default batch size is 2. Four
  takes is four times the bill, and item 6 will make that visible.
- **Should the local provider come before the cloud path is polished?** Three
  later items are gated on it, yet the target user is defined by having no GPU.
- **What can a visitor with no GPU and no key hear?** Today: nothing. Every
  self-hosted project we compared against ships a working demo in its README.
  This is a product decision and should not be allowed to look solved by being
  mentioned in a ticket.
