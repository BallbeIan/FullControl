#!/bin/sh
# Installs the FullControl wake relay as a systemd service on a Linux machine that is always on (a Proxmox host, a Raspberry Pi, a
# Debian or Ubuntu container...). Run as root:
#
#   curl -fsSL https://github.com/BallbeIan/FullControl/releases/latest/download/install-relay.sh | sh
#
# In a Proxmox container: it needs its own address on the home network (bridged, e.g. vmbr0, not a private NAT bridge) and systemd
# (Debian or Ubuntu template, not Alpine).
#
# The machine must be on the same home network as the PCs you want to wake, and reachable from your phone (for example with
# Tailscale installed on it). The relay listens on port 9443 and does nothing but send Wake-on-LAN packets.
set -eu

[ "$(id -u)" -eq 0 ] || { echo "Run this as root (for example: sudo sh install-relay.sh)." >&2; exit 1; }
command -v systemctl >/dev/null || { echo "This needs systemd." >&2; exit 1; }

case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "Unsupported processor: $(uname -m)" >&2; exit 1 ;;
esac

base="${FULLCONTROL_RELAY_BASE:-https://github.com/BallbeIan/FullControl/releases/latest/download}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
name="FullControl-relay-linux-$arch"

echo "Downloading $name ..."
curl -fsSL -o "$tmp/$name" "$base/$name"
curl -fsSL -o "$tmp/$name.sha256" "$base/$name.sha256"
(cd "$tmp" && sha256sum -c "$name.sha256") || { echo "The download does not match its checksum; not installing." >&2; exit 1; }

install -m 0755 "$tmp/$name" /usr/local/bin/fullcontrol-relay
mkdir -p /etc/fullcontrol-relay
chmod 700 /etc/fullcontrol-relay

cat > /etc/systemd/system/fullcontrol-relay.service <<'UNIT'
[Unit]
Description=FullControl wake relay (sends Wake-on-LAN packets for the phone app)
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/fullcontrol-relay serve
Restart=always
RestartSec=5
# It only needs to listen on a port and send UDP packets (AF_NETLINK is how Go lists the network interfaces).
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ReadWritePaths=/etc/fullcontrol-relay
ProtectKernelTunables=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable --now fullcontrol-relay
sleep 1
if ! systemctl is-active --quiet fullcontrol-relay; then
  # Some containers (unprivileged LXC without "nesting") refuse systemd's sandbox settings. Try again without them: the relay still
  # only listens on one port and sends UDP packets.
  echo "The service did not start with the sandbox settings; trying without them ..."
  sed -i '/^NoNewPrivileges=/d;/^ProtectSystem=/d;/^ProtectHome=/d;/^PrivateTmp=/d;/^ReadWritePaths=/d;/^ProtectKernel/d;/^ProtectControlGroups=/d;/^RestrictAddressFamilies=/d' /etc/systemd/system/fullcontrol-relay.service
  systemctl daemon-reload
  systemctl restart fullcontrol-relay
  sleep 1
  systemctl is-active --quiet fullcontrol-relay || { echo "The service did not start: journalctl -u fullcontrol-relay" >&2; exit 1; }
fi

echo
/usr/local/bin/fullcontrol-relay pair
