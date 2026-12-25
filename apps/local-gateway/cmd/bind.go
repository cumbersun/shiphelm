package cmd

import (
	"context"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/spf13/cobra"
	"github.com/zeromicro/go-zero/core/conf"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"
)

var exchangeBinding = func(ctx context.Context, previousBackend, backend, token string) error {
	name, _ := os.Hostname()
	_, err := (device.BindClient{HTTP: &http.Client{Timeout: 15 * time.Second}, Store: device.MacKeychain{BackendURL: backend}, PreviousBackendURL: previousBackend}).Bind(ctx, backend, token, name, runtime.GOARCH)
	return err
}

func init() {
	command := &cobra.Command{Use: "bind", Short: "绑定当前账号；安装版自动重启，指定 -f 时手动重启", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			unlock, err := lifecycle.Lock(managementDir(), "operation.lock")
			if err != nil {
				return err
			}
			defer unlock()
			path, cfg, err := managementConfig()
			if err != nil {
				return fmt.Errorf("请先安装 Gateway: %w", err)
			}
			if err = validateBindingConfig(path); err != nil {
				return err
			}
			state, running, err := managedState(path, cfg.Port)
			if err != nil {
				return err
			}
			if running {
				if state.Backend != cfg.BackendURL {
					return fmt.Errorf("运行配置与安装配置不同，请先执行 restart")
				}
				if _, err = lifecycle.Request(managementDir(), http.MethodPost, "/prepare"); err != nil {
					return err
				}
				defer func() { _, _ = lifecycle.Request(managementDir(), http.MethodPost, "/resume") }()
			}
			err = bindGatewayConfig(path, func() error {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				return exchangeBinding(ctx, cfg.BackendURL, serviceBackendURL, serviceBindToken)
			})
			if err != nil {
				return err
			}
			if cfgPath != "" {
				notice(cmd.OutOrStdout(), "完成", "账号绑定已保存")
				detail(cmd.OutOrStdout(), "配置文件", path)
				notice(cmd.OutOrStdout(), "提示", "已指定 -f 配置，请使用同一程序和配置手动重启，以加载新凭据")
				return nil
			}
			notice(cmd.OutOrStdout(), "进行中", "账号绑定已保存，正在自动重启本机服务…")
			if err = stopManaged(path, cfg.Port, cmd.OutOrStdout()); err == nil {
				err = startManaged(path, cfg.Port, cmd.OutOrStdout())
			}
			if err != nil {
				return fmt.Errorf("绑定已成功，但自动重启未完成（无需再次绑定）：%w", err)
			}
			for until := time.Now().Add(15 * time.Second); time.Now().Before(until); time.Sleep(300 * time.Millisecond) {
				current, e := lifecycle.Request(managementDir(), http.MethodGet, "/status")
				if e == nil && current.Connected {
					notice(cmd.OutOrStdout(), "完成", "账号已绑定，Gateway 已连接平台")
					detail(cmd.OutOrStdout(), "下一步", "返回 ShipHelm 执行页使用")
					return nil
				}
			}
			notice(cmd.OutOrStdout(), "提示", "账号绑定已保存，本机服务已启动，平台连接尚未就绪")
			detail(cmd.OutOrStdout(), "下一步", "检查网络并执行 shiphelm-gateway status；无需重新绑定")
			return nil
		}}
	command.Flags().StringVar(&serviceBackendURL, "backend-url", "", "绑定目标 Backend（必须与安装配置一致）")
	command.Flags().StringVar(&serviceBindToken, "bind-token", "", "十分钟一次性绑定凭证")
	_ = command.MarkFlagRequired("backend-url")
	_ = command.MarkFlagRequired("bind-token")
	serviceCmd.AddCommand(command)
}

// Binding never rewrites installed environment settings or origins.
func validateBindingConfig(file string) error {
	if strings.TrimSpace(serviceBackendURL) == "" || strings.TrimSpace(serviceBindToken) == "" {
		return fmt.Errorf("backend-url and bind-token are required")
	}
	var cfg config.Config
	if err := conf.Load(file, &cfg, conf.UseEnv()); err != nil {
		return fmt.Errorf("无法读取安装配置，请先安装 Gateway: %w", err)
	}
	if strings.TrimRight(cfg.BackendURL, "/") != strings.TrimRight(serviceBackendURL, "/") {
		return fmt.Errorf("绑定目标不属于当前安装环境（安装：%s，绑定：%s），未使用绑定凭证", cfg.BackendURL, serviceBackendURL)
	}
	origins, err := protocol.NormalizeConversationOrigins(cfg.ConversationAllowedOrigins)
	if err != nil || len(origins) == 0 || len(cfg.AllowedOrigins) == 0 {
		return fmt.Errorf("安装配置缺少有效网页白名单，请先更新安装配置；绑定不会修改 origins")
	}
	return nil
}
func bindGatewayConfig(file string, bind func() error) error {
	if err := validateBindingConfig(file); err != nil {
		return err
	}
	if err := bind(); err != nil {
		return fmt.Errorf("绑定失败: %w", err)
	}
	return nil
}
