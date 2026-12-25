/**
 * @file apps/local-gateway/internal/server/conversation.go
 * @module local-gateway/server
 * @description 按冻结顺序启动 SQLite、旧 ledger 清理、Provider 探测、Supervisor 和 Platform WebSocket。
 * @owner Snow-Web3-BE
 */
package server

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/attachments"
	"gateai_aicp/apps/local-gateway/internal/conversation/browserws"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/nexussetup"
	"gateai_aicp/apps/local-gateway/internal/conversation/platformclient"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"gateai_aicp/apps/local-gateway/internal/conversation/supervisor"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/pkg/version"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func startConversationRuntime(ctx context.Context, cfg *config.Config, mux *http.ServeMux) (func(), error) {
	switch runtime.GOOS {
	case "linux", "windows", "darwin":
	default:
		return func() {}, nil
	}
	credStore := device.NewCredentialStore(cfg.BackendURL)
	credentials, err := credStore.Load(ctx)
	if err != nil {
		return func() {}, nil
	}
	lifecycle.Current.Connection(true, false)
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	durable, err := store.Open(ctx, filepath.Join(home, config.DefaultDataDirName, "conversation-v1.db"))
	if err != nil {
		return nil, err
	}
	adapters := make(map[provider.Name]provider.ProviderAdapter, 3)
	probeAdapters := make(map[provider.Name]provider.ProviderAdapter, 3)
	for _, name := range []provider.Name{provider.Codex, provider.Cursor, provider.Claude} {
		adapter, adapterErr := provider.NewAdapter(name)
		if adapterErr == nil {
			// Read the native CLI catalog, like the terminal. Execution still uses
			// the scoped adapters below; discovery never starts a prompt or login.
			probeAdapters[name] = adapter
		}
		if name == provider.Codex {
			adapter, adapterErr = provider.NewScopedCodexAdapter(home, cfg.BackendURL, credentials.UserID, credentials.GatewayID)
			if adapterErr != nil {
				_ = durable.Close()
				return nil, adapterErr
			}
		}
		if name == provider.Cursor {
			adapter, adapterErr = provider.NewScopedCursorAdapter(home, cfg.BackendURL, credentials.UserID, credentials.GatewayID)
		}
		if adapterErr != nil {
			continue
		}
		if provider.ProductionExecutionReady(name) {
			adapters[name] = adapter
		}
	}
	runner, err := supervisor.New(durable, 20, adapters)
	if err != nil {
		_ = durable.Close()
		return nil, err
	}
	var client *platformclient.Client
	setup := configureProviderSetup(cfg, home, credentials, runner, func() bool { return client != nil && client.Online() }, func() {
		if client != nil {
			refreshCtx, cancel := context.WithTimeout(ctx, 50*time.Second)
			defer cancel()
			_, _ = client.RefreshCapabilities(refreshCtx, "")
		}
	})
	runtimeStarted := false
	defer func() {
		if !runtimeStarted {
			setup.Close()
		}
	}()
	if setup != nil {
		for name := range setup.drivers {
			if adapter := adapters[name]; adapter != nil {
				adapters[name] = provider.WithRuntimeSelection(name, adapter, setup.Resolver(name))
			}
			if adapter := probeAdapters[name]; adapter != nil {
				probeAdapters[name] = provider.WithRuntimeSelection(name, adapter, setup.Resolver(name))
			}
		}
	}
	probeCapabilities := func(ctx context.Context, target string) []protocol.ProviderCapability {
		if target != "" {
			return probeNativeAuthentication(ctx, setup.Summaries(provider.ProbeCapabilities(ctx, probeAdapters, provider.Name(target))), checkNativeAuthentication)
		}
		return probeNativeAuthentication(ctx, setup.Summaries(provider.ProbeCapabilities(ctx, probeAdapters)), checkNativeAuthentication)
	}
	capabilities := probeCapabilities(ctx, "")
	_, err = runner.RecoverOrphans(ctx, supervisor.OSProcessVerifier{})
	if err != nil {
		_ = durable.Close()
		return nil, err
	}
	images, err := attachments.New(os.TempDir(), credentials.UserID, credentials.GatewayID)
	if err != nil {
		_ = durable.Close()
		return nil, err
	}
	installSkill := func(ctx context.Context, name provider.Name, ref protocol.SkillRef, url string) (provider.SkillInput, error) {
		installer, ok := adapters[name].(interface {
			InstallSkill(context.Context, protocol.SkillRef, string) (provider.SkillInput, error)
		})
		if !ok {
			return provider.SkillInput{}, errors.New("执行工具尚未启用 Skill 包安装")
		}
		return installer.InstallSkill(ctx, ref, url)
	}

	ensureNexus := func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		target, err := nexussetup.Environment(ctx, cfg.BackendURL, credentials.DeviceToken)
		if err != nil {
			log.Printf("[nexus-mcp] environment unavailable: %v", err)
			return
		}
		err = nexussetup.Ensure(ctx, home, target, func(ctx context.Context) (*protocol.NexusMCPConfig, error) {
			return nexussetup.Fetch(ctx, cfg.BackendURL, credentials.DeviceToken)
		})
		if err != nil {
			log.Printf("[nexus-mcp] setup incomplete: %v", err)
		}
	}
	client, err = platformclient.New(platformclient.Config{
		ProviderSetup:      setup != nil,
		AfterAuthenticated: ensureNexus,
		OnCredentialsRevoked: func(revokeCtx context.Context) {
			lifecycle.Current.Connection(false, false)
			if err := credStore.Forget(revokeCtx); err != nil {
				log.Printf("[conversation] failed to clear revoked local device credentials: %v", err)
			}
			if err := runner.Revoke(revokeCtx); err != nil {
				log.Printf("[conversation] failed to stop active runs after credential revocation: %v", err)
			}
		},
		ResolveImage:      images.Resolve,
		InstallSkill:      installSkill,
		BackendURL:        cfg.BackendURL,
		WorkingDir:        cfg.WorkingDir,
		GatewayVersion:    version.LocalVersion(),
		Credentials:       credentials,
		Capabilities:      capabilities,
		ProbeCapabilities: probeCapabilities,
	}, durable, runner)
	if err != nil {
		_ = durable.Close()
		return nil, err
	}
	lifecycle.Current.Guard(runner.PrepareRestart)
	lifecycle.Current.Drain(runner.Drain)
	go client.Run(ctx)
	ip := net.ParseIP(cfg.Host)
	if ip != nil && ip.IsLoopback() {
		if setup != nil {
			mux.Handle("/api/execution/v1/provider-setup/", setup.handler)
		}
		browser := browserws.New(durable, cfg.ConversationAllowedOrigins)
		browser.Stopper = runner
		mux.Handle("/api/execution/v1/ws", browser)
		files := browserws.NewFiles(durable, cfg.ConversationAllowedOrigins, cfg.WorkingDir)
		files.Images = images
		files.Approvals = runner
		files.GenerateTitle = provider.GenerateConversationTitle
		files.CLIStatus = nativeCLIStatus
		files.RefreshCapabilities = client.RefreshCapabilities
		mux.Handle("/api/execution/v1/", files)
	}
	runtimeStarted = true
	return func() {
		setup.Close()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer shutdownCancel()
		_ = runner.Shutdown(shutdownCtx)
		_ = durable.Close()
	}, nil
}
