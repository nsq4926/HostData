# HostData Lite

[简体中文](README.zh-CN.md) · English

**HostData Lite** is a single-host monitoring and cooling-control stack for an always-on Debian 13 mini-PC. It is a specialized fork of [Netdata](https://github.com/netdata/netdata) 2.13 with a lightweight Go web gateway, a modern Chinese-language UI, and fan control backed by the [CoolerControl](https://gitlab.com/coolercontrol/coolercontrol) daemon.

It is designed for one trusted LAN host—not as a general replacement for upstream Netdata.

## Highlights

- **One unified UI, no login**: replaces the Netdata Cloud dashboard and the old static portal. All UI pages are in Simplified Chinese.
- **Fan control in the same page**: automatic curve editor, manual duty control, firmware/BIOS-auto reset, and live RPM/PWM/temperature display.
- **Lightweight by construction**: official dashboard, Netdata Cloud/ACLK, OTel, DEM, ML, StatsD, Python/Charts collectors and unneeded plugins are disabled or removed.
- **Keeps what this host needs**: systemd journal logs, eBPF (apps/socket/OOM, without cachestat chart bloat), Intel iGPU, NVMe, trusted temperatures, per-process resource usage.
- **Automatic service and port discovery**: systemd services, Docker containers and non-systemd listeners are discovered on the host; the UI shows their ports, collapses OS system services by default, and opens detected web UIs in one click.
- **Grouped processes and mobile-ready UI**: the processes page groups processes by software/service, Docker container, or kernel thread, with expandable groups, per-metric sorting, group/member search and process details. The key-services card has a fixed height and scrolls internally. All five pages (overview, fan, processes, hardware, logs) adapt from 360px phones with a drawer sidebar.
- **Fast initial load**: embedded Preact SPA is ~54.5 KB JavaScript + ~7.8 KB CSS gzipped; no 49 MB dashboard bundle.
- **Hardware-aware filtering**: bogus NCT6793D sensor channels are filtered by `sensors3.conf`; only `fan2`/`pwm2` and trusted temperature sources are used.

## Measured on the reference host

| Metric | Upstream Netdata 2.13.1 | HostData Lite |
|---|---:|---:|
| Charts | 3,003 | ~1,000 |
| `/api/v1/charts` payload | 4.2 MB | ~1.3 MB |
| Dashboard frontend | ~49 MB unpacked (~9.9 MB gzip) | ~62 KB gzip total |
| Plugin binaries | ~417 MB | ~219 MB install tree |
| Installed plugins | 20+ | 9 needed plugins |

These figures are from the reference Debian 13 host (i7-8850H, NCT6793D, NVMe, Intel UHD 630). Your host may differ.

## Architecture

```text
Browser (Chinese SPA: overview / fan / processes / hardware / logs)
    │  HTTP :80, single public origin
    ▼
hostdata-web  (Go single binary, embeds UI)
    ├─ /api/host/*  ──► hostdata agent (trimmed Netdata)  127.0.0.1:29999
    └─ /api/fan/*   ──► coolercontrold (fan backend)      127.0.0.1:11987
                        server-side Bearer token, no UI/login exposed
```

- **`hostdata.service`** — trimmed Netdata agent; loopback only.
- **`hostdata-web.service`** — static UI + API gateway; proxies Netdata and CoolerControl APIs on the same origin.
- **`coolercontrold.service`** — remains an independent process and the only PWM writer. Its standalone Web UI is not exposed; HostData uses server-side API tokens.
- **No reverse proxy required**: the gateway can listen directly on `:80`.

### Netdata fork changes

- Unauthenticated local requests receive full function access, removing the Netdata Cloud SSO requirement for `processes`, `systemd-journal`, `sensors`, etc.
- ACLK/Cloud thread disabled; official dashboard not built.
- Go plugin registry trimmed to `intelgpu` and `nvme`; go.d runtime charts and service discovery disabled.
- OTEL plugin and SNMP trap profile generator are not built or installed.
- `debugfs.plugin` prefers the user `sensors3.conf`; eBPF Go cachestat is off by default while apps/socket/OOM remain available.
- Plugin capabilities/setuid and file permissions follow the Debian package layout.

## Repository layout

```text
packaging/hostdata/        Build, install, systemd units, configs, token setup, docs
src/hostdata-web/          Go gateway (main.go, netdata.go, services.go, processes.go, fan.go, static.go)
  ui/                      Preact + Vite + uPlot Chinese SPA
src/collectors/...         Netdata fork patches
src/web/api/web_api.c      Local no-login function access
src/go/...                 Trimmed go.d registry, runtime policy
src/daemon/static_threads.c  ACLK disabled
```

## Requirements

- Debian 13 (or a compatible Linux with systemd)
- CMake, GCC/G++, Make
- Go **>= 1.27** (required by the Netdata fork)
- Rust/Cargo >= 1.91 (for Netdata's Rust components)
- Node.js 20 and npm (UI build)
- Build libraries:
  `libcurl4-openssl-dev uuid-dev zlib1g-dev libelf-dev libsystemd-dev libmnl-dev libpcre2-dev libcap-dev liblz4-dev libzstd-dev libbrotli-dev libyaml-dev libjson-c-dev libsqlite3-dev protobuf-compiler libprotobuf-dev clang llvm libbpf-dev autoconf automake libtool bison flex`

Initialize submodules once:

```bash
git submodule update --init --depth 1
```

## Build

```bash
./packaging/hostdata/compile.sh
```

Outputs:
- `build/netdata`
- `build/hostdata-web`
- `src/hostdata-web/ui/dist` (embedded into `hostdata-web`)

If `go` on `PATH` is older than 1.27, `compile.sh` looks for `~/.local/toolchains/go1.27.0/bin/go`; set `HOSTDATA_GO=/path/to/go` to override.

## Install / update

Run as root:

```bash
sudo ./packaging/hostdata/install.sh
# or install and start immediately:
sudo ./packaging/hostdata/install.sh --start
```

Installed layout:
- `/opt/hostdata/` — agent, gateway, plugins, config, runtime data
- `/opt/hostdata/etc/netdata/` — `netdata.conf`, `sensors3.conf`, `ebpf.d.conf`, `go.d/*.conf`
- `/etc/hostdata/hostdata-web.env` — gateway listen address and backend URLs
- `/etc/hostdata/coolercontrol.token` — CoolerControl API tokens (0600, created by setup)
- `/etc/systemd/system/hostdata.service`, `hostdata-web.service`

The installer sets plugin capabilities/setuid like the Debian Netdata package and prunes unused payloads.

## CoolerControl token setup

CoolerControl 5.2.1 requires authentication. Run once:

```bash
sudo hostdata-setup-fan
```

Enter the CoolerControl admin password (`CCAdmin`) at the prompt. The script:
1. Logs in once;
2. Deletes old `hostdata-*` tokens;
3. Creates a read-only and a read/write token;
4. Writes them to `/etc/hostdata/coolercontrol.token` (`0600`).

Only tokens are stored—not the password. The gateway reloads the file automatically; no restart is needed. The admin password itself can be set with CoolerControl's normal `--reset-password` + `POST /set-passwd` flow before running setup.

## Running

```bash
sudo systemctl enable --now hostdata hostdata-web
```

Gateway listen address is controlled by `HOSTDATA_WEB_LISTEN` in `/etc/hostdata/hostdata-web.env` (default in the packaged env file: `0.0.0.0:80`; repository binary default is `0.0.0.0:18080`). Change it to a high port if you do not want to bind `:80` as root.

Open `http://<host>/`.

### Fan control notes

- The reference mini-PC exposes only NCT6793D `fan2`/`pwm2`; other fan/pwm channels are unconnected or bogus.
- CoolerControl names the controllable speed channel `fan2`; sysfs uses `pwm2`.
- HostData creates/updates the profile `hostdata-curve` (“HostData 自动曲线”) and can apply manual duty, automatic curve, or hand control back to firmware/BIOS.
- Initial startup does not enable a curve automatically. If a curve is currently active, the UI shows it and allows switching modes.

## Security model

- **No built-in login** on the HostData UI, by design for a trusted LAN. Put your own HTTPS/auth reverse proxy in front if the host is reachable from untrusted networks.
- Netdata agent (`127.0.0.1:29999`) and CoolerControl (`127.0.0.1:11987`) listen on loopback only.
- CoolerControl's standalone UI is not exposed through HostData; all fan operations go through the gateway using server-side tokens.
- `coolercontrol.token` must remain readable only by root (`0600`). Never commit credentials, `.passwd`, or `coolercontrol.token` to this repository.

## Reference hardware

Tested on a SYWZ S210H mini-PC: Intel Core i7-8850H (6C/12T), 16 GB DDR4 (non-ECC), 512 GB NVMe, Intel UHD 630 iGPU, Nuvoton NCT6793D Super I/O (`nct6775` module), Debian 13, kernel 6.12.

## License and credits

HostData is based on [Netdata](https://github.com/netdata/netdata) (GPL-3.0-or-later) and integrates with [CoolerControl](https://gitlab.com/coolercontrol/coolercontrol) (GPL-3.0-or-later) as an external fan-control backend. The HostData gateway and UI additions in this repository are distributed under the same GPL-3.0-or-later terms. See `LICENSE`.
