# syntax=docker/dockerfile:1

## Build stage: compile a static binary for the requested target platform.
FROM golang:1.26-bookworm AS builder
WORKDIR /src

# Cache the module graph first; this project has no external dependencies, so
# the layer is a no-op but keeps the Dockerfile portable for future deps.
COPY go.mod ./
RUN go mod download

COPY . .

ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/goldalloc ./cmd/goldalloc

## Runtime stage: distroless static keeps only the executable and its data.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/goldalloc /usr/local/bin/goldalloc
COPY examples /goldalloc/examples
WORKDIR /goldalloc
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/goldalloc"]
