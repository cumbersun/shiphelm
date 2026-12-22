package providersetup

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type NativeConfig struct {
	Provider         string
	Installer        *Installer
	ResolveExisting  func(context.Context) (string, error)
	ResolveInstalled func(context.Context) (string, error)
	PrepareRuntime   func(context.Context, Runtime) (Runtime, error)
	BeforeLogin      func(context.Context, Runtime) error
	Run              CommandRunner
}
type NativeDriver struct {
	config         NativeConfig
	identityMu     sync.Mutex
	identityPath   string
	identityInfo   os.FileInfo
	identityDigest string
}

func NewNativeDriver(config NativeConfig) *NativeDriver {
	if config.Run == nil {
		config.Run = runNativeCommand
	}
	return &NativeDriver{config: config}
}

func (d *NativeDriver) Discover(ctx context.Context, previous Runtime) (Runtime, error) {
	configured := strings.TrimSpace(os.Getenv("CODRIVER_" + strings.ToUpper(d.config.Provider) + "_PATH"))
	path := configured
	if path == "" && previous.Source == "official_installer" && d.config.ResolveInstalled != nil {
		var err error
		path, err = d.config.ResolveInstalled(ctx)
		if err != nil {
			return Runtime{}, ErrNotInstalled
		}
	}
	if path == "" {
		path = previous.BinaryPath
	}
	if path == "" && d.config.ResolveExisting != nil {
		var err error
		path, err = d.config.ResolveExisting(ctx)
		if err != nil {
			return Runtime{}, ErrNotInstalled
		}
	}
	if path == "" {
		return Runtime{}, ErrNotInstalled
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		if configured != "" {
			return Runtime{}, setupError("configured_path_invalid")
		}
		return Runtime{}, ErrNotInstalled
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return Runtime{}, setupError("invalid_executable")
	}
	identity, err := binaryIdentity(resolved)
	if err != nil {
		if configured != "" {
			return Runtime{}, setupError("configured_path_invalid")
		}
		return Runtime{}, err
	}
	version := ""
	args := []string{"--version"}
	if d.config.Provider == "cursor" {
		args = append([]string{"--disable-auto-update"}, args...)
	}
	exit, err := d.config.Run(ctx, NativeCommand{Binary: resolved, Args: args, Env: d.environment(previous), OnLine: func(line string, _ io.Writer) bool {
		if candidate, ok := compatibleCLIVersion(d.config.Provider, line); ok {
			version = candidate
		}
		return false
	}})
	if err != nil || exit != 0 || version == "" {
		if configured != "" {
			return Runtime{}, setupError("configured_cli_incompatible")
		}
		return Runtime{}, setupError("unsupported_cli_version")
	}
	r := previous
	r.BinaryPath = resolved
	r.Version = version
	r.Identity = identity
	if r.Source == "" || (previous.BinaryPath != resolved && (configured != "" || previous.Source != "official_installer")) {
		r.Source = "external"
	}
	if r.AuthStrategy == "" {
		r.AuthStrategy = "existing"
	}
	return d.prepare(ctx, r)
}
func (d *NativeDriver) prepare(ctx context.Context, r Runtime) (Runtime, error) {
	if d.config.PrepareRuntime != nil {
		return d.config.PrepareRuntime(ctx, r)
	}
	return r, nil
}
func (d *NativeDriver) Install(ctx context.Context, progress Progress) (Runtime, error) {
	if d.config.Installer == nil {
		return Runtime{}, setupError("unsupported_platform")
	}
	if err := d.config.Installer.Install(ctx, d.config.Provider, progress); err != nil {
		return Runtime{}, err
	}
	resolve := d.config.ResolveInstalled
	if resolve == nil {
		resolve = d.config.ResolveExisting
	}
	if resolve == nil {
		return Runtime{}, setupError("installation_not_found")
	}
	path, err := resolve(ctx)
	if err != nil || path == "" {
		return Runtime{}, setupError("installation_not_found")
	}
	progress("detecting", nil)
	r, err := d.Discover(ctx, Runtime{BinaryPath: path, AuthStrategy: "existing", Source: "official_installer"})
	if err == nil {
		r.Source = "official_installer"
	}
	return r, err
}
func (d *NativeDriver) environment(r Runtime) []string {
	env := []string{"NO_COLOR=1"}
	switch d.config.Provider {
	case "codex":
		if r.ConfigDir != "" {
			env = append(env, "CODEX_HOME="+r.ConfigDir)
		}
	case "cursor":
		if r.ConfigDir != "" {
			env = append(env, "CURSOR_CONFIG_DIR="+r.ConfigDir)
		}
	case "claude":
		env = append(env, "DISABLE_UPDATES=1", "DISABLE_AUTOUPDATER=1")
		if r.ConfigDir != "" {
			env = append(env, "CLAUDE_CONFIG_DIR="+r.ConfigDir)
		}
	}
	return env
}

// Environment is also injected into execution; it never contains credentials.
func (d *NativeDriver) Environment(r Runtime) []string { return d.environment(r) }

// ValidateRuntime is read-only. Explicit configuration wins, and a replaced or
// removed executable must be checked again before its saved auth state is used.
func (d *NativeDriver) ValidateRuntime(r Runtime) error {
	configured := strings.TrimSpace(os.Getenv("CODRIVER_" + strings.ToUpper(d.config.Provider) + "_PATH"))
	if configured != "" {
		resolved, err := filepath.EvalSymlinks(configured)
		if err != nil {
			return setupError("configured_path_invalid")
		}
		resolved, err = filepath.Abs(resolved)
		if err != nil || resolved != r.BinaryPath {
			return setupError("runtime_changed")
		}
	}
	identity, err := d.runtimeIdentity(r.BinaryPath)
	if err != nil {
		return ErrNotInstalled
	}
	if identity != r.Identity {
		return setupError("runtime_changed")
	}
	return nil
}

// Polling checks metadata first. Hashing a hundreds-of-megabytes CLI on every
// one-second snapshot would turn a status read into sustained disk work.
func (d *NativeDriver) runtimeIdentity(path string) (string, error) {
	d.identityMu.Lock()
	defer d.identityMu.Unlock()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", ErrNotInstalled
	}
	if d.identityPath == path && d.identityInfo != nil && os.SameFile(info, d.identityInfo) && info.Size() == d.identityInfo.Size() && info.ModTime().Equal(d.identityInfo.ModTime()) {
		return d.identityDigest, nil
	}
	digest, err := binaryIdentity(path)
	if err != nil {
		return "", err
	}
	d.identityPath = path
	d.identityInfo = info
	d.identityDigest = digest
	return digest, nil
}

func (d *NativeDriver) Check(ctx context.Context, r Runtime) (Authentication, error) {
	a := Authentication{State: "unknown", Scope: r.AuthStrategy, CheckedAt: time.Now().UTC()}
	if d.config.Provider == "codex" {
		return d.checkCodex(ctx, r, a)
	}
	a.Scope = "shared"
	args := []string{"auth", "status"}
	if d.config.Provider == "cursor" {
		args = []string{"--disable-auto-update", "status", "--format", "json"}
	}
	var output strings.Builder
	exit, runErr := d.config.Run(ctx, NativeCommand{Binary: r.BinaryPath, Args: args, Env: d.environment(r), OnLine: func(line string, _ io.Writer) bool {
		if output.Len() < 64<<10 {
			output.WriteString(line)
			output.WriteByte('\n')
		}
		return false
	}})
	if ctx.Err() != nil {
		return a, ctx.Err()
	}
	if d.config.Provider == "cursor" {
		var status struct {
			Status          string `json:"status"`
			Authenticated   *bool  `json:"isAuthenticated"`
			HasAccessToken  bool   `json:"hasAccessToken"`
			HasRefreshToken bool   `json:"hasRefreshToken"`
			Message         string `json:"message"`
		}
		if runErr != nil || exit != 0 || json.Unmarshal([]byte(output.String()), &status) != nil || status.Authenticated == nil {
			return a, setupError("auth_probe_failed")
		}
		if status.Message == "Logged in (unable to fetch user details)" {
			return a, setupError("auth_probe_failed")
		}
		if status.Status == "authenticated" && *status.Authenticated && status.HasAccessToken && status.HasRefreshToken {
			a.State = "authenticated"
			return a, nil
		}
		if !*status.Authenticated && (status.Status == "unauthenticated" || status.Status == "partially-authenticated") {
			a.State = "login_required"
			return a, nil
		}
		return a, setupError("auth_probe_failed")
	}
	var status struct {
		LoggedIn   *bool      `json:"loggedIn"`
		AuthMethod string     `json:"authMethod"`
		ExpiresAt  *time.Time `json:"loginExpiresAt"`
	}
	if json.Unmarshal([]byte(output.String()), &status) != nil || status.LoggedIn == nil || (exit != 0 && exit != 1) {
		return a, setupError("auth_probe_failed")
	}
	if *status.LoggedIn && exit == 0 {
		a.State = "authenticated"
	} else if !*status.LoggedIn && status.AuthMethod == "none" {
		a.State = "login_required"
	} else {
		return a, setupError("auth_probe_failed")
	}
	if status.ExpiresAt != nil && !status.ExpiresAt.After(time.Now()) {
		a.State = "expired"
	}
	return a, nil
}
func (d *NativeDriver) checkCodex(ctx context.Context, r Runtime, a Authentication) (Authentication, error) {
	var seen bool
	var valid bool
	input := `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"codriver-gateway-setup","version":"1"}}}` + "\n"
	_, err := d.config.Run(ctx, NativeCommand{Binary: r.BinaryPath, Args: []string{"app-server", "--listen", "stdio://"}, Env: d.environment(r), Input: input, OnLine: func(line string, stdin io.Writer) bool {
		var message struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(line), &message) != nil {
			return false
		}
		if message.ID == 1 {
			if len(message.Error) > 0 {
				return true
			}
			refresh := "false"
			if r.AuthStrategy == "managed" {
				refresh = "true"
			}
			_, _ = io.WriteString(stdin, "{\"method\":\"initialized\",\"params\":{}}\n{\"id\":2,\"method\":\"account/read\",\"params\":{\"refreshToken\":"+refresh+"}}\n")
		}
		if message.ID != 2 {
			return false
		}
		seen = true
		var result struct {
			Account            json.RawMessage `json:"account"`
			RequiresOpenAIAuth *bool           `json:"requiresOpenaiAuth"`
		}
		if len(message.Error) > 0 || json.Unmarshal(message.Result, &result) != nil || result.RequiresOpenAIAuth == nil {
			return true
		}
		valid = true
		if !*result.RequiresOpenAIAuth {
			a.State = "not_required"
			a.Scope = "configured"
		} else if len(result.Account) == 0 || string(result.Account) == "null" {
			a.State = "login_required"
		} else {
			a.State = "authenticated"
		}
		return true
	}})
	if err != nil || !seen || !valid {
		a.State = "unknown"
		return a, setupError("auth_probe_failed")
	}
	return a, nil
}

var authorizationURLPattern = regexp.MustCompile(`https://[^\s<>"'\x1b]+`)

func trustedAuthorizationURL(provider, value string) string {
	u, err := url.Parse(strings.TrimRight(value, ").,;"))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	allowed := map[string][]string{"codex": {"auth.openai.com", "chatgpt.com"}, "cursor": {"cursor.com", "www.cursor.com"}, "claude": {"claude.ai", "console.anthropic.com", "platform.claude.com"}}
	for _, host := range allowed[provider] {
		if u.Hostname() == host && (strings.Contains(u.Path, "auth") || strings.Contains(u.Path, "login")) {
			return u.String()
		}
	}
	return ""
}
func (d *NativeDriver) Login(ctx context.Context, r Runtime, progress Progress) error {
	if d.config.BeforeLogin != nil {
		if err := d.config.BeforeLogin(ctx, r); err != nil {
			return err
		}
	}
	args := []string{"login"}
	switch d.config.Provider {
	case "cursor":
		args = []string{"--disable-auto-update", "login"}
	case "claude":
		args = []string{"auth", "login"}
	}
	published := false
	exit, err := d.config.Run(ctx, NativeCommand{Binary: r.BinaryPath, Args: args, Env: d.environment(r), OnLine: func(line string, _ io.Writer) bool {
		if published {
			return false
		}
		for _, candidate := range authorizationURLPattern.FindAllString(line, -1) {
			if url := trustedAuthorizationURL(d.config.Provider, candidate); url != "" {
				progress("authorizing", &AuthorizationPrompt{URL: url})
				published = true
				break
			}
		}
		return false
	}})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || exit != 0 {
		return setupError("login_failed")
	}
	return nil
}
