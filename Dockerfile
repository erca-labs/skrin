# Single image and single container: the box command prepares /data, migrates,
# supervises local Syncthing, and runs Skrin's web server and queue worker.
FROM node:22.23-alpine AS frontend
WORKDIR /src
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY vite.config.ts tsconfig.json components.json ./
COPY resources ./resources
RUN npm run build

FROM golang:1.27.4-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=development
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X app/internal/version.Current=$VERSION" -o /app . \
    && sh scripts/build-agent.sh "$VERSION"

FROM alpine:3.25
# libavif-apps gives avifdec, which makes thumbnails of AVIF photos.
RUN apk add --no-cache ca-certificates tzdata syncthing libavif-apps \
    && addgroup -S -g 10001 app \
    && adduser -S -u 10001 -G app -h /srv/app app
WORKDIR /srv/app
COPY --from=backend /app ./app
COPY --from=backend /src/dist ./dist
COPY public ./public
COPY --from=frontend /src/public/build ./public/build
RUN mkdir storage /data && chown app:app storage /data
USER app
VOLUME /data

ENV APP_NAME=Skrin \
    APP_ENV=production \
    APP_DEBUG=false \
    LOG_CHANNEL=stderr \
    SKRIN_DATA_DIR=/data \
    DATABASE_URL=sqlite:/data/skrin.sqlite \
    SKRIN_SYNCTHING_BIN=/usr/bin/syncthing \
    SKRIN_SYNCTHING_URL=http://127.0.0.1:8384 \
    SKRIN_MAC_RELEASES=https://github.com/erca-labs/skrin/releases/latest/download \
    CACHE_STORE=database \
    QUEUE_CONNECTION=database \
    SESSION_DRIVER=database \
    SESSION_LIFETIME=43200 \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8080 \
    SERVER_SHUTDOWN_TIMEOUT=7
EXPOSE 8080 22000/tcp 22000/udp
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/up || exit 1
CMD ["./app", "box"]
