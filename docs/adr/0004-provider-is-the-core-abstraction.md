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
- **Lyra mints the seed, not the provider.** It is generated and persisted with
  the row at insert time, before any worker sees it, so a take is reproducible
  even when the backend declines to report which seed it used — which is the
  case on Replicate. A retry therefore re-runs the same recipe instead of
  quietly becoming a different take.
- `Result.Meta` carries back what the backend says it actually did: its own
  seed, a prompt its planner rewrote, detected tempo and key, the model version
  that ran. It is free-form because every backend reports a different shape, and
  it is persisted verbatim. Lyra is the only layer positioned to write this
  down; before it existed, providers that volunteered the information had
  nowhere to put it.

Both of the above were defects for the whole of v0.1: the worker built a
`Request` without `Seed` or `Extra`, so no generation was reproducible and the
escape hatch this file documented silently did nothing. Fixed in v0.2 as
[roadmap item 1](../roadmap.md).
