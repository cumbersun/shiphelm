package cmd

import (
	"context"
	"os"
	"path/filepath"

	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/logger"
	"github.com/spf13/cobra"
)

var serverCmd = &cobra.Command{
	Use:   "server",
	Short: "启动本地网关 HTTP 服务",
	Long:  `启动本地网关服务，监听指定端口，处理多平台 AI Agent 任务唤起请求。`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// 初始化日志系统（失败也不影响启动）
		homeDir, _ := os.UserHomeDir()
		logDir := filepath.Join(homeDir, config.DefaultDataDirName, "logs")
		logLevel := logger.INFO
		if os.Getenv("GATEWAY_LOG_LEVEL") == "DEBUG" {
			logLevel = logger.DEBUG
		}
		if err := logger.Init(logDir, logLevel); err != nil {
			// 日志初始化失败时继续启动，只打印警告
			logger.Warn(context.Background(), "日志系统初始化失败：%v，将使用默认输出", err)
		}
		logger.Info(context.Background(), "日志系统初始化成功 | log_dir=%s level=%s", logDir, logLevel)
		
		return runServer(cmd)
	},
}
