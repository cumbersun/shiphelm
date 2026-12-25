package cmd

import (
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"io"
	"path/filepath"
	"strings"
)

func runUpgrade(out io.Writer, args []string) error {
	resourceType := "cli"
	for _, arg := range args {
		if strings.HasPrefix(arg, "--resource-type=") {
			resourceType = strings.TrimPrefix(arg, "--resource-type=")
		}
	}
	if resourceType != "cli" {
		return fmt.Errorf("暂不支持更新 %s；更新本机服务请执行 shiphelm-gateway upgrade", resourceType)
	}
	job, err := maintenance.Start(maintenance.Request{Action: "update"})
	if err != nil {
		return err
	}
	notice(out, "进行中", "更新任务已提交，正在后台处理")
	detail(out, "任务编号", job.ID)
	detail(out, "执行方式", "如有任务运行，将等待任务完成后更新")
	detail(out, "查看进度", "shiphelm-gateway status，或打开 ShipHelm「本机连接」")
	detail(out, "维护日志", filepath.Join(maintenance.Dir(), "maintenance.log"))
	return nil
}
