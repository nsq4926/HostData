# HostData Lite

HostData 是在 Netdata 2.13 基础上裁剪的本地监控与 CoolerControl 温控统一入口。

## 组成

| 组件 | 位置 | 说明 |
|---|---|---|
| 精简 Netdata Agent | `/opt/hostdata/usr/sbin/netdata` | 无官方 dashboard、无 Netdata Cloud/ACLK、无登录限制；仅监听 `127.0.0.1:29999` |
| HostData Web 网关 | `/opt/hostdata/usr/sbin/hostdata-web` | Go 单二进制，内嵌中文前端；直接监听 `:80`，同源代理 Netdata API 与 CoolerControl API |
| 中文前端 | 嵌入 `hostdata-web` | 总览、风扇控制、进程、硬件与存储、系统日志；自动发现服务与监听端口；进程分组与移动端适配；JS ~54.5 KB gzip、CSS ~7.8 KB gzip |
| CoolerControl 后端 | 系统已有 `coolercontrold.service` | **仅作为内部风扇控制后端**，监听 `127.0.0.1:11987`，没有对外独立 Web 入口；是唯一的 PWM 写入者 |

旧方案的 Caddy、旧 Netdata（含插件、配置、数据、apt 源）和静态门户已全部清除；CoolerControl 只保留守护进程后端，其独立 UI 不再对外暴露。

## 构建

要求：Debian 13、CMake、GCC、Go >= 1.27、Node 20；Netdata 子模块已初始化。

```bash
cd HostData
./packaging/hostdata/compile.sh
```

主机上已有 Go 1.24 时，脚本会优先使用 `~/.local/toolchains/go1.27.0/bin/go`。

产物：
- `build/netdata`
- `build/hostdata-web`
- `src/hostdata-web/ui/dist`

## 安装 / 更新

```bash
sudo ./packaging/hostdata/install.sh
# 可选：安装后立即启动
sudo ./packaging/hostdata/install.sh --start
```

安装内容：
- `/opt/hostdata`：agent、网关、插件与用户配置
- `/opt/hostdata/etc/netdata/`：`netdata.conf`、`sensors3.conf`、`ebpf.d.conf`、`go.d/*.conf`
- `/etc/hostdata/`：网关环境文件、CoolerControl token
- `/etc/systemd/system/hostdata.service`、`hostdata-web.service`
- 插件权限按 Debian 包方式设置（capabilities / setuid）

## 服务与端口自动发现

`hostdata-web` 直接读取本机 systemd、`/proc` 和 Docker socket，提供 `GET /api/host/services`，统一驱动总览页与日志页的“关键服务”卡片：

- 自动发现 systemd 服务、Docker 容器（含 host 网络端口）和非 systemd 监听进程；
- 展示 TCP/UDP 监听端口，系统基础服务默认隐藏、可展开；
- 轻量 HTTP 探测识别有 Web 页面的服务，点击服务名或端口直接跳转；仅回环监听的服务不会生成局域网不可达链接。

## 进程分组、定高服务卡片与移动端

- `GET /api/host/processes` 在原有进程字段基础上返回 `group_key`、`group_name`、`group_kind`、`unit`；网关读取 `/proc/<pid>/cgroup`，按 systemd 单元/软件家族（HostData、Samba、Docker、xrdp、CUPS 等）、Docker 容器、内核线程归组，其余按可执行文件归组；分组规则由 `src/hostdata-web/processes_test.go` 覆盖。
- 进程页按组折叠展示，组行聚合 CPU/内存/磁盘/线程，支持展开/收起、展开全部、六种排序、按组名或成员搜索，以及进程详情展开；搜索时自动展开命中分组。
- 总览页与日志页的“关键服务”卡片固定内容区高度（桌面 `404px`，≤680px 为 `360px`，≤520px 为 `340px`），超出时在卡片内部纵向滚动，系统服务展开/收起同样在滚动区内完成。
- 五个页面适配 360–430px 手机宽度：≤1024px 侧栏变抽屉并带遮罩，≤760px 进程与日志行卡片化，≤680px 图表降高、统计/温度卡片两列，风扇曲线编辑器在窄屏可横向滑动并支持触控拖动圆点。

## 风扇 Token（已配置）

CoolerControl 5.2.1 需要鉴权；HostData 网关使用服务端只读/读写 Token。首次部署执行一次：

```bash
sudo hostdata-setup-fan
```

输入 CoolerControl 管理员密码（`CCAdmin`）一次，脚本会清理旧的 `hostdata-*` token 并生成新 token 写入 `/etc/hostdata/coolercontrol.token`（`0600`，不保存密码）。网关会自动检测文件变化，无需重启。

当前已配置完成并验证过手动/自动写入；风扇当前保持 BIOS 自动（`pwm2_enable=5`），CoolerControl 中预置 profile `hostdata-curve`（HostData 自动曲线）但未启用。

## 服务与入口

```bash
sudo systemctl enable --now hostdata hostdata-web
sudo systemctl status hostdata hostdata-web
```

HostData 网关直接监听 `:80`（由 `/etc/hostdata/hostdata-web.env` 中的 `HOSTDATA_WEB_LISTEN=0.0.0.0:80` 指定），无需反向代理。访问：
- `http://192.168.3.2/` 或 `http://portal.home.arpa/`
- Tailscale：`http://100.97.158.9/`

## 停止 / 清理

```bash
sudo systemctl disable --now hostdata-web hostdata
```

CoolerControl 后端（`coolercontrold.service`）仅在需要风扇控制时运行；若停用它，HostData 的风扇页将无法读写，监控页面不受影响。旧方案已清除，不再提供 Caddy/旧 Netdata 回滚路径。
