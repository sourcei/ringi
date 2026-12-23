# syntax=docker/dockerfile:1
FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/sourcei/ringi/backend/internal/platform/buildinfo.Version=${VERSION}" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/sourcei/ringi/backend/internal/platform/buildinfo.Version=${VERSION}" -o /out/worker ./cmd/worker && \
    mkdir -p /out/data/files

FROM gcr.io/distroless/static-debian12:nonroot AS api
COPY --from=build /out/api /usr/local/bin/api
# Local file storage (RINGI_STORAGE_DRIVER=local); mount a volume here.
COPY --from=build --chown=nonroot:nonroot /out/data /data
EXPOSE 8080 9090
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/api"]

FROM gcr.io/distroless/static-debian12:nonroot AS worker
COPY --from=build /out/worker /usr/local/bin/worker
COPY --from=build --chown=nonroot:nonroot /out/data /data
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/worker"]
