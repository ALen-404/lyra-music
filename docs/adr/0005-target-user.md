# 0005. We build for the musically naive, technically capable user

- **Status:** Accepted
- **Date:** 2026-07-30

## Context

"Beginner-friendly" hides two incompatible audiences, and a tool that tries to
serve both serves neither.

A **non-technical consumer** wants a website: sign up, type a sentence, get a
song for a birthday video. They will not run Docker or obtain an API key. Every
one of Lyra's architectural properties — self-hosting, bring-your-own-key,
optional local inference — is an obstacle to them, not a feature. Serving them
means operating a hosted service and answering who pays the inference bill.

A **professional producer** wants bar-accurate editing, stems, plugin hosts, and
DAW integration. That audience is well served already, including by a browser
DAW from the market leader, and competing there means competing on generation
quality against companies that own their models.

Between them is a third group that nobody in this ecosystem serves: people who
cannot read music and do not know what a key signature is, but who can run
`docker compose up`, obtain an API key, and read a stack trace.

## Decision

Lyra is built for the musically naive, technically capable user.

Two rules follow, and they resolve most product arguments before they start:

**Never assume music theory.** Bars, keys, time signatures, and section tags are
not input chrome. Where the underlying model accepts them, they are reached
through plain-language controls, or surfaced as *detected output* attached to
audio the user already likes — which teaches the vocabulary instead of demanding
it.

**Freely assume technical literacy.** Docker, environment variables, an API key,
a raw upstream error message, and a JSON config file are all fair game. The
4.6k-star incumbent's canonical failure message is "Generation failed. Please
try again." Our user can read the real error; they are simply never handed one.

## Consequences

- The multi-track timeline is demoted from the entry point to an optional
  advanced mode. The `projects`/`tracks`/`clips` schema stays, but no near-term
  feature touches it, and it should not be allowed to accrete code.
- Self-hosting and BYOK stop being a compromise and become the product. This
  user wants their files in their own storage and their spend on their own key.
- We do not operate a hosted service, and the README must not imply that we do.
- Documentation may assume Docker. It may never assume the reader knows what
  120 BPM means.
- A consequence we have not solved: a visitor with no GPU and no API key
  currently cannot hear a single note. Every self-hosted project we compared
  against puts a working demo in its README. This is an open product question,
  not a documentation one.
