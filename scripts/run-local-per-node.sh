#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if ! command -v go >/dev/null 2>&1; then
  echo "Go is required. Install Go 1.26 or newer, then rerun this script." >&2
  exit 1
fi

GO_VERSION="$(go env GOVERSION | sed 's/^go//')"
if [[ "$(printf '%s\n' "1.26" "$GO_VERSION" | sort -V | head -n1)" != "1.26" ]]; then
  echo "Go 1.26 or newer is required; detected $(go version)." >&2
  exit 1
fi

NODE_DIR="$ROOT/.per-node"
DATA_DIR="$NODE_DIR/data"
IDENTITY_FILE="$NODE_DIR/identity.seed"
BIN_DIR="$NODE_DIR/bin"
mkdir -p "$DATA_DIR" "$BIN_DIR"
chmod 700 "$NODE_DIR" "$DATA_DIR" "$BIN_DIR"

if [[ ! -s "$IDENTITY_FILE" ]]; then
  if ! command -v openssl >/dev/null 2>&1; then
    echo "OpenSSL is required to create the persistent node identity." >&2
    exit 1
  fi
  umask 077
  openssl rand -hex 32 > "$IDENTITY_FILE"
  chmod 600 "$IDENTITY_FILE"
  echo "Created a persistent local PER identity at $IDENTITY_FILE"
fi

export PER_PROVIDER_IDENTITY_SEED
PER_PROVIDER_IDENTITY_SEED="$(cat "$IDENTITY_FILE")"
export PER_PROVIDER_DATA_DIR="$DATA_DIR"
export GOMAXPROCS="${GOMAXPROCS:-2}"

echo "Building the laptop node (build parallelism: 2)..."
go build -p 2 -trimpath -o "$BIN_DIR/per-local-ipfs-node" ./cmd/per-local-ipfs-node

echo "Starting PER. Keep this terminal open; press Ctrl+C to stop."
exec "$BIN_DIR/per-local-ipfs-node"
