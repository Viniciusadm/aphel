# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS back
WORKDIR /src/back-go
COPY back-go/go.mod back-go/go.sum ./
COPY back-go/third_party/ ./third_party/
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY back-go/ ./
COPY --from=web /src/web/dist/ ./webapp/dist/
ARG TARGETOS TARGETARCH
ENV CGO_ENABLED=0
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /aphel ./cmd/aphel

FROM debian:bookworm-slim
LABEL org.opencontainers.image.source="https://github.com/Viniciusadm/aphel"
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system --gid 10001 aphel \
    && useradd --system --uid 10001 --gid aphel --home-dir /app --shell /usr/sbin/nologin aphel \
    && mkdir -p /app/storage \
    && chown -R aphel:aphel /app
WORKDIR /app
COPY --from=back /aphel /usr/local/bin/aphel
ENV HTTP_HOST=0.0.0.0 \
    HTTP_PORT=3001
USER 10001:10001
EXPOSE 3001
VOLUME ["/app/storage"]
ENTRYPOINT ["/usr/local/bin/aphel"]
CMD ["serve"]
