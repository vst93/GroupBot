# syntax=docker/dockerfile:1

# Build stages are pinned and cached separately from the runtime image so a
# change to Go code does not rebuild the web bundle and vice versa.
# Alpine build stages: smaller to pull, and the runtime binary is static anyway.
FROM node:22-alpine AS web-build
WORKDIR /src
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts
COPY web ./web
RUN npm run build:web

FROM golang:1.26.3-alpine AS go-build
WORKDIR /src
# Module download is cached across builds; go.sum pins the content.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY extensions ./extensions
# The embedded UI must exist before the Go build; it is a build output, not a
# source file, so it comes from the web stage rather than the build context.
COPY --from=web-build /src/internal/webui/dist ./internal/webui/dist
# -trimpath keeps host paths out; -s -w drop symbols. CGO stays off so the
# binary is static and can run on a scratch-like base.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/groupbot ./cmd/groupbot

# The runtime needs no Node at all: the web bundle is embedded in the Go binary
# and the Pi extension is embedded too, with typebox supplied by Pi itself. The
# previous image copied 51 MB of production node_modules that nothing read.
# Alpine rather than distroless: the binary is static, so the base only supplies
# /etc/passwd and a shell for debugging, and alpine is small and mirrored
# everywhere. ca-certificates is kept because Pi itself (when mounted in) and
# any future outbound call need a trust store; tzdata is not installed because
# the server stores UTC and the browser localizes.
FROM alpine:3.21 AS runtime
# No apk in the runtime stage: the trust store is copied from the Go builder,
# so a build never needs the Alpine package network.
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN adduser -D -u 10001 groupbot \
 && mkdir -p /data \
 && chown groupbot:groupbot /data
ENV GROUPBOT_DATA_DIR=/data \
    GROUPBOT_LISTEN=0.0.0.0:8080
COPY --from=go-build --chown=groupbot:groupbot /out/groupbot /app/groupbot
USER groupbot
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/app/groupbot"]
CMD ["serve"]
