#!/usr/bin/env bash
# Firewall rules. Usage: firewall.sh <dev|prod> [tailscale-only|public|custom|k3s] [extra_ports] [db_from]
set -euo pipefail

MODE="${1:-dev}"
FIREWALL_MODE="${2:-}"
FIREWALL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Validate mode
if [ "$MODE" != "dev" ] && [ "$MODE" != "prod" ]; then
  echo "[firewall] ERROR: invalid mode '$MODE'. Use 'dev' or 'prod'." >&2
  exit 1
fi

# Validate firewall mode
if [ -n "$FIREWALL_MODE" ]; then
  case "$FIREWALL_MODE" in
    tailscale-only|public|custom|k3s) ;;
    *)
      echo "[firewall] ERROR: invalid firewall mode '$FIREWALL_MODE'. Use 'tailscale-only', 'public', 'custom', or 'k3s'." >&2
      exit 1
      ;;
  esac
fi
FIREWALL_EXTRA_PORTS="${3:-${FIREWALL_EXTRA_PORTS:-}}"
ALLOW_DB_FROM="${4:-${ALLOW_DB_FROM:-}}"

k3s_detected() {
  command -v k3s >/dev/null 2>&1 && return 0
  systemctl list-unit-files 2>/dev/null | grep -qE '^k3s(-agent)?\.service'
}

# Node addresses used for cluster traffic. An explicit K3S_PEER_IPS wins,
# otherwise ask k3s for every node's InternalIP. The tailnet range is always
# allowed as well, so a host remains reachable while the API is degraded.
k3s_peer_ips() {
  if [ -n "${K3S_PEER_IPS:-}" ]; then
    echo "$K3S_PEER_IPS" | tr ',' ' '
    return 0
  fi
  if command -v k3s >/dev/null 2>&1; then
    k3s kubectl get nodes -o jsonpath='{range .items[*]}{.status.addresses[?(@.type=="InternalIP")].address}{" "}{end}' 2>/dev/null | tr ',' ' '
  fi
}

# Idempotent: safe to call on a fresh reset or an already-active firewall.
apply_k3s_rules() {
  ufw allow 41641/udp comment 'Tailscale' >/dev/null
  ufw allow from 100.64.0.0/10 to any port 22 comment 'SSH via Tailscale' >/dev/null
  ufw allow 22/tcp comment 'SSH (break-glass, always open)' >/dev/null
  ufw allow 80/tcp comment 'HTTP' >/dev/null
  ufw allow 443/tcp comment 'HTTPS' >/dev/null
  ufw allow from 100.64.0.0/10 to any port 6443 proto tcp comment 'k3s API via Tailscale' >/dev/null
  ufw allow from 100.64.0.0/10 to any port 8472 proto udp comment 'Flannel VXLAN via Tailscale' >/dev/null

  local peers ip
  peers="$(k3s_peer_ips)"
  for ip in $peers; do
    [ -z "$ip" ] && continue
    ufw allow from "$ip" to any port 6443 proto tcp comment "k3s API from $ip" >/dev/null
    ufw allow from "$ip" to any port 2380 proto tcp comment "etcd peer from $ip" >/dev/null
    ufw allow from "$ip" to any port 10250 proto tcp comment "kubelet from $ip" >/dev/null
    ufw allow from "$ip" to any port 8472 proto udp comment "Flannel VXLAN from $ip" >/dev/null
  done

  if [ "${K3S_API_PUBLIC:-false}" = "true" ]; then
    ufw allow 6443/tcp comment 'k3s API (public)' >/dev/null
  fi

  echo "[firewall] Mode: k3s (SSH via Tailscale + break-glass, 80/443, peer-restricted cluster ports)"
  if [ -z "$peers" ]; then
    echo "[firewall] WARNING: no k3s node addresses discovered; only Tailscale can reach the API, kubelet and flannel."
    echo "[firewall] Set K3S_PEER_IPS (comma-separated) if the cluster spans public addresses."
  fi
}

# A k3s host must never run the narrow tailscale-only profile: it drops 6443,
# 2380 and 8472 and takes the cluster down until ufw is disabled.
if [ -z "$FIREWALL_MODE" ]; then
  if k3s_detected; then
    FIREWALL_MODE="k3s"
  elif [ "$MODE" = "prod" ]; then
    FIREWALL_MODE="tailscale-only"
  else
    FIREWALL_MODE="public"
  fi
fi
if k3s_detected && [ "$FIREWALL_MODE" = "tailscale-only" ]; then
  echo "[firewall] k3s detected: upgrading tailscale-only to the k3s profile."
  FIREWALL_MODE="k3s"
fi

if ! command -v ufw &>/dev/null; then
  apt-get install -y -qq ufw
fi

# --- Existing firewall detection ---
# Only an *active* firewall is preserved. An inactive ufw can still hold stale
# rules from a previous run; leaving it inactive would silently skip protection.
UFW_ACTIVE=false
if ufw status 2>/dev/null | grep -q "^Status: active"; then
  UFW_ACTIVE=true
fi

FORCE_FIREWALL="${FORCE_FIREWALL:-false}"
if [ "$UFW_ACTIVE" = "true" ] && [ "$FORCE_FIREWALL" != "true" ]; then
  echo "[firewall] Existing firewall rules detected:"
  ufw status numbered 2>/dev/null | grep -E "ALLOW|DENY" | while IFS= read -r line; do echo "  $line"; done
  echo "[firewall] Keeping existing rules."
  echo "[firewall] To rebuild from scratch: set FORCE_FIREWALL=true or use --force-firewall"
  # Even when preserving rules, ensure k3s/flannel prerequisites are in place:
  # ufw defaults FORWARD to DROP, which breaks pod-to-pod traffic across nodes.
  sed -i 's/^DEFAULT_FORWARD_POLICY=.*/DEFAULT_FORWARD_POLICY="ACCEPT"/' /etc/default/ufw 2>/dev/null || true
  if k3s_detected; then
    apply_k3s_rules
    if [ -f "$FIREWALL_DIR/k3s-network.sh" ]; then
      bash "$FIREWALL_DIR/k3s-network.sh" --forward-only >/dev/null 2>&1 || true
    fi
  else
    ufw allow 8472/udp comment 'Flannel VXLAN (k3s)' >/dev/null 2>&1 || true
  fi
  # rp_filter=1 drops decapsulated VXLAN packets; loosen for multi-homed/k3s hosts.
  if [ -f /etc/sysctl.d/99-mainframe.conf ]; then
    sed -i 's/^net.ipv4.conf.all.rp_filter = .*/net.ipv4.conf.all.rp_filter = 2/' /etc/sysctl.d/99-mainframe.conf 2>/dev/null || true
    sed -i 's/^net.ipv4.conf.default.rp_filter = .*/net.ipv4.conf.default.rp_filter = 2/' /etc/sysctl.d/99-mainframe.conf 2>/dev/null || true
    sysctl -w net.ipv4.conf.all.rp_filter=2 >/dev/null 2>&1 || true
  fi
  if [ -n "${PROJECT_DIR:-}" ]; then
    ufw status numbered > "$PROJECT_DIR/firewall.existing" 2>/dev/null || true
    echo "[firewall] Existing rules saved to $PROJECT_DIR/firewall.existing"
  fi
  exit 0
fi

ufw --force reset >/dev/null 2>&1
ufw default deny incoming
ufw default allow outgoing
ufw default allow routed

case "$FIREWALL_MODE" in
  tailscale-only)
    ufw allow 41641/udp comment 'Tailscale' >/dev/null
    ufw allow from 100.64.0.0/10 to any port 22 comment 'SSH via Tailscale' >/dev/null
    ufw allow 22/tcp comment 'SSH (break-glass, always open)' >/dev/null
    echo "[firewall] Mode: tailscale-only (SSH via Tailscale + break-glass on 22)"
    ;;
  public)
    ufw allow 80/tcp comment 'HTTP' >/dev/null
    ufw allow 443/tcp comment 'HTTPS' >/dev/null
    ufw allow 22/tcp comment 'SSH (break-glass)' >/dev/null
    ufw allow 41641/udp comment 'Tailscale' >/dev/null
    ufw allow 8472/udp comment 'Flannel VXLAN (k3s)' >/dev/null
    echo "[firewall] Mode: public (80/443 + SSH + Tailscale + flannel)"
    ;;
  k3s)
    apply_k3s_rules
    ;;
  custom)
    CONF="${SCRIPT_DIR:-.}/firewall.conf"
    if [ -f "$CONF" ]; then
      while IFS= read -r line; do
        line="${line%%#*}"
        line="$(echo "$line" | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
        [ -z "$line" ] && continue
        ufw $line 2>&1 | tail -1
      done < "$CONF"
      echo "[firewall] Mode: custom (from $CONF)"
    else
      echo "[firewall] custom mode but no firewall.conf found. Denying all."
    fi
    ;;
esac

# DB port allowlisting (from --allow-db-from)
if [ -n "$ALLOW_DB_FROM" ]; then
  ufw allow from "$ALLOW_DB_FROM" to any port 5432 proto tcp comment "PostgreSQL from $ALLOW_DB_FROM" >/dev/null
  ufw allow from "$ALLOW_DB_FROM" to any port 6432 proto tcp comment "PgBouncer from $ALLOW_DB_FROM" >/dev/null
  echo "[firewall] DB ports allowed from: $ALLOW_DB_FROM"
fi

# Extra ports
if [ -n "$FIREWALL_EXTRA_PORTS" ]; then
  IFS=',' read -ra PORTS <<< "$FIREWALL_EXTRA_PORTS"
  for port in "${PORTS[@]}"; do
    ufw allow "$port" comment "extra port" >/dev/null
  done
  echo "[firewall] Extra ports opened: $FIREWALL_EXTRA_PORTS"
fi

# Safety: verify SSH is working before enabling the firewall.
if [ "$FIREWALL_MODE" = "tailscale-only" ]; then
  if ! tailscale status >/dev/null 2>&1; then
    echo "[firewall] WARNING: Tailscale is not connected. tailscale-only mode will block ALL SSH."
    echo "[firewall] Aborting firewall enable. Fix Tailscale first, then re-run."
    exit 1
  fi
fi
if [ "$FIREWALL_MODE" = "k3s" ] || [ "$FIREWALL_MODE" = "tailscale-only" ]; then
  TS_IP=$(tailscale ip -4 2>/dev/null || echo "")
  if [ -n "$TS_IP" ]; then
    echo "[firewall] Tailscale IP: $TS_IP — SSH is allowed via Tailscale"
  elif [ "$FIREWALL_MODE" = "k3s" ]; then
    echo "[firewall] WARNING: no Tailscale IP; relying on the public break-glass SSH rule"
  else
    echo "[firewall] WARNING: No Tailscale IP. Cannot verify SSH access."
    echo "[firewall] Aborting firewall enable."
    exit 1
  fi
fi

# Persist FORWARD policy=ACCEPT (ufw defaults to DROP, breaks pod-to-pod traffic).
sed -i 's/^DEFAULT_FORWARD_POLICY=.*/DEFAULT_FORWARD_POLICY="ACCEPT"/' /etc/default/ufw 2>/dev/null || true
# Apply rp_filter=0/2 for multi-homed (k3s/flannel) hosts.
sysctl -w net.ipv4.conf.all.rp_filter=2 >/dev/null 2>&1 || true
sysctl -w net.ipv4.conf.default.rp_filter=2 >/dev/null 2>&1 || true

ufw --force enable
echo "[firewall] Firewall enabled"

# Post-enable verification: ensure SSH is still accessible.
sleep 2
if ss -tlnp 2>/dev/null | grep -q ':22 '; then
  echo "[firewall] SSH port 22 is listening: OK"
else
  echo "[firewall] WARNING: SSH port 22 is NOT listening after firewall enable!"
  echo "[firewall] Disabling firewall to prevent lockout..."
  ufw disable
  echo "[firewall] Firewall disabled for safety. Fix manually, then re-enable."
  exit 1
fi

# Persist FORWARD ACCEPT after ufw/docker at every boot. k3s sets it at
# startup, but ufw or docker can reset it to DROP on a later boot.
if k3s_detected && [ -f "$FIREWALL_DIR/k3s-network.sh" ]; then
  bash "$FIREWALL_DIR/k3s-network.sh" --forward-only >/dev/null 2>&1 || true
fi
