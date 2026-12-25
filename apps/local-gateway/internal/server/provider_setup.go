package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"path/filepath"
	"runtime"
	"strings"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/providersetup"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

type providerSetupRuntime struct {
	manager *providersetup.Manager
	store   *providersetup.Store
	handler *providersetup.HTTPHandler
	drivers map[provider.Name]*providersetup.NativeDriver
}

func configureProviderSetup(cfg *config.Config, home string, credentials device.Credentials, runner *supervisor.Supervisor, online func() bool, changed func()) *providerSetupRuntime {
	setup, err := newProviderSetup(cfg, home, credentials, runner, online, changed)
	if err == nil {
		return setup
	}
	// Setup has its own database. An unreadable journal must not stop the
	// conversation WAL, orphan recovery or other Providers. Protect only the
	// configured Providers because old setup process ownership is uncertain.
	if runner != nil {
		for _, name := range cfg.ProviderSetupProviders {
			if name == "codex" || name == "cursor" || name == "claude" {
				_, _ = runner.AcquireProviderSetup(name)
			}
		}
	}
	log.Print("[provider-setup] unavailable code=local_setup_unhealthy; conversation storage remains available")
	return nil
}

func newProviderSetup(cfg *config.Config, home string, credentials device.Credentials, runner *supervisor.Supervisor, online func() bool, changed func()) (*providerSetupRuntime, error) {
	if len(cfg.ProviderSetupProviders) == 0 {
		return nil, nil
	}
	drivers := map[provider.Name]*providersetup.NativeDriver{}
	interfaces := map[string]providersetup.Driver{}
	for _, name := range cfg.ProviderSetupProviders {
		if !providersetup.SupportsInstallation(name, runtime.GOOS, runtime.GOARCH) {
			continue
		}
		driver := providersetup.NewNativeDriver(providersetup.NativeConfig{
			Provider:  name,
			Installer: &providersetup.Installer{},
			ResolveExisting: func(ctx context.Context) (string, error) {
				return provider.ResolveSetupExecutable(ctx, provider.Name(name))
			},
			ResolveInstalled: func(ctx context.Context) (string, error) {
				return provider.ResolveInstalledSetupExecutable(ctx, provider.Name(name))
			},
			PrepareRuntime: func(_ context.Context, r providersetup.Runtime) (providersetup.Runtime, error) {
				dir, err := provider.SetupConfigDirectory(provider.Name(name), home, cfg.BackendURL, credentials.UserID, credentials.GatewayID)
				r.ConfigDir = dir
				if name != "codex" {
					r.AuthStrategy = "shared"
				}
				return r, err
			},
			BeforeLogin: func(_ context.Context, r providersetup.Runtime) error {
				if name != "codex" {
					return nil
				}
				if err := provider.BeginManagedCodexLogin(r.ConfigDir); err != nil {
					return err
				}
				// Refresh native config after persisting ownership so the CLI writes
				// its auth file inside exactly the same home used by execution.
				_, err := provider.SetupConfigDirectory(provider.Codex, home, cfg.BackendURL, credentials.UserID, credentials.GatewayID)
				return err
			},
		})
		drivers[provider.Name(name)] = driver
		interfaces[name] = driver
	}
	if len(drivers) == 0 {
		return nil, nil
	}
	consume, err := providersetup.NewTicketConsumer(cfg.BackendURL, credentials.DeviceToken)
	if err != nil {
		return nil, err
	}
	durable, err := providersetup.OpenStore(filepath.Join(home, config.DefaultDataDirName, "provider-setup-v1.db"))
	if err != nil {
		return nil, err
	}
	scope := sha256.Sum256([]byte(strings.TrimRight(cfg.BackendURL, "/") + "\x00" + credentials.UserID + "\x00" + credentials.GatewayID))
	manager, err := providersetup.New(providersetup.Config{Scope: hex.EncodeToString(scope[:]), Drivers: interfaces, Online: online, Changed: changed, Acquire: func(name string) (func(), error) {
		if runner == nil {
			return nil, errors.New("execution supervisor unavailable")
		}
		release, err := runner.AcquireProviderSetup(name)
		if err != nil {
			return nil, err
		}
		unlock, err := lifecycle.Lock(filepath.Join(home, config.DefaultDataDirName), "provider-setup-"+name+".lock")
		if err != nil {
			release()
			return nil, err
		}
		return func() { unlock(); release() }, nil
	}}, durable)
	if err != nil {
		durable.Close()
		return nil, err
	}
	handler := providersetup.NewHTTPHandler(manager, providersetup.HTTPConfig{UserID: credentials.UserID, GatewayID: credentials.GatewayID, Origins: cfg.ConversationAllowedOrigins, VerifyTicket: consume, Valid: online})
	return &providerSetupRuntime{manager: manager, store: durable, handler: handler, drivers: drivers}, nil
}

func (r *providerSetupRuntime) Close() {
	if r != nil {
		r.manager.Close()
		_ = r.store.Close()
	}
}
func (r *providerSetupRuntime) Resolver(name provider.Name) provider.RuntimeResolver {
	return func() (provider.RuntimeSelection, error) {
		selected, err := r.manager.ResolveRuntime(string(name))
		if errors.Is(err, providersetup.ErrNotInstalled) {
			return provider.RuntimeSelection{}, nil
		}
		if err != nil {
			return provider.RuntimeSelection{}, err
		}
		selection := provider.RuntimeSelection{Binary: selected.BinaryPath, DisableUpdates: true, Invalidate: func() { _ = r.manager.Invalidate(string(name)) }}
		driver := r.drivers[name]
		if err = driver.ValidateRuntime(selected); err != nil {
			return selection, err
		}
		selection.Env = driver.Environment(selected)
		return selection, nil
	}
}
func (r *providerSetupRuntime) Summaries(caps []protocol.ProviderCapability) []protocol.ProviderCapability {
	if r == nil {
		return caps
	}
	for i := range caps {
		s, err := r.manager.Snapshot(caps[i].Provider)
		if err != nil {
			continue
		}
		summary := &protocol.ProviderSetupSummary{ProtocolVersion: 1, Actions: []string{"prepare", "login", "check"}, InstallationState: s.Installation.State, AuthenticationState: s.Authentication.State, Readiness: s.Readiness, ErrorCode: s.ErrorCode}
		if !s.Authentication.CheckedAt.IsZero() {
			summary.CheckedAt = &protocol.RFC3339Time{Time: s.Authentication.CheckedAt}
		}
		if !caps[i].Installed && s.Installation.State == "installed" {
			summary.InstallationState = "unknown"
			summary.AuthenticationState = "unknown"
			summary.Readiness = "unknown"
			summary.ErrorCode = "runtime_changed"
		}
		caps[i].Setup = summary
	}
	return caps
}
