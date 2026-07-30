# 0004. The provider interface is the thing the project is built around

- **Status:** Accepted
- **Date:** 2026-07-30

## Context

Lyra does not own a model and will not train one. The models it calls are
replaced faster than a product can be rewritten: within roughly a year the
open-weight leader changed more than once, one hosted vendor withdrew user
downloads after a licensing deal, and licence terms diverged sharply between
models that look interchangeable from the outside.

The open-source landscape shows what happens without an abstraction. Every one
of the forty-odd ACE-Step frontends is welded to ACE-Step: none can call a
hosted API, none works without a GPU, and none can put two models side by side.

## Decision

`provider.Provider` is the compatibility surface of the project. A backend
implements four methods — `Name`, `Configured`, `Models`, `Generate` — and
registers itself. Nothing else in the codebase changes.

Three supporting choices follow from it:

- **Per-model input mapping.** Providers translate Lyra's neutral `Request` into
  whatever schema a specific model expects. Model-specific knowledge lives in
  exactly one function.
- **Runtime-overridable catalogue.** `LYRA_REPLICATE_MODELS` lets an operator
  add or re-pin models without rebuilding, because upstream slugs and schemas
  drift and we should not ship a release for that.
- **Unconfigured is not absent.** A provider missing its credentials stays
  registered but is filtered out of the public catalogue, so the API can tell
  "no such provider" apart from "you forgot the key".

## Consequences

- Cloud and local models appear in one list and can be mixed inside one project.
  No other tool in this ecosystem can do that; it is the differentiator this
  interface exists to enable.
- Lyra works with zero GPU, because the first provider is a hosted API and the
  user brings their own key. Local inference is an upgrade, not a prerequisite.
- The `Request` and `Result` types are a lowest common denominator. Anything a
  single backend supports uniquely has to reach it through `Extra`, or the
  interface grows — and growing it touches every provider.
- **Known defect, not yet fixed.** The worker builds `provider.Request` without
  populating `Seed` or `Extra`, even though both exist and `replicate.go` has
  code to send them. Consequently every generation to date is unreproducible,
  and the `Extra` escape hatch described above does not currently work. See
  [the roadmap](../roadmap.md); this is the first thing v0.2 fixes.
- `Result` has no field for what the backend actually did. ACE-Step's API
  returns the seed it used, the rewritten prompt, and detected BPM and key on
  every call, and we currently have nowhere to put any of it. Adding a `Meta`
  map is part of the same fix.
