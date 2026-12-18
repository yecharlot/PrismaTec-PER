#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if ! command -v go >/dev/null 2>&1; then
  echo "Go 1.26 or newer is required." >&2
  exit 1
fi

if [[ "$#" -lt 2 ]]; then
  echo "Usage: $0 <CID> <node-A-multiaddress>" >&2
  echo "Example: $0 bafk... /ip4/127.0.0.1/tcp/34551/p2p/12D3KooW..." >&2
  exit 2
fi

export GOMAXPROCS="${GOMAXPROCS:-2}"
mkdir -p .per-node-verifier/bin
echo "Building independent PER verifier (build parallelism: 2)..."
go build -p 2 -trimpath -o .per-node-verifier/bin/per-node-verify ./cmd/per-node-verify
exec ./.per-node-verifier/bin/per-node-verify --cid "$1" --provider-address "$2"
