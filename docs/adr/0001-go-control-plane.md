# 0001. Go for the control plane; Python only across a process boundary

- **Status:** Accepted
- **Date:** 2026-07-30

## Context

The first plan for Lyra put a Python FastAPI service at the centre, on the
reasoning that music generation is machine learning and machine learning is
Python.

That reasoning does not survive contact with what the control plane actually
does. In the shipped design it receives a request, calls a provider's HTTP API,
polls it, downloads a file, uploads it to object storage, and publishes a
progress event. There is no model code in the process. There is no tensor. The
work is I/O orchestration from end to end.

The cost of getting this wrong is concrete for a self-hosted project. A Python
image carrying Torch and CUDA runs to several gigabytes; a distroless Go binary
is tens of megabytes. Someone who only wants to call a hosted API would pay the
whole Python cost for none of the benefit.

There is a second, larger cost. The most popular open-source frontend in this
space (`ace-step-ui`, 4.6k stars) shells out to a Python virtualenv and drives
the model through Gradio's client API. Its issue tracker is dominated by the
consequences: `spawn python ENOENT` on both Windows and Linux, dependency
resolution failures on win32, missing `bitsandbytes`, and a Gradio client
serialization bug that crashes the server when a slider value arrives as a
boolean. One open issue is titled "Project dead". These are not bugs of
carelessness — they are what happens when a product's reliability is coupled to
another language's packaging and to a UI framework's private client protocol.

## Decision

The control plane is Go: a single static binary with no runtime dependencies.

Python is permitted, but only on the far side of a process boundary and only
over a documented HTTP interface. Local inference is reached by talking to
ACE-Step's own headless REST server (`acestep-api`), not by embedding it,
subprocessing it, or driving its Gradio client.

Rust was considered and rejected. It would win if the server did heavy DSP, but
mixing and export happen in the browser via the Web Audio API, so the server's
work is I/O-bound. Contributor accessibility mattered more than the performance
ceiling we would not have used.

## Consequences

- The runtime image is small enough that pulling it is not a decision.
- We cannot hit the `spawn python ENOENT` class of failure, because we never
  spawn Python. Upstream packaging changes cannot break our install.
- Adding local inference is adding a provider that speaks HTTP — the same shape
  as adding a cloud one. See [0004](0004-provider-is-the-core-abstraction.md).
- We give up in-process model access permanently. Anything requiring direct
  tensor manipulation is out of scope for this repository, by construction.
- Contributors need Go for the backend and TypeScript for the frontend. Nobody
  needs a Python toolchain to build or run Lyra.
