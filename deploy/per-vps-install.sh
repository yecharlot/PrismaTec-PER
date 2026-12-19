#!/usr/bin/env bash
# Download and start the prebuilt static PER VPS node.
# Run as the normal VPS user; sudo is neither needed nor accepted.
set -Eeuo pipefail

REPO="yecharlot/PrismaTec-PER"
RELEASE_TAG="${PER_RELEASE_TAG:-vps-latest}"
LISTEN_PORT="${PER_LISTEN_PORT:-4001}"
APP_HOME="${PER_HOME:-$HOME/.local/share/prismatec-per}"
BIN_NAME=""

log() { printf '[PER VPS] %s\n' "$*"; }
fail() { printf '[PER VPS] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $EUID -ne 0 ]] || fail "Do not use sudo or root. Run this installer as your normal VPS user."
[[ -n "${HOME:-}" && -d "$HOME" && -w "$HOME" ]] || fail "HOME must be a writable user directory."
[[ "$LISTEN_PORT" =~ ^[0-9]+$ ]] || fail "PER_LISTEN_PORT must be numeric."
PORT_NUM=$((10#$LISTEN_PORT))
(( PORT_NUM >= 1024 && PORT_NUM <= 65535 )) || fail "PER_LISTEN_PORT must be between 1024 and 65535."
LISTEN_PORT="$PORT_NUM"

for tool in curl sha256sum od nohup; do
  command -v "$tool" >/dev/null 2>&1 || fail "Required host utility '$tool' is missing. Install/provide it yourself; PER will not modify the OS."
done

case "$(uname -m)" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) fail "Unsupported architecture: $(uname -m). Supported: x86_64 and aarch64." ;;
esac
BIN_NAME="per-node-linux-$ARCH"

[[ ! -e "$APP_HOME" ]] || fail "PER directory already exists at $APP_HOME. It will not be overwritten."

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/per-vps.XXXXXXXX")"
trap 'rm -rf "$TMP_DIR"' EXIT

BASE_URL="https://github.com/$REPO/releases/download/$RELEASE_TAG"
log "Downloading prebuilt static PER binary for linux/$ARCH ($RELEASE_TAG)..."
curl --fail --location --retry 3 --silent --show-error "$BASE_URL/$BIN_NAME" -o "$TMP_DIR/$BIN_NAME"
curl --fail --location --retry 3 --silent --show-error "$BASE_URL/$BIN_NAME.sha256" -o "$TMP_DIR/$BIN_NAME.sha256"

EXPECTED="$(tr -d '[:space:]' < "$TMP_DIR/$BIN_NAME.sha256")"
[[ "$EXPECTED" =~ ^[[:xdigit:]]{64}$ ]] || fail "Release checksum file is invalid."
printf '%s  %s\n' "$EXPECTED" "$TMP_DIR/$BIN_NAME" | sha256sum --check --status || fail "Static binary SHA-256 verification failed."

mkdir -p "$APP_HOME/bin" "$APP_HOME/data" "$APP_HOME/logs"
install -m 0755 "$TMP_DIR/$BIN_NAME" "$APP_HOME/bin/per-node"
printf '%s\n' "$RELEASE_TAG" > "$APP_HOME/RELEASE"
chmod 0600 "$APP_HOME/RELEASE"

CONFIG="$APP_HOME/per-node.env"
if [[ ! -e "$CONFIG" ]]; then
  umask 077
  IDENTITY_SEED="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
  ADMIN_TOKEN="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
  MCP_TOKEN="$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')"
  {
    printf 'PER_PROVIDER_IDENTITY_SEED=%s\n' "$IDENTITY_SEED"
    # Bash-escape the path so sourcing this private env file also works with spaces.
    printf 'PER_PROVIDER_DATA_DIR=%q\n' "$APP_HOME/data"
    printf 'PER_PROVIDER_STORAGE_MODE=pebble\n'
    printf 'PER_PROVIDER_DHT_STORAGE_MODE=pebble\n'
    # Optional: quote the full semicolon-separated RootCID=PeerID allowlist when editing.
    printf 'PER_PROVIDER_CUSTODY_ALLOWLIST=""\n'
    printf 'PER_PROVIDER_LISTEN_PORT=%s\n' "$LISTEN_PORT"
    # Optional public IP or DNS multiaddresses; edit later without changing node identity.
    printf 'PER_PROVIDER_ANNOUNCE_ADDRS=""\n'
    printf 'PER_ADMIN_HTTP_ADDR=127.0.0.1:8788\n'
    # Public app serving stays disabled until the operator explicitly configures both values.
    printf 'PER_APP_HTTP_ADDR=""\n'
    printf 'PER_APP_ANS_SCOPE=""\n'
    printf 'PER_ADMIN_TOKEN=%s\n' "$ADMIN_TOKEN"
    printf 'PER_MCP_TOKEN=%s\n' "$MCP_TOKEN"
    printf 'GOMAXPROCS=2\n'
  } > "$CONFIG"
  chmod 0600 "$CONFIG"
else
  fail "Configuration already exists at $CONFIG. Refusing to replace identity or credentials."
fi

# Load the persistent node configuration into this process only.
set -a
# shellcheck disable=SC1090
. "$CONFIG"
set +a

PID_FILE="$APP_HOME/per-node.pid"
LOG_FILE="$APP_HOME/logs/per-node.log"
if [[ -f "$PID_FILE" ]] && kill -0 "$(cat "$PID_FILE")" 2>/dev/null; then
  fail "PER already appears to be running (PID $(cat "$PID_FILE"))."
fi
rm -f "$PID_FILE"

log "Starting PER in the background..."
nohup "$APP_HOME/bin/per-node" >> "$LOG_FILE" 2>&1 < /dev/null &
PID=$!
printf '%s\n' "$PID" > "$PID_FILE"
chmod 0600 "$PID_FILE"

sleep 2
if ! kill -0 "$PID" 2>/dev/null; then
  rm -f "$PID_FILE"
  tail -n 60 "$LOG_FILE" >&2 || true
  fail "PER exited during startup. See $LOG_FILE."
fi

log "PER process started (PID $PID)."
log "Binary: $APP_HOME/bin/per-node"
log "Persistent Pebble data: $APP_HOME/data"
log "Logs: $LOG_FILE"
log "Identity and private tokens: $CONFIG (mode 0600; never share it)."
log "Dashboard: http://127.0.0.1:8788/ (use an SSH tunnel; do not expose this port)."
log "MCP: http://127.0.0.1:8788/mcp (separate MCP bearer token in the protected config)."
log "Network: allow TCP and UDP $LISTEN_PORT in the VPS provider firewall if you want inbound peer connectivity."
log "Stop: kill \$(cat \"$PID_FILE\")"
log "No OS packages, users, services, firewall rules, repositories, or system configuration were changed."
