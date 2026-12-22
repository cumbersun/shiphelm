package provider

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

type RuntimeSelection struct {
	Binary         string
	Env            []string
	DisableUpdates bool
	Invalidate     func()
}
type RuntimeResolver func() (RuntimeSelection, error)
type runtimeSelectedAdapter struct {
	ProviderAdapter
	name    Name
	resolve RuntimeResolver
}

func (a *runtimeSelectedAdapter) Start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	return a.startSelected(ctx, input, "", false, sink)
}
func (a *runtimeSelectedAdapter) Resume(ctx context.Context, input RunInput, session string, sink EventSink) (ProcessHandle, error) {
	return a.startSelected(ctx, input, session, true, sink)
}
func (a *runtimeSelectedAdapter) startSelected(ctx context.Context, input RunInput, session string, resume bool, sink EventSink) (ProcessHandle, error) {
	selected, err := a.resolve()
	if err != nil {
		if selected.Invalidate != nil {
			selected.Invalidate()
		}
		return ProcessHandle{}, err
	}
	var handle ProcessHandle
	if resume {
		handle, err = a.ProviderAdapter.Resume(ctx, input, session, sink)
	} else {
		handle, err = a.ProviderAdapter.Start(ctx, input, sink)
	}
	invalidate := func(err error) {
		if selected.Invalidate != nil && err != nil && !errors.Is(err, context.Canceled) {
			selected.Invalidate()
		}
	}
	if err != nil {
		invalidate(err)
		return handle, err
	}
	if selected.Invalidate == nil || handle.Done == nil {
		return handle, nil
	}
	original := handle.Done
	done := make(chan RunResult, 1)
	handle.Done = done
	go func() {
		defer close(done)
		if result, ok := <-original; ok {
			if !result.CompletionConfirmed {
				invalidate(result.Err)
			}
			done <- result
		}
	}()
	return handle, nil
}

// WithRuntimeSelection is wired once before adapters are used. It keeps setup's
// storage implementation outside the execution package and resolves every Run.
func WithRuntimeSelection(name Name, adapter ProviderAdapter, resolve RuntimeResolver) ProviderAdapter {
	wrap := func(base CommandFactory) CommandFactory {
		return func(input RunInput) (Invocation, []string, error) {
			inv, env, err := base(input)
			if err != nil {
				return inv, env, err
			}
			selected, err := resolve()
			if err != nil {
				return inv, env, err
			}
			if selected.Binary != "" {
				inv.Binary = selected.Binary
				if name == Cursor && selected.DisableUpdates {
					inv.Args = append([]string{"--disable-auto-update"}, inv.Args...)
				}
			}
			return inv, append(env, selected.Env...), nil
		}
	}
	switch a := adapter.(type) {
	case *scopedCodexAdapter:
		a.factory = wrap(a.factory)
	case *codexAdapter:
		a.factory = wrap(a.factory)
	case *scopedCursorAdapter:
		a.factory = wrap(a.factory)
	case *cursorAdapter:
		a.factory = wrap(a.factory)
	case *claudeAdapter:
		a.factory = wrap(a.factory)
	case *JSONLAdapter:
		a.factory = wrap(a.factory)
	}
	return &runtimeSelectedAdapter{ProviderAdapter: adapter, name: name, resolve: resolve}
}
func (a *runtimeSelectedAdapter) Probe(ctx context.Context) (Capability, error) {
	selected, err := a.resolve()
	if err != nil {
		return Capability{}, err
	}
	if selected.Binary == "" {
		return a.ProviderAdapter.Probe(ctx)
	}
	args := []string{"--version"}
	if a.name == Cursor && selected.DisableUpdates {
		args = append([]string{"--disable-auto-update"}, args...)
	}
	cmd := exec.CommandContext(ctx, selected.Binary, args...)
	cmd.Env = providerEnvironment(a.name, selected.Env)
	output, err := cmd.Output()
	if err != nil {
		return Capability{}, err
	}
	cap := Capability{Installed: true, Version: strings.TrimSpace(string(output)), PermissionModes: []string{"ask"}}
	if a.name == Cursor {
		args = []string{"--help"}
		if selected.DisableUpdates {
			args = append([]string{"--disable-auto-update"}, args...)
		}
		cmd = exec.CommandContext(ctx, selected.Binary, args...)
		cmd.Env = providerEnvironment(a.name, selected.Env)
		if help, err := cmd.Output(); err == nil {
			cap.PermissionModes = cursorPermissionModes(string(help))
		}
	}
	return cap, nil
}
func (a *runtimeSelectedAdapter) ListModels(ctx context.Context) (ModelCatalog, error) {
	selected, err := a.resolve()
	if err != nil {
		return ModelCatalog{}, err
	}
	if selected.Binary == "" || a.name != Codex {
		return a.ProviderAdapter.ListModels(ctx)
	}
	cmd := exec.CommandContext(ctx, selected.Binary, "debug", "models", "--bundled")
	cmd.Env = providerEnvironment(Codex, selected.Env)
	output, err := cmd.Output()
	if err != nil {
		return ModelCatalog{}, err
	}
	models, err := parseCodexModels(output)
	if err != nil {
		return ModelCatalog{}, err
	}
	for _, env := range selected.Env {
		if strings.HasPrefix(env, "CODEX_HOME=") {
			models = codexConfiguredModels(strings.TrimPrefix(env, "CODEX_HOME="), models)
		}
	}
	return ModelCatalog{Models: models, Source: "provider"}, nil
}
func (a *runtimeSelectedAdapter) InstallSkill(ctx context.Context, ref protocol.SkillRef, url string) (SkillInput, error) {
	installer, ok := a.ProviderAdapter.(interface {
		InstallSkill(context.Context, protocol.SkillRef, string) (SkillInput, error)
	})
	if !ok {
		return SkillInput{}, errors.New("当前执行工具不支持 Skill 安装")
	}
	return installer.InstallSkill(ctx, ref, url)
}

// ResolveSetupExecutable shares discovery with execution, including explicit paths.
func ResolveSetupExecutable(ctx context.Context, name Name) (string, error) {
	return resolveProviderExecutable(ctx, name)
}

// Official installers create a user-bin launcher. Check it before Homebrew or
// npm versions already present in the Gateway's old process environment.
func ResolveInstalledSetupExecutable(ctx context.Context, name Name) (string, error) {
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return resolveInstalledSetupExecutable(ctx, name, userHome)
}
func resolveInstalledSetupExecutable(ctx context.Context, name Name, userHome string) (string, error) {
	if configured := strings.TrimSpace(os.Getenv(providerPathEnvironment(name))); configured != "" {
		return resolveProviderExecutable(ctx, name)
	}
	spec, err := Spec(name)
	if err != nil {
		return "", err
	}
	binDir := filepath.Join(userHome, ".local", "bin")
	if name == Codex {
		if configured := os.Getenv("CODEX_INSTALL_DIR"); configured != "" {
			return executableCandidate(filepath.Join(configured, spec.Binary))
		}
	}
	if path, err := executableCandidate(filepath.Join(binDir, spec.Binary)); err == nil {
		return path, nil
	}
	return resolveProviderExecutable(ctx, name)
}

func SetupConfigDirectory(name Name, userHome, backend, user, gateway string) (string, error) {
	switch name {
	case Codex:
		a, err := NewScopedCodexAdapter(userHome, backend, user, gateway)
		if err != nil {
			return "", err
		}
		return a.(*scopedCodexAdapter).home, nil
	case Cursor:
		a, err := NewScopedCursorAdapter(userHome, backend, user, gateway)
		if err != nil {
			return "", err
		}
		dir := filepath.Join(a.(*scopedCursorAdapter).home, "config")
		return dir, privateCodexDir(dir)
	case Claude:
		if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
			return filepath.Abs(dir)
		}
		return filepath.Join(userHome, ".claude"), nil
	}
	return "", errors.New("unsupported provider")
}

const managedCodexAuthMarker = ".codriver-managed-auth"

func usesManagedCodexAuth(home string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(home, managedCodexAuthMarker))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if string(data) != "managed\n" {
		return false, errors.New("Gateway Codex 凭据策略无效")
	}
	return true, nil
}
func BeginManagedCodexLogin(home string) error {
	if err := privateCodexDir(home); err != nil {
		return err
	}
	// Persist the strategy before unlinking. Refresh and a future restart must
	// never reconnect the personal auth file after the user chooses local login.
	if err := writePrivateCodexFile(filepath.Join(home, managedCodexAuthMarker), []byte("managed\n")); err != nil {
		return err
	}
	path := filepath.Join(home, "auth.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return os.Remove(path)
	}
	if !info.Mode().IsRegular() {
		return errors.New("Gateway Codex 登录文件不是普通文件")
	}
	return nil
}
