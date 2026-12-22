package cmd

import (
	"os"

	"github.com/kardianos/service"
	"github.com/spf13/cobra"
)

var svcConfig = &service.Config{
	Name:        "codriver-gateway",
	DisplayName: "GateAI Codriver Gateway",
	Description: "GateAI Codriver 本地多平台 Agent 网关服务",
}

type program struct{}

func (p *program) Start(s service.Service) error {
	go p.run()
	return nil
}

func (p *program) run() {
	// 实际的服务启动逻辑在 cmd/server.go 中处理
	// 这里仅作为 systemd/launchd 服务包装器
}

func (p *program) Stop(s service.Service) error {
	notice(os.Stderr, "完成", "系统服务已停止")
	return nil
}

// installCmd 已废弃，功能迁移至 service install 子命令。
// 保留此命令仅作为兼容别名，内部委托给 service install。
var installCmd = &cobra.Command{
	Use:        "install",
	Short:      "安装为系统服务（开机自启）[已迁移至 service install]",
	Deprecated: "请使用 \"codriver-gateway service install\" 代替",
	RunE: func(cmd *cobra.Command, args []string) error {
		// 委托给 service install 执行
		notice(cmd.OutOrStdout(), "提示", "正在使用兼容入口；后续请使用 codriver-gateway service install")
		return runServiceInstall()
	},
}

var uninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "卸载系统服务",
	RunE: func(cmd *cobra.Command, args []string) error {
		p := &program{}
		s, err := service.New(p, svcConfig)
		if err != nil {
			return err
		}
		if err := s.Uninstall(); err != nil {
			return err
		}
		notice(cmd.OutOrStdout(), "完成", "系统服务注册已移除")
		return nil
	},
}
