# Build stage
FROM golang:1.27-alpine AS builder

WORKDIR /build

# Install git for version stamping
RUN apk add --no-cache git

# Configure Go proxy for China mainland
ENV GOPROXY=https://goproxy.cn,direct

# Copy dependency files first for better caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source
COPY . .

# Build binary with version stamping
# 版本必须写进 internal/version.Version：容器里 `xylem version` 要与
# 镜像 tag 中的版本一致（deploy/entrypoint.sh 与 make deploy 都会核这一项）。
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w -X github.com/eomecon/xylem/internal/version.Version=${VERSION}" \
    -o /xylem ./app

# Runtime stage
FROM alpine:3.20

# curl: HEALTHCHECK
RUN apk add --no-cache ca-certificates curl

# Create non-root user (compose overrides it with the host HOST_UID:HOST_GID)
RUN adduser -D -u 1000 xylem

# Startup checks run before the binary: data dir owner and version consistency.
COPY deploy/entrypoint.sh /usr/local/bin/xylem-entrypoint
RUN chmod 0755 /usr/local/bin/xylem-entrypoint

USER xylem

WORKDIR /home/xylem

# Copy binary from builder
COPY --from=builder /xylem /usr/local/bin/xylem

# Config directory (mount or copy config.json here)
RUN mkdir -p /home/xylem/.xylem && chown xylem:xylem /home/xylem/.xylem

# Expose gateway port
EXPOSE 10178

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD curl -f http://localhost:10178/health || exit 1

# Startup validation, then the gateway
ENTRYPOINT ["/usr/local/bin/xylem-entrypoint"]
CMD ["xylem", "serve", "--addr", ":10178"]
