// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Netdata struct {
	base   string
	client *http.Client

	mu    sync.Mutex
	cat   *Catalog
	catAt time.Time
	cache map[string]cacheEntry
}

type cacheEntry struct {
	expires time.Time
	body    []byte
}

func NewNetdata(base string) *Netdata {
	return &Netdata{
		base: base,
		client: &http.Client{
			Timeout: 15 * time.Second,
		},
		cache: make(map[string]cacheEntry),
	}
}

type ChartMeta struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Label      string   `json:"label"`
	Units      string   `json:"units"`
	Context    string   `json:"context"`
	Plugin     string   `json:"plugin"`
	Dimensions []string `json:"dimensions,omitempty"`
}

type CatalogGroup struct {
	Key    string      `json:"key"`
	Title  string      `json:"title"`
	Charts []ChartMeta `json:"charts"`
}

type HostInfo struct {
	Hostname      string `json:"hostname"`
	OSName        string `json:"os_name"`
	OSVersion     string `json:"os_version"`
	KernelName    string `json:"kernel_name"`
	KernelVersion string `json:"kernel_version"`
	Architecture  string `json:"architecture"`
	CoresTotal    int    `json:"cores_total"`
	RAMTotal      int64  `json:"ram_total"`
	Version       string `json:"version"`
}

type Catalog struct {
	Host      HostInfo       `json:"host"`
	Groups    []CatalogGroup `json:"groups"`
	Generated int64          `json:"generated"`
	byID      map[string]ChartMeta
}

type rawChart struct {
	ID         string                     `json:"id"`
	Title      string                     `json:"title"`
	Units      string                     `json:"units"`
	Context    string                     `json:"context"`
	Plugin     string                     `json:"plugin"`
	Dimensions map[string]json.RawMessage `json:"dimensions"`
}

type rawInfo struct {
	Version       string   `json:"version"`
	OSName        string   `json:"os_name"`
	OSVersion     string   `json:"os_version"`
	KernelName    string   `json:"kernel_name"`
	KernelVersion string   `json:"kernel_version"`
	Architecture  string   `json:"architecture"`
	CoresTotal    string   `json:"cores_total"`
	RAMTotal      string   `json:"ram_total"`
	MirroredHosts []string `json:"mirrored_hosts"`
	Hostname      string   `json:"hostname"`
}

func (n *Netdata) do(ctx context.Context, method, path string, body []byte, out any) error {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, n.base+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("netdata %s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("netdata %s: decode: %w", path, err)
		}
	}
	return nil
}

func (n *Netdata) Info(ctx context.Context) (HostInfo, error) {
	var raw rawInfo
	if err := n.do(ctx, http.MethodGet, "/api/v1/info", nil, &raw); err != nil {
		return HostInfo{}, err
	}
	cores, _ := strconv.Atoi(raw.CoresTotal)
	ram, _ := strconv.ParseInt(raw.RAMTotal, 10, 64)
	hostname := raw.Hostname
	if hostname == "" && len(raw.MirroredHosts) > 0 {
		hostname = raw.MirroredHosts[0]
	}
	return HostInfo{
		Hostname:      hostname,
		OSName:        raw.OSName,
		OSVersion:     raw.OSVersion,
		KernelName:    raw.KernelName,
		KernelVersion: raw.KernelVersion,
		Architecture:  raw.Architecture,
		CoresTotal:    cores,
		RAMTotal:      ram,
		Version:       raw.Version,
	}, nil
}

func (n *Netdata) Catalog(ctx context.Context, force bool) (*Catalog, error) {
	n.mu.Lock()
	if !force && n.cat != nil && time.Since(n.catAt) < 60*time.Second {
		c := n.cat
		n.mu.Unlock()
		return c, nil
	}
	n.mu.Unlock()

	info, err := n.Info(ctx)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Charts map[string]rawChart `json:"charts"`
	}
	if err := n.do(ctx, http.MethodGet, "/api/v1/charts", nil, &raw); err != nil {
		return nil, err
	}

	byID := make(map[string]ChartMeta, len(raw.Charts))
	for id, c := range raw.Charts {
		dims := make([]string, 0, len(c.Dimensions))
		for d := range c.Dimensions {
			dims = append(dims, d)
		}
		sort.Strings(dims)
		byID[id] = ChartMeta{
			ID:         id,
			Title:      c.Title,
			Label:      friendlyChartLabel(id, c.Title, c.Context),
			Units:      c.Units,
			Context:    c.Context,
			Plugin:     c.Plugin,
			Dimensions: dims,
		}
	}

	cat := &Catalog{
		Host:      info,
		Generated: time.Now().Unix(),
		byID:      byID,
	}

	add := func(key, title string, ids []string) {
		g := CatalogGroup{Key: key, Title: title}
		for _, id := range ids {
			if c, ok := byID[id]; ok {
				g.Charts = append(g.Charts, c)
			}
		}
		if len(g.Charts) > 0 {
			cat.Groups = append(cat.Groups, g)
		}
	}

	var coreIDs []string
	for _, id := range []string{
		"system.cpu", "system.ram", "system.load", "system.uptime", "system.processes",
		"system.active_processes", "system.cpu_some_pressure", "system.memory_some_pressure",
		"system.io", "system.net", "system.intr", "system.ctxt", "system.forks",
	} {
		if _, ok := byID[id]; ok {
			coreIDs = append(coreIDs, id)
		}
	}
	add("system", "系统", coreIDs)

	var cpuExtraIDs []string
	for _, id := range []string{
		"cpu.cpufreq", "cpu.powercap_intel_rapl_zone_package-0",
		"cpu.powercap_intel_rapl_subzones_package-0", "cpu.core_throttling",
	} {
		if _, ok := byID[id]; ok {
			cpuExtraIDs = append(cpuExtraIDs, id)
		}
	}
	add("cpu_extra", "CPU 频率与功耗", cpuExtraIDs)

	var netIDs []string
	for id, c := range byID {
		if c.Context != "net.net" {
			continue
		}
		iface := strings.TrimPrefix(id, "net.")
		if iface == "Meta" || iface == "eno1" || iface == "docker0" || strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "br-") {
			continue
		}
		netIDs = append(netIDs, id)
	}
	sort.Strings(netIDs)
	add("network", "网络", netIDs)

	var diskIDs []string
	for id, c := range byID {
		if c.Context != "disk.io" {
			continue
		}
		dev := strings.TrimPrefix(id, "disk.")
		if strings.HasPrefix(dev, "nbd") || strings.HasPrefix(dev, "loop") || strings.HasPrefix(dev, "ram") {
			continue
		}
		diskIDs = append(diskIDs, id)
	}
	sort.Strings(diskIDs)
	var diskCharts []string
	for _, id := range diskIDs {
		dev := strings.TrimPrefix(id, "disk.")
		for _, pre := range []string{"disk.", "disk_ops.", "disk_util.", "disk_await."} {
			if _, ok := byID[pre+dev]; ok {
				diskCharts = append(diskCharts, pre+dev)
			}
		}
	}
	add("disk_io", "磁盘 I/O", diskCharts)

	var spaceIDs []string
	for _, id := range []string{"disk_space./", "disk_space./boot/efi"} {
		if _, ok := byID[id]; ok {
			spaceIDs = append(spaceIDs, id)
		}
	}
	add("disk_space", "磁盘空间", spaceIDs)

	var tempIDs []string
	for id := range byID {
		if strings.HasPrefix(id, "sensors.temperature_") && strings.HasSuffix(id, "_input") && trustedTemperature(id) {
			tempIDs = append(tempIDs, id)
		}
	}
	sort.Slice(tempIDs, func(i, j int) bool { return tempOrder(tempIDs[i]) < tempOrder(tempIDs[j]) })
	add("temperatures", "温度", tempIDs)

	var fanIDs []string
	for id := range byID {
		if strings.HasPrefix(id, "sensors.fan_") && strings.HasSuffix(id, "_input") {
			fanIDs = append(fanIDs, id)
		}
	}
	sort.Strings(fanIDs)
	add("fans", "风扇", fanIDs)

	var nvmeIDs []string
	nvmeOrder := []string{
		"nvme.device_composite_temperature",
		"nvme.device_available_spare_perc",
		"nvme.device_estimated_endurance_perc",
		"nvme.device_media_errors_rate",
		"nvme.device_unsafe_shutdowns_count",
		"nvme.device_power_on_time",
		"nvme.device_power_cycles_count",
		"nvme.device_io_transferred_count",
	}
	for _, ctx := range nvmeOrder {
		var ids []string
		for id, c := range byID {
			if c.Context == ctx && strings.HasPrefix(id, "nvme.") {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		if len(ids) > 0 {
			nvmeIDs = append(nvmeIDs, ids[0])
		}
	}
	add("nvme", "NVMe", nvmeIDs)

	var gpuIDs []string
	for id, c := range byID {
		if strings.HasPrefix(id, "intelgpu.") && strings.HasPrefix(c.Context, "intelgpu.") {
			gpuIDs = append(gpuIDs, id)
		}
	}
	sort.Strings(gpuIDs)
	add("gpu", "Intel 核显", gpuIDs)

	var svcIDs []string
	for id, c := range byID {
		if c.Context == "systemd.service_unit_state" {
			svcIDs = append(svcIDs, id)
		}
	}
	sort.Slice(svcIDs, func(i, j int) bool {
		return friendlyChartLabel(svcIDs[i], "", "systemd.service_unit_state") <
			friendlyChartLabel(svcIDs[j], "", "systemd.service_unit_state")
	})
	add("services", "关键服务", svcIDs)

	n.mu.Lock()
	n.cat = cat
	n.catAt = time.Now()
	n.mu.Unlock()
	return cat, nil
}

func trustedTemperature(id string) bool {
	switch {
	case strings.Contains(id, "coretemp"):
		return true
	case strings.Contains(id, "nvme-pci"):
		return true
	case strings.Contains(id, "pch_cannonlake"):
		return true
	case strings.Contains(id, "iwlwifi"):
		return true
	case strings.Contains(id, "acpitz"):
		return true
	case strings.Contains(id, "nct6793"):
		return strings.Contains(id, "CPUTIN") || strings.Contains(id, "AUXTIN3") || strings.Contains(id, "PECI_Agent_0")
	default:
		return false
	}
}

func chartTempNum(id string) int {
	i := strings.Index(id, "_temp")
	if i < 0 {
		return 99
	}
	rest := id[i+5:]
	j := strings.Index(rest, "_")
	if j < 0 {
		return 99
	}
	n, err := strconv.Atoi(rest[:j])
	if err != nil {
		return 99
	}
	return n
}

func tempOrder(id string) int {
	switch {
	case strings.Contains(id, "coretemp") && strings.Contains(id, "Package_id_0"):
		return 0
	case strings.Contains(id, "coretemp"):
		return 10 + chartTempNum(id)
	case strings.Contains(id, "nvme-pci"):
		return 20
	case strings.Contains(id, "nct6793") && strings.Contains(id, "CPUTIN"):
		return 30
	case strings.Contains(id, "nct6793") && strings.Contains(id, "PECI"):
		return 31
	case strings.Contains(id, "nct6793") && strings.Contains(id, "AUXTIN3"):
		return 32
	case strings.Contains(id, "pch_cannonlake"):
		return 40
	case strings.Contains(id, "iwlwifi"):
		return 41
	case strings.Contains(id, "acpitz"):
		return 42
	default:
		return 99
	}
}

func friendlyChartLabel(id, fallback, context string) string {
	switch {
	case strings.Contains(id, "coretemp"):
		if strings.Contains(id, "Package_id_0") {
			return "CPU 封装"
		}
		if i := strings.Index(id, "Core_"); i >= 0 {
			rest := id[i+5:]
			if j := strings.Index(rest, "_input"); j >= 0 {
				return "CPU 核心 " + rest[:j]
			}
		}
		return "CPU 温度"
	case strings.Contains(id, "nvme-pci"):
		return "NVMe 温度"
	case strings.Contains(id, "pch_cannonlake"):
		return "PCH 温度"
	case strings.Contains(id, "iwlwifi"):
		return "Wi-Fi 温度"
	case strings.Contains(id, "acpitz"):
		return "主板 ACPI"
	case strings.HasPrefix(id, "sensors.fan_"):
		if strings.Contains(id, "fan2") {
			return "CPU 风扇 (fan2)"
		}
		return "风扇"
	case strings.Contains(id, "nct6793"):
		switch {
		case strings.Contains(id, "CPUTIN"):
			return "主板 CPU 温度"
		case strings.Contains(id, "AUXTIN3"):
			return "主板 AUXTIN3"
		case strings.Contains(id, "PECI_Agent_0"):
			return "PECI 温度"
		}
	case context == "nvme.device_composite_temperature" || id == "nvme.device_nvme0_temperature":
		return "NVMe 温度"
	case context == "nvme.device_available_spare_perc" || id == "nvme.device_nvme0_available_spare_perc":
		return "可用备用空间"
	case context == "nvme.device_estimated_endurance_perc" || id == "nvme.device_nvme0_estimated_endurance_perc":
		return "预计寿命已用"
	case context == "nvme.device_media_errors_rate" || id == "nvme.device_nvme0_media_errors_rate":
		return "介质错误"
	case context == "nvme.device_unsafe_shutdowns_count" || id == "nvme.device_nvme0_unsafe_shutdowns_count":
		return "异常断电次数"
	case context == "nvme.device_power_on_time" || id == "nvme.device_nvme0_power_on_time":
		return "通电时间"
	case context == "nvme.device_power_cycles_count" || id == "nvme.device_nvme0_power_cycles_count":
		return "通电次数"
	case context == "nvme.device_io_transferred_count" || id == "nvme.device_nvme0_io_transferred_count":
		return "累计读写量"
	case context == "intelgpu.engine_busy_perc":
		switch {
		case strings.Contains(id, "Render") || strings.Contains(id, "render"):
			return "3D 渲染"
		case strings.Contains(id, "VideoEnhance") || strings.Contains(id, "videoenhance"):
			return "视频增强"
		case strings.Contains(id, "Video") || strings.Contains(id, "video"):
			return "视频引擎"
		case strings.Contains(id, "Blitter") || strings.Contains(id, "blitter"):
			return "Blitter 引擎"
		}
		return "GPU 引擎"
	case context == "intelgpu.frequency":
		return "GPU 频率"
	case context == "intelgpu.power":
		return "GPU 功耗"
	case id == "intelgpu.igpu_frequency":
		return "GPU 频率"
	case id == "intelgpu.igpu_power_gpu":
		return "GPU 功耗"
	case id == "intelgpu.igpu_engine_render_3d_busy_percentage":
		return "3D 渲染"
	case id == "intelgpu.igpu_engine_video_busy_percentage":
		return "视频引擎"
	case id == "intelgpu.igpu_engine_videoenhance_busy_percentage":
		return "视频增强"
	case id == "intelgpu.igpu_engine_blitter_busy_percentage":
		return "Blitter 引擎"
	case id == "system.cpu":
		return "CPU 使用率"
	case id == "system.uptime":
		return "运行时间"
	case id == "system.processes":
		return "进程状态"
	case id == "system.active_processes":
		return "活动进程数"
	case id == "system.intr":
		return "中断次数"
	case id == "system.ctxt":
		return "上下文切换"
	case id == "system.forks":
		return "新建进程数"
	case id == "system.cpu_some_pressure_stall_time":
		return "CPU 压力停顿时间"
	case id == "system.memory_some_pressure_stall_time":
		return "内存压力停顿时间"
	case id == "cpu.cpufreq":
		return "CPU 频率"
	case id == "cpu.core_throttling":
		return "CPU 降频事件"
	case id == "cpu.powercap_intel_rapl_zone_package-0":
		return "CPU 封装功耗"
	case id == "cpu.powercap_intel_rapl_subzones_package-0":
		return "CPU 分项功耗"
	case id == "system.ram":
		return "内存"
	case id == "system.load":
		return "系统负载"
	case id == "system.io":
		return "磁盘 I/O"
	case id == "system.net":
		return "网络总吞吐"
	case id == "system.cpu_some_pressure":
		return "CPU 压力"
	case id == "system.memory_some_pressure":
		return "内存压力"
	case id == "disk_space./":
		return "根分区 /"
	case id == "disk_space./boot/efi":
		return "EFI 分区"
	case strings.HasPrefix(id, "net."):
		return strings.TrimPrefix(id, "net.")
	case strings.HasPrefix(id, "disk.") && strings.HasSuffix(id, "nvme0n1"):
		return strings.TrimPrefix(id, "disk.") + " 吞吐"
	case strings.HasPrefix(id, "disk_ops."):
		return strings.TrimPrefix(id, "disk_ops.") + " IOPS"
	case strings.HasPrefix(id, "disk_util."):
		return strings.TrimPrefix(id, "disk_util.") + " 利用率"
	case strings.HasPrefix(id, "disk_await."):
		return strings.TrimPrefix(id, "disk_await.") + " 延迟"
	case strings.HasPrefix(id, "systemdunits_service-units.unit_"):
		u := strings.TrimPrefix(id, "systemdunits_service-units.unit_")
		u = strings.TrimSuffix(u, "_service_state")
		return systemdServiceLabel(strings.ReplaceAll(u, "_", "-") + ".service")
	case context == "systemd.service_unit_state":
		if i := strings.Index(id, "systemd_service_unit_state_"); i >= 0 {
			return systemdServiceLabel(id[i+len("systemd_service_unit_state_"):] + ".service")
		}
		return "服务状态"
	}
	if fallback != "" {
		return fallback
	}
	return id
}

func systemdServiceLabel(unit string) string {
	switch unit {
	case "hostdata.service":
		return "HostData 采集服务"
	case "hostdata-web.service":
		return "HostData Web 网关"
	case "coolercontrold.service":
		return "CoolerControl 温控服务"
	case "tailscaled.service":
		return "Tailscale 组网服务"
	case "ssh.service":
		return "SSH 远程登录"
	case "caddy.service":
		return "Caddy 反向代理"
	case "systemd-journald.service":
		return "系统日志服务"
	case "systemd-udevd.service":
		return "设备管理服务"
	}
	return unit
}

type netdataData struct {
	Labels []string            `json:"labels"`
	Data   [][]json.RawMessage `json:"data"`
}

func (n *Netdata) chartData(ctx context.Context, chart string, window, points int, group string) (*netdataData, error) {
	q := url.Values{}
	q.Set("chart", chart)
	q.Set("after", "-"+strconv.Itoa(window))
	q.Set("points", strconv.Itoa(points))
	q.Set("group", group)
	q.Set("format", "json")
	var d netdataData
	if err := n.do(ctx, http.MethodGet, "/api/v1/data?"+q.Encode(), nil, &d); err != nil {
		return nil, err
	}
	// Netdata returns newest-first; the UI expects chronological order.
	for i, j := 0, len(d.Data)-1; i < j; i, j = i+1, j-1 {
		d.Data[i], d.Data[j] = d.Data[j], d.Data[i]
	}
	return &d, nil
}

func (n *Netdata) Function(ctx context.Context, name string, body []byte, timeout time.Duration) (json.RawMessage, int, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	u := n.base + "/api/v3/function?function=" + url.QueryEscape(name)
	if body == nil {
		body = []byte("{}")
	}
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, 0, err
	}
	return json.RawMessage(data), resp.StatusCode, nil
}

// ---- HTTP handlers ----

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	out := map[string]any{
		"ok":   true,
		"time": time.Now().Unix(),
	}
	ndOK := false
	if info, err := a.nd.Info(ctx); err == nil {
		ndOK = true
		out["netdata"] = map[string]any{"ok": true, "version": info.Version, "hostname": info.Hostname}
	} else {
		out["ok"] = false
		out["netdata"] = map[string]any{"ok": false, "error": err.Error()}
	}
	if hs, err := a.cc.Health(ctx); err == nil {
		out["coolercontrol"] = map[string]any{"ok": true, "handshake": hs}
	} else {
		out["ok"] = false
		out["coolercontrol"] = map[string]any{"ok": false, "error": err.Error()}
	}
	_ = ndOK
	writeJSON(w, http.StatusOK, out)
}

func (a *App) handleCatalog(w http.ResponseWriter, r *http.Request) {
	cat, err := a.nd.Catalog(r.Context(), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法获取 Netdata 图表目录: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

func (a *App) handleHostData(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	chartsRaw := strings.TrimSpace(q.Get("charts"))
	if chartsRaw == "" {
		writeError(w, http.StatusBadRequest, "缺少 charts 参数")
		return
	}
	window, _ := strconv.Atoi(q.Get("window"))
	if window < 10 {
		window = 300
	}
	if window > 86400 {
		window = 86400
	}
	points, _ := strconv.Atoi(q.Get("points"))
	if points < 1 {
		points = 120
	}
	if points > 1000 {
		points = 1000
	}
	group := q.Get("group")
	switch group {
	case "average", "sum", "min", "max":
	default:
		group = "average"
	}

	cat, err := a.nd.Catalog(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法获取 Netdata 图表目录: "+err.Error())
		return
	}
	var charts []string
	seen := map[string]bool{}
	for _, id := range strings.Split(chartsRaw, ",") {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if _, ok := cat.byID[id]; !ok {
			continue
		}
		seen[id] = true
		charts = append(charts, id)
	}
	if len(charts) == 0 {
		writeError(w, http.StatusBadRequest, "没有可用的图表")
		return
	}
	if len(charts) > 60 {
		charts = charts[:60]
	}

	cacheKey := fmt.Sprintf("%s|%d|%d|%s", strings.Join(charts, ","), window, points, group)
	a.nd.mu.Lock()
	if ce, ok := a.nd.cache[cacheKey]; ok && time.Now().Before(ce.expires) {
		body := ce.body
		a.nd.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
		return
	}
	a.nd.mu.Unlock()

	type result struct {
		id  string
		d   *netdataData
		err error
	}
	results := make(chan result, len(charts))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, id := range charts {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			d, err := a.nd.chartData(r.Context(), id, window, points, group)
			results <- result{id: id, d: d, err: err}
		}(id)
	}
	wg.Wait()
	close(results)

	series := map[string]*netdataData{}
	errs := map[string]string{}
	for res := range results {
		if res.err != nil {
			errs[res.id] = res.err.Error()
			continue
		}
		series[res.id] = res.d
	}
	resp := map[string]any{
		"ts":     time.Now().Unix(),
		"series": series,
	}
	if len(errs) > 0 {
		resp["errors"] = errs
	}
	body, _ := json.Marshal(resp)
	a.nd.mu.Lock()
	if len(a.nd.cache) > 128 {
		for k := range a.nd.cache {
			delete(a.nd.cache, k)
		}
	}
	a.nd.cache[cacheKey] = cacheEntry{expires: time.Now().Add(time.Second), body: body}
	a.nd.mu.Unlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func (a *App) handleProcesses(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sortBy := q.Get("sort")
	if sortBy == "" {
		sortBy = "cpu"
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 80
	}
	if limit > 500 {
		limit = 500
	}

	raw, status, err := a.nd.Function(r.Context(), "processes", []byte("{}"), 15*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "进程数据不可用: "+err.Error())
		return
	}
	if status >= 400 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Netdata processes 函数返回 %d: %s", status, strings.TrimSpace(string(raw))))
		return
	}

	var env struct {
		Status       int `json:"status"`
		Data         json.RawMessage
		Columns      map[string]struct {
			Index int    `json:"index"`
			Name  string `json:"name"`
			Type  string `json:"type"`
		} `json:"columns"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		writeError(w, http.StatusBadGateway, "解析进程数据失败: "+err.Error())
		return
	}
	if env.Status >= 400 || env.ErrorMessage != "" {
		writeError(w, http.StatusBadGateway, "Netdata processes 函数错误: "+env.ErrorMessage)
		return
	}
	var rows [][]any
	if err := json.Unmarshal(env.Data, &rows); err != nil {
		// Some versions wrap rows in an object.
		var obj struct {
			Rows [][]any `json:"rows"`
		}
		if err2 := json.Unmarshal(env.Data, &obj); err2 == nil && obj.Rows != nil {
			rows = obj.Rows
		} else {
			writeError(w, http.StatusBadGateway, "无法解析进程表: "+err.Error())
			return
		}
	}
	idx := map[string]int{}
	for name, c := range env.Columns {
		idx[name] = c.Index
	}
	// Some Netdata versions key columns by name but don't guarantee index for all.
	get := func(row []any, name string) any {
		i, ok := idx[name]
		if !ok || i < 0 || i >= len(row) {
			return nil
		}
		return row[i]
	}

	type procRow struct {
		PID        int     `json:"pid"`
		Cmd        string  `json:"cmd"`
		Name       string  `json:"name"`
		CmdLine    string  `json:"cmdline,omitempty"`
		Category   string  `json:"category,omitempty"`
		User       string  `json:"user,omitempty"`
		CPU        float64 `json:"cpu"`
		UserCPU    float64 `json:"user_cpu"`
		SysCPU     float64 `json:"sys_cpu"`
		MemPct     float64 `json:"mem_pct"`
		Resident   float64 `json:"resident"`
		Virtual    float64 `json:"virtual"`
		Shared     float64 `json:"shared"`
		Swap       float64 `json:"swap"`
		DiskRead   float64 `json:"disk_read"`
		DiskWrite  float64 `json:"disk_write"`
		PhysRead   float64 `json:"phys_read"`
		PhysWrite  float64 `json:"phys_write"`
		Threads    float64 `json:"threads"`
		Processes  float64 `json:"processes"`
		Uptime     float64 `json:"uptime"`
		VolCtx     float64 `json:"vol_ctx"`
		InvolCtx   float64 `json:"invol_ctx"`
	}

	out := make([]procRow, 0, len(rows))
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		pr := procRow{
			PID:       int(toFloat(get(row, "PID"))),
			Cmd:       toStr(get(row, "Cmd")),
			Name:      toStr(get(row, "Name")),
			CmdLine:   toStr(get(row, "CmdLine")),
			Category:  toStr(get(row, "Category")),
			User:      toStr(get(row, "User")),
			UserCPU:   toFloat(get(row, "UserCPU")),
			SysCPU:    toFloat(get(row, "SysCPU")),
			MemPct:    toFloat(get(row, "Memory")),
			Resident:  toFloat(get(row, "Resident")),
			Virtual:   toFloat(get(row, "Virtual")),
			Shared:    toFloat(get(row, "Shared")),
			Swap:      toFloat(get(row, "Swap")),
			DiskRead:  toFloat(get(row, "LReads")),
			DiskWrite: toFloat(get(row, "LWrites")),
			PhysRead:  toFloat(get(row, "PReads")),
			PhysWrite: toFloat(get(row, "PWrites")),
			Threads:   toFloat(get(row, "Threads")),
			Processes: toFloat(get(row, "Processes")),
			Uptime:    toFloat(get(row, "Uptime")),
			VolCtx:    toFloat(get(row, "vCtxSwitch")),
			InvolCtx:  toFloat(get(row, "iCtxSwitch")),
		}
		if pr.Cmd == "" {
			pr.Cmd = pr.Name
		}
		if pr.CPU == 0 {
			pr.CPU = toFloat(get(row, "CPU"))
		}
		if pr.CPU == 0 {
			pr.CPU = pr.UserCPU + pr.SysCPU
		}
		out = append(out, pr)
	}

	less := func(i, j int) bool { return out[i].CPU > out[j].CPU }
	switch sortBy {
	case "mem":
		less = func(i, j int) bool { return out[i].Resident > out[j].Resident }
	case "pid":
		less = func(i, j int) bool { return out[i].PID < out[j].PID }
	case "name":
		less = func(i, j int) bool { return strings.ToLower(out[i].Cmd) < strings.ToLower(out[j].Cmd) }
	case "disk_read":
		less = func(i, j int) bool { return out[i].DiskRead > out[j].DiskRead }
	case "disk_write":
		less = func(i, j int) bool { return out[i].DiskWrite > out[j].DiskWrite }
	}
	sort.SliceStable(out, less)
	total := len(out)
	if len(out) > limit {
		out = out[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ts":    time.Now().Unix(),
		"total": total,
		"rows":  out,
	})
}

var allowedFunctions = map[string]bool{
	"systemd-journal":     true,
	"systemd-list-units":  true,
	"systemd-services":    true,
	"network-connections": true,
	"network-interfaces":  true,
	"network-protocols":   true,
	"block-devices":       true,
	"mount-points":        true,
	"sensors":             true,
	"processes":           true,
	"processes info":      true,
}

func (a *App) handleHostFunction(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if !allowedFunctions[name] {
		writeError(w, http.StatusBadRequest, "不允许的函数: "+name)
		return
	}
	body, err := readBody(r, 1<<20)
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取请求体失败")
		return
	}
	if len(bytes.TrimSpace(body)) == 0 {
		body = []byte("{}")
	}
	raw, status, err := a.nd.Function(r.Context(), name, body, 60*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Netdata 函数调用失败: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	case nil:
		return 0
	default:
		return 0
	}
}

func toStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(x)
	}
}

var errNotFound = errors.New("not found")
