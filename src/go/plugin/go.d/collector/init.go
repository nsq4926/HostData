// SPDX-License-Identifier: GPL-3.0-or-later

package collector

import (
	"maps"

	"github.com/netdata/netdata/go/plugins/plugin/framework/collectorapi"

	// HostData keeps only the collectors this host needs. The full upstream
	// registry imports 145 collectors and makes go.d.plugin ~200 MB.
	_ "github.com/netdata/netdata/go/plugins/plugin/go.d/collector/intelgpu"
	_ "github.com/netdata/netdata/go/plugins/plugin/go.d/collector/nvme"
	_ "github.com/netdata/netdata/go/plugins/plugin/go.d/collector/systemdunits"
)

// Services are the process services that collectors of one registry share.
// HostData's trimmed registry has none.
type Services struct{}

// NewRegistry returns the HostData collector registry.
func NewRegistry(stateDir string) (collectorapi.Registry, Services) {
	return maps.Clone(collectorapi.DefaultRegistry), Services{}
}
