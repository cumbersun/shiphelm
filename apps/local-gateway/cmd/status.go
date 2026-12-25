package cmd

import (
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"io"
	"path/filepath"

	"gateai_aicp/apps/local-gateway/internal/config"

	"github.com/spf13/cobra"
	"github.com/zeromicro/go-zero/core/conf"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "查看本机服务、绑定和平台连接状态",
	Long: `查询本地网关运行状态，包括：
- 实际配置文件、版本、PID 和端口
- 本机服务是否启动
- 账号绑定及平台 WebSocket 是否连接`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runStatus(cmd.OutOrStdout())
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)
}

func runStatus(out io.Writer) error {
	path, cfg, err := managementConfig()
	if err != nil {
		return fmt.Errorf("无法读取配置，请检查安装配置：%w", err)
	}
	state, running, err := managedState(path, cfg.Port)
	if err != nil {
		return fmt.Errorf("无法确认本机服务状态：%w", err)
	}
	fmt.Fprintln(out, "Gateway 状态")
	switch {
	case !running:
		detail(out, "本机服务", "未运行")
	case !state.Ready:
		detail(out, "本机服务", "启动中")
	default:
		detail(out, "本机服务", "已启动")
	}
	if running {
		detail(out, "版本", state.Version)
		detail(out, "进程 PID", state.PID)
		detail(out, "端口", state.Port)
		switch {
		case !state.Bound:
			detail(out, "账号绑定", "未绑定，请到执行页绑定")
		case state.Connected:
			detail(out, "平台连接", "已连接")
		default:
			detail(out, "平台连接", "未连接，正在重试；请检查网络和服务日志")
		}
	}
	detail(out, "配置文件", path)
	detail(out, "平台地址", cfg.BackendURL)
	detail(out, "服务日志", filepath.Join(managementDir(), "logs", "gateway-server.log"))
	if !running {
		detail(out, "启动命令", "shiphelm-gateway start")
	}
	if job := maintenance.Inspect(maintenance.Dir()); job != nil {
		fmt.Fprintln(out, "\n最近维护任务")
		detail(out, "任务编号", job.ID)
		detail(out, "操作", maintenance.ActionText(job.Action))
		detail(out, "状态", maintenance.JobText(*job))
		if job.Error != "" {
			detail(out, "原因", job.Error)
		}
		detail(out, "维护日志", filepath.Join(managementDir(), "maintenance.log"))
	}
	return nil
}

type GatewayStatus struct {
	Enabled        bool           `json:"enabled"`
	GatewayVersion string         `json:"gateway_version"`
	LatestVersion  string         `json:"latest_version"`
	WarnVersion    string         `json:"warn_version"`
	FatalVersion   string         `json:"fatal_version"`
	WarnMessage    string         `json:"warn_message"`
	FatalMessage   string         `json:"fatal_message"`
	Platforms      []PlatformInfo `json:"platforms"`
}

type PlatformInfo struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func loadConfigForCLI() config.Config {
	cfg := config.Default()
	resolvedPath := resolveConfigPath(cfgPath)
	configLoaded := false
	if fileExists(resolvedPath) {
		conf.MustLoad(resolvedPath, &cfg)
		configLoaded = true
	}

	applyEnvFallback(&cfg, configLoaded)

	if overridePort > 0 {
		cfg.Port = overridePort
	}
	if overrideBackendURL != "" {
		cfg.BackendURL = overrideBackendURL
	}
	return cfg
}
