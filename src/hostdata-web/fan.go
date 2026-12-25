// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	hostdataCurveUID  = "hostdata-curve"
	hostdataCurveName = "HostData 自动曲线"
	fanDeviceMatch    = "nct6793"
	// CoolerControl exposes hwmon pwm channels as speed channels named fanN.
	fanChannel        = "fan2"
	fanTach           = "fan2"
)

type Cooler struct {
	base      string
	tokenFile string
	client    *http.Client

	mu       sync.Mutex
	tokens   coolerTokens
	tokenMod time.Time
}

type coolerTokens struct {
	Read  string `json:"read"`
	Write string `json:"write"`
}

func NewCooler(base, tokenFile string) *Cooler {
	return &Cooler{
		base:      base,
		tokenFile: tokenFile,
		client: &http.Client{
			Timeout: 12 * time.Second,
		},
	}
}

func (c *Cooler) loadTokens() (coolerTokens, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fi, err := os.Stat(c.tokenFile)
	if err != nil {
		if c.tokens.Read != "" || c.tokens.Write != "" {
			return c.tokens, nil
		}
		return coolerTokens{}, fmt.Errorf("CoolerControl API token 文件不可用 (%s): %w", c.tokenFile, err)
	}
	if c.tokenMod.Equal(fi.ModTime()) && (c.tokens.Read != "" || c.tokens.Write != "") {
		return c.tokens, nil
	}
	data, err := os.ReadFile(c.tokenFile)
	if err != nil {
		return coolerTokens{}, err
	}
	trimmed := bytes.TrimSpace(data)
	var t coolerTokens
	if len(trimmed) > 0 && trimmed[0] == '{' {
		if err := json.Unmarshal(trimmed, &t); err != nil {
			return coolerTokens{}, fmt.Errorf("解析 token 文件失败: %w", err)
		}
	} else {
		t.Write = strings.TrimSpace(string(trimmed))
		t.Read = t.Write
	}
	c.tokens = t
	c.tokenMod = fi.ModTime()
	return t, nil
}

func (c *Cooler) token(write bool) (string, error) {
	t, err := c.loadTokens()
	if err != nil {
		return "", err
	}
	if write {
		if t.Write == "" {
			return "", errors.New("未配置 CoolerControl 写权限 Token")
		}
		return t.Write, nil
	}
	if t.Read != "" {
		return t.Read, nil
	}
	if t.Write != "" {
		return t.Write, nil
	}
	return "", errors.New("未配置 CoolerControl Token")
}

func (c *Cooler) do(ctx context.Context, method, path string, body any, write bool) ([]byte, int, error) {
	tok, err := c.token(write)
	if err != nil {
		return nil, 0, err
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return data, resp.StatusCode, fmt.Errorf("CoolerControl %s %s: HTTP %d: %s", method, path, resp.StatusCode, msg)
	}
	return data, resp.StatusCode, nil
}

func (c *Cooler) get(ctx context.Context, path string, out any) error {
	data, _, err := c.do(ctx, http.MethodGet, path, nil, false)
	if err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("解析 CoolerControl 响应失败: %w", err)
		}
	}
	return nil
}

func (c *Cooler) Health(ctx context.Context) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, c.base+"/handshake", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return strings.TrimSpace(string(b)), nil
}

// ---- CoolerControl wire types ----

type ccDevicesResp struct {
	Devices []ccDevice `json:"devices"`
}

type ccDevice struct {
	UID        string `json:"uid"`
	Name       string `json:"name"`
	SystemName string `json:"system_name"`
	Type       string `json:"type"`
	TypeIndex  int    `json:"type_index"`
	Info       struct {
		Channels map[string]struct {
			Label        *string `json:"label"`
			SpeedOptions *struct {
				MinDuty      int  `json:"min_duty"`
				MaxDuty      int  `json:"max_duty"`
				FixedEnabled bool `json:"fixed_enabled"`
			} `json:"speed_options"`
		} `json:"channels"`
		Temps map[string]struct {
			Label  string `json:"label"`
			Number int    `json:"number"`
		} `json:"temps"`
		TempMin int     `json:"temp_min"`
		TempMax int     `json:"temp_max"`
		Model   *string `json:"model"`
	} `json:"info"`
}

type ccStatusResp struct {
	Devices []struct {
		UID           string `json:"uid"`
		StatusHistory []struct {
			Timestamp string `json:"timestamp"`
			Channels  []struct {
				Name    string   `json:"name"`
				Duty    *float64 `json:"duty"`
				RPM     *int     `json:"rpm"`
				PWMMode *int     `json:"pwm_mode"`
			} `json:"channels"`
			Temps []struct {
				Name string  `json:"name"`
				Temp float64 `json:"temp"`
			} `json:"temps"`
		} `json:"status_history"`
	} `json:"devices"`
}

type ccProfile struct {
	UID          string       `json:"uid"`
	Name         string       `json:"name"`
	PType        string       `json:"p_type"`
	FunctionUID  string       `json:"function_uid"`
	TempSource   *ccTempSrc   `json:"temp_source,omitempty"`
	SpeedProfile [][2]float64 `json:"speed_profile,omitempty"`
	SpeedFixed   *int         `json:"speed_fixed,omitempty"`
	TempMin      *float64     `json:"temp_min,omitempty"`
	TempMax      *float64     `json:"temp_max,omitempty"`
}

type ccTempSrc struct {
	DeviceUID string `json:"device_uid"`
	TempName  string `json:"temp_name"`
}

type ccProfilesResp struct {
	Profiles []ccProfile `json:"profiles"`
}

type ccSettingsResp struct {
	Settings []ccSetting `json:"settings"`
}

type ccSetting struct {
	ChannelName string `json:"channel_name"`
	SpeedFixed  *int   `json:"speed_fixed"`
	ProfileUID  string `json:"profile_uid"`
}

type ccFunctionsResp struct {
	Functions []struct {
		UID  string `json:"uid"`
		Name string `json:"name"`
	} `json:"functions"`
}

type fanSnapshot struct {
	device  *ccDevice
	channel string
	fan     string
	status  *struct {
		Duty    *float64
		RPM     *int
		PWMMode *int
	}
	settings []ccSetting
	profiles []ccProfile
	latest   map[string]map[string]float64 // device uid -> temp name -> temp
}

func isNctDevice(d *ccDevice) bool {
	s := strings.ToLower(d.SystemName + " " + d.Name)
	return strings.Contains(s, fanDeviceMatch) || (d.Info.Channels != nil && hasChannel(d, fanChannel))
}

func hasChannel(d *ccDevice, name string) bool {
	_, ok := d.Info.Channels[name]
	return ok
}

func (a *App) fanSnapshot(ctx context.Context) (*fanSnapshot, error) {
	var devs ccDevicesResp
	if err := a.cc.get(ctx, "/devices", &devs); err != nil {
		return nil, err
	}
	var dev *ccDevice
	for i := range devs.Devices {
		d := &devs.Devices[i]
		if strings.Contains(strings.ToLower(d.SystemName+" "+d.Name), fanDeviceMatch) && hasChannel(d, fanChannel) {
			dev = d
			break
		}
	}
	if dev == nil {
		for i := range devs.Devices {
			d := &devs.Devices[i]
			if hasChannel(d, fanChannel) {
				dev = d
				break
			}
		}
	}
	if dev == nil {
		return nil, fmt.Errorf("CoolerControl 中未找到可控风扇通道 %s", fanChannel)
	}

	snap := &fanSnapshot{device: dev, channel: fanChannel, fan: fanTach, latest: map[string]map[string]float64{}}

	var st ccStatusResp
	if err := a.cc.get(ctx, "/status", &st); err == nil {
		for _, sd := range st.Devices {
			if len(sd.StatusHistory) == 0 {
				continue
			}
			last := sd.StatusHistory[len(sd.StatusHistory)-1]
			tm := map[string]float64{}
			for _, t := range last.Temps {
				tm[t.Name] = t.Temp
			}
			snap.latest[sd.UID] = tm
			if sd.UID == dev.UID {
				cs := struct {
					Duty    *float64
					RPM     *int
					PWMMode *int
				}{}
				for _, ch := range last.Channels {
					if ch.Name == fanChannel {
						cs.Duty = ch.Duty
						cs.RPM = ch.RPM
						cs.PWMMode = ch.PWMMode
					}
				}
				snap.status = &cs
			}
		}
	}

	var profs ccProfilesResp
	if err := a.cc.get(ctx, "/profiles", &profs); err == nil {
		snap.profiles = profs.Profiles
	}
	var sets ccSettingsResp
	if err := a.cc.get(ctx, "/devices/"+url.PathEscape(dev.UID)+"/settings", &sets); err == nil {
		snap.settings = sets.Settings
	}
	return snap, nil
}

type tempSourceOption struct {
	DeviceUID string  `json:"device_uid"`
	TempName  string  `json:"temp_name"`
	Label     string  `json:"label"`
	Device    string  `json:"device"`
	Temp      float64 `json:"temp"`
	Primary   bool    `json:"primary"`
}

func tempLabelKind(label string) string {
	l := strings.ToLower(strings.TrimSpace(label))
	switch {
	case strings.Contains(l, "package id 0"):
		return "package"
	case strings.Contains(l, "cputin"):
		return "cputin"
	case strings.Contains(l, "auxtin3"):
		return "auxtin3"
	case strings.Contains(l, "peci"):
		return "peci"
	case strings.Contains(l, "composite"):
		return "composite"
	case strings.HasPrefix(l, "core "):
		return "core"
	}
	return ""
}

func trustedCoolerTempLabel(label string) bool {
	return tempLabelKind(label) != ""
}

func primaryTempLabel(label string) bool {
	switch tempLabelKind(label) {
	case "package", "cputin", "peci", "auxtin3", "composite":
		return true
	}
	return false
}

func (a *App) fanTempSources(ctx context.Context, snap *fanSnapshot) ([]tempSourceOption, error) {
	var devs ccDevicesResp
	if err := a.cc.get(ctx, "/devices", &devs); err != nil {
		return nil, err
	}
	var out []tempSourceOption
	for _, d := range devs.Devices {
		for name, t := range d.Info.Temps {
			if !trustedCoolerTempLabel(t.Label) || !primaryTempLabel(t.Label) {
				continue
			}
			cur := 0.0
			if tm, ok := snap.latest[d.UID]; ok {
				if v, ok := tm[name]; ok {
					cur = v
				}
			}
			out = append(out, tempSourceOption{
				DeviceUID: d.UID,
				TempName:  name,
				Label:     t.Label,
				Device:    d.Name,
				Temp:      cur,
				Primary:   tempLabelKind(t.Label) == "package",
			})
		}
	}
	if len(out) == 0 {
		// Label naming can vary between hwmon drivers and CoolerControl versions.
		// Fall back to all temperatures of the known devices instead of failing.
		for _, d := range devs.Devices {
			sn := strings.ToLower(d.SystemName + " " + d.Name)
			if !strings.Contains(sn, "coretemp") && !strings.Contains(sn, "nct6793") && !strings.Contains(sn, "nvme") {
				continue
			}
			for name, t := range d.Info.Temps {
				cur := 0.0
				if tm, ok := snap.latest[d.UID]; ok {
					if v, ok := tm[name]; ok {
						cur = v
					}
				}
				out = append(out, tempSourceOption{
					DeviceUID: d.UID,
					TempName:  name,
					Label:     t.Label,
					Device:    d.Name,
					Temp:      cur,
					Primary:   len(out) == 0,
				})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(l string) int {
			switch tempLabelKind(l) {
			case "package":
				return 0
			case "cputin":
				return 1
			case "peci":
				return 2
			case "auxtin3":
				return 3
			case "composite":
				return 4
			case "core":
				return 5
			}
			return 9
		}
		return rank(out[i].Label) < rank(out[j].Label)
	})
	return out, nil
}

func defaultCurve() [][2]float64 {
	return [][2]float64{{30, 25}, {45, 35}, {60, 60}, {70, 80}, {80, 100}}
}

func (a *App) handleFanOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	snap, err := a.fanSnapshot(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	sources, err := a.fanTempSources(ctx, snap)
	if err != nil {
		sources = nil
	}

	duty, rpm := 0.0, 0
	if snap.status != nil {
		if snap.status.Duty != nil {
			duty = *snap.status.Duty
		}
		if snap.status.RPM != nil {
			rpm = *snap.status.RPM
		}
	}

	mode := "firmware"
	activeProfile := ""
	manualPWM := 0
	for _, s := range snap.settings {
		if s.ChannelName != fanChannel {
			continue
		}
		if s.ProfileUID != "" {
			activeProfile = s.ProfileUID
			if s.ProfileUID == hostdataCurveUID {
				mode = "auto"
			} else {
				mode = "profile"
			}
		} else if s.SpeedFixed != nil {
			mode = "manual"
			manualPWM = *s.SpeedFixed
		}
	}
	if mode == "firmware" && snap.status != nil && snap.status.PWMMode != nil && *snap.status.PWMMode > 1 {
		// pwm_enable > 1 is a firmware/BIOS controlled mode.
		mode = "firmware"
	}

	curve := map[string]any{
		"uid":         hostdataCurveUID,
		"name":        hostdataCurveName,
		"points":      defaultCurve(),
		"exists":      false,
		"temp_source": nil,
	}
	for _, p := range snap.profiles {
		if p.UID != hostdataCurveUID {
			continue
		}
		curve["exists"] = true
		if p.Name != "" {
			curve["name"] = p.Name
		}
		if len(p.SpeedProfile) > 0 {
			curve["points"] = p.SpeedProfile
		}
		curve["temp_source"] = p.TempSource
		if p.TempMin != nil {
			curve["temp_min"] = *p.TempMin
		}
		if p.TempMax != nil {
			curve["temp_max"] = *p.TempMax
		}
	}

	// Trusted temperatures of the fan device + all primary sources.
	temps := []map[string]any{}
	seen := map[string]bool{}
	addTemp := func(devUID, devName, name, label string) {
		key := devUID + "|" + name
		if seen[key] {
			return
		}
		seen[key] = true
		v := 0.0
		if tm, ok := snap.latest[devUID]; ok {
			if x, ok := tm[name]; ok {
				v = x
			}
		}
		temps = append(temps, map[string]any{
			"device_uid": devUID,
			"device":     devName,
			"name":       name,
			"label":      label,
			"temp":       v,
		})
	}
	for name, t := range snap.device.Info.Temps {
		if tempLabelKind(t.Label) != "" && primaryTempLabel(t.Label) {
			addTemp(snap.device.UID, snap.device.Name, name, t.Label)
		}
	}
	// Core package and NVMe from other devices are useful context on the fan page.
	for _, s := range sources {
		if tempLabelKind(s.Label) == "package" || tempLabelKind(s.Label) == "composite" {
			addTemp(s.DeviceUID, s.Device, s.TempName, s.Label)
		}
	}

	speedOpts := map[string]any{"min_duty": 0, "max_duty": 100, "fixed_enabled": true}
	if ch, ok := snap.device.Info.Channels[fanChannel]; ok && ch.SpeedOptions != nil {
		speedOpts = map[string]any{
			"min_duty":      ch.SpeedOptions.MinDuty,
			"max_duty":      ch.SpeedOptions.MaxDuty,
			"fixed_enabled": ch.SpeedOptions.FixedEnabled,
		}
	}

	out := map[string]any{
		"device": map[string]any{
			"uid":         snap.device.UID,
			"name":        snap.device.Name,
			"system_name": snap.device.SystemName,
			"type":        snap.device.Type,
			"model":       snap.device.Info.Model,
		},
		"channel": map[string]any{
			"name":       fanChannel,
			"fan":        fanTach,
			"duty":       duty,
			"rpm":        rpm,
			"pwm_mode":   pwmMode(snap),
			"min_duty":   speedOpts["min_duty"],
			"max_duty":   speedOpts["max_duty"],
			"controllable": speedOpts["fixed_enabled"],
		},
		"mode":               mode,
		"active_profile_uid": activeProfile,
		"manual_pwm":         manualPWM,
		"curve":              curve,
		"temp_sources":       sources,
		"temperatures":       temps,
		"ts":                 time.Now().Unix(),
	}
	writeJSON(w, http.StatusOK, out)
}

func pwmMode(snap *fanSnapshot) any {
	if snap.status == nil || snap.status.PWMMode == nil {
		return nil
	}
	return *snap.status.PWMMode
}

func (a *App) handleFanProfiles(w http.ResponseWriter, r *http.Request) {
	var profs ccProfilesResp
	if err := a.cc.get(r.Context(), "/profiles", &profs); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	type item struct {
		UID  string `json:"uid"`
		Name string `json:"name"`
		Type string `json:"type"`
	}
	out := make([]item, 0, len(profs.Profiles))
	for _, p := range profs.Profiles {
		out = append(out, item{UID: p.UID, Name: p.Name, Type: p.PType})
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": out})
}

type fanControlRequest struct {
	Mode       string       `json:"mode"`
	PWM        *int         `json:"pwm"`
	Curve      [][2]float64 `json:"curve"`
	TempSource *ccTempSrc   `json:"temp_source"`
	Name       string       `json:"name"`
}

func (a *App) handleFanControl(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(r, 1<<20)
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取请求体失败")
		return
	}
	var req fanControlRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
		return
	}
	ctx := r.Context()
	snap, err := a.fanSnapshot(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	devPath := "/devices/" + url.PathEscape(snap.device.UID) + "/settings/" + fanChannel

	switch req.Mode {
	case "manual":
		if req.PWM == nil {
			writeError(w, http.StatusBadRequest, "缺少 pwm 参数")
			return
		}
		pwm := *req.PWM
		if pwm < 0 || pwm > 100 {
			writeError(w, http.StatusBadRequest, "pwm 必须在 0-100 之间")
			return
		}
		if _, _, err := a.cc.do(ctx, http.MethodPut, devPath+"/manual", map[string]any{"speed_fixed": pwm}, true); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}

	case "firmware":
		if _, _, err := a.cc.do(ctx, http.MethodPut, devPath+"/reset", nil, true); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}

	case "auto":
		pts := req.Curve
		if len(pts) < 2 {
			writeError(w, http.StatusBadRequest, "曲线至少需要 2 个点")
			return
		}
		if len(pts) > 17 {
			pts = pts[:17]
		}
		clean := make([][2]float64, 0, len(pts))
		for _, p := range pts {
			temp := math.Round(p[0]*10) / 10
			duty := math.Round(p[1])
			if temp < 0 || temp > 110 {
				writeError(w, http.StatusBadRequest, "曲线温度超出范围 (0-110°C)")
				return
			}
			if duty < 0 || duty > 100 {
				writeError(w, http.StatusBadRequest, "曲线占空比超出范围 (0-100%)")
				return
			}
			clean = append(clean, [2]float64{temp, duty})
		}
		sort.SliceStable(clean, func(i, j int) bool { return clean[i][0] < clean[j][0] })
		for i := 1; i < len(clean); i++ {
			if clean[i][0] == clean[i-1][0] {
				clean[i][0] += 0.1
			}
		}

		sources, _ := a.fanTempSources(ctx, snap)
		var src *ccTempSrc
		if req.TempSource != nil && req.TempSource.DeviceUID != "" && req.TempSource.TempName != "" {
			ok := false
			for _, s := range sources {
				if s.DeviceUID == req.TempSource.DeviceUID && s.TempName == req.TempSource.TempName {
					ok = true
					break
				}
			}
			if !ok {
				// Accept a valid source that wasn't in the primary shortlist only if it exists.
				var devs ccDevicesResp
				if err := a.cc.get(ctx, "/devices", &devs); err == nil {
					for _, d := range devs.Devices {
						if d.UID == req.TempSource.DeviceUID {
							if _, exists := d.Info.Temps[req.TempSource.TempName]; exists {
								ok = true
							}
						}
					}
				}
			}
			if !ok {
				writeError(w, http.StatusBadRequest, "温度源不存在")
				return
			}
			src = req.TempSource
		} else {
			for _, s := range sources {
				if s.Primary {
					src = &ccTempSrc{DeviceUID: s.DeviceUID, TempName: s.TempName}
					break
				}
			}
			if src == nil && len(sources) > 0 {
				src = &ccTempSrc{DeviceUID: sources[0].DeviceUID, TempName: sources[0].TempName}
			}
			if src == nil {
				writeError(w, http.StatusBadRequest, "未找到可用温度源")
				return
			}
		}

		var funcs ccFunctionsResp
		funcUID := "0"
		if err := a.cc.get(ctx, "/functions", &funcs); err == nil && len(funcs.Functions) > 0 {
			found := false
			for _, f := range funcs.Functions {
				if f.UID == "0" {
					found = true
					break
				}
			}
			if !found {
				funcUID = funcs.Functions[0].UID
			}
		}

		tmin, tmax := 20.0, 90.0
		if snap.device.Info.TempMin > 0 && float64(snap.device.Info.TempMin) > tmin {
			tmin = float64(snap.device.Info.TempMin)
		}
		if snap.device.Info.TempMax > 0 && float64(snap.device.Info.TempMax) < tmax {
			tmax = float64(snap.device.Info.TempMax)
		}
		if clean[0][0] < tmin {
			tmin = clean[0][0]
		}
		if clean[len(clean)-1][0] > tmax {
			tmax = clean[len(clean)-1][0]
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = hostdataCurveName
		}
		if len([]rune(name)) > 50 {
			name = string([]rune(name)[:50])
		}
		profile := map[string]any{
			"uid":           hostdataCurveUID,
			"name":          name,
			"p_type":        "Graph",
			"function_uid":  funcUID,
			"temp_source":   src,
			"speed_profile": clean,
			"temp_min":      tmin,
			"temp_max":      tmax,
		}
		exists := false
		for _, p := range snap.profiles {
			if p.UID == hostdataCurveUID {
				exists = true
				break
			}
		}
		method := http.MethodPost
		if exists {
			method = http.MethodPut
		}
		if _, _, err := a.cc.do(ctx, method, "/profiles", profile, true); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if _, _, err := a.cc.do(ctx, http.MethodPut, devPath+"/profile", map[string]any{"profile_uid": hostdataCurveUID}, true); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}

	default:
		writeError(w, http.StatusBadRequest, "未知模式，应为 auto / manual / firmware")
		return
	}

	a.handleFanOverview(w, r)
}

func (a *App) handleFanEvents(w http.ResponseWriter, r *http.Request) {
	tok, err := a.cc.token(false)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.cc.base+"/sse", nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := (&http.Client{Timeout: 0}).Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("CoolerControl SSE HTTP %d", resp.StatusCode))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 8192)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}
