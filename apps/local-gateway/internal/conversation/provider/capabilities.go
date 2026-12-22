package provider

import (
	"context"
	"sync"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// ProbeCapabilities gates availability on installation only. Model catalogs are
// read independently through each adapter, without interactive authentication or
// inference. Catalog failure never blocks execution.
func ProbeCapabilities(ctx context.Context, adapters map[Name]ProviderAdapter, selected ...Name) []protocol.ProviderCapability {
	names := []Name{Codex, Cursor, Claude}
	if len(selected) > 0 {
		names = selected
	}
	capabilities := make([]protocol.ProviderCapability, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			adapter := adapters[name]
			if adapter == nil {
				capabilities[i] = protocol.ProviderCapability{Provider: string(name)}
				return
			}
			capability := protocol.ProviderCapability{Provider: string(name), Protocol: "stream-json", SupportsResume: true, SupportsModelList: false, Models: []protocol.Model{}, ModelCatalogSource: "unavailable"}
			probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			probe, probeErr := adapter.Probe(probeCtx)
			cancel()
			capability.Installed = probe.Installed
			ready := ProductionExecutionReady(name)
			capability.Available = probe.Installed && ready
			capability.Version = probe.Version
			capability.PermissionModes = probe.PermissionModes
			if name == Cursor {
				capability.Protocol = "acp_stdio"
			}
			if name == Codex {
				capability.Protocol = "app_server_stdio"
			}
			if probeErr != nil && !probe.Installed {
				code := "probe_failed"
				if name == Cursor {
					code = cursorProbeCode(probeErr, code)
				}
				capability.ProbeErrorCode = &code
			} else if !ready {
				code := "adapter_not_implemented"
				capability.ProbeErrorCode = &code

			}

			if capability.Installed && ready {
				modelCtx, modelCancel := context.WithTimeout(ctx, 15*time.Second)
				catalog, err := adapter.ListModels(modelCtx)
				modelCancel()
				if err == nil && len(catalog.Models) > 0 {
					capability.Models = catalog.Models
					capability.SupportsModelList = true
					capability.ModelCatalogSource = catalog.Source
				}
			}
			capabilities[i] = capability
		}()
	}
	wg.Wait()
	return capabilities
}
