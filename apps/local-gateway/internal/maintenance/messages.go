package maintenance

import (
	"fmt"
	"io"
	"log"
)

func ActionText(action string) string {
	if text, ok := map[string]string{"switch_environment": "连接目标环境", "update": "更新服务", "restart": "重启服务", "stop": "停止服务", "bind": "连接账号", "autostart": "设置登录启动"}[action]; ok {
		return text
	}
	return action
}
func StageText(stage string) string {
	if text, ok := map[string]string{
		"configuring": "正在更新环境配置", "verifying_environment": "正在验证目标环境连接", "restoring_environment": "正在恢复原环境", "preparing": "正在准备", "downloading": "正在下载并校验更新", "waiting": "正在等待任务完成，暂不接收新任务",
		"stopping": "正在停止本机服务", "installing": "正在安装更新", "restarting": "正在启动本机服务",
		"verifying": "正在验证新版本", "restoring": "正在恢复原版本", "binding": "正在保存账号连接", "completed": "操作已完成",
	}[stage]; ok {
		return text
	}
	return stage
}
func JobText(job Job) string {
	switch job.Status {
	case "success":
		return "已完成"
	case "failed":
		return "未完成"
	default:
		return StageText(job.Stage)
	}
}

// One line per transition. Never log a Request: it may contain a binding token.
func LogJob(out io.Writer, job Job) {
	level := "INFO"
	if job.Status == "failed" {
		level = "ERROR"
	}
	message := fmt.Sprintf("[%s] [maintenance] task_id=%q action=%q stage=%q status=%q message=%q", level, job.ID, job.Action, job.Stage, job.Status, JobText(job))
	if job.Error != "" {
		message += fmt.Sprintf(" error=%q", job.Error)
	}
	log.New(out, "", log.Ldate|log.Ltime).Print(message)
}
