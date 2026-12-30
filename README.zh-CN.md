# HostData Lite

简体中文 · [English](README.md)

**HostData Lite** 是一套面向单台常开 Debian 13 迷你主机的监控与温控一体化方案。它基于 [Netdata](https://github.com/netdata/netdata) 2.13 做精简定制，配合轻量 Go Web 网关、现代化中文前端，并以 [CoolerControl](https://gitlab.com/coolercontrol/coolercontrol) 守护进程作为风扇控制后端。

本项目面向少量可信局域网主机，不是上游 Netdata 的通用替代品。

## 主要特性

- **统一界面、无需登录**：替代 Netdata Cloud 官方 dashboard 和旧静态门户，全部页面为简体中文。
- **页面内直接控风扇**：自动曲线编辑、手动占空比、恢复主板固件自动模式，实时显示 RPM / PWM / 温度。
- **真正精简**：关闭或移除官方 dashboard、Netdata Cloud/ACLK、OTel、DEM、ML、StatsD、Python、Charts 以及本机不需要的插件。
- **保留必要能力**：systemd journal 系统日志、eBPF（apps/socket/OOM，关闭 cachestat 避免大量缓存图表）、Intel 核显、NVMe、可信温度传感器、进程级资源占用。
- **服务与端口自动发现**：自动发现主机上的 systemd 服务、Docker 容器和非 systemd 监听进程，展示监听端口；系统基础服务默认折叠，识别到 Web 页面可一键跳转。
- **进程分组与移动端适配**：进程页按软件/服务、Docker 容器和内核线程归组，支持分组展开/收起、同指标排序、按组或成员搜索和进程详情；关键服务卡片固定高度并在卡片内滚动；总览、风扇控制、进程、硬件与存储、系统日志五个页面均适配 360px 起的手机屏幕，侧栏切换为抽屉。
- **首屏加载快**：内嵌 Preact SPA 压缩后约 54.5 KB JavaScript + 7.8 KB CSS，不再下载约 49 MB 的官方 dashboard 静态资源。
- **按本机硬件过滤**：`sensors3.conf` 过滤 NCT6793D 假传感器通道，只使用 `fan2`/`pwm2` 和可信温度源。

## 参考主机实测数据

| 指标 | 上游 Netdata 2.13.1 | HostData Lite |
|---|---:|---:|
| 图表总数 | 3,003 | 约 1,000 |
| `/api/v1/charts` 数据量 | 4.2 MB | 约 1.3 MB |
| Dashboard 前端 | 解压后约 49 MB（gzip 约 9.9 MB） | gzip 合计约 62 KB |
| 插件二进制 | 约 417 MB | 安装目录约 219 MB |
| 已启用插件 | 20+ | 9 个必要插件 |

数据来自参考主机：Debian 13、i7-8850H、NCT6793D、NVMe、Intel UHD 630。不同主机会有差异。

## 架构

```text
浏览器（中文单页应用：总览 / 风扇控制 / 进程 / 硬件与存储 / 系统日志）
    │  HTTP :80，单一对外入口
    ▼
hostdata-web  （Go 单二进制，内嵌前端）
    ├─ /api/host/*  ──► hostdata 采集服务（精简 Netdata） 127.0.0.1:29999
    └─ /api/fan/*   ──► coolercontrold（风扇控制后端）   127.0.0.1:11987
                        网关服务端注入 Bearer Token，不暴露独立 UI/登录页
```

- **`hostdata.service`**：精简 Netdata Agent，仅监听本机回环地址。
- **`hostdata-web.service`**：静态前端 + API 网关，同源代理 Netdata 与 CoolerControl API。
- **`coolercontrold.service`**：仍为独立进程，是唯一的 PWM 写入者；不对外暴露其独立 Web UI，HostData 使用服务端 API Token 访问。
- **不需要额外反向代理**：网关可直接监听 `:80`。

### Netdata 源码定制

- 本地未登录请求获得完整函数权限，去除 Netdata Cloud SSO 对 `processes`、`systemd-journal`、`sensors` 等函数的限制。
- 禁用 ACLK/Cloud 线程；不构建官方 dashboard。
- Go 采集器白名单仅保留 `intelgpu`、`nvme`；关闭 go.d 自监控图表与服务发现。
- 不构建、不安装 OTEL 插件和 SNMP trap profile 生成器。
- `debugfs.plugin` 优先读取用户配置的 `sensors3.conf`；eBPF Go 的 cachestat 默认关闭，保留 apps/socket/OOM。
- 插件 capabilities/setuid 与文件权限遵循 Debian 包布局。

## 仓库结构

```text
packaging/hostdata/        构建、安装、systemd 单元、配置、Token 脚本与部署文档
src/hostdata-web/          Go 网关（main.go、netdata.go、services.go、processes.go、fan.go、static.go）
  ui/                      Preact + Vite + uPlot 中文前端
src/collectors/...         Netdata 源码定制补丁
src/web/api/web_api.c      本地免登录函数访问
src/go/...                 go.d 白名单与运行时策略
src/daemon/static_threads.c  禁用 ACLK
```

## 环境要求

- Debian 13（或带 systemd 的兼容 Linux）
- CMake、GCC/G++、Make
- Go **>= 1.27**（Netdata 定制构建要求）
- Rust/Cargo >= 1.91（Netdata 的 Rust 组件）
- Node.js 20 与 npm（前端构建）
- 构建依赖库：
  `libcurl4-openssl-dev uuid-dev zlib1g-dev libelf-dev libsystemd-dev libmnl-dev libpcre2-dev libcap-dev liblz4-dev libzstd-dev libbrotli-dev libyaml-dev libjson-c-dev libsqlite3-dev protobuf-compiler libprotobuf-dev clang llvm libbpf-dev autoconf automake libtool bison flex`

首次构建前初始化子模块：

```bash
git submodule update --init --depth 1
```

## 构建

```bash
./packaging/hostdata/compile.sh
```

产物：
- `build/netdata`
- `build/hostdata-web`
- `src/hostdata-web/ui/dist`（会被内嵌进 `hostdata-web`）

如果 `PATH` 中的 Go 低于 1.27，脚本会尝试使用 `~/.local/toolchains/go1.27.0/bin/go`；也可通过 `HOSTDATA_GO=/path/to/go` 指定。

## 安装 / 更新

使用 root 运行：

```bash
sudo ./packaging/hostdata/install.sh
# 或安装后立即启动：
sudo ./packaging/hostdata/install.sh --start
```

安装位置：
- `/opt/hostdata/`：Agent、网关、插件、配置、运行时数据
- `/opt/hostdata/etc/netdata/`：`netdata.conf`、`sensors3.conf`、`ebpf.d.conf`、`go.d/*.conf`
- `/etc/hostdata/hostdata-web.env`：网关监听地址与后端地址
- `/etc/hostdata/coolercontrol.token`：CoolerControl API Token（0600，由配置脚本生成）
- `/etc/systemd/system/hostdata.service`、`hostdata-web.service`

安装脚本会参照 Debian Netdata 包设置插件 capabilities/setuid，并清理未使用的文件。

## 配置 CoolerControl Token

CoolerControl 5.2.1 强制鉴权，首次使用风扇控制前执行一次：

```bash
sudo hostdata-setup-fan
```

在提示中输入 CoolerControl 管理员密码（`CCAdmin`）。脚本会：

1. 登录一次；
2. 删除旧的 `hostdata-*` Token；
3. 创建只读与读写 Token；
4. 写入 `/etc/hostdata/coolercontrol.token`（权限 `0600`）。

只保存 Token，不保存密码。网关会自动重新加载该文件，无需重启。若需要先修改管理员密码，使用 CoolerControl 正常的 `--reset-password` + `POST /set-passwd` 流程即可。

## 运行

```bash
sudo systemctl enable --now hostdata hostdata-web
```

网关监听地址由 `/etc/hostdata/hostdata-web.env` 的 `HOSTDATA_WEB_LISTEN` 控制（仓库打包的环境文件默认为 `0.0.0.0:80`，二进制默认值为 `0.0.0.0:18080`）。如果不希望以 root 绑定 `:80`，可改为高端口。

浏览器访问 `http://<主机地址>/`。

### 风扇控制说明

- 参考主机只有 NCT6793D 的 `fan2`/`pwm2` 有效，其余风扇/PWM 通道未连接或为假通道。
- CoolerControl 将可调速通道命名为 `fan2`；sysfs 对应 `pwm2`。
- HostData 会创建/更新名为 `hostdata-curve`（“HostData 自动曲线”）的配置文件，支持手动占空比、自动曲线，以及交还固件/BIOS 自动控制。
- 初次启动不会自动启用曲线；如果当前已有曲线在运行，界面会显示当前状态并允许切换模式。

## 安全模型

- **HostData UI 不内置登录**，仅适用于可信局域网；若主机可从不可信网络访问，请在前面加自己的 HTTPS/鉴权反向代理。
- Netdata Agent（`127.0.0.1:29999`）与 CoolerControl（`127.0.0.1:11987`）仅监听回环地址。
- CoolerControl 独立 UI 不通过 HostData 暴露；所有风扇操作由网关使用服务端 Token 转发。
- `/etc/hostdata/coolercontrol.token` 应保持仅 root 可读（`0600`）。切勿把凭据、`.passwd` 或 `coolercontrol.token` 提交到仓库。

## 参考硬件

在 SYWZ S210H 迷你主机上验证：Intel Core i7-8850H（6 核 12 线程）、16 GB DDR4（非 ECC）、512 GB NVMe、Intel UHD 630 核显、Nuvoton NCT6793D Super I/O（`nct6775` 驱动）、Debian 13、内核 6.12。

## 许可与致谢

HostData 基于 [Netdata](https://github.com/netdata/netdata)（GPL-3.0-or-later），并集成 [CoolerControl](https://gitlab.com/coolercontrol/coolercontrol)（GPL-3.0-or-later）作为外部风扇控制后端。本仓库新增的 HostData 网关与前端同样遵循 GPL-3.0-or-later。详见 `LICENSE`。
