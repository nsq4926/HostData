// SPDX-License-Identifier: GPL-3.0-or-later

package policy

// RunModePolicy defines runtime-mode behavior gates injected from composition root.
type RunModePolicy struct {
	IsTerminal             bool
	AutoEnableDiscovered   bool
	EnableServiceDiscovery bool
	EnableRuntimeCharts    bool
}

// Agent returns the shared defaults for long-lived agent processes.
// HostData Lite disables go.d runtime self-monitoring charts and service
// discovery: its three collectors are all configured statically.
func Agent(isTerminal bool) RunModePolicy {
	return RunModePolicy{
		IsTerminal:             isTerminal,
		AutoEnableDiscovered:   isTerminal,
		EnableServiceDiscovery: false,
		EnableRuntimeCharts:    false,
	}
}
