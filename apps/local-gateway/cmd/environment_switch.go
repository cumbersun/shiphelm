package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"gateai_aicp/apps/local-gateway/pkg/version"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	goversion "github.com/hashicorp/go-version"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

func environmentConfig(original []byte, target protocol.GatewayEnvironment) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(original, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, errors.New("安装配置不是 JSON 对象")
	}
	for key, value := range map[string]any{"BackendURL": target.BackendURL, "backend_url": target.BackendURL, "AllowedOrigins": target.Origins, "allowed_origins": target.Origins, "ConversationAllowedOrigins": target.Origins} {
		fields[key], _ = json.Marshal(value)
	}
	return json.MarshalIndent(fields, "", "  ")
}
func writeEnvironmentConfig(path string, body []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".environment-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(body); err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func switchGatewayEnvironment(req maintenance.Request, job *maintenance.Job, work, path string, cfg config.Config, running bool, phase func(string)) error {
	return switchGatewayEnvironmentWithRuntime(req, job, work, path, cfg, running, phase, environmentRuntime{
		store:       device.NewCredentialStore(req.Backend),
		prepare:     func() error { _, err := lifecycle.Request(managementDir(), http.MethodPost, "/prepare"); return err },
		stop:        func() error { return stopManaged(path, cfg.Port, io.Discard) },
		start:       func() error { return startManaged(path, cfg.Port, io.Discard) },
		version:     client.NewBackendClient(req.Backend, 10*time.Second).GetLatestVersion,
		environment: client.NewBackendClient(req.Backend, 10*time.Second).GetGatewayConfig,
		bind: func(ctx context.Context, previousBackend, backend, token string) error {
			name, _ := os.Hostname()
			_, err := (device.BindClient{HTTP: &http.Client{Timeout: 15 * time.Second}, Store: device.NewCredentialStore(backend), PreviousBackendURL: previousBackend, ExpectedGatewayID: &req.GatewayID}).Bind(ctx, backend, token, name, runtime.GOARCH)
			return err
		},
		verify: func() error {
			for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(300 * time.Millisecond) {
				status, e := lifecycle.Request(managementDir(), http.MethodGet, "/status")
				if e == nil && status.Ready && status.Connected && status.Backend == req.Backend && status.Config == path {
					return nil
				}
			}
			return errors.New("目标环境连接未就绪")
		},
	})
}

type environmentRuntime struct {
	store                        device.CredentialStore
	prepare, stop, start, verify func() error
	version                      func(context.Context) (*client.VersionInfo, error)
	environment                  func(context.Context) (*client.GatewayConfig, error)
	bind                         func(context.Context, string, string, string) error
}

func switchGatewayEnvironmentWithRuntime(req maintenance.Request, job *maintenance.Job, work, path string, cfg config.Config, running bool, phase func(string), runtime environmentRuntime) error {

	target, ok := protocol.GatewayEnvironmentForBackend(cfg.Environments, req.Backend)
	if !ok || !target.AllowsOrigin(req.Origin) || req.Token == "" {
		return errors.New("环境切换请求不可信，请从目标环境重新连接")
	}
	if path != installedConfig() {
		return errors.New("开发进程请使用安装版 Gateway 后再切换环境")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	next, err := environmentConfig(original, target)
	if err != nil {
		return err
	}
	backup := filepath.Join(work, "previous-config.json")
	if err = os.WriteFile(backup, original, 0600); err != nil {
		return err
	}
	store := runtime.store
	return maintenance.SwitchEnvironment(maintenance.EnvironmentSwitch{
		Prepare: func() error {
			if running {
				if e := runtime.prepare(); e != nil {
					return fmt.Errorf("请先完成运行中的任务再连接：%w", e)
				}
			}
			remote, e := runtime.environment(context.Background())
			if e != nil || remote == nil || remote.Environment == nil || !protocol.SameGatewayEnvironment(*remote.Environment, target) {
				return errors.New("目标环境配置不一致，未切换")
			}
			info, e := runtime.version(context.Background())
			if e != nil {
				return fmt.Errorf("无法验证目标环境版本要求：%w", e)
			}
			if info != nil && info.FatalVersion != "" {
				current, ce := goversion.NewVersion(version.LocalVersion())
				fatal, fe := goversion.NewVersion(info.FatalVersion)
				if ce != nil || fe != nil {
					return errors.New("目标环境版本要求无效，未切换")
				}
				if !current.GreaterThan(fatal) {
					return errors.New("当前 Gateway 不兼容目标环境，请先更新本机服务")
				}
			}
			return nil
		},
		Bind: func() error {
			phase("binding")
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			// Matching target credentials preserve identity; missing or mismatched
			// credentials create a fresh binding using the current account's one-time token.
			if e := runtime.bind(ctx, cfg.BackendURL, target.BackendURL, req.Token); e != nil {
				return e
			}
			credentials, e := store.Load(ctx)
			if e != nil {
				return e
			}
			job.GatewayID = credentials.GatewayID
			job.Backend = target.BackendURL
			return nil
		},
		Stop:      func() error { phase("stopping"); return runtime.stop() },
		Configure: func() error { phase("configuring"); return writeEnvironmentConfig(path, next) },
		Start:     func() error { phase("restarting"); return runtime.start() },
		Verify:    func() error { phase("verifying_environment"); return runtime.verify() },
		Restore: func() error {
			phase("restoring_environment")
			if e := runtime.stop(); e != nil {
				return e
			}
			if e := writeEnvironmentConfig(path, original); e != nil {
				return e
			}
			if running {
				return runtime.start()
			}
			return nil
		},
	})
}
