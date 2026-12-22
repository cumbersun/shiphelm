package larknotify

import (
	"strings"
)

// ResolveEnvDisplay 返回用于推送文案的环境展示名。
// envLabel 非空时优先使用（便于 Nacos 按集群自定义）；否则根据 go-zero RestConf.Mode 推断。
func ResolveEnvDisplay(envLabel, appMode string) string {
	if s := strings.TrimSpace(envLabel); s != "" {
		return s
	}
	m := strings.ToLower(strings.TrimSpace(appMode))
	switch m {
	case "pro", "prod", "production", "release":
		return "生产环境"
	case "dev", "development", "local":
		return "开发环境"
	case "pre", "staging", "gray", "canary", "preview":
		return "预发环境"
	case "test", "testing", "qa":
		return "测试环境"
	case "":
		return "未标注环境"
	default:
		return appMode
	}
}
