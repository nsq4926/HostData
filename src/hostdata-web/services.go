// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ServicePort struct {
	Proto   string `json:"proto"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Web     bool   `json:"web,omitempty"`
	Scheme  string `json:"-"`
	WebURL  string `json:"web_url,omitempty"`
}

type ServiceInfo struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Kind        string        `json:"kind"`
	Category    string        `json:"category"`
	State       string        `json:"state"`
	Unit        string        `json:"unit,omitempty"`
	Description string        `json:"description,omitempty"`
	Enabled     bool          `json:"enabled"`
	PIDs        []int         `json:"-"`
	Ports       []ServicePort `json:"ports,omitempty"`
	WebURL      string        `json:"web_url,omitempty"`
}

type ServicesResponse struct {
	Generated int64         `json:"generated"`
	Services  []ServiceInfo `json:"services"`
}

type servicesSnapshot struct {
	services  []ServiceInfo
	generated time.Time
}

type probeResult struct {
	Web    bool
	Scheme string
}

type probeCacheEntry struct {
	result probeResult
	at     time.Time
}

type ServiceDiscovery struct {
	dockerSocket string
	ttl          time.Duration
	probeTTL     time.Duration
	client       *http.Client
	httpsClient  *http.Client
	dockerClient *http.Client

	mu      sync.Mutex
	buildMu sync.Mutex
	snap    *servicesSnapshot
	probes  map[string]probeCacheEntry
}

func NewServiceDiscovery() *ServiceDiscovery {
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 300 * time.Millisecond}).DialContext,
	}
	httpsTransport := &http.Transport{
		DialContext:     (&net.Dialer{Timeout: 300 * time.Millisecond}).DialContext,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	d := &ServiceDiscovery{
		dockerSocket: "/var/run/docker.sock",
		ttl:          10 * time.Second,
		probeTTL:     2 * time.Minute,
		client: &http.Client{
			Transport:     transport,
			Timeout:       350 * time.Millisecond,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		httpsClient: &http.Client{
			Transport:     httpsTransport,
			Timeout:       350 * time.Millisecond,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		probes: make(map[string]probeCacheEntry),
	}
	d.dockerClient = &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var dialer net.Dialer
				return dialer.DialContext(ctx, "unix", d.dockerSocket)
			},
		},
		Timeout: 2 * time.Second,
	}
	return d
}

func (d *ServiceDiscovery) Services(ctx context.Context, host string) ServicesResponse {
	d.mu.Lock()
	snap := d.snap
	d.mu.Unlock()

	if snap == nil {
		snap = d.refreshSync()
	} else if time.Since(snap.generated) >= d.ttl {
		d.refreshAsync()
	}
	return responseFromSnapshot(snap, host)
}

func (d *ServiceDiscovery) refreshSync() *servicesSnapshot {
	d.buildMu.Lock()
	defer d.buildMu.Unlock()
	if snap := d.currentSnapshot(); snap != nil && time.Since(snap.generated) < d.ttl {
		return snap
	}
	return d.buildSnapshot()
}

func (d *ServiceDiscovery) refreshAsync() {
	if !d.buildMu.TryLock() {
		return
	}
	go func() {
		defer d.buildMu.Unlock()
		if snap := d.currentSnapshot(); snap != nil && time.Since(snap.generated) < d.ttl {
			return
		}
		d.buildSnapshot()
	}()
}

func (d *ServiceDiscovery) currentSnapshot() *servicesSnapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snap
}

func (d *ServiceDiscovery) buildSnapshot() *servicesSnapshot {
	buildCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	services := d.discover(buildCtx)
	if buildCtx.Err() != nil {
		if snap := d.currentSnapshot(); snap != nil {
			return snap
		}
	}
	snap := &servicesSnapshot{services: services, generated: time.Now()}
	d.mu.Lock()
	d.snap = snap
	d.mu.Unlock()
	return snap
}

func responseFromSnapshot(snap *servicesSnapshot, host string) ServicesResponse {
	out := make([]ServiceInfo, 0, len(snap.services))
	for _, s := range snap.services {
		ns := s
		ns.Ports = make([]ServicePort, len(s.Ports))
		copy(ns.Ports, s.Ports)
		ns.WebURL = ""
		for i := range ns.Ports {
			p := &ns.Ports[i]
			if !p.Web {
				continue
			}
			p.WebURL = serviceURL(*p, host)
			if ns.WebURL == "" && p.WebURL != "" {
				ns.WebURL = p.WebURL
			}
		}
		out = append(out, ns)
	}
	return ServicesResponse{Generated: snap.generated.Unix(), Services: out}
}

type systemdUnit struct {
	Name        string
	Load        string
	Active      string
	Sub         string
	Description string
	FileState   string
}

type procSocket struct {
	Proto string
	Addr  string
	Port  int
	Inode uint64
}

type procListener struct {
	Proto string
	Addr  string
	Port  int
	PIDs  []int
}

type procInfo struct {
	Comm        string
	Unit        string
	ContainerID string
}

type dockerContainer struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Labels map[string]string `json:"Labels"`
	Ports  []struct {
		IP          string `json:"IP"`
		PrivatePort int    `json:"PrivatePort"`
		PublicPort  int    `json:"PublicPort"`
		Type        string `json:"Type"`
	} `json:"Ports"`
}

func (d *ServiceDiscovery) discover(ctx context.Context) []ServiceInfo {
	services := make(map[string]*ServiceInfo)

	units := readSystemdUnits(ctx)
	for _, u := range units {
		state := normalizeUnitState(u.Active, u.Sub)
		enabled := u.FileState == "enabled" || u.FileState == "enabled-runtime"
		if u.Active == "inactive" && !enabled {
			continue
		}
		if u.Active == "active" && u.Sub == "exited" && !enabled {
			continue
		}
		svc := &ServiceInfo{
			ID:          "systemd:" + u.Name,
			Name:        serviceDisplayName(u.Name, u.Description),
			Kind:        "systemd",
			Category:    serviceCategory(u.Name),
			State:       state,
			Unit:        u.Name,
			Description: u.Description,
			Enabled:     enabled,
		}
		services[svc.ID] = svc
	}

	containers := d.readDockerContainers(ctx)
	dockerByID := make(map[string]*ServiceInfo)
	for _, c := range containers {
		if c.ID == "" {
			continue
		}
		short := c.ID
		if len(short) > 12 {
			short = short[:12]
		}
		name := "容器 " + short
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		svc := &ServiceInfo{
			ID:          "docker:" + short,
			Name:        name,
			Kind:        "docker",
			Category:    "third-party",
			State:       dockerState(c.State),
			Description: c.Image,
		}
		for _, p := range c.Ports {
			if p.PublicPort <= 0 {
				continue
			}
			addr := p.IP
			if addr == "" {
				addr = "0.0.0.0"
			}
			proto := p.Type
			if proto == "" {
				proto = "tcp"
			}
			svc.Ports = append(svc.Ports, ServicePort{Proto: proto, Address: addr, Port: p.PublicPort})
		}
		services[svc.ID] = svc
		dockerByID[c.ID] = svc
	}

	listeners := readListeners()
	pids := make([]int, 0)
	seenPIDs := make(map[int]bool)
	for _, l := range listeners {
		for _, pid := range l.PIDs {
			if !seenPIDs[pid] {
				seenPIDs[pid] = true
				pids = append(pids, pid)
			}
		}
	}
	procs := readProcessInfos(pids)

	for _, l := range listeners {
		target := resolveListenerTarget(l.PIDs, procs, services, dockerByID, len(containers) > 0)
		if target == nil {
			continue
		}
		target.Ports = append(target.Ports, ServicePort{Proto: l.Proto, Address: l.Addr, Port: l.Port})
		for _, pid := range l.PIDs {
			target.PIDs = addUniqueInt(target.PIDs, pid)
		}
	}

	list := make([]ServiceInfo, 0, len(services))
	for _, svc := range services {
		svc.Ports = dedupeServicePorts(svc.Ports)
		sort.Ints(svc.PIDs)
		list = append(list, *svc)
	}

	d.probeServices(ctx, list)
	sortServices(list)
	return list
}

func resolveListenerTarget(pids []int, procs map[int]procInfo, services map[string]*ServiceInfo, dockerByID map[string]*ServiceInfo, hasContainers bool) *ServiceInfo {
	for pass := 0; pass < 2; pass++ {
		for _, pid := range pids {
			info := procs[pid]
			if pass == 0 && len(pids) > 1 && info.Comm == "systemd" {
				continue
			}
			if info.ContainerID != "" {
				if svc := dockerByID[info.ContainerID]; svc != nil {
					return svc
				}
			}
			if info.Comm == "docker-proxy" && hasContainers {
				continue
			}
			if info.Unit != "" {
				if svc := services["systemd:"+info.Unit]; svc != nil {
					return svc
				}
				if strings.HasSuffix(info.Unit, ".service") {
					id := "systemd:" + info.Unit
					svc := &ServiceInfo{
						ID:       id,
						Name:     serviceDisplayName(info.Unit, ""),
						Kind:     "systemd",
						Category: serviceCategory(info.Unit),
						State:    "active",
						Unit:     info.Unit,
						Enabled:  true,
					}
					services[id] = svc
					return svc
				}
			}
			comm := info.Comm
			if comm == "" {
				comm = "unknown"
			}
			id := "process:" + comm
			svc := services[id]
			if svc == nil {
				svc = &ServiceInfo{
					ID:          id,
					Name:        comm,
					Kind:        "process",
					Category:    processCategory(comm),
					State:       "active",
					Description: "独立进程",
				}
				services[id] = svc
			}
			return svc
		}
	}
	return nil
}

func readSystemdUnits(ctx context.Context) map[string]systemdUnit {
	units := make(map[string]systemdUnit)
	out, err := exec.CommandContext(ctx, "systemctl", "list-units", "--type=service", "--all", "--plain", "--no-legend", "--no-pager").Output()
	if err != nil {
		return units
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "● "))
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		name, load, active, sub := fields[0], fields[1], fields[2], fields[3]
		if load != "loaded" {
			continue
		}
		desc := strings.Join(fields[4:], " ")
		units[name] = systemdUnit{Name: name, Load: load, Active: active, Sub: sub, Description: desc}
	}

	out, err = exec.CommandContext(ctx, "systemctl", "list-unit-files", "--type=service", "--no-legend", "--no-pager", "--plain").Output()
	if err != nil {
		return units
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, state := fields[0], fields[1]
		if u, ok := units[name]; ok {
			u.FileState = state
			units[name] = u
			continue
		}
		if (state == "enabled" || state == "enabled-runtime") && !strings.HasSuffix(name, "@.service") {
			units[name] = systemdUnit{Name: name, Load: "loaded", Active: "inactive", Sub: "dead", FileState: state}
		}
	}
	return units
}

func normalizeUnitState(active, sub string) string {
	switch active {
	case "active":
		return "active"
	case "failed":
		return "failed"
	case "activating":
		return "activating"
	case "deactivating":
		return "deactivating"
	case "reloading":
		return "active"
	case "inactive":
		return "inactive"
	default:
		if sub == "failed" {
			return "failed"
		}
		return active
	}
}

func dockerState(state string) string {
	switch state {
	case "running":
		return "active"
	case "restarting":
		return "activating"
	case "dead":
		return "failed"
	default:
		return "inactive"
	}
}

func serviceCategory(unit string) string {
	if isSystemService(unit) {
		return "system"
	}
	return "third-party"
}

func processCategory(comm string) string {
	switch comm {
	case "systemd", "dbus-daemon", "NetworkManager", "wpa_supplicant", "avahi-daemon", "cupsd", "systemd-resolve", "systemd-timesyn", "systemd-journal":
		return "system"
	}
	return "third-party"
}

func isSystemService(unit string) bool {
	if unit == "wifi-powersave-off.service" {
		return false
	}
	for _, prefix := range []string{
		"systemd-", "user@", "getty@", "serial-getty@", "NetworkManager", "wpa_supplicant",
		"ModemManager", "apt-daily", "alsa-", "grub-", "keyboard-setup", "console-setup",
		"nvmf", "nvmefc", "e2scrub", "wtmpdb", "apparmor", "dbus", "kmod-", "plymouth-",
		"user-runtime-dir@", "modprobe@", "ifupdown-pre", "rsyslog", "chrony", "chronyd",
		"bluetooth", "snapd", "unattended-upgrades", "packagekit", "thermald", "irqbalance",
		"haveged", "rpcbind",
	} {
		if strings.HasPrefix(unit, prefix) {
			return true
		}
	}
	switch unit {
	case "accounts-daemon.service", "anacron.service", "avahi-daemon.service", "colord.service",
		"cron.service", "cups.service", "cups-browsed.service", "lightdm.service", "lm-sensors.service",
		"networking.service", "polkit.service", "rtkit-daemon.service", "smartmontools.service",
		"ssh.service", "sshd.service", "sshd-keygen.service", "udisks2.service", "upower.service":
		return true
	}
	return false
}

func serviceDisplayName(unit, description string) string {
	switch unit {
	case "hostdata.service":
		return "HostData 采集服务"
	case "hostdata-web.service":
		return "HostData Web 网关"
	case "coolercontrold.service":
		return "CoolerControl 温控服务"
	case "caddy.service":
		return "Caddy 反向代理"
	case "tailscaled.service":
		return "Tailscale 组网服务"
	case "ssh.service", "sshd.service":
		return "SSH 远程登录"
	case "systemd-journald.service":
		return "系统日志服务"
	case "systemd-udevd.service":
		return "设备管理服务"
	case "AdGuardHome.service":
		return "AdGuard Home 广告过滤 DNS"
	case "mihomo.service":
		return "mihomo 代理服务"
	case "docker.service":
		return "Docker 容器引擎"
	case "containerd.service":
		return "containerd 容器运行时"
	case "smbd.service":
		return "Samba 文件共享"
	case "nmbd.service":
		return "Samba NetBIOS 名称服务"
	case "winbind.service":
		return "Samba Winbind 服务"
	case "samba-ad-dc.service":
		return "Samba AD 域控制器"
	case "xrdp.service":
		return "xrdp 远程桌面"
	case "xrdp-sesman.service":
		return "xrdp 会话管理"
	case "cups.service":
		return "CUPS 打印服务"
	case "cups-browsed.service":
		return "CUPS 打印机发现"
	case "avahi-daemon.service":
		return "Avahi 网络发现"
	case "NetworkManager.service":
		return "网络管理服务"
	case "wpa_supplicant.service":
		return "Wi-Fi 认证服务"
	case "ModemManager.service":
		return "调制解调器管理"
	case "systemd-timesyncd.service":
		return "时间同步服务"
	case "systemd-logind.service":
		return "登录管理服务"
	case "dbus.service":
		return "D-Bus 系统总线"
	case "polkit.service":
		return "权限管理服务"
	case "udisks2.service":
		return "磁盘管理服务"
	case "upower.service":
		return "电源管理服务"
	case "lightdm.service":
		return "登录界面"
	case "cron.service":
		return "定时任务服务"
	case "smartmontools.service":
		return "磁盘 S.M.A.R.T. 服务"
	case "lm-sensors.service":
		return "温度传感器服务"
	case "networking.service":
		return "网络配置服务"
	case "apparmor.service":
		return "AppArmor 安全模块"
	case "accounts-daemon.service":
		return "账户管理服务"
	case "colord.service":
		return "色彩管理服务"
	case "rtkit-daemon.service":
		return "实时调度服务"
	case "wifi-powersave-off.service":
		return "Wi-Fi 省电关闭脚本"
	}
	if strings.TrimSpace(description) != "" {
		return description
	}
	return unit
}

func parseProcNet(r io.Reader, proto string) ([]procSocket, error) {
	var out []procSocket
	sc := bufio.NewScanner(r)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		local, remote, state := fields[1], fields[2], fields[3]
		if proto == "tcp" && state != "0A" {
			continue
		}
		if proto == "udp" {
			_, rport, err := parseProcAddr(remote)
			if err != nil || rport != 0 {
				continue
			}
		}
		addr, port, err := parseProcAddr(local)
		if err != nil || port <= 0 {
			continue
		}
		inode, err := strconv.ParseUint(fields[9], 10, 64)
		if err != nil || inode == 0 {
			continue
		}
		out = append(out, procSocket{Proto: proto, Addr: addr, Port: port, Inode: inode})
	}
	return out, sc.Err()
}

func parseProcAddr(s string) (string, int, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return "", 0, errors.New("invalid proc address")
	}
	port, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		return "", 0, err
	}
	ip, err := parseProcIP(parts[0])
	if err != nil {
		return "", 0, err
	}
	return ip, int(port), nil
}

func parseProcIP(raw string) (string, error) {
	raw = strings.ToUpper(raw)
	if len(raw) == 8 {
		b, err := hex.DecodeString(raw)
		if err != nil || len(b) != 4 {
			return "", errors.New("invalid IPv4 address")
		}
		return net.IPv4(b[3], b[2], b[1], b[0]).String(), nil
	}
	if len(raw) == 32 {
		b, err := hex.DecodeString(raw)
		if err != nil || len(b) != 16 {
			return "", errors.New("invalid IPv6 address")
		}
		ip := make(net.IP, 16)
		for i := 0; i < 4; i++ {
			ip[i*4] = b[i*4+3]
			ip[i*4+1] = b[i*4+2]
			ip[i*4+2] = b[i*4+1]
			ip[i*4+3] = b[i*4]
		}
		return ip.String(), nil
	}
	return "", errors.New("invalid proc IP length")
}

func readListeners() []procListener {
	specs := []struct {
		path  string
		proto string
	}{
		{"/proc/net/tcp", "tcp"},
		{"/proc/net/tcp6", "tcp"},
		{"/proc/net/udp", "udp"},
		{"/proc/net/udp6", "udp"},
	}
	var sockets []procSocket
	for _, spec := range specs {
		f, err := os.Open(spec.path)
		if err != nil {
			continue
		}
		parsed, err := parseProcNet(f, spec.proto)
		_ = f.Close()
		if err == nil {
			sockets = append(sockets, parsed...)
		}
	}
	if len(sockets) == 0 {
		return nil
	}

	wanted := make(map[uint64]bool, len(sockets))
	for _, s := range sockets {
		wanted[s.Inode] = true
	}
	inodePIDs := mapInodePIDs(wanted)
	out := make([]procListener, 0, len(sockets))
	for _, s := range sockets {
		pids := inodePIDs[s.Inode]
		if len(pids) == 0 {
			continue
		}
		sortListenerPIDs(pids)
		out = append(out, procListener{Proto: s.Proto, Addr: s.Addr, Port: s.Port, PIDs: pids})
	}
	return out
}

func sortListenerPIDs(pids []int) {
	sort.Slice(pids, func(i, j int) bool {
		if (pids[i] == 1) != (pids[j] == 1) {
			return pids[j] == 1
		}
		return pids[i] < pids[j]
	})
}

func mapInodePIDs(wanted map[uint64]bool) map[uint64][]int {
	out := make(map[uint64][]int)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join("/proc", e.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil || !strings.HasPrefix(link, "socket:[") || !strings.HasSuffix(link, "]") {
				continue
			}
			inode, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]"), 10, 64)
			if err != nil || !wanted[inode] {
				continue
			}
			out[inode] = addUniqueInt(out[inode], pid)
		}
	}
	return out
}

func readProcessInfos(pids []int) map[int]procInfo {
	out := make(map[int]procInfo, len(pids))
	for _, pid := range pids {
		info := procInfo{}
		if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
			info.Comm = strings.TrimSpace(string(b))
		}
		if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid)); err == nil {
			info.Unit, info.ContainerID = parseCgroupText(string(b))
		}
		out[pid] = info
	}
	return out
}

func parseCgroupText(text string) (string, string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		unit, cid := parseCgroupPath(parts[2])
		if unit != "" || cid != "" {
			return unit, cid
		}
	}
	return "", ""
}

func parseCgroupPath(path string) (string, string) {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for i := len(segs) - 1; i >= 0; i-- {
		seg := segs[i]
		if strings.HasPrefix(seg, "docker-") && strings.HasSuffix(seg, ".scope") {
			id := strings.TrimSuffix(strings.TrimPrefix(seg, "docker-"), ".scope")
			if len(id) >= 12 && isHexString(id) {
				return "", id
			}
		}
		if strings.HasSuffix(seg, ".service") {
			if strings.HasPrefix(seg, "user@") {
				return "", ""
			}
			return seg, ""
		}
	}
	return "", ""
}

func isHexString(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func (d *ServiceDiscovery) readDockerContainers(ctx context.Context) []dockerContainer {
	if _, err := os.Stat(d.dockerSocket); err != nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil
	}
	resp, err := d.dockerClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var out []dockerContainer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil
	}
	return out
}

func dedupeServicePorts(in []ServicePort) []ServicePort {
	if len(in) == 0 {
		return nil
	}
	best := make(map[string]ServicePort)
	priority := func(addr string) int {
		switch addr {
		case "0.0.0.0", "::", "*":
			return 3
		default:
			if isLoopbackAddr(addr) {
				return 1
			}
			return 2
		}
	}
	for _, p := range in {
		key := p.Proto + "|" + strconv.Itoa(p.Port)
		cur, ok := best[key]
		if !ok || priority(p.Address) > priority(cur.Address) {
			best[key] = p
		}
	}
	out := make([]ServicePort, 0, len(best))
	for _, p := range best {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		if out[i].Proto != out[j].Proto {
			return out[i].Proto < out[j].Proto
		}
		return out[i].Address < out[j].Address
	})
	return out
}

func (d *ServiceDiscovery) probeServices(ctx context.Context, services []ServiceInfo) {
	type target struct {
		key  string
		addr string
		port int
	}
	seen := make(map[string]bool)
	var targets []target
	for _, s := range services {
		if s.Unit == "tailscaled.service" {
			continue
		}
		for _, p := range s.Ports {
			if p.Proto != "tcp" {
				continue
			}
			key := p.Address + "|" + strconv.Itoa(p.Port)
			if seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, target{key: key, addr: p.Address, port: p.Port})
		}
	}
	if len(targets) == 0 {
		return
	}

	now := time.Now()
	results := make(map[string]probeResult, len(targets))
	var pending []target
	for _, t := range targets {
		if entry, ok := d.probes[t.key]; ok && now.Sub(entry.at) < d.probeTTL {
			results[t.key] = entry.result
			continue
		}
		pending = append(pending, t)
	}
	var mu sync.Mutex
	valid := make(map[string]bool, len(pending))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, t := range pending {
		wg.Add(1)
		go func(t target) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			res := d.probeWeb(ctx, t.addr, t.port)
			if ctx.Err() != nil {
				return
			}
			mu.Lock()
			results[t.key] = res
			valid[t.key] = true
			mu.Unlock()
		}(t)
	}
	wg.Wait()
	for _, t := range pending {
		if !valid[t.key] {
			continue
		}
		d.probes[t.key] = probeCacheEntry{result: results[t.key], at: now}
	}
	for k, entry := range d.probes {
		if now.Sub(entry.at) >= d.probeTTL {
			delete(d.probes, k)
		}
	}

	for i := range services {
		for j := range services[i].Ports {
			p := &services[i].Ports[j]
			if p.Proto != "tcp" {
				continue
			}
			res := results[p.Address+"|"+strconv.Itoa(p.Port)]
			p.Web = res.Web
			p.Scheme = res.Scheme
		}
	}
}

func (d *ServiceDiscovery) probeWeb(ctx context.Context, addr string, port int) probeResult {
	switch port {
	case 22, 25, 53, 110, 139, 143, 389, 445, 465, 587, 993, 995, 3306, 3389, 5432, 6379, 21027, 22000, 41641:
		return probeResult{}
	}
	hosts := []string{}
	if addr == "0.0.0.0" || addr == "::" || addr == "*" {
		hosts = append(hosts, "127.0.0.1")
		if addr == "::" {
			hosts = append(hosts, "::1")
		}
	} else {
		hosts = append(hosts, stripZone(addr))
	}
	schemes := []string{"http"}
	if port == 443 || port == 8443 || port == 9443 {
		schemes = []string{"https", "http"}
	}
	for _, scheme := range schemes {
		client := d.client
		if scheme == "https" {
			client = d.httpsClient
		}
		for _, host := range hosts {
			u := fmt.Sprintf("%s://%s/", scheme, net.JoinHostPort(host, strconv.Itoa(port)))
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				continue
			}
			req.Header.Set("User-Agent", "hostdata-web")
			resp, err := client.Do(req)
			if err != nil {
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
			_ = resp.Body.Close()
			if looksLikeWeb(resp, body) {
				return probeResult{Web: true, Scheme: scheme}
			}
		}
	}
	return probeResult{}
}

func looksLikeWeb(resp *http.Response, body []byte) bool {
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.Header.Get("Location") != "" {
		return true
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml") {
			return true
		}
		head := strings.ToLower(strings.TrimSpace(string(body)))
		if strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html") {
			return true
		}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		if resp.Header.Get("WWW-Authenticate") != "" || strings.Contains(ct, "text/html") {
			return true
		}
	}
	return false
}

func serviceURL(p ServicePort, reqHost string) string {
	if !p.Web {
		return ""
	}
	scheme := p.Scheme
	if scheme == "" {
		scheme = "http"
	}
	reqName := requestHostname(reqHost)
	host := ""
	switch {
	case p.Address == "0.0.0.0" || p.Address == "::" || p.Address == "*":
		if reqName == "" {
			reqName = "localhost"
		}
		if isLoopbackHost(reqName) {
			if p.Address == "0.0.0.0" || p.Address == "*" {
				host = "127.0.0.1"
			} else {
				host = "::1"
			}
		} else {
			if (p.Address == "0.0.0.0" || p.Address == "*") && hostFamily(reqName) == 6 {
				return ""
			}
			host = reqName
		}
	case isLoopbackAddr(p.Address):
		if !isLoopbackHost(reqName) {
			return ""
		}
		host = stripZone(p.Address)
	default:
		host = stripZone(p.Address)
	}
	if host == "" {
		return ""
	}
	if (scheme == "http" && p.Port == 80) || (scheme == "https" && p.Port == 443) {
		hostPart := host
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			hostPart = "[" + host + "]"
		}
		return scheme + "://" + hostPart + "/"
	}
	return scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(p.Port)) + "/"
}

func stripZone(addr string) string {
	if i := strings.IndexByte(addr, '%'); i >= 0 {
		return addr[:i]
	}
	return addr
}

func hostFamily(host string) int {
	ip := net.ParseIP(stripZone(host))
	if ip == nil {
		return 0
	}
	if ip.To4() != nil {
		return 4
	}
	return 6
}

func requestHostname(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if hostport == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(hostport, "[]")
}

func isLoopbackAddr(addr string) bool {
	ip := net.ParseIP(stripZone(addr))
	return ip != nil && ip.IsLoopback()
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func addUniqueInt(list []int, v int) []int {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func sortServices(list []ServiceInfo) {
	running := func(s ServiceInfo) bool { return s.State == "active" }
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Category != b.Category {
			return a.Category == "third-party"
		}
		if running(a) != running(b) {
			return running(a)
		}
		ap, bp := len(a.Ports) > 0, len(b.Ports) > 0
		if ap != bp {
			return ap
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

func (a *App) handleServices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.svc.Services(r.Context(), r.Host))
}
