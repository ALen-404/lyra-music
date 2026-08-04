# Build the control plane as a static binary, then ship it on distroless.
# The result is tens of megabytes — the whole reason the control plane is Go
# and not Python.
#
# Build context is the repository root, not apps/api, so the shipped presets and
# styles can be copied in. They stay files on disk rather than being embedded:
# an operator must be able to add their own by mounting over the directory,
# without rebuilding anything.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Copy manifests first so dependency download is cached independently of source.
COPY apps/api/go.mod apps/api/go.sum ./
RUN go mod download

COPY apps/api/ ./

# Stamped so /api/health and the boot log can say what is running. Without it an
# operator six months in cannot name the build in a bug report.
ARG LYRA_VERSION=dev
ARG LYRA_COMMIT=""
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w \
      -X github.com/ALen-404/lyra-music/apps/api/internal/build.Version=${LYRA_VERSION} \
      -X github.com/ALen-404/lyra-music/apps/api/internal/build.Commit=${LYRA_COMMIT}" \
    -o /out/lyra-api ./cmd/lyra-api

# Stage the runtime directories here, because distroless has no shell to mkdir
# with. Docker seeds a fresh named volume from the image's contents at that
# path, ownership included — which is what stops the API, running as nonroot,
# from meeting a root-owned volume it cannot write to.
RUN mkdir -p /out/data/audio

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/lyra-api /lyra-api
COPY --from=build --chown=nonroot:nonroot /out/data /data
COPY --chown=nonroot:nonroot presets /presets
COPY --chown=nonroot:nonroot styles /styles

ENV LYRA_PRESETS_DIR=/presets \
    LYRA_STYLES_DIR=/styles
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/lyra-api"]
