# Build Stage
FROM golang:1.27-alpine AS builder

WORKDIR /app

# Dependencies
COPY go.mod go.sum ./
RUN go mod download

# Source
COPY . .

# Build
RUN go build -o tusk ./cmd/tusk

# Runtime Stage
FROM alpine:3.24

WORKDIR /app

# Install PHP for the worker (and extensions as needed)
RUN apk add --no-cache \
    php83 \
    php83-ctype \
    php83-curl \
    php83-dom \
    php83-fileinfo \
    php83-mbstring \
    php83-openssl \
    php83-pdo \
    php83-phar \
    php83-session \
    php83-xml \
    php83-tokenizer

# Link php83 to php
RUN ln -sf /usr/bin/php83 /usr/bin/php

# Copy Engine Binary
COPY --from=builder /app/tusk /usr/local/bin/tusk

# Mount a modern application project at /app before running tusk start.
# The project supplies bootstrap/app.php; the Engine creates
# .tusk/runtime/worker.php there and RoadRunner runs it through PHP.
# This Engine image does not install a repository-owned project worker.

# Run as non-root user
RUN addgroup -S tusk && adduser -S -G tusk tusk && chown -R tusk:tusk /app
USER tusk

# Expose Port
EXPOSE 8080

# Entrypoint
CMD ["tusk", "start"]
