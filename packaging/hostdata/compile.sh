#!/usr/bin/env bash
# Build HostData Lite: trimmed Netdata agent, Go gateway and embedded Preact UI.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BUILD_DIR="${HOSTDATA_BUILD_DIR:-$ROOT/build}"
PREFIX="${HOSTDATA_PREFIX:-/opt/hostdata}"
JOBS="${JOBS:-$(nproc)}"

GO_BIN="${HOSTDATA_GO:-}"
if [ -z "$GO_BIN" ]; then
  if command -v go >/dev/null 2>&1; then
    GO_BIN="$(command -v go)"
  elif [ -x "$HOME/.local/toolchains/go1.27.0/bin/go" ]; then
    GO_BIN="$HOME/.local/toolchains/go1.27.0/bin/go"
  else
    echo "error: Go >= 1.27 is required (set HOSTDATA_GO or install Go)" >&2
    exit 1
  fi
fi
GO_VER="$("$GO_BIN" env GOVERSION 2>/dev/null | sed 's/^go//')"
if [ -n "$GO_VER" ] && [ "$(printf '%s\n' "1.27.0" "$GO_VER" | sort -V | head -1)" != "1.27.0" ]; then
  if [ -x "$HOME/.local/toolchains/go1.27.0/bin/go" ]; then
    GO_BIN="$HOME/.local/toolchains/go1.27.0/bin/go"
  else
    echo "error: Go >= 1.27 required, found $GO_VER" >&2
    exit 1
  fi
fi
export PATH="$(dirname "$GO_BIN"):$HOME/.cargo/bin:$PATH"

echo "==> CMake configure (prefix=$PREFIX, build=$BUILD_DIR)"
cmake -S "$ROOT" -B "$BUILD_DIR" \
  -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_INSTALL_PREFIX="$PREFIX" \
  -DENABLE_DASHBOARD=OFF \
  -DENABLE_ML=OFF \
  -DENABLE_PLUGIN_OTEL=OFF \
  -DENABLE_PLUGIN_DEM=OFF \
  -DENABLE_PLUGIN_SCRIPTS=OFF \
  -DENABLE_PLUGIN_STATSD=OFF \
  -DENABLE_PLUGIN_IPMI=OFF \
  -DENABLE_PLUGIN_FREEIPMI=OFF \
  -DENABLE_PLUGIN_CUPS=OFF \
  -DENABLE_PLUGIN_NFACCT=OFF \
  -DENABLE_PLUGIN_PERF=OFF \
  -DENABLE_PLUGIN_SLABINFO=OFF \
  -DENABLE_PLUGIN_LOCAL_LISTENERS=OFF \
  -DENABLE_PLUGIN_PYTHON=OFF \
  -DENABLE_PLUGIN_CHARTS=OFF \
  -DENABLE_PLUGIN_CGROUP_NETWORK=OFF \
  -DENABLE_CGROUP_NAME=OFF \
  -DENABLE_PLUGIN_HA=OFF \
  -DENABLE_PLUGIN_WMI=OFF \
  -DENABLE_PLUGIN_IBM=OFF \
  -DENABLE_PLUGIN_NETFLOW=OFF \
  -DENABLE_PLUGIN_XENSTAT=OFF \
  -DENABLE_EXPORTER_PROMETHEUS_REMOTE_WRITE=OFF \
  -DENABLE_EXPORTER_MONGODB=OFF \
  -DENABLE_ND_MCP=OFF \
  -DENABLE_UNITTESTS=OFF \
  -DENABLE_SENTRY=OFF \
  -DENABLE_LOG2JOURNAL=OFF

echo "==> Build Netdata agent (jobs=$JOBS)"
cmake --build "$BUILD_DIR" -j"$JOBS"

echo "==> Build UI"
cd "$ROOT/src/hostdata-web/ui"
if [ ! -d node_modules ]; then
  npm ci --no-audit --no-fund 2>/dev/null || npm install --no-audit --no-fund
fi
npm run build

echo "==> Build hostdata-web gateway"
cd "$ROOT/src/hostdata-web"
CGO_ENABLED=0 "$GO_BIN" build -trimpath -ldflags "-s -w" -o "$BUILD_DIR/hostdata-web" .

echo "==> Build complete"
echo "    agent:   $BUILD_DIR/netdata"
echo "    gateway: $BUILD_DIR/hostdata-web"
echo "    ui:      $ROOT/src/hostdata-web/ui/dist"
