# Build the control plane as a static binary, then ship it on distroless.
# The result is tens of megabytes — the whole reason the control plane is Go
# and not Python.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Copy manifests first so dependency download is cached independently of source.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lyra-api ./cmd/lyra-api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/lyra-api /lyra-api
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/lyra-api"]
