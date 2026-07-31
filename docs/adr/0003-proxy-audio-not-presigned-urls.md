# 0003. The API streams audio instead of handing out presigned URLs

- **Status:** Accepted
- **Date:** 2026-07-30

## Context

The efficient way to serve generated audio is a presigned S3 URL: the browser
fetches bytes straight from object storage and the API never touches them.

Inside Docker Compose this breaks in a way that is easy to misdiagnose. The API
signs against the endpoint it can reach, `minio:9000`, which the browser cannot
resolve. The natural fix — rewrite the host to `localhost:9000` before handing
the URL over — does not work either, because SigV4 covers the `Host` header. A
rewritten host is an invalid signature.

The workarounds all cost something. Making the bucket public-read gives up
access control. Aligning internal and external hostnames means fighting DNS on
every deployment. Both turn "one command to run it" into "one command, plus a
networking caveat that appears as a mysterious 403".

## Decision

Audio is served by the API: `GET /api/generations/{id}/audio` opens the object
and streams it to the client.

Objects are addressed by **generation ID**, not by object key. The handler looks
up the row, reads `audio_key` from it, and opens that. A client cannot name a
path in the bucket.

## Consequences

- `docker compose up` works with no networking caveats, which is the property
  the project is optimising for.
- Audio bytes pass through the Go process. For self-hosting this is irrelevant;
  at real scale it is the first thing to revisit.
- Path traversal into the bucket is impossible by construction rather than by
  validation.
- Responses set a long immutable `Cache-Control`, which is safe because the key
  embeds the generation ID and is never reused.
- Range requests are not supported (`Accept-Ranges: none`). Seeking within long
  files re-downloads. Worth fixing when generations get long enough to matter.
- A deployment fronted by a real S3 endpoint — where the browser and the server
  agree on the hostname — can switch to presigning later. The storage interface
  does not prevent it; this is a default, not a wall.
