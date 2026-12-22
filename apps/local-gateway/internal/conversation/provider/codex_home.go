package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gateai_aicp/apps/local-gateway/internal/conversation/skillcache"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/pelletier/go-toml/v2"
)

// NewScopedCodexAdapter separates runtime state from the personal Codex home.
// Only the child environment is changed. No legacy sessions are imported.
func NewScopedCodexAdapter(userHome, backend, userID, gatewayID string) (ProviderAdapter, error) {
	source := os.Getenv("CODEX_HOME")
	if source == "" {
		source = filepath.Join(userHome, ".codex")
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(userHome, ".gcdx")
	home := filepath.Join(root, scopeHash(backend+"\x00"+userID+"\x00"+gatewayID))
	// macOS sockaddr_un.sun_path is 104 bytes including its terminator.
	if len(home+"/app-server-control/app-server-control.sock") >= 104 {
		return nil, errors.New("独立 Codex 目录路径过长，无法创建本机控制 socket")
	}
	home, err = prepareScopedCodexHome(root, source, backend, userID, gatewayID)
	if err != nil {
		return nil, err
	}
	factory := func(input RunInput) (Invocation, []string, error) {
		invocation, err := BuildInvocation(input)
		return invocation, nil, err
	}
	return &scopedCodexAdapter{codexAdapter: newCodexAdapter(factory), home: home, source: source}, nil
}

func scopeHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}

// Only the scoped adapter may install packages; unscoped adapters have no cache.
func (a *scopedCodexAdapter) InstallSkill(ctx context.Context, ref protocol.SkillRef, url string) (SkillInput, error) {
	installed, err := skillcache.New(filepath.Join(a.home, "skill-cache"), nil).Install(ctx, ref, url)
	return SkillInput{Name: installed.Name, Path: installed.Path}, err
}

func privateCodexDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode().Perm() != 0700 || !ok || stat.Uid != uint32(os.Getuid()) {
		return errors.New("Codex 隔离目录必须是当前系统用户拥有的私有目录")
	}
	return nil
}

func prepareScopedCodexHome(root, source, backend, userID, gatewayID string) (string, error) {
	if backend == "" || userID == "" || gatewayID == "" {
		return "", errors.New("Codex 环境缺少绑定信息")
	}
	if err := privateCodexDir(root); err != nil {
		return "", err
	}
	home := filepath.Join(root, scopeHash(backend+"\x00"+userID+"\x00"+gatewayID))
	if filepath.Clean(home) == filepath.Clean(source) {
		return "", errors.New("Codex 个人目录不能作为隔离目录")
	}
	if err := privateCodexDir(home); err != nil {
		return "", err
	}
	if err := refreshScopedCodexConfig(home, source); err != nil {
		return "", err
	}

	return home, nil
}

// Refresh before each run so manually added or removed MCP servers take effect.
func refreshScopedCodexConfig(home, source string) error {
	// Never share sessions, SQLite indexes, writer locks, or the whole home.
	config := map[string]any{}
	data, err := os.ReadFile(filepath.Join(source, "config.toml"))
	if err != nil && !os.IsNotExist(err) {
		return errors.New("无法读取本机 Codex 配置")
	}
	if err == nil {
		if toml.Unmarshal(data, &config) != nil {
			return errors.New("本机 Codex 配置格式无效")
		}
	}
	if err := normalizeCodexConfig(config, source); err != nil {
		return err
	}
	configureCodexTransport(config)
	managed, err := usesManagedCodexAuth(home)
	if err != nil {
		return err
	}
	if managed {
		config["cli_auth_credentials_store"] = "file"
	}
	encoded, err := toml.Marshal(config)
	if err != nil {
		return errors.New("无法生成独立 Codex 配置")
	}
	if err := writePrivateCodexFile(filepath.Join(home, "config.toml"), encoded); err != nil {
		return err
	}
	return syncScopedCodexAuth(home, source)
}

// Codex 0.154 ignores overrides for the built-in "openai" provider. Use a
// scoped alias with the same OpenAI auth/transport semantics; never edit the
// personal configuration or replace a user's custom provider.
func configureCodexTransport(config map[string]any) {
	selection := config
	if profile, ok := config["profile"].(string); ok {
		if profiles, ok := config["profiles"].(map[string]any); ok {
			if active, ok := profiles[profile].(map[string]any); ok {
				selection = active
			}
		}
	}
	id, _ := selection["model_provider"].(string)
	if id == "" {
		id, _ = config["model_provider"].(string)
	}
	if id != "" && id != "openai" {
		return
	}
	providers, ok := config["model_providers"].(map[string]any)
	if !ok {
		providers = map[string]any{}
		config["model_providers"] = providers
	}
	// An explicitly configured alias remains user-owned, including its timeout.
	if _, exists := providers["codriver-openai"]; !exists {
		p := map[string]any{
			"name": "OpenAI", "wire_api": "responses", "requires_openai_auth": true,
			"supports_websockets": true, "supports_standalone_web_search": true,
			"stream_idle_timeout_ms": 90000, "stream_max_retries": 3,
			"websocket_connect_timeout_ms": 15000,
			"env_http_headers":             map[string]any{"OpenAI-Organization": "OPENAI_ORGANIZATION", "OpenAI-Project": "OPENAI_PROJECT"},
		}
		if base, ok := config["openai_base_url"].(string); ok && base != "" {
			p["base_url"] = base
		}
		providers["codriver-openai"] = p
	}
	selection["model_provider"] = "codriver-openai"
	// Retry within this turn, with a finite budget; never resubmit the prompt.
	features, ok := selection["features"].(map[string]any)
	if !ok {
		features = map[string]any{}
		selection["features"] = features
	}
	features["unbounded_connection_retries"] = false
}

func normalizeCodexConfig(config map[string]any, source string) error {
	// Explicit SQLite overrides must not point back to the desktop's index.
	delete(config, "sqlite_home")
	for key, value := range config {
		switch key {
		case "model_instructions_file", "experimental_instructions_file", "model_catalog_json":
			if path, ok := value.(string); ok && path != "" && !filepath.IsAbs(path) && !strings.HasPrefix(path, "~/") {
				config[key] = filepath.Join(source, path)
			}
		}
		if child, ok := value.(map[string]any); ok {
			if err := normalizeCodexConfig(child, source); err != nil {
				return err
			}
		}
	}
	// Desktop-only plugin skill entries have no path and are rejected by CLI versions.
	if skills, ok := config["skills"].(map[string]any); ok {
		if entries, ok := skills["config"].([]any); ok {
			filtered := []any{}
			for _, entry := range entries {
				if row, ok := entry.(map[string]any); ok {
					if path, ok := row["path"].(string); ok && path != "" {
						if !filepath.IsAbs(path) && !strings.HasPrefix(path, "~/") {
							row["path"] = filepath.Join(source, path)
						}
						filtered = append(filtered, row)
					}
				}
			}
			skills["config"] = filtered
		}
	}
	return nil
}

func writePrivateCodexFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".codriver-write-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func acquireCodexConversation(home, conversation string) (func(), error) {
	if conversation == "" {
		return nil, errors.New("Codex 请求缺少平台会话标识")
	}
	dir := filepath.Join(home, "codriver-conversations")
	if err := privateCodexDir(dir); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, scopeHash(conversation)+".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, errors.New("此平台会话正在执行，请等待完成后重试")
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN); _ = file.Close() }, nil
}

type scopedCodexAdapter struct {
	*codexAdapter
	home   string
	source string
}

func (a *scopedCodexAdapter) Start(ctx context.Context, input RunInput, sink EventSink) (ProcessHandle, error) {
	return a.execute(ctx, input, "", sink)
}
func (a *scopedCodexAdapter) Resume(ctx context.Context, input RunInput, session string, sink EventSink) (ProcessHandle, error) {
	return a.execute(ctx, input, session, sink)
}
func (a *scopedCodexAdapter) execute(ctx context.Context, input RunInput, session string, sink EventSink) (ProcessHandle, error) {
	release, err := acquireCodexConversation(a.home, input.ConversationID)
	if err != nil {
		return ProcessHandle{}, err
	}
	marker := filepath.Join(a.home, "codriver-conversations", scopeHash(input.ConversationID)+".session")
	known, readErr := os.ReadFile(marker)
	if (session != "" && (readErr != nil || string(known) != session)) || (session == "" && readErr == nil) {
		release()
		return ProcessHandle{}, errors.New("此会话不属于当前独立 Codex 环境，请新建会话；原测试历史已保留，不会自动迁移或重置")
	}
	if readErr != nil && !os.IsNotExist(readErr) {
		release()
		return ProcessHandle{}, errors.New("无法读取本机 Codex 会话归属")
	}
	if a.source != "" {
		if err := refreshScopedCodexConfig(a.home, a.source); err != nil {
			release()
			return ProcessHandle{}, err
		}
	}
	input.CodexHome = a.home
	wrapped := scopedCodexSink{sink: sink, marker: marker}
	var handle ProcessHandle
	if session == "" {
		handle, err = a.codexAdapter.Start(ctx, input, wrapped)
	} else {
		handle, err = a.codexAdapter.Resume(ctx, input, session, wrapped)
	}
	if err != nil {
		release()
		return handle, err
	}
	done := make(chan RunResult, 1)
	original := handle.Done
	handle.Done = done
	go func() {
		result, ok := <-original
		if !ok {
			result.Err = errors.New("Codex 进程未返回执行结果")
		}
		result.ResumeRejected = false
		release()
		done <- result
		close(done)
	}()
	return handle, nil
}

type scopedCodexSink struct {
	sink   EventSink
	marker string
}

func (s scopedCodexSink) Emit(ctx context.Context, event SinkEvent) error {
	if event.Name == protocol.EventProviderSessionUpdated {
		var data struct {
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(event.Data, &data) != nil || data.SessionID == "" {
			return errors.New("Codex 返回无效会话标识")
		}
		if err := writePrivateCodexFile(s.marker, []byte(data.SessionID)); err != nil {
			return fmt.Errorf("保存 Codex 会话归属失败: %w", err)
		}
	}
	return s.sink.Emit(ctx, event)
}

// Recheck before every run: the personal login may have been created after startup.
func syncScopedCodexAuth(home, source string) error {
	managed, err := usesManagedCodexAuth(home)
	if err != nil || managed {
		return err
	}
	sourceAuth := filepath.Join(source, "auth.json")
	info, err := os.Stat(sourceAuth)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.New("无法读取本机 Codex 登录文件，请检查文件权限")
	}
	if !info.Mode().IsRegular() {
		return errors.New("本机 Codex 登录文件不是普通文件")
	}
	dest := filepath.Join(home, "auth.json")
	_, err = os.Lstat(dest)
	if os.IsNotExist(err) {
		// Concurrent conversations may both observe the newly created login.
		err = os.Symlink(sourceAuth, dest)
		if err == nil {
			return nil
		}
		if !os.IsExist(err) {
			return err
		}
		err = nil
	}
	if err != nil {
		return errors.New("无法检查 Gateway Codex 登录文件")
	}
	target, err := os.Readlink(dest)
	if err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(home, target)
		}
		if filepath.Clean(target) == filepath.Clean(sourceAuth) {
			return nil
		}
	}
	return errors.New("Gateway Codex 登录文件与本机登录文件冲突，请检查独立目录中的 auth.json；已有凭据未被覆盖")
}
