package provider

import (
	"context"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"testing"
)

type capabilityAdapter struct {
	ProviderAdapter
	installed bool
	fail      bool
	catalog   ModelCatalog
	modelErr  error
}

func (a *capabilityAdapter) Probe(context.Context) (Capability, error) {
	if a.fail {
		return Capability{}, errors.New("missing CLI")
	}
	return Capability{Installed: a.installed, Version: "1"}, nil
}
func (a *capabilityAdapter) ListModels(context.Context) (ModelCatalog, error) {
	return a.catalog, a.modelErr
}
func TestModelsDoNotGateInstallation(t *testing.T) {
	for _, name := range []Name{Codex, Cursor, Claude} {
		t.Run(string(name), func(t *testing.T) {
			for _, fails := range []bool{false, true} {
				a := &capabilityAdapter{installed: true, catalog: ModelCatalog{Source: "provider", Models: []protocol.Model{{ID: "opus", Label: "Opus"}}}}
				if fails {
					a.modelErr = errors.New("catalog unavailable")
				}
				c := ProbeCapabilities(context.Background(), map[Name]ProviderAdapter{name: a}, name)[0]
				if !c.Installed || !c.Available {
					t.Fatal(c)
				}
				if !fails && (len(c.Models) != 1 || !c.SupportsModelList || c.ModelCatalogSource != "provider") {
					t.Fatalf("missing CLI catalog: %+v", c)
				}
				if fails && len(c.Models) != 0 {
					t.Fatal(c)
				}
			}
		})
	}
}
func TestProbeCapabilitiesAvailabilityDependsOnInstallation(t *testing.T) {
	a := &capabilityAdapter{installed: true}
	caps := ProbeCapabilities(context.Background(), map[Name]ProviderAdapter{Codex: a, Cursor: a, Claude: a})
	for _, c := range caps {
		if !c.Available || !c.Installed || len(c.Models) != 0 || c.SupportsModelList {
			t.Fatalf("unexpected installation status: %+v", c)
		}
	}
	a.fail = true
	caps = ProbeCapabilities(context.Background(), map[Name]ProviderAdapter{Codex: a})
	if caps[0].Available || caps[0].Installed {
		t.Fatal("missing executable still available")
	}
}
func TestScopedProbeDoesNotTouchOtherCLIs(t *testing.T) {
	for _, target := range []Name{Codex, Cursor, Claude} {
		adapters := map[Name]ProviderAdapter{Codex: &struct{ ProviderAdapter }{}, Cursor: &struct{ ProviderAdapter }{}, Claude: &struct{ ProviderAdapter }{}}
		adapters[target] = &capabilityAdapter{installed: true}
		caps := ProbeCapabilities(context.Background(), adapters, target)
		if len(caps) != 1 || caps[0].Provider != string(target) || !caps[0].Installed {
			t.Fatal(caps)
		}
	}
}
