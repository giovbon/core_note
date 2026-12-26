#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
PORT="${E2E_PORT:-18765}"
RUN_DIR="$ROOT/.run/e2e"

rm -rf "$RUN_DIR"
mkdir -p "$RUN_DIR/data"

(cd "$ROOT/frontend" && npm run build)
(cd "$ROOT/backend" && go build -o "$RUN_DIR/notes-core" ./cmd/server)

exec "$RUN_DIR/notes-core" \
  -addr "127.0.0.1:$PORT" \
  -db "$RUN_DIR/data/e2e.db" \
  -blobs "$RUN_DIR/data/blobs"
