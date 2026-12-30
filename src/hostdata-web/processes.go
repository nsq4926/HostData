// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"path"
	"strings"
)

type ProcRow struct {
	PID       int     `json:"pid"`
	Cmd       string  `json:"cmd"`
	Name      string  `json:"name"`
	CmdLine   string  `json:"cmdline,omitempty"`
	Category  string  `json:"category,omitempty"`
	User      string  `json:"user,omitempty"`
	CPU       float64 `json:"cpu"`
	UserCPU   float64 `json:"user_cpu"`
	SysCPU    float64 `json:"sys_cpu"`
	MemPct    float64 `json:"mem_pct"`
	Resident  float64 `json:"resident"`
	Virtual   float64 `json:"virtual"`
	Shared    float64 `json:"shared"`
	Swap      float64 `json:"swap"`
	DiskRead  float64 `json:"disk_read"`
	DiskWrite float64 `json:"disk_write"`
	PhysRead  float64 `json:"phys_read"`
	PhysWrite float64 `json:"phys_write"`
	Threads   float64 `json:"threads"`
	Processes float64 `json:"processes"`
	Uptime    float64 `json:"uptime"`
	VolCtx    float64 `json:"vol_ctx"`
	InvolCtx  float64 `json:"invol_ctx"`
	GroupKey  string  `json:"group_key"`
	GroupName string  `json:"group_name"`
	GroupKind string  `json:"group_kind"`
	Unit      string  `json:"unit,omitempty"`
	software  string
}

type procGroupInfo struct {
	Key      string `json:"group_key"`
	Name     string `json:"group_name"`
	Kind     string `json:"group_kind"`
	Unit     string `json:"unit,omitempty"`
	software string
}

var unitFamilies = map[string]struct {
	key  string
	name string
}{
	"hostdata.service":     {"hostdata", "HostData 监控服务"},
	"hostdata-web.service": {"hostdata", "HostData 监控服务"},
	"smbd.service":         {"samba", "Samba 文件共享"},
	"nmbd.service":         {"samba", "Samba 文件共享"},
	"winbind.service":      {"samba", "Samba 文件共享"},
	"samba-ad-dc.service":  {"samba", "Samba 文件共享"},
	"docker.service":       {"docker", "Docker 容器引擎"},
	"containerd.service":   {"docker", "Docker 容器引擎"},
	"xrdp.service":         {"xrdp", "xrdp 远程桌面"},
	"xrdp-sesman.service":  {"xrdp", "xrdp 远程桌面"},
	"cups.service":         {"cups", "CUPS 打印服务"},
	"cups-browsed.service": {"cups", "CUPS 打印服务"},
	"lightdm.service":      {"lightdm", "LightDM 显示管理器"},
	"magpie.service":       {"magpie", "Magpie 服务"},
}

func readProcCgroup(pid int) string {
	if pid <= 0 {
		return ""
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return ""
	}
	return parseProcCgroupText(string(b))
}

func parseProcCgroupText(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		if p := strings.TrimSpace(parts[2]); p != "" {
			return p
		}
	}
	return ""
}

// parseCgroupMembership extracts the systemd unit (if any) and Docker container ID
// from a delegated cgroup path such as /system.slice/hostdata.service.
func parseCgroupMembership(cgroupPath string) (unit, containerID string) {
	segs := strings.Split(strings.Trim(cgroupPath, "/"), "/")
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

func classifyProcessGroup(pid int, comm, cmd, cmdline, category, cgroupPath string) procGroupInfo {
	comm = strings.TrimSpace(comm)
	cmd = strings.TrimSpace(cmd)
	cmdline = strings.TrimSpace(cmdline)

	if isKernelProcess(pid, category, cgroupPath) {
		return procGroupInfo{Key: "kernel", Name: "Linux 内核线程", Kind: "kernel"}
	}

	unit, containerID := parseCgroupMembership(cgroupPath)
	if containerID != "" {
		short := containerID
		if len(short) > 12 {
			short = short[:12]
		}
		return procGroupInfo{
			Key:      "container:" + short,
			Name:     "Docker 容器 " + short,
			Kind:     "container",
			software: softwareDisplay(comm, cmdline),
		}
	}
	if unit != "" {
		if fam, ok := unitFamilies[unit]; ok {
			return procGroupInfo{
				Key:  "sw:" + fam.key,
				Name: fam.name,
				Kind: "service",
				Unit: unit,
			}
		}
		if strings.HasPrefix(cgroupPath, "/system.slice/") {
			name := serviceDisplayName(unit, "")
			if strings.TrimSpace(name) == "" || name == unit {
				name = strings.TrimSuffix(unit, ".service")
			}
			return procGroupInfo{
				Key:  "unit:" + unit,
				Name: name,
				Kind: "service",
				Unit: unit,
			}
		}
	}

	exe := processExecutable(comm, cmdline)
	probe := strings.ToLower(comm + " " + exe + " " + cmdline)
	commLower := strings.ToLower(comm)
	exeLower := strings.ToLower(exe)

	if fam := softwareFamily(commLower, exeLower, probe); fam != nil {
		return *fam
	}

	display := softwareDisplayFrom(comm, cmd, exe)
	if display == "" {
		display = "未知进程"
	}
	return procGroupInfo{
		Key:      "app:" + strings.ToLower(display),
		Name:     display,
		Kind:     "app",
		software: display,
	}
}

func isKernelProcess(pid int, category, cgroupPath string) bool {
	if pid <= 1 {
		return false
	}
	if cgroupPath == "/" {
		return true
	}
	if cgroupPath != "" {
		return false
	}
	switch category {
	case "kernel", "kmigration", "cifs", "kcompactd", "ksmd", "khugepaged", "kswapd":
		return true
	}
	return false
}

func processExecutable(comm, cmdline string) string {
	fields := strings.Fields(cmdline)
	if len(fields) > 0 {
		first := strings.Trim(fields[0], "\"'")
		base := path.Base(first)
		if base != "" && base != "." && base != "/" && base != "exe" && base != "self" {
			return base
		}
	}
	comm = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(comm), "["), "]"))
	return comm
}

func softwareDisplay(comm, cmdline string) string {
	exe := processExecutable(comm, cmdline)
	if exe == "" {
		exe = comm
	}
	return strings.TrimSpace(strings.TrimSuffix(exe, ":"))
}

func softwareDisplayFrom(comm, cmd, exe string) string {
	if exe != "" && exe != "exe" && exe != "self" {
		return strings.TrimSpace(strings.TrimSuffix(exe, ":"))
	}
	if comm != "" {
		return strings.TrimSpace(strings.TrimSuffix(comm, ":"))
	}
	return strings.TrimSpace(strings.TrimSuffix(cmd, ":"))
}

func softwareFamily(commLower, exeLower, probe string) *procGroupInfo {
	family := func(key, name string) *procGroupInfo {
		return &procGroupInfo{Key: "sw:" + key, Name: name, Kind: "app"}
	}
	familySvc := func(key, name string) *procGroupInfo {
		return &procGroupInfo{Key: "sw:" + key, Name: name, Kind: "service"}
	}
	switch {
	case strings.Contains(probe, "zcode"):
		return family("zcode", "ZCode")
	case strings.Contains(probe, "magpie"):
		return familySvc("magpie", "Magpie 服务")
	case strings.Contains(probe, "xrdp"):
		return familySvc("xrdp", "xrdp 远程桌面")
	case isXFCEComponent(commLower, exeLower):
		return family("xfce", "XFCE 桌面环境")
	case strings.Contains(probe, "gvfs"):
		return family("gvfs", "GVFS 虚拟文件系统")
	case strings.Contains(probe, "at-spi"):
		return family("atspi", "AT-SPI 无障碍服务")
	case strings.Contains(probe, "xdg-desktop-portal"), strings.Contains(probe, "xdg-permission-store"), strings.Contains(probe, "xdg-document-portal"):
		return family("xdg-portal", "XDG 桌面门户")
	case commLower == "dbus-daemon", commLower == "dbus-run-session", commLower == "dbus-launch", exeLower == "dbus-daemon", exeLower == "dbus-run-session", exeLower == "dbus-launch":
		return family("dbus", "D-Bus 消息总线")
	case commLower == "systemd", commLower == "(sd-pam)", exeLower == "systemd":
		return family("systemd", "systemd 服务管理")
	case strings.Contains(probe, "lightdm"):
		return familySvc("lightdm", "LightDM 显示管理器")
	case commLower == "xorg", exeLower == "xorg":
		return family("xorg", "Xorg 显示服务器")
	case commLower == "ssh-agent", exeLower == "ssh-agent":
		return family("ssh-agent", "SSH 认证代理")
	case commLower == "pulseaudio", exeLower == "pulseaudio":
		return family("pulseaudio", "PulseAudio 音频服务")
	}
	return nil
}

func isXFCEComponent(commLower, exeLower string) bool {
	for _, name := range []string{commLower, exeLower} {
		for _, prefix := range []string{"xfce", "xfwm", "xfdesktop", "xfsettings", "thunar", "wrapper-2.0"} {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
	}
	return false
}

func finalizeContainerGroups(rows []ProcRow) {
	names := make(map[string]map[string]bool)
	for i := range rows {
		if rows[i].GroupKind != "container" || rows[i].software == "" {
			continue
		}
		if names[rows[i].GroupKey] == nil {
			names[rows[i].GroupKey] = make(map[string]bool)
		}
		names[rows[i].GroupKey][rows[i].software] = true
	}
	for i := range rows {
		if rows[i].GroupKind != "container" {
			continue
		}
		if set := names[rows[i].GroupKey]; len(set) == 1 {
			for name := range set {
				rows[i].GroupName = name
			}
		}
	}
}
