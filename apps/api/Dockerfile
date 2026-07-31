# Build the control plane as a static binary, then ship it on distroless.
# The result is tens of megabytes — the whole reason the control plane is Go
# and not Python.
#
# Build context is the repository root, not apps/api, so the shipped presets
# can be copied in. They stay files on disk rather than being embedded: an
# operator must be able to add their own by mounting over the directory,
# without rebuilding anything.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Copy manifests first so dependency download is cached independently of source.
COPY apps/api/go.mod apps/api/go.sum ./
RUN go mod download

COPY apps/api/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lyra-api ./cmd/lyra-api

# Stage the runtime directories here, because distroless has no shell to mkdir
# with. Docker seeds a fresh named volume from the image's contents at that
# path, ownership included — which is what stops the API, running as nonroot,
# from meeting a root-owned volume it cannot write to.
RUN mkdir -p /out/data/audio

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/lyra-api /lyra-api
COPY --from=build --chown=nonroot:nonroot /out/data /data
COPY --chown=nonroot:nonroot presets /presets

ENV LYRA_PRESETS_DIR=/presets
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/lyra-api"]
