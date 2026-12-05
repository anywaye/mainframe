#!/usr/bin/env bash
# Keep k3s multi-node networking healthy across reboots.
# Usage: k3s-network.sh [--check|--forward-only|--fdb-only]
set -uo pipefail

MODE="fix"
case "${1:-}" in
  --check) MODE="check" ;;
  --forward-only) MODE="forward" ;;
  --fdb-only) MODE="fdb" ;;
  "") ;;
  *) echo "[k3s-net] unknown argument: $1" >&2; exit 2 ;;
esac

FORWARD_UNIT=/etc/systemd/system/mainframe-forward.service
NETWORK_UNIT=/etc/systemd/system/mainframe-k3s-network.service
FORWARD_BIN=/usr/local/sbin/mainframe-forward
NETWORK_BIN=/usr/local/sbin/mainframe-k3s-network

log() { echo "[k3s-net] $*"; }

install_units() {
  cat > "$FORWARD_BIN" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
iptables -P FORWARD ACCEPT
ip6tables -P FORWARD ACCEPT 2>/dev/null || true
EOF
  chmod 755 "$FORWARD_BIN"

  # Keep a persistent copy: /tmp/mainframe-assets may be gone after a reboot.
  if [ "$(readlink -f "$0")" != "$NETWORK_BIN" ]; then
    install -m 755 "$0" "$NETWORK_BIN"
  fi

  cat > "$FORWARD_UNIT" <<'EOF'
[Unit]
Description=Mainframe: allow forwarded traffic for k3s/flannel
After=ufw.service docker.service k3s.service k3s-agent.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/mainframe-forward
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
EOF

  cat > "$NETWORK_UNIT" <<'EOF'
[Unit]
Description=Mainframe: reconcile k3s VXLAN peer routes
After=k3s.service k3s-agent.service mainframe-forward.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/mainframe-k3s-network --fdb-only
RemainAfterExit=yes
Restart=on-failure
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload 2>/dev/null || true
  systemctl enable mainframe-forward.service mainframe-k3s-network.service >/dev/null 2>&1 || true
  systemctl restart mainframe-forward.service >/dev/null 2>&1 || true
}

check_state() {
  local rc=0
  if ! systemctl is-enabled --quiet mainframe-forward.service 2>/dev/null; then
    log "mainframe-forward.service is not enabled"
    rc=1
  fi
  if ! systemctl is-enabled --quiet mainframe-k3s-network.service 2>/dev/null; then
    log "mainframe-k3s-network.service is not enabled"
    rc=1
  fi
  if ! iptables -L FORWARD -n 2>/dev/null | head -1 | grep -q "policy ACCEPT"; then
    log "FORWARD policy is not ACCEPT"
    rc=1
  fi
  if [ -f /etc/default/ufw ] && ! grep -q '^DEFAULT_FORWARD_POLICY="ACCEPT"' /etc/default/ufw; then
    log "DEFAULT_FORWARD_POLICY is not ACCEPT"
    rc=1
  fi
  return "$rc"
}

# Flannel does not always add a replacement node's VtepMAC to the VXLAN FDB
# on existing peers. Derive each peer's MAC and public IP from its flannel
# annotations and make sure flannel.1 can reach it.
ensure_fdb() {
  command -v k3s >/dev/null 2>&1 || return 0
  command -v bridge >/dev/null 2>&1 || return 0
  ip link show flannel.1 >/dev/null 2>&1 || return 0

  local nodes
  nodes=$(k3s kubectl get nodes -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.metadata.annotations.flannel\.alpha\.coreos\.com/public-ip}{"\t"}{.metadata.annotations.flannel\.alpha\.coreos\.com/backend-data}{"\n"}{end}' 2>/dev/null) || return 0
  [ -z "$nodes" ] && return 0

  local self local_ips fdb
  self=$(hostname)
  local_ips=" $(hostname -I 2>/dev/null) "
  fdb=$(bridge fdb show dev flannel.1 2>/dev/null) || return 0

  local missing=0
  local name public backend mac
  while IFS=$'\t' read -r name public backend; do
    [ -z "$name" ] && continue
    [ "$name" = "$self" ] && continue
    [ -z "$public" ] && continue
    case "$local_ips" in *" $public "*) continue ;; esac
    mac=$(printf '%s' "$backend" | sed -n 's/.*"VtepMAC":"\([^"]*\)".*/\1/p' | tr 'A-F' 'a-f')
    [ -z "$mac" ] && continue
    if printf '%s\n' "$fdb" | grep -qi "^$mac .*dst $public"; then
      continue
    fi
    if [ "$MODE" = "check" ]; then
      log "missing VXLAN FDB route $mac -> $public ($name)"
      missing=1
    else
      bridge fdb replace "$mac" dst "$public" dev flannel.1 2>/dev/null || true
    fi
  done <<< "$nodes"
  return "$missing"
}

if [ "$MODE" = "check" ]; then
  rc=0
  check_state || rc=1
  ensure_fdb || rc=1
  exit "$rc"
fi

if [ "$MODE" = "fdb" ]; then
  ensure_fdb
  exit 0
fi

install_units
if [ "$MODE" = "forward" ]; then
  log "forwarding policy installed"
  exit 0
fi

ensure_fdb
log "k3s networking reconciled"
