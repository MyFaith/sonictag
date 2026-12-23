# syntax=docker/dockerfile:1

# ---- Stage 1: Build shared & Vue web frontend ----
FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder

RUN npm install -g pnpm@10

WORKDIR /app

COPY package.json pnpm-workspace.yaml tsconfig.base.json ./
COPY packages/shared/package.json ./packages/shared/
COPY packages/web/package.json ./packages/web/

RUN pnpm install --no-frozen-lockfile

COPY packages/shared ./packages/shared
COPY packages/web ./packages/web

RUN pnpm --filter @sonictag/shared build && pnpm --filter @sonictag/web build

# ---- Stage 2: Cross-compile pure Go backend with embedded frontend (zero CGO) ----
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server-builder

ARG TARGETOS
ARG TARGETARCH
ARG APP_VERSION=""

WORKDIR /app/packages/server

COPY packages/server/go.mod packages/server/go.sum ./
RUN go mod download

COPY packages/server ./
COPY --from=web-builder /app/packages/web/dist ./webdist
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X github.com/MyFaith/sonictag/packages/server/internal/version.BuildVersion=${APP_VERSION}" \
    -o /out/sonictag-server .

# ---- Stage 3: Minimal production runtime (Alpine + static FFmpeg + single Go binary) ----
FROM alpine:3.21 AS runner

ENV PORT=3840 \
    HOST=0.0.0.0 \
    AUTO_OPEN=false \
    SONICTAG_DB_PATH=/data/sonictag.db

RUN apk add --no-cache ca-certificates tzdata

COPY --from=mwader/static-ffmpeg:7.1 /ffmpeg /usr/local/bin/ffmpeg

WORKDIR /app

COPY package.json ./package.json
COPY --from=server-builder /out/sonictag-server /usr/local/bin/sonictag-server

RUN mkdir -p /data /music/source /music/target

VOLUME ["/data"]
EXPOSE 3840

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- "http://127.0.0.1:${PORT:-3840}/api/health" > /dev/null || exit 1

CMD ["sonictag-server"]
