# Architecture decision records

Short records of the decisions that shaped Lyra, written so that someone arriving
later — including us in six months — can tell the difference between a considered
choice and an accident.

Each record states what we knew at the time. When a decision is reversed we add a
new record and mark the old one superseded, rather than editing history: the
reasoning that turned out to be wrong is usually more instructive than the
conclusion that replaced it.

A record's **status** says whether the code matches it yet. `Accepted` means
decided *and* implemented. `Accepted, not implemented` means we have committed to
it but the code still does something else — check these before trusting the code
to reflect the design.

| # | Decision | Status |
| --- | --- | --- |
| [0001](0001-go-control-plane.md) | Go for the control plane; Python only across a process boundary | Accepted |
| [0002](0002-postgres-for-queue-and-pubsub.md) | Postgres is the store, the queue, and the pub/sub bus | Accepted |
| [0003](0003-proxy-audio-not-presigned-urls.md) | The API streams audio instead of handing out presigned URLs | Accepted |
| [0004](0004-provider-is-the-core-abstraction.md) | The provider interface is the thing the project is built around | Accepted |
| [0005](0005-target-user.md) | We build for the musically naive, technically capable user | Accepted |
| [0006](0006-filesystem-default-storage.md) | Filesystem is the default storage backend; S3 becomes optional | Accepted, not implemented |
