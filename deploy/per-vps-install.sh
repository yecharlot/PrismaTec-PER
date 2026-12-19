#!/usr/bin/env bash
# Install a persistent PrismaTec PER libp2p node on Ubuntu (amd64/arm64).
# Run as root: sudo bash per-vps-install.sh
set -Eeuo pipefail

REPO_URL="https://github.com/yecharlot/PrismaTec-PER.git"
GIT_REF="${PER_GIT_REF:-main}"
LISTEN_PORT="${PER_LISTEN_PORT:-4001}"
GO_VERSION="1.26.12"
APP_ROOT="/opt/prismatec-per"
STATE_DIR="/var/lib/per"
CONFIG_DIR="/etc/per"
SERVICE_NAME="per-node"

log() { printf '[PER VPS] %s\n' "$*"; }
fail() { printf '[PER VPS] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || fail "Run with sudo: sudo bash $0"
[[ -r /etc/os-release ]] || fail "Cannot identify Linux distribution."
. /etc/os-release
[[ "${ID:-}" == "ubuntu" ]] || fail "This installer targets Ubuntu. Detected: ${PRETTY_NAME:-unknown}."
[[ "${VERSION_ID:-}" == "22.04" || "${VERSION_ID:-}" == "24.04" || "${VERSION_ID:-}" == "26.04" ]] || log "Ubuntu ${VERSION_ID:-unknown}: not one of the validated LTS targets; proceeding best-effort."
[[ "$LISTEN_PORT" =~ ^[0-9]+$ ]] || fail "PER_LISTEN_PORT must be numeric."
LISTEN_PORT_NUM=$((10#$LISTEN_PORT))
(( LISTEN_PORT_NUM >= 1024 && LISTEN_PORT_NUM <= 65535 )) || fail "PER_LISTEN_PORT must be 1024..65535."
LISTEN_PORT="$LISTEN_PORT_NUM"
[[ ! -e "$APP_ROOT" && ! -e "$CONFIG_DIR/$SERVICE_NAME.env" ]] || fail "Existing PER installation detected. This installer will not overwrite it."

case "$(uname -m)" in
  x86_64)
    GO_ARCH="amd64"
    GO_SHA="625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f"
    ;;
  aarch64|arm64)
    GO_ARCH="arm64"
    GO_SHA="f9d17b1a3568a74cf5ff519f43de64dd6b90460fb0fc875324b3df8aba991428"
    ;;
  *) fail "Unsupported CPU architecture: $(uname -m). Supported: x86_64, aarch64." ;;
esac

log "Installing OS prerequisites..."
export DEBIAN_FRONTEND=noninteractive
APT_PACKAGES=(ca-certificates curl git openssl tar)
if ! apt-get update; then
  log "APT update reported errors. Checking whether Ubuntu package indexes are still usable..."
  missing_packages=()
  for package in "${APT_PACKAGES[@]}"; do
    candidate="$(LC_ALL=C apt-cache policy "$package" 2>/dev/null | awk '/Candidate:/ { print $2; exit }')"
    if [[ -z "$candidate" || "$candidate" == "(none)" ]]; then
      missing_packages+=("$package")
    fi
  done
  if (( ${#missing_packages[@]} > 0 )); then
    fail "APT could not refresh package indexes and no cached candidate exists for: ${missing_packages[*]}. Repair or temporarily disable the failing APT source, run apt-get update, then retry. No APT source was modified by this installer."
  fi
  log "Continuing with available signed package indexes. Third-party APT sources were not changed."
fi
apt-get install -y --no-install-recommends "${APT_PACKAGES[@]}"

log "Installing verified Go $GO_VERSION ($GO_ARCH)..."
TOOL_ROOT="/opt/per-toolchain"
mkdir -p "$TOOL_ROOT"
TMP_ARCHIVE="$(mktemp)"
trap 'rm -f "$TMP_ARCHIVE"' EXIT
curl --fail --location --retry 3 --output "$TMP_ARCHIVE" "https://go.dev/dl/go${GO_VERSION}.linux-${GO_ARCH}.tar.gz"
printf '%s  %s\n' "$GO_SHA" "$TMP_ARCHIVE" | sha256sum --check --status || fail "Go archive SHA-256 mismatch."
mkdir -p "$TOOL_ROOT/go${GO_VERSION}"
tar -C "$TOOL_ROOT/go${GO_VERSION}" --strip-components=1 -xzf "$TMP_ARCHIVE"
ln -sfn "$TOOL_ROOT/go${GO_VERSION}" "$TOOL_ROOT/go"
export PATH="$TOOL_ROOT/go/bin:$PATH"
go version

log "Creating dedicated unprivileged service account and directories..."
if ! id per >/dev/null 2>&1; then
  useradd --system --home-dir "$STATE_DIR" --create-home --shell /usr/sbin/nologin per
fi
install -d -o root -g root -m 0755 "$APP_ROOT"
install -d -o per -g per -m 0750 "$STATE_DIR" "$STATE_DIR/data"
install -d -o root -g per -m 0750 "$CONFIG_DIR"

log "Fetching PER source ($GIT_REF)..."
git clone --depth 1 --branch "$GIT_REF" "$REPO_URL" "$APP_ROOT/src"
SOURCE_SHA="$(git -C "$APP_ROOT/src" rev-parse HEAD)"

log "Building PER node binary..."
cd "$APP_ROOT/src"
GOMAXPROCS=2 "$TOOL_ROOT/go/bin/go" build -p 2 -trimpath -ldflags="-s -w" -o "$APP_ROOT/per-node" ./cmd/per-local-ipfs-node
chown root:root "$APP_ROOT/per-node"
chmod 0755 "$APP_ROOT/per-node"

log "Creating persistent node identity and protected configuration..."
umask 077
IDENTITY_SEED="$(openssl rand -hex 32)"
ADMIN_TOKEN="$(openssl rand -hex 32)"
MCP_TOKEN="$(openssl rand -hex 32)"
cat > "$CONFIG_DIR/$SERVICE_NAME.env" <<EOF
PER_PROVIDER_IDENTITY_SEED=$IDENTITY_SEED
PER_PROVIDER_DATA_DIR=$STATE_DIR/data
PER_PROVIDER_STORAGE_MODE=pebble
PER_PROVIDER_DHT_STORAGE_MODE=pebble
PER_PROVIDER_LISTEN_PORT=$LISTEN_PORT
PER_ADMIN_HTTP_ADDR=127.0.0.1:8788
PER_ADMIN_TOKEN=$ADMIN_TOKEN
PER_MCP_TOKEN=$MCP_TOKEN
GOMAXPROCS=2
EOF
chown root:per "$CONFIG_DIR/$SERVICE_NAME.env"
chmod 0640 "$CONFIG_DIR/$SERVICE_NAME.env"
printf 'source_ref=%s\nsource_commit=%s\ngo_version=%s\n' "$GIT_REF" "$SOURCE_SHA" "$GO_VERSION" > "$APP_ROOT/BUILD-INFO"
chmod 0644 "$APP_ROOT/BUILD-INFO"

log "Installing systemd service..."
cat > "/etc/systemd/system/$SERVICE_NAME.service" <<EOF
[Unit]
Description=PrismaTec PER Persistent Entity Runtime node
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
User=per
Group=per
WorkingDirectory=$STATE_DIR
EnvironmentFile=$CONFIG_DIR/$SERVICE_NAME.env
ExecStart=$APP_ROOT/per-node
Restart=on-failure
RestartSec=5
TimeoutStopSec=90
KillSignal=SIGINT
LimitNOFILE=65536
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
ReadWritePaths=$STATE_DIR

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now "$SERVICE_NAME"
if ! systemctl is-active --quiet "$SERVICE_NAME"; then
  journalctl -u "$SERVICE_NAME" -n 60 --no-pager || true
  fail "PER node service did not remain active; inspect the journal above."
fi

if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
  log "Opening PER libp2p port $LISTEN_PORT/tcp and $LISTEN_PORT/udp in UFW..."
  ufw allow "$LISTEN_PORT/tcp" comment "PER libp2p TCP"
  ufw allow "$LISTEN_PORT/udp" comment "PER libp2p QUIC"
else
  log "UFW is not active; no host firewall rules were changed."
fi

log "Installation complete."
log "Node identity is stored in $CONFIG_DIR/$SERVICE_NAME.env (root:per, mode 0640). Back it up securely; never publish it."
log "Persistent Pebble data: $STATE_DIR/data"
log "Source commit: $SOURCE_SHA"
log "Listening port: $LISTEN_PORT/tcp and $LISTEN_PORT/udp (QUIC)"
log "Dashboard: http://127.0.0.1:8788/ (SSH tunnel required for remote access)"
log "MCP endpoint: http://127.0.0.1:8788/mcp (use the separate MCP bearer token in the protected env file)"
log "Admin/MCP credentials are stored in $CONFIG_DIR/$SERVICE_NAME.env; do not print or share that file."
log "Next: allow BOTH TCP and UDP $LISTEN_PORT in the VPS provider firewall/security group."
log "Check: systemctl status $SERVICE_NAME --no-pager"
log "Logs: journalctl -u $SERVICE_NAME -f"
log "DHT readiness: journalctl -u $SERVICE_NAME | grep PER_LOCAL_NODE_DHT_READY"
log "No Cloudflare, paid service, relay, Docker, or billing configuration was enabled."
