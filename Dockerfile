FROM node:22-bookworm-slim AS web-build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts
COPY workers/pi ./workers/pi
RUN npm run build:worker
COPY web ./web
RUN npm run build:web

FROM node:22-bookworm-slim AS production-deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts

FROM golang:1.26-bookworm AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web-build /src/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/groupbot ./cmd/groupbot

FROM node:22-bookworm-slim AS runtime
ENV GROUPBOT_DATA_DIR=/data \
    GROUPBOT_PI_WORKER=/app/workers/pi/dist/worker.js \
    GROUPBOT_LISTEN=0.0.0.0:8080
WORKDIR /app
COPY --from=production-deps --chown=node:node /app/node_modules ./node_modules
COPY --from=web-build --chown=node:node /src/workers/pi/dist ./workers/pi/dist
COPY --from=go-build --chown=node:node /out/groupbot ./groupbot
RUN mkdir -p /data && chown node:node /data
USER node
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/app/groupbot"]
CMD ["serve"]
