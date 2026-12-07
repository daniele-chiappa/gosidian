# syntax=docker/dockerfile:1.6
#
# Multi-stage build for gosidian v2.0:
#   1. node:24-alpine builds the Vue 3 SPA (`npm run build`).
#   2. golang:1.27-alpine compiles the binary, embedding the dist/.
#   3. alpine:3.24 runtime with git on PATH for gitsync (stage `runtime`).
#
# Build it with `--pull --no-cache-filter runtime`, as the CI does: the
# bases come fresh, and the runtime's packages are those of the build's
# day, not of the layer a cache kept (git 2.54.0 in v2.163.0, after
# Alpine shipped the fix).
#
# Final image is ~35 MB and runs as nonroot UID 65532. The
# distroless→alpine switch is documented in ADR-003 (gitsync
# requires git at runtime).

# -----------------------------------------------------------------
# 1. SPA build
# -----------------------------------------------------------------
FROM node:24-alpine AS web-builder
WORKDIR /web

# Cache `npm ci` against the lockfile. The `plancia` dependency is the
# tarball of one of its GitHub releases, pinned with its integrity in the
# lockfile, so the lockfile alone is enough — no vendored tarball to COPY in.
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund

# i18n catalogues are imported via the @catalogs Vite alias and
# precompiled at build time by @intlify/unplugin-vue-i18n. We mount
# them next to the web/ tree so the alias `../internal/i18n/catalogs`
# resolves without escaping the web-builder stage's cwd.
COPY internal/i18n/catalogs /internal/i18n/catalogs

# Source.
COPY web/ ./

# Vite outputs to ../internal/server/web/dist by default. We pin the
# outDir explicitly so the path is always absolute (avoids surprises
# if package.json changes the build script).
RUN npm run build -- --outDir /out/dist --emptyOutDir

# -----------------------------------------------------------------
# 2. Go compile
# -----------------------------------------------------------------
FROM golang:1.27-alpine AS go-builder
RUN apk add --no-cache git ca-certificates
WORKDIR /src

COPY go.mod go.sum ./
# Retried: proxy.golang.org sometimes drops a stream mid-download.
RUN for i in 1 2 3 4; do go mod download && exit 0; \
      echo "go mod download failed (attempt $i), retrying in $((i * 10))s"; sleep $((i * 10)); \
    done; exit 1

# Bring in the Go source after deps so Go-only edits don't bust npm.
COPY . .

# Drop in the freshly-built SPA. The Go side picks it up via the
# //go:embed all:dist directive in internal/server/web/embed.go, so
# the dist/ tree must be present BEFORE go build runs.
COPY --from=web-builder /out/dist ./internal/server/web/dist

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux \
    go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION}" \
      -o /out/gosidian ./cmd/gosidian

# -----------------------------------------------------------------
# 3. Runtime
# -----------------------------------------------------------------
FROM alpine:3.25 AS runtime-root
# The base's packages at their latest fixes: an image tag lags the Alpine
# repository (on 2026-11-20 alpine:3.24 still had zlib 1.3.2-r1, the repository 1.4-r0).
RUN apk upgrade --no-cache \
    && apk add --no-cache git ca-certificates tini \
    && addgroup -g 65532 -S nonroot \
    && adduser -u 65532 -S nonroot -G nonroot \
    && mkdir -p /vault /data \
    && chown 65532:65532 /vault /data

# One layer: on the base's, the upgrade would add the packages it changes
# a second time (6 MB more, seen on 2026-11-21).
FROM scratch AS runtime
COPY --from=runtime-root / /
ENV PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

COPY --from=go-builder /out/gosidian /gosidian

# The official MCP Registry verifies ownership of an OCI package by reading
# this label from the referenced image; it must equal the server name in
# server.json (IMP-093).
LABEL io.modelcontextprotocol.server.name="io.github.daniele-chiappa/gosidian"

USER 65532:65532
# /data is the recommended mount for GOSIDIAN_STATE_DIR (ADR-023): mount a
# volume there and set the env to keep credentials, config, audit log and
# index out of the vault. Deliberately not a VOLUME — an anonymous volume
# would hide the choice; the default state dir stays <vault>/.gosidian.
WORKDIR /data
VOLUME ["/vault"]

# MCP is served on the web port (/mcp). The deprecated standalone SSE
# listener stays off unless GOSIDIAN_MCP_ADDR is set (IMP-038).
ENV GOSIDIAN_VAULT=/vault \
    GOSIDIAN_ADDR=:8080

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/gosidian","healthcheck"]

# tini is PID 1: it reaps the processes git leaves orphaned, a helper for
# the remote after a failed push, which gosidian as PID 1 never did, and
# passes the signals on to gosidian (BUG-165).
ENTRYPOINT ["/sbin/tini", "--", "/gosidian"]
