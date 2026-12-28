FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-build
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json frontend/.npmrc ./frontend/
WORKDIR /src/frontend
RUN npm ci --no-audit --no-fund
WORKDIR /src
COPY backend ./backend
COPY frontend ./frontend
RUN cd frontend && npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS backend-build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend ./
COPY --from=frontend-build /src/backend/internal/web/dist ./internal/web/dist
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -buildvcs=false -ldflags="-s -w" \
    -o /out/notes-core ./cmd/server

FROM rust:1.88-alpine AS embeddings-build
RUN apk add --no-cache build-base ca-certificates
WORKDIR /src/embedding-worker
COPY embedding-worker/Cargo.toml embedding-worker/Cargo.lock ./
# Compile dependencies in a separate cached layer. Source edits then rebuild only the worker crate.
RUN mkdir src && printf '%s\n' 'fn main() {}' > src/main.rs && cargo build --locked --release
RUN rm -rf src
COPY embedding-worker/src ./src
# COPY preserves source mtimes, which can be older than the dummy build above.
# Touch the sources so Cargo replaces the stub binary instead of reusing it.
RUN find src -type f -exec touch {} + && cargo build --locked --release

FROM alpine:3.22 AS runtime
RUN apk add --no-cache ca-certificates \
    && update-ca-certificates \
    && addgroup -S -g 10001 notes \
    && adduser -S -D -H -u 10001 -G notes notes \
    && mkdir -p /data \
    && chown -R 10001:10001 /data

ENV HOME=/data \
    HF_HOME=/data/.cache/huggingface
COPY --from=backend-build --chown=10001:10001 /out/notes-core /usr/local/bin/notes-core
COPY --from=embeddings-build --chown=10001:10001 /src/embedding-worker/target/release/notes-embeddings /usr/local/bin/notes-embeddings

USER 10001:10001
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/api/health || exit 1

ENTRYPOINT ["/usr/local/bin/notes-core"]
CMD ["-addr", "0.0.0.0:8080", "-db", "/data/notes.db", "-blobs", "/data/blobs"]
