# syntax=docker/dockerfile:1

# Build stage: static binary, no cgo, reproducible paths.
FROM golang:1.27-alpine AS build
WORKDIR /src

# Module download gets its own layer so code changes reuse the cache.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# Runtime stage: no shell, no package manager, runs as uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/api"]
