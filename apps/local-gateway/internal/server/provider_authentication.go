package server

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"gateai_aicp/apps/local-gateway/internal/providersetup"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// Check the user's native CLI account without enabling installation/login jobs
// or changing the execution profile. NativeDriver returns only sanitized states.
func checkNativeAuthentication(ctx context.Context, name string) (providersetup.Authentication, error) {
	binary, err := provider.ResolveSetupExecutable(ctx, provider.Name(name))
	if err != nil {
		return providersetup.Authentication{}, err
	}
	driver := providersetup.NewNativeDriver(providersetup.NativeConfig{Provider: name})
	return driver.Check(ctx, providersetup.Runtime{BinaryPath: binary, AuthStrategy: "existing"})
}

func probeNativeAuthentication(ctx context.Context, caps []protocol.ProviderCapability, check func(context.Context, string) (providersetup.Authentication, error)) []protocol.ProviderCapability {
	var wg sync.WaitGroup
	for i := range caps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state := &protocol.NativeAuthentication{State: "not_installed", CheckedAt: protocol.RFC3339Time{Time: time.Now().UTC()}}
			if caps[i].Installed {
				probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				auth, err := check(probeCtx, caps[i].Provider)
				state.State = auth.State
				if err != nil || probeCtx.Err() != nil {
					state.State = "unknown"
					state.ErrorCode = "auth_probe_failed"
				}
				switch state.State {
				case "authenticated", "login_required", "expired", "not_required", "unknown":
				default:
					state.State = "unknown"
					state.ErrorCode = "auth_probe_failed"
				}
				state.CheckedAt = protocol.RFC3339Time{Time: time.Now().UTC()}
			}
			caps[i].Authentication = state
		}()
	}
	wg.Wait()
	return caps
}

func nativeCLIStatus(ctx context.Context, name string) (protocol.ProviderCapability, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cap := protocol.ProviderCapability{Provider: name}
	binary, err := provider.ResolveSetupExecutable(ctx, provider.Name(name))
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil {
			return cap, nil
		}
		return cap, err
	}
	cap.Installed = true
	caps := probeNativeAuthentication(ctx, []protocol.ProviderCapability{cap}, func(ctx context.Context, name string) (providersetup.Authentication, error) {
		return providersetup.NewNativeDriver(providersetup.NativeConfig{Provider: name}).Check(ctx, providersetup.Runtime{BinaryPath: binary, AuthStrategy: "existing"})
	})
	return caps[0], nil
}
