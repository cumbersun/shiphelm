package cmd

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/logger"
	"gateai_aicp/apps/local-gateway/internal/server"
	"gateai_aicp/apps/local-gateway/pkg/version"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"
	"github.com/zeromicro/go-zero/core/conf"
)

var cfgPath string
var overridePort int
var overrideBackendURL string
var overrideAllowedOrigins string

var rootCmd = &cobra.Command{
	Use:           "codriver-gateway",
	SilenceErrors: true,
	SilenceUsage:  true,
	Short:         "GateAI Codriver 本地多平台 Agent 网关",
	Long: `GateAI Codriver Local Gateway 是一个本地代理服务，
将前端请求路由到不同的 AI 客户端（Cursor、Claude、Codex），
并自动管理 MCP server 配置，实现用户无感知的多平台任务执行。`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runServer(cmd)
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		notice(os.Stderr, "失败", "%v", err)
		detail(os.Stderr, "帮助", "codriver-gateway --help")
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&cfgPath, "file", "f", "", "配置文件路径（支持绝对路径、~/ 用户路径，留空则按优先级自动查找）")
	rootCmd.PersistentFlags().IntVarP(&overridePort, "port", "p", 0, "HTTP 服务监听端口（覆盖 YAML 配置）")
	rootCmd.PersistentFlags().StringVar(&overrideBackendURL, "backend-url", "", "GateAI Codriver 后端地址（覆盖 YAML 配置）")
	rootCmd.PersistentFlags().StringVar(&overrideAllowedOrigins, "allowed-origins", "", "CORS 允许的域名列表，逗号分隔（默认 *）")

	rootCmd.AddCommand(serverCmd)
	rootCmd.AddCommand(installCmd)
	rootCmd.AddCommand(uninstallCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(upgradeCmd)
}

// 配置文件搜索优先级：
// 1. 用户通过 -f 显式指定的路径
// 2. ~/.gate-codriver/config.json（CLI 默认写入路径）
// 3. ~/.gate-codriver/config.yaml（安装后系统服务用）
// 4. ~/.gate-codriver/gateway.yaml（兼容旧路径）
// 5. 项目目录 etc/gateway-local.yaml（开发调试用，仅文件存在时使用）
func resolveConfigPath(explicit string) string {
	if explicit != "" {
		return expandHome(explicit)
	}

	userConfig := filepath.Join(homeDir(), ".gate-codriver", "config.json")
	candidates := []string{
		userConfig,
		filepath.Join(homeDir(), ".gate-codriver", "config.yaml"),
		filepath.Join(homeDir(), ".gate-codriver", "gateway.yaml"),
		"etc/gateway-local.yaml",
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	return userConfig
}

func homeDir() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}

func expandHome(path string) string {
	if strings.HasPrefix(path, "~") {
		return filepath.Join(homeDir(), path[1:])
	}
	return path
}

func loadEnv() {
	_ = godotenv.Load(filepath.Join("..", "..", ".env"))
	_ = godotenv.Load(".env")
	if hd := homeDir(); hd != "" {
		_ = godotenv.Load(filepath.Join(hd, ".gate-codriver", ".env"))
	}
}

func runServer(cmd *cobra.Command) error {
	loadEnv()

	// 初始化日志系统（失败也不影响启动）
	homeDir, _ := os.UserHomeDir()
	logDir := filepath.Join(homeDir, ".gate-codriver", "logs")
	logLevel := logger.INFO
	if os.Getenv("GATEWAY_LOG_LEVEL") == "DEBUG" {
		logLevel = logger.DEBUG
	}
	if err := logger.Init(logDir, logLevel); err != nil {
		// 日志初始化失败时继续启动，只打印警告
		logger.Warn(context.Background(), "[gateway] 日志文件不可用，将输出到标准错误：%v", err)
	} else {
		logger.Info(context.Background(), "[gateway] 日志已就绪 | log_dir=%s level=%s", logDir, logLevel)
	}

	resolvedPath := resolveConfigPath(cfgPath)
	cfg := config.Default()
	configLoaded := false
	if fileExists(resolvedPath) {
		conf.MustLoad(resolvedPath, &cfg, conf.UseEnv())
		configLoaded = true
	} else {
		log.Printf("[WARN] [gateway] 配置文件不存在： %s，使用默认配置", resolvedPath)
	}

	// 环境变量覆盖（install.sh 注册的系统服务会设置这些变量）
	applyEnvFallback(&cfg, configLoaded)
	// Vibe Live：桌面客户端托管 gateway 时注入这些变量（applyEnvFallback 未覆盖）。
	if secret := os.Getenv("BRIDGE_SHARED_SECRET"); secret != "" {
		cfg.SharedSecret = secret
	}
	if bin := os.Getenv("CODRIVER_CLAUDE_BIN"); bin != "" {
		cfg.ClaudeBin = bin
	}

	// 命令行参数优先级最高
	if cmd.Flags().Changed("port") && overridePort > 0 {
		cfg.Port = overridePort
	}
	if cmd.Flags().Changed("backend-url") && overrideBackendURL != "" {
		cfg.BackendURL = overrideBackendURL
	}
	if cmd.Flags().Changed("allowed-origins") && overrideAllowedOrigins != "" {
		cfg.AllowedOrigins = strings.Split(overrideAllowedOrigins, ",")
	}

	logger.Info(context.Background(), "启动本地网关 | name=%s backend=%s host=%s port=%d config=%s",
		cfg.Name, cfg.BackendURL, cfg.Host, cfg.Port, resolvedPath)
	absConfig, err := filepath.Abs(resolvedPath)
	if err != nil {
		return err
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	closeControl, err := lifecycle.Current.Serve(managementDir(), lifecycle.Status{PID: os.Getpid(), Config: absConfig, Executable: binary, Backend: cfg.BackendURL, Port: cfg.Port, Version: version.LocalVersion()})
	if err != nil {
		return err
	}
	defer closeControl()
	return server.Start(&cfg)
}

func applyEnvFallback(cfg *config.Config, configLoaded bool) {
	if cfg == nil {
		return
	}
	if !configLoaded || strings.TrimSpace(cfg.BackendURL) == "" {
		if url := os.Getenv("CODRIVER_BACKEND_URL"); url != "" {
			cfg.BackendURL = url
		} else if url := os.Getenv("BACKENDURL"); url != "" {
			cfg.BackendURL = url
		}
	}
	if !configLoaded || cfg.Port <= 0 {
		if portStr := os.Getenv("CODRIVER_GATEWAY_PORT"); portStr != "" {
			if port, err := parseInt(portStr); err == nil && port > 0 {
				cfg.Port = port
			}
		} else if portStr := os.Getenv("PORT"); portStr != "" {
			if port, err := parseInt(portStr); err == nil && port > 0 {
				cfg.Port = port
			}
		}
	}
	if !configLoaded || len(cfg.AllowedOrigins) == 0 {
		if origins := os.Getenv("CODRIVER_ALLOWED_ORIGINS"); origins != "" {
			cfg.AllowedOrigins = strings.Split(origins, ",")
		}
	}
	if origins := strings.TrimSpace(os.Getenv("CODRIVER_CONVERSATION_ORIGINS")); origins != "" && (!configLoaded || len(cfg.ConversationAllowedOrigins) == 0) {
		cfg.ConversationAllowedOrigins = nil
		for _, origin := range strings.Split(origins, ",") {
			cfg.ConversationAllowedOrigins = append(cfg.ConversationAllowedOrigins, strings.TrimSpace(origin))
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func parseInt(s string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(s))
}

// version 命令
var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "显示版本信息",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println(version.LocalVersion())
		buildTime, commit := version.BuildInfo()
		if buildTime != "" {
			fmt.Printf("Build Time: %s\n", buildTime)
		}
		if commit != "" {
			fmt.Printf("Commit: %s\n", commit)
		}
	},
}

// upgrade 命令
var upgradeCmd = &cobra.Command{
	Use:   "upgrade",
	Short: "升级网关或组件",
	Long:  `升级网关二进制、Skill 或 MCP 组件。`,
	RunE: func(cmd *cobra.Command, args []string) error {
		resourceType, _ := cmd.Flags().GetString("resource-type")
		resourceID, _ := cmd.Flags().GetString("resource-id")

		args = append(args, "--resource-type="+resourceType)
		args = append(args, "--resource-id="+resourceID)
		return runUpgrade(cmd.OutOrStdout(), args)
	},
}

func init() {
	upgradeCmd.Flags().String("resource-type", "cli", "升级类型: cli / skill / mcp")
	upgradeCmd.Flags().String("resource-id", "", "资源 ID（skill_id 或 mcp_name）")
}
