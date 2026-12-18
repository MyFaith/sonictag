# syntax=docker/dockerfile:1

# ---- Stage 1: Build shared & Vue web frontend ----
FROM node:22-alpine AS web-builder

RUN npm install -g pnpm@10

WORKDIR /app

COPY package.json pnpm-workspace.yaml tsconfig.base.json ./
COPY packages/shared/package.json ./packages/shared/
COPY packages/web/package.json ./packages/web/

RUN pnpm install --no-frozen-lockfile

COPY packages/shared ./packages/shared
COPY packages/web ./packages/web

RUN pnpm --filter @sonictag/shared build && pnpm --filter @sonictag/web build

# ---- Stage 2: Build Rust backend binary ----
FROM rust:1-bookworm AS server-builder

WORKDIR /app/packages/server

COPY packages/server/Cargo.toml packages/server/Cargo.lock* ./
COPY packages/server/src ./src

RUN cargo build --release

# ---- Stage 3: Minimal production runtime (no Node.js, FFmpeg pre-installed) ----
FROM debian:bookworm-slim AS runner

ENV PORT=3840 \
    HOST=0.0.0.0 \
    SONICTAG_DB_PATH=/data/sonictag.db

RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl \
  && rm -rf /var/lib/apt/lists/*

COPY --from=mwader/static-ffmpeg:7.1 /ffmpeg /usr/local/bin/ffmpeg

WORKDIR /app

COPY package.json ./package.json
COPY --from=server-builder /app/packages/server/target/release/sonictag-server /usr/local/bin/sonictag-server
COPY --from=web-builder /app/packages/web/dist ./packages/web/dist

RUN mkdir -p /data /music/source /music/target

VOLUME ["/data"]
EXPOSE 3840

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS "http://127.0.0.1:${PORT:-3840}/api/health" > /dev/null || exit 1

CMD ["sonictag-server"]
