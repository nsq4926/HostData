// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestParseProcAddr(t *testing.T) {
	tests := map[string]struct {
		in      string
		addr    string
		port    int
		wantErr bool
	}{
		"ipv4 loopback":  {in: "0100007F:0277", addr: "127.0.0.1", port: 631},
		"ipv4 wildcard":  {in: "00000000:0050", addr: "0.0.0.0", port: 80},
		"ipv6 wildcard":  {in: "00000000000000000000000000000000:0050", addr: "::", port: 80},
		"ipv6 v4mapped":  {in: "0000000000000000FFFF00000100007F:1F90", addr: "127.0.0.1", port: 8080},
		"ipv6 specific":  {in: "00000000000000000000000001000000:1538", addr: "::1", port: 5432},
		"invalid format": {in: "0100007F0277", wantErr: true},
		"invalid hex":    {in: "ZZZZZZZZ:0050", wantErr: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			addr, port, err := parseProcAddr(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseProcAddr(%q) expected error, got %q:%d", tc.in, addr, port)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseProcAddr(%q): %v", tc.in, err)
			}
			if got := struct {
				Addr string
				Port int
			}{addr, port}; got != (struct {
				Addr string
				Port int
			}{tc.addr, tc.port}) {
				t.Fatalf("parseProcAddr(%q) = %+v, want %+v", tc.in, got, struct {
					Addr string
					Port int
				}{tc.addr, tc.port})
			}
		})
	}
}

func TestParseProcNet(t *testing.T) {
	input := strings.Join([]string{
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode",
		"   0: 00000000:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 100 1 0",
		"   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 101 1 0",
		"   2: 0100007F:1F90 0100007F:9999 01 00000000:00000000 00:00000000 00000000     0        0 102 1 0",
	}, "\n")
	got, err := parseProcNet(strings.NewReader(input), "tcp")
	if err != nil {
		t.Fatal(err)
	}
	want := []procSocket{
		{Proto: "tcp", Addr: "0.0.0.0", Port: 80, Inode: 100},
		{Proto: "tcp", Addr: "127.0.0.1", Port: 8080, Inode: 101},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseProcNet tcp = %+v, want %+v", got, want)
	}

	udpInput := strings.Join([]string{
		"  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode",
		"   0: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 200 1 0",
		"   1: 00000000:0035 08080808:0035 01 00000000:00000000 00:00000000 00000000     0        0 201 1 0",
	}, "\n")
	got, err = parseProcNet(strings.NewReader(udpInput), "udp")
	if err != nil {
		t.Fatal(err)
	}
	want = []procSocket{{Proto: "udp", Addr: "0.0.0.0", Port: 53, Inode: 200}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseProcNet udp = %+v, want %+v", got, want)
	}
}

func TestParseCgroupPath(t *testing.T) {
	const cid = "9c9c4b782d5bb008dcd28d53380d6b14ae5d3f669f5e0e3df0a12f1e5268a912"
	tests := map[string]struct {
		path string
		unit string
		cid  string
	}{
		"system service":   {path: "/system.slice/coolercontrold.service", unit: "coolercontrold.service"},
		"docker container": {path: "/system.slice/docker-" + cid + ".scope", cid: cid},
		"user service":     {path: "/user.slice/user-1000.slice/user@1000.service/app.slice/syncthing.service", unit: "syncthing.service"},
		"user app scope":   {path: "/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-org.gnome.Terminal-123.scope"},
		"user init scope":  {path: "/user.slice/user-1000.slice/user@1000.service/init.scope"},
		"user manager":     {path: "/user.slice/user-1000.slice/user@1000.service"},
		"docker daemon":    {path: "/system.slice/docker.service", unit: "docker.service"},
		"init scope":       {path: "/init.scope"},
		"session scope":    {path: "/system.slice/session-1.scope"},
		"empty":            {path: ""},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			unit, cid := parseCgroupPath(tc.path)
			if got := struct {
				Unit string
				CID  string
			}{unit, cid}; got != (struct {
				Unit string
				CID  string
			}{tc.unit, tc.cid}) {
				t.Fatalf("parseCgroupPath(%q) = %+v, want %+v", tc.path, got, struct {
					Unit string
					CID  string
				}{tc.unit, tc.cid})
			}
		})
	}
}

func TestParseCgroupText(t *testing.T) {
	const cid = "9c9c4b782d5bb008dcd28d53380d6b14ae5d3f669f5e0e3df0a12f1e5268a912"
	tests := map[string]struct {
		text string
		unit string
		cid  string
	}{
		"v2 container": {
			text: "0::/system.slice/docker-" + cid + ".scope\n",
			cid:  cid,
		},
		"v2 service": {
			text: "0::/system.slice/hostdata-web.service\n",
			unit: "hostdata-web.service",
		},
		"v1 legacy lines": {
			text: "12:cpu,cpuacct:/system.slice/ssh.service\n1:name=systemd:/system.slice/ssh.service\n",
			unit: "ssh.service",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			unit, cid := parseCgroupText(tc.text)
			if got := struct {
				Unit string
				CID  string
			}{unit, cid}; got != (struct {
				Unit string
				CID  string
			}{tc.unit, tc.cid}) {
				t.Fatalf("parseCgroupText(%q) = %+v, want %+v", tc.text, got, struct {
					Unit string
					CID  string
				}{tc.unit, tc.cid})
			}
		})
	}
}

func TestIsSystemService(t *testing.T) {
	tests := map[string]bool{
		"systemd-journald.service":    true,
		"dbus.service":                true,
		"NetworkManager.service":      true,
		"wpa_supplicant.service":      true,
		"ssh.service":                 true,
		"cups.service":                true,
		"getty@tty1.service":          true,
		"user@1000.service":           true,
		"hostdata.service":            false,
		"hostdata-web.service":        false,
		"coolercontrold.service":      false,
		"AdGuardHome.service":         false,
		"mihomo.service":              false,
		"tailscaled.service":          false,
		"smbd.service":                false,
		"xrdp.service":                false,
		"docker.service":              false,
		"wifi-powersave-off.service":  false,
		"rsyslog.service":             true,
		"chrony.service":              true,
		"bluetooth.service":           true,
		"snapd.service":               true,
		"unattended-upgrades.service": true,
		"caddy.service":               false,
	}
	for unit, want := range tests {
		t.Run(unit, func(t *testing.T) {
			if got := isSystemService(unit); got != want {
				t.Fatalf("isSystemService(%q) = %v, want %v", unit, got, want)
			}
		})
	}
}

func TestDedupeServicePorts(t *testing.T) {
	tests := map[string]struct {
		in   []ServicePort
		want []ServicePort
	}{
		"wildcard beats specific and loopback": {
			in: []ServicePort{
				{Proto: "tcp", Address: "127.0.0.1", Port: 80},
				{Proto: "tcp", Address: "192.168.3.2", Port: 80},
				{Proto: "tcp", Address: "0.0.0.0", Port: 80},
				{Proto: "tcp", Address: "::", Port: 80},
			},
			want: []ServicePort{{Proto: "tcp", Address: "0.0.0.0", Port: 80}},
		},
		"tcp and udp same port both kept": {
			in: []ServicePort{
				{Proto: "udp", Address: "0.0.0.0", Port: 53},
				{Proto: "tcp", Address: "0.0.0.0", Port: 53},
			},
			want: []ServicePort{
				{Proto: "tcp", Address: "0.0.0.0", Port: 53},
				{Proto: "udp", Address: "0.0.0.0", Port: 53},
			},
		},
		"specific beats loopback": {
			in: []ServicePort{
				{Proto: "tcp", Address: "127.0.0.1", Port: 11987},
				{Proto: "tcp", Address: "192.168.3.2", Port: 11987},
			},
			want: []ServicePort{{Proto: "tcp", Address: "192.168.3.2", Port: 11987}},
		},
		"sorted by port then proto": {
			in: []ServicePort{
				{Proto: "udp", Address: "0.0.0.0", Port: 53},
				{Proto: "tcp", Address: "0.0.0.0", Port: 80},
				{Proto: "tcp", Address: "0.0.0.0", Port: 53},
			},
			want: []ServicePort{
				{Proto: "tcp", Address: "0.0.0.0", Port: 53},
				{Proto: "udp", Address: "0.0.0.0", Port: 53},
				{Proto: "tcp", Address: "0.0.0.0", Port: 80},
			},
		},
		"empty": {in: nil, want: nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := dedupeServicePorts(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("dedupeServicePorts(%+v) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestServiceURL(t *testing.T) {
	tests := map[string]struct {
		port    ServicePort
		reqHost string
		want    string
	}{
		"wildcard port 80 omits port": {
			port:    ServicePort{Proto: "tcp", Address: "0.0.0.0", Port: 80, Web: true, Scheme: "http"},
			reqHost: "192.168.3.2",
			want:    "http://192.168.3.2/",
		},
		"wildcard custom port": {
			port:    ServicePort{Proto: "tcp", Address: "0.0.0.0", Port: 3000, Web: true, Scheme: "http"},
			reqHost: "portal.home.arpa",
			want:    "http://portal.home.arpa:3000/",
		},
		"wildcard with request port and ipv6": {
			port:    ServicePort{Proto: "tcp", Address: "::", Port: 8384, Web: true, Scheme: "http"},
			reqHost: "[fd7a:115c:a1e0::1]:80",
			want:    "http://[fd7a:115c:a1e0::1]:8384/",
		},
		"https port 443 omits port": {
			port:    ServicePort{Proto: "tcp", Address: "0.0.0.0", Port: 443, Web: true, Scheme: "https"},
			reqHost: "host.lan",
			want:    "https://host.lan/",
		},
		"specific address ignores request host": {
			port:    ServicePort{Proto: "tcp", Address: "192.168.3.2", Port: 9090, Web: true, Scheme: "http"},
			reqHost: "portal.home.arpa",
			want:    "http://192.168.3.2:9090/",
		},
		"loopback skipped from lan": {
			port:    ServicePort{Proto: "tcp", Address: "127.0.0.1", Port: 11987, Web: true, Scheme: "http"},
			reqHost: "192.168.3.2",
			want:    "",
		},
		"loopback allowed from localhost": {
			port:    ServicePort{Proto: "tcp", Address: "127.0.0.1", Port: 631, Web: true, Scheme: "http"},
			reqHost: "127.0.0.1:80",
			want:    "http://127.0.0.1:631/",
		},
		"not web": {
			port:    ServicePort{Proto: "tcp", Address: "0.0.0.0", Port: 22},
			reqHost: "192.168.3.2",
			want:    "",
		},
		"ipv4 wildcard with remote ipv6 host": {
			port:    ServicePort{Proto: "tcp", Address: "0.0.0.0", Port: 3000, Web: true, Scheme: "http"},
			reqHost: "[fd7a::1]:80",
			want:    "",
		},
		"ipv4 wildcard with loopback ipv6 request": {
			port:    ServicePort{Proto: "tcp", Address: "0.0.0.0", Port: 3000, Web: true, Scheme: "http"},
			reqHost: "[::1]:80",
			want:    "http://127.0.0.1:3000/",
		},
		"ipv6 wildcard dual-stack with ipv4 host": {
			port:    ServicePort{Proto: "tcp", Address: "::", Port: 3000, Web: true, Scheme: "http"},
			reqHost: "192.168.3.2",
			want:    "http://192.168.3.2:3000/",
		},
		"ipv6 loopback with ipv4 loopback request": {
			port:    ServicePort{Proto: "tcp", Address: "::1", Port: 8080, Web: true, Scheme: "http"},
			reqHost: "127.0.0.1:80",
			want:    "http://[::1]:8080/",
		},
		"ipv4 loopback with ipv6 loopback request": {
			port:    ServicePort{Proto: "tcp", Address: "127.0.0.1", Port: 631, Web: true, Scheme: "http"},
			reqHost: "[::1]:80",
			want:    "http://127.0.0.1:631/",
		},
		"ipv6 loopback skipped from lan": {
			port:    ServicePort{Proto: "tcp", Address: "::1", Port: 8080, Web: true, Scheme: "http"},
			reqHost: "192.168.3.2",
			want:    "",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := serviceURL(tc.port, tc.reqHost); got != tc.want {
				t.Fatalf("serviceURL(%+v, %q) = %q, want %q", tc.port, tc.reqHost, got, tc.want)
			}
		})
	}
}

func TestLooksLikeWeb(t *testing.T) {
	tests := map[string]struct {
		status int
		header http.Header
		body   string
		want   bool
	}{
		"html 200": {
			status: 200,
			header: http.Header{"Content-Type": {"text/html; charset=utf-8"}},
			body:   "<!doctype html>",
			want:   true,
		},
		"redirect": {
			status: 302,
			header: http.Header{"Location": {"/login"}},
			want:   true,
		},
		"json 200": {
			status: 200,
			header: http.Header{"Content-Type": {"application/json"}},
			body:   `{"ok":true}`,
			want:   false,
		},
		"plain html body": {
			status: 200,
			header: http.Header{"Content-Type": {"text/plain"}},
			body:   "<html><body>hi</body></html>",
			want:   true,
		},
		"auth required": {
			status: 401,
			header: http.Header{"Www-Authenticate": {"Basic realm=x"}},
			want:   true,
		},
		"404 html": {
			status: 404,
			header: http.Header{"Content-Type": {"text/html"}},
			want:   false,
		},
		"403 json": {
			status: 403,
			header: http.Header{"Content-Type": {"application/json"}},
			want:   false,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			resp := &http.Response{StatusCode: tc.status, Header: tc.header}
			if got := looksLikeWeb(resp, []byte(tc.body)); got != tc.want {
				t.Fatalf("looksLikeWeb(%d, %v, %q) = %v, want %v", tc.status, tc.header, tc.body, got, tc.want)
			}
		})
	}
}

func TestStateHelpers(t *testing.T) {
	unitTests := map[string]struct {
		active, sub string
		want        string
	}{
		"active":     {active: "active", sub: "running", want: "active"},
		"failed":     {active: "failed", sub: "failed", want: "failed"},
		"activating": {active: "activating", sub: "start", want: "activating"},
		"reloading":  {active: "reloading", sub: "reload", want: "active"},
		"inactive":   {active: "inactive", sub: "dead", want: "inactive"},
	}
	for name, tc := range unitTests {
		t.Run("unit "+name, func(t *testing.T) {
			if got := normalizeUnitState(tc.active, tc.sub); got != tc.want {
				t.Fatalf("normalizeUnitState(%q, %q) = %q, want %q", tc.active, tc.sub, got, tc.want)
			}
		})
	}
	dockerTests := map[string]string{
		"running":    "active",
		"restarting": "activating",
		"dead":       "failed",
		"exited":     "inactive",
		"paused":     "inactive",
	}
	for state, want := range dockerTests {
		t.Run("docker "+state, func(t *testing.T) {
			if got := dockerState(state); got != want {
				t.Fatalf("dockerState(%q) = %q, want %q", state, got, want)
			}
		})
	}
}

func TestServiceDisplayName(t *testing.T) {
	tests := map[string]struct {
		unit, desc string
		want       string
	}{
		"friendly hostdata": {unit: "hostdata-web.service", desc: "HostData Web UI and API gateway", want: "HostData Web 网关"},
		"friendly docker":   {unit: "docker.service", desc: "Docker Application Container Engine", want: "Docker 容器引擎"},
		"friendly adguard":  {unit: "AdGuardHome.service", desc: "AdGuard Home DNS ad blocker", want: "AdGuard Home 广告过滤 DNS"},
		"description fallback": {
			unit: "unknown.service", desc: "Some Unknown Service", want: "Some Unknown Service",
		},
		"unit fallback": {unit: "unknown.service", desc: "", want: "unknown.service"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := serviceDisplayName(tc.unit, tc.desc); got != tc.want {
				t.Fatalf("serviceDisplayName(%q, %q) = %q, want %q", tc.unit, tc.desc, got, tc.want)
			}
		})
	}
}

func TestRequestHostname(t *testing.T) {
	tests := map[string]string{
		"192.168.3.2":           "192.168.3.2",
		"192.168.3.2:80":        "192.168.3.2",
		"portal.home.arpa":      "portal.home.arpa",
		"portal.home.arpa:8080": "portal.home.arpa",
		"[::1]:80":              "::1",
		"[fd7a::1]":             "fd7a::1",
		"":                      "",
	}
	for in, want := range tests {
		t.Run(in, func(t *testing.T) {
			if got := requestHostname(in); got != want {
				t.Fatalf("requestHostname(%q) = %q, want %q", in, got, want)
			}
		})
	}
}

func TestSortListenerPIDs(t *testing.T) {
	tests := map[string]struct {
		in   []int
		want []int
	}{
		"pid 1 last":   {in: []int{1, 500, 20}, want: []int{20, 500, 1}},
		"numeric sort": {in: []int{300, 20, 100}, want: []int{20, 100, 300}},
		"only pid 1":   {in: []int{1}, want: []int{1}},
		"empty":        {in: nil, want: nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			in := append([]int(nil), tc.in...)
			sortListenerPIDs(in)
			if !reflect.DeepEqual(in, tc.want) {
				t.Fatalf("sortListenerPIDs(%v) = %v, want %v", tc.in, in, tc.want)
			}
		})
	}
}

func TestResolveListenerTarget(t *testing.T) {
	const cid = "9c9c4b782d5bb008dcd28d53380d6b14ae5d3f669f5e0e3df0a12f1e5268a912"
	tests := map[string]struct {
		pids          []int
		procs         map[int]procInfo
		hasContainers bool
		setup         func(map[string]*ServiceInfo, map[string]*ServiceInfo)
		wantID        string
	}{
		"docker proxy in docker service skipped when containers known": {
			pids:          []int{100},
			procs:         map[int]procInfo{100: {Comm: "docker-proxy", Unit: "docker.service"}},
			hasContainers: true,
			setup: func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {
				services["systemd:docker.service"] = &ServiceInfo{ID: "systemd:docker.service", Kind: "systemd"}
			},
			wantID: "",
		},
		"docker proxy attaches to docker service without container api": {
			pids:          []int{100},
			procs:         map[int]procInfo{100: {Comm: "docker-proxy", Unit: "docker.service"}},
			hasContainers: false,
			setup: func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {
				services["systemd:docker.service"] = &ServiceInfo{ID: "systemd:docker.service", Kind: "systemd"}
			},
			wantID: "systemd:docker.service",
		},
		"container cgroup wins": {
			pids:  []int{100},
			procs: map[int]procInfo{100: {Comm: "syncthing", ContainerID: cid}},
			setup: func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {
				docker[cid] = &ServiceInfo{ID: "docker:9c9c4b782d5b", Kind: "docker"}
			},
			wantID: "docker:9c9c4b782d5b",
		},
		"systemd unit wins": {
			pids:  []int{100},
			procs: map[int]procInfo{100: {Comm: "coolercontrold", Unit: "coolercontrold.service"}},
			setup: func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {
				services["systemd:coolercontrold.service"] = &ServiceInfo{ID: "systemd:coolercontrold.service", Kind: "systemd"}
			},
			wantID: "systemd:coolercontrold.service",
		},
		"unknown user process falls back to process group": {
			pids:   []int{100},
			procs:  map[int]procInfo{100: {Comm: "node"}},
			setup:  func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {},
			wantID: "process:node",
		},
		"nested user service creates synthetic unit": {
			pids:   []int{100},
			procs:  map[int]procInfo{100: {Comm: "syncthing", Unit: "syncthing.service"}},
			setup:  func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {},
			wantID: "systemd:syncthing.service",
		},
		"pid 1 skipped in favor of later service pid": {
			pids:  []int{100, 1},
			procs: map[int]procInfo{100: {Comm: "app", Unit: "app.service"}, 1: {Comm: "systemd"}},
			setup: func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {
				services["systemd:app.service"] = &ServiceInfo{ID: "systemd:app.service", Kind: "systemd"}
			},
			wantID: "systemd:app.service",
		},
		"user systemd manager skipped in favor of user service pid": {
			pids:  []int{1020, 500},
			procs: map[int]procInfo{1020: {Comm: "systemd"}, 500: {Comm: "app", Unit: "app.service"}},
			setup: func(services map[string]*ServiceInfo, docker map[string]*ServiceInfo) {
				services["systemd:app.service"] = &ServiceInfo{ID: "systemd:app.service", Kind: "systemd"}
			},
			wantID: "systemd:app.service",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			services := make(map[string]*ServiceInfo)
			docker := make(map[string]*ServiceInfo)
			tc.setup(services, docker)
			got := resolveListenerTarget(tc.pids, tc.procs, services, docker, tc.hasContainers)
			gotID := ""
			if got != nil {
				gotID = got.ID
			}
			if gotID != tc.wantID {
				t.Fatalf("resolveListenerTarget() = %q, want %q", gotID, tc.wantID)
			}
		})
	}
}

func TestProbeCacheSkipsCanceledContext(t *testing.T) {
	d := NewServiceDiscovery()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	services := []ServiceInfo{{
		ID: "test",
		Ports: []ServicePort{
			{Proto: "tcp", Address: "127.0.0.1", Port: 65000},
		},
	}}
	d.probeServices(ctx, services)
	if len(d.probes) != 0 {
		t.Fatalf("probeServices cached %d results for canceled context, want 0", len(d.probes))
	}
}
