#!/usr/bin/env bash
# Install HostData Lite to /opt/hostdata (side-by-side with the existing stack).
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
  echo "error: run as root (sudo $0)" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BUILD_DIR="${HOSTDATA_BUILD_DIR:-$ROOT/build}"
PREFIX="${HOSTDATA_PREFIX:-/opt/hostdata}"
CONFIG_DIR="${HOSTDATA_CONFIG_DIR:-/etc/hostdata}"
START=0
for arg in "$@"; do
  case "$arg" in
    --start) START=1 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

if [ ! -x "$BUILD_DIR/netdata" ] || [ ! -x "$BUILD_DIR/hostdata-web" ]; then
  echo "error: build artifacts not found in $BUILD_DIR; run packaging/hostdata/compile.sh first" >&2
  exit 1
fi

echo "==> Installing Netdata agent to $PREFIX"
cmake --install "$BUILD_DIR" >/dev/null

echo "==> Installing hostdata-web"
install -d -m 0755 "$PREFIX/usr/sbin"
install -m 0755 "$BUILD_DIR/hostdata-web" "$PREFIX/usr/sbin/hostdata-web"

echo "==> Pruning unused payload"
PLUGINS="$PREFIX/usr/libexec/netdata/plugins.d"
rm -f "$PLUGINS/otelcol.plugin" "$PLUGINS/netdata-otelcol" "$PLUGINS/snmp-trap-profile-gen" \
      "$PLUGINS/cgroup-name" "$PLUGINS/cgroup-network-helper.sh" "$PLUGINS/get-kubernetes-labels.sh" \
      "$PLUGINS/alarm-notify.sh"
rm -rf "$PREFIX/usr/lib/netdata/conf.d/otelcol" "$PREFIX/usr/lib/netdata/conf.d/otelcol.conf" \
       "$PREFIX/etc/netdata/otelcol" "$PREFIX/etc/netdata/statsd.d" \
       "$PREFIX/usr/lib/netdata/conf.d/statsd.d"

echo "==> Configuring plugin privileges"
if ! getent group netdata >/dev/null 2>&1; then
  groupadd --system netdata
fi
if ! id netdata >/dev/null 2>&1; then
  useradd --system --gid netdata --no-create-home --shell /usr/sbin/nologin netdata
fi
chown -R root:netdata "$PLUGINS"
chmod 0750 "$PLUGINS/apps.plugin" "$PLUGINS/debugfs.plugin" "$PLUGINS/network-viewer.plugin" \
           "$PLUGINS/systemd-journal.plugin" "$PLUGINS/systemd-units.plugin" "$PLUGINS/go.d.plugin"
SETCAP="$(command -v setcap || true)"
if [ -z "$SETCAP" ] && [ -x /usr/sbin/setcap ]; then SETCAP=/usr/sbin/setcap; fi
if [ -n "$SETCAP" ]; then
  "$SETCAP" cap_dac_read_search,cap_sys_ptrace=ep "$PLUGINS/apps.plugin" || true
  "$SETCAP" cap_dac_read_search,cap_audit_control=ep "$PLUGINS/debugfs.plugin" || true
  "$SETCAP" cap_dac_read_search,cap_net_admin,cap_net_raw,cap_net_bind_service=eip "$PLUGINS/go.d.plugin" || true
  "$SETCAP" cap_sys_admin,cap_sys_ptrace,cap_dac_read_search=ep "$PLUGINS/network-viewer.plugin" || true
  "$SETCAP" cap_dac_read_search=ep "$PLUGINS/systemd-journal.plugin" || true
else
  echo "warning: setcap not found; plugins may lack privileges" >&2
fi
# eBPF plugins and ndsudo run setuid root, like the Debian package.
for f in ebpf.plugin ebpf-go.plugin ndsudo; do
  if [ -f "$PLUGINS/$f" ]; then
    chown root:netdata "$PLUGINS/$f"
    chmod 4750 "$PLUGINS/$f"
  fi
done
# Remove stock go.d collector configs for collectors that were trimmed out.
if [ -d "$PREFIX/usr/lib/netdata/conf.d/go.d" ]; then
  find "$PREFIX/usr/lib/netdata/conf.d/go.d" -maxdepth 1 -type f -name '*.conf' \
    ! -name 'intelgpu.conf' ! -name 'nvme.conf' -delete
fi
rm -f "$PREFIX/usr/lib/netdata/conf.d/health.d/systemdunits.conf"

echo "==> Installing HostData configuration"
install -d -m 0755 "$PREFIX/etc/netdata/go.d"
install -m 0644 "$HERE/netdata.conf" "$PREFIX/etc/netdata/netdata.conf"
install -m 0644 "$HERE/sensors3.conf" "$PREFIX/etc/netdata/sensors3.conf"
install -m 0644 "$HERE/ebpf.d.conf" "$PREFIX/etc/netdata/ebpf.d.conf"
install -m 0644 "$HERE/intelgpu.conf" "$PREFIX/etc/netdata/go.d/intelgpu.conf"
install -m 0644 "$HERE/nvme.conf" "$PREFIX/etc/netdata/go.d/nvme.conf"
rm -f "$PREFIX/etc/netdata/go.d/systemdunits.conf"
install -d -m 0775 "$PREFIX/var/cache/netdata" "$PREFIX/var/lib/netdata" "$PREFIX/var/log/netdata" "$PREFIX/var/run/netdata"
install -d -m 0755 "$CONFIG_DIR"
install -m 0644 "$HERE/hostdata-web.env" "$CONFIG_DIR/hostdata-web.env"
install -d -m 0755 "$PREFIX/lib/hostdata"
install -m 0755 "$HERE/setup-fan-token.py" "$PREFIX/lib/hostdata/setup-fan-token.py"
ln -sfn "$PREFIX/lib/hostdata/setup-fan-token.py" /usr/local/bin/hostdata-setup-fan

echo "==> Installing systemd units"
install -m 0644 "$HERE/hostdata.service" /etc/systemd/system/hostdata.service
install -m 0644 "$HERE/hostdata-web.service" /etc/systemd/system/hostdata-web.service
systemctl daemon-reload

echo
echo "Installed. Next steps:"
echo "  1. CoolerControl API tokens (first install only):  sudo hostdata-setup-fan"
echo "  2. Start services:            sudo systemctl enable --now hostdata hostdata-web"
echo "  3. Open UI:                   http://<host>/   (gateway listens on :80 via /etc/hostdata/hostdata-web.env)"
if [ "$START" = "1" ]; then
  systemctl enable --now hostdata hostdata-web
fi
