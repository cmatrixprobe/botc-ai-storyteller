# ==============================================================================
# Stage 1: Build Vue 2 Frontend (native BUILDPLATFORM; output is static HTML/JS/CSS)
# ==============================================================================
FROM --platform=$BUILDPLATFORM node:20-alpine AS frontend-builder

WORKDIR /app/frontend

COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --registry=https://registry.npmjs.org --no-audit --no-fund

COPY frontend/ ./
# Ensure local dev overrides never leak into the NAS production image
RUN rm -f .env.local
ENV NODE_OPTIONS="--openssl-legacy-provider"
ENV VUE_APP_SAME_ORIGIN="true"
RUN npm run build

# ==============================================================================
# Stage 2: Build Go Backend (native cross-compile to linux/amd64 & linux/arm64)
# ==============================================================================
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS backend-builder

WORKDIR /app/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/agentdm ./cmd/server

# ==============================================================================
# Stage 3: Minimal Runtime (~30MB single container: Frontend + API + WebSocket)
# ==============================================================================
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -S botc && adduser -S -G botc botc

WORKDIR /app

COPY --from=backend-builder /out/agentdm /app/agentdm
COPY --from=frontend-builder /app/frontend/dist /app/static

RUN mkdir -p /app/data && chown -R botc:botc /app
USER botc

ENV HTTP_ADDR=":8080" \
    STATIC_DIR="/app/static" \
    DATA_DIR="/app/data" \
    DB_DSN="memory" \
    RABBITMQ_URL="" \
    QDRANT_HOST="" \
    TRACE_STDOUT="false" \
    TZ="Asia/Shanghai"

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/health | grep -q ok || exit 1

ENTRYPOINT ["/app/agentdm"]
