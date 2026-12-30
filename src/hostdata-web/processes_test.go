// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "testing"

func TestClassifyProcessGroup(t *testing.T) {
	cases := map[string]struct {
		pid        int
		comm       string
		cmd        string
		cmdline    string
		category   string
		cgroupPath string
		want       procGroupInfo
	}{
		"kernel root cgroup": {
			pid: 2, comm: "kthreadd", cmd: "kthreadd", cmdline: "kthreadd", category: "kernel", cgroupPath: "/",
			want: procGroupInfo{Key: "kernel", Name: "Linux 内核线程", Kind: "kernel"},
		},
		"kernel missing cgroup falls back to category": {
			pid: 469, comm: "psimon", cmd: "psimon", cmdline: "psimon", category: "kernel", cgroupPath: "",
			want: procGroupInfo{Key: "kernel", Name: "Linux 内核线程", Kind: "kernel"},
		},
		"pid 1 systemd manager": {
			pid: 1, comm: "systemd", cmd: "systemd", cmdline: "/usr/lib/systemd/systemd --system", category: "systemd", cgroupPath: "/init.scope",
			want: procGroupInfo{Key: "sw:systemd", Name: "systemd 服务管理", Kind: "app"},
		},
		"hostdata agent service": {
			pid: 730368, comm: "netdata", cmd: "netdata", cmdline: "/opt/hostdata/usr/sbin/netdata -D", category: "netdata", cgroupPath: "/system.slice/hostdata.service",
			want: procGroupInfo{Key: "sw:hostdata", Name: "HostData 监控服务", Kind: "service", Unit: "hostdata.service"},
		},
		"hostdata web service shares hostdata group": {
			pid: 740798, comm: "hostdata-web", cmd: "hostdata-web", cmdline: "/opt/hostdata/usr/sbin/hostdata-web", category: "hostdata-web", cgroupPath: "/system.slice/hostdata-web.service",
			want: procGroupInfo{Key: "sw:hostdata", Name: "HostData 监控服务", Kind: "service", Unit: "hostdata-web.service"},
		},
		"samba smbd service": {
			pid: 100, comm: "smbd", cmd: "smbd:", cmdline: "/usr/sbin/smbd --foreground", category: "smbd", cgroupPath: "/system.slice/smbd.service",
			want: procGroupInfo{Key: "sw:samba", Name: "Samba 文件共享", Kind: "service", Unit: "smbd.service"},
		},
		"samba winbind service shares group": {
			pid: 101, comm: "winbindd", cmd: "winbindd:", cmdline: "/usr/sbin/winbindd --foreground", category: "winbind", cgroupPath: "/system.slice/winbind.service",
			want: procGroupInfo{Key: "sw:samba", Name: "Samba 文件共享", Kind: "service", Unit: "winbind.service"},
		},
		"docker engine and containerd share group": {
			pid: 200, comm: "containerd", cmd: "containerd", cmdline: "/usr/bin/containerd", category: "containerd", cgroupPath: "/system.slice/containerd.service",
			want: procGroupInfo{Key: "sw:docker", Name: "Docker 容器引擎", Kind: "service", Unit: "containerd.service"},
		},
		"docker container scope": {
			pid: 701736, comm: "syncthing", cmd: "syncthing", cmdline: "/bin/syncthing", category: "syncthing",
			cgroupPath: "/system.slice/docker-0e063b3f15b450cb5dfb05d99951b7c316d790fb9ec7236f26d4aa316267f042.scope",
			want:       procGroupInfo{Key: "container:0e063b3f15b4", Name: "Docker 容器 0e063b3f15b4", Kind: "container", software: "syncthing"},
		},
		"zcode cli family": {
			pid: 580300, comm: "zcode-cli", cmd: "zcode-cli", cmdline: "zcode-cli", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:zcode", Name: "ZCode", Kind: "app"},
		},
		"zcode electron process family": {
			pid: 580068, comm: "zcode", cmd: "zcode", cmdline: "/opt/zcode/zcode --type=zygote", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:zcode", Name: "ZCode", Kind: "app"},
		},
		"zcode helper with proc self exe": {
			pid: 580257, comm: "zcode-media,zcode-sandbox,zcode-html", cmd: "zcode-media,zcode-sandbox,zcode-html", cmdline: "/proc/self/exe --type=utility", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:zcode", Name: "ZCode", Kind: "app"},
		},
		"magpie user service joins magpie family": {
			pid: 1548352, comm: "doubao_cli", cmd: "doubao_cli", cmdline: "/home/sanqiu/.local/share/doubao_cli/app/current/doubao --type=service", category: "magpie",
			cgroupPath: "/user.slice/user-1000.slice/user@1000.service/app.slice/magpie.service",
			want:       procGroupInfo{Key: "sw:magpie", Name: "Magpie 服务", Kind: "service", Unit: "magpie.service"},
		},
		"magpie tray joins magpie family": {
			pid: 1528808, comm: "magpie", cmd: "magpie", cmdline: "/home/sanqiu/.local/bin/magpie tray", category: "magpie", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:magpie", Name: "Magpie 服务", Kind: "service"},
		},
		"xfce components share desktop family": {
			pid: 1410, comm: "xfce4-session", cmd: "xfce4-session", cmdline: "xfce4-session", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:xfce", Name: "XFCE 桌面环境", Kind: "app"},
		},
		"xfce panel wrapper shares desktop family": {
			pid: 1598, comm: "wrapper-2.0", cmd: "wrapper-2.0", cmdline: "/usr/lib/x86_64-linux-gnu/xfce4/panel/wrapper-2.0 plugin", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:xfce", Name: "XFCE 桌面环境", Kind: "app"},
		},
		"gvfs family": {
			pid: 1517, comm: "gvfsd", cmd: "gvfsd", cmdline: "/usr/libexec/gvfsd", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:gvfs", Name: "GVFS 虚拟文件系统", Kind: "app"},
		},
		"dbus daemon family": {
			pid: 1409, comm: "dbus-daemon", cmd: "dbus-daemon", cmdline: "dbus-daemon --nofork --session", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:dbus", Name: "D-Bus 消息总线", Kind: "app"},
		},
		"xrdp session process joins xrdp family": {
			pid: 1378, comm: "xrdp-sesexec", cmd: "xrdp-sesexec", cmdline: "xrdp-sesexec", category: "xrdp-sesman", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:xrdp", Name: "xrdp 远程桌面", Kind: "service"},
		},
		"lightdm session process joins lightdm family": {
			pid: 1012, comm: "lightdm", cmd: "lightdm", cmdline: "lightdm --session-child 13 16", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-1.scope",
			want: procGroupInfo{Key: "sw:lightdm", Name: "LightDM 显示管理器", Kind: "service"},
		},
		"known system unit uses Chinese label": {
			pid: 300, comm: "systemd-journal", cmd: "systemd-journald", cmdline: "/usr/lib/systemd/systemd-journald", category: "systemd", cgroupPath: "/system.slice/systemd-journald.service",
			want: procGroupInfo{Key: "unit:systemd-journald.service", Name: "系统日志服务", Kind: "service", Unit: "systemd-journald.service"},
		},
		"system unit with nested cgroup": {
			pid: 301, comm: "systemd-udevd", cmd: "systemd-udevd", cmdline: "/usr/lib/systemd/systemd-udevd", category: "systemd", cgroupPath: "/system.slice/systemd-udevd.service/udev",
			want: procGroupInfo{Key: "unit:systemd-udevd.service", Name: "设备管理服务", Kind: "service", Unit: "systemd-udevd.service"},
		},
		"unknown system unit falls back to unit name": {
			pid: 302, comm: "foo-daemon", cmd: "foo-daemon", cmdline: "/usr/sbin/foo-daemon", category: "other", cgroupPath: "/system.slice/foo-daemon.service",
			want: procGroupInfo{Key: "unit:foo-daemon.service", Name: "foo-daemon", Kind: "service", Unit: "foo-daemon.service"},
		},
		"user service without family falls back to executable": {
			pid: 303, comm: "dconf-service", cmd: "dconf-service", cmdline: "/usr/libexec/dconf-service", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/user@1000.service/app.slice/dconf.service",
			want: procGroupInfo{Key: "app:dconf-service", Name: "dconf-service", Kind: "app", software: "dconf-service"},
		},
		"regular application grouped by executable": {
			pid: 304, comm: "mihomo", cmd: "mihomo", cmdline: "/usr/local/bin/mihomo -d /etc/mihomo", category: "mihomo", cgroupPath: "/system.slice/mihomo.service",
			want: procGroupInfo{Key: "unit:mihomo.service", Name: "mihomo 代理服务", Kind: "service", Unit: "mihomo.service"},
		},
		"standalone desktop application": {
			pid: 305, comm: "Thunar", cmd: "Thunar", cmdline: "Thunar --daemon", category: "desktop", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "sw:xfce", Name: "XFCE 桌面环境", Kind: "app"},
		},
		"standalone unknown process": {
			pid: 306, comm: "myapp:", cmd: "myapp:", cmdline: "/opt/myapp/bin/myapp --serve", category: "other", cgroupPath: "/user.slice/user-1000.slice/session-c1.scope",
			want: procGroupInfo{Key: "app:myapp", Name: "myapp", Kind: "app", software: "myapp"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := classifyProcessGroup(tc.pid, tc.comm, tc.cmd, tc.cmdline, tc.category, tc.cgroupPath)
			if got != tc.want {
				t.Fatalf("classifyProcessGroup() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseCgroupMembership(t *testing.T) {
	cases := map[string]struct {
		path       string
		wantUnit   string
		wantDocker string
	}{
		"system service":    {path: "/system.slice/hostdata.service", wantUnit: "hostdata.service"},
		"nested service":    {path: "/system.slice/systemd-udevd.service/udev", wantUnit: "systemd-udevd.service"},
		"user app service":  {path: "/user.slice/user-1000.slice/user@1000.service/app.slice/magpie.service", wantUnit: "magpie.service"},
		"user manager only": {path: "/user.slice/user-1000.slice/user@1000.service/init.scope"},
		"user session":      {path: "/user.slice/user-1000.slice/session-c1.scope"},
		"docker container":  {path: "/system.slice/docker-0e063b3f15b450cb5dfb05d99951b7c316d790fb9ec7236f26d4aa316267f042.scope", wantDocker: "0e063b3f15b450cb5dfb05d99951b7c316d790fb9ec7236f26d4aa316267f042"},
		"invalid docker id": {path: "/system.slice/docker-short.scope"},
		"root cgroup":       {path: "/"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			unit, docker := parseCgroupMembership(tc.path)
			if unit != tc.wantUnit || docker != tc.wantDocker {
				t.Fatalf("parseCgroupMembership(%q) = (%q, %q), want (%q, %q)", tc.path, unit, docker, tc.wantUnit, tc.wantDocker)
			}
		})
	}
}

func TestParseProcCgroupText(t *testing.T) {
	cases := map[string]struct {
		text string
		want string
	}{
		"v2 single line": {text: "0::/system.slice/hostdata.service\n", want: "/system.slice/hostdata.service"},
		"v1 mixed lines": {text: "12:cpuset:/system.slice/foo.service\n1:name=systemd:/system.slice/bar.service\n0::/\n", want: "/system.slice/foo.service"},
		"empty":          {text: "", want: ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := parseProcCgroupText(tc.text); got != tc.want {
				t.Fatalf("parseProcCgroupText(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestFinalizeContainerGroups(t *testing.T) {
	rows := []ProcRow{
		{GroupKey: "container:abc", GroupName: "Docker 容器 abc", GroupKind: "container", software: "syncthing"},
		{GroupKey: "container:abc", GroupName: "Docker 容器 abc", GroupKind: "container", software: "syncthing"},
		{GroupKey: "container:def", GroupName: "Docker 容器 def", GroupKind: "container", software: "nginx"},
		{GroupKey: "container:def", GroupName: "Docker 容器 def", GroupKind: "container", software: "php"},
	}
	finalizeContainerGroups(rows)
	if rows[0].GroupName != "syncthing" || rows[1].GroupName != "syncthing" {
		t.Fatalf("single-software container group names = %q, %q, want syncthing", rows[0].GroupName, rows[1].GroupName)
	}
	if rows[2].GroupName != "Docker 容器 def" || rows[3].GroupName != "Docker 容器 def" {
		t.Fatalf("mixed-software container group names = %q, %q, want fallback", rows[2].GroupName, rows[3].GroupName)
	}
}
