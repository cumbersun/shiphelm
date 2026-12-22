package handler

import (
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func buildGatewayWebInstallCommand(cfg config.GatewayConf, platform PlatformInfo) (string, error) {
	if strings.TrimSpace(cfg.WebInstallScriptURL) != "" {
		return cfg.WebInstallScriptURL, nil
	}
	return buildGatewayInstallCommand(cfg, platform)
}

func GetGatewayBootstrapHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := sc.Conf().Gateway
		// A short command pointing back to this route would download itself forever.
		if strings.TrimSpace(cfg.InstallCommand) == "" || strings.Contains(cfg.InstallCommand, "/internal/v1/gateway/install.sh") {
			http.Error(w, "请在 InstallCommand 中配置本环境的完整安装命令", http.StatusServiceUnavailable)
			return
		}
		platform := detectPlatform(r.UserAgent(), "")
		if strings.Contains(cfg.InstallCommand, "{{.ZipURL}}") && platform.OS == "unknown" {
			http.Error(w, "请从配置页面复制适用于本机的安装命令", http.StatusBadRequest)
			return
		}
		script, err := buildGatewayInstallCommand(cfg, platform)
		if err != nil {
			http.Error(w, "Codrive CLI 安装配置不完整", http.StatusServiceUnavailable)
			return
		}
		// A shared bootstrap must preserve an existing installation's account and origins.
		updateScript := "echo 'Codrive CLI 更新配置不完整' >&2; exit 1"
		if download, err := buildGatewayNativeDownload(cfg); err == nil {
			updateScript = gatewayInlineUpdateCommand(download)
		}
		writeGatewayScript(w, "#!/bin/bash\nif [ -f \"$HOME/.gate-codriver/config.json\" ]; then\n"+updateScript+"\nexit $?\nfi\n"+script+"\n")
	}
}

func GetGatewayUpdateBootstrapHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		download, err := buildGatewayNativeDownload(sc.Conf().Gateway)
		if err != nil {
			http.Error(w, "Codrive CLI 更新配置不完整", http.StatusServiceUnavailable)
			return
		}
		writeGatewayScript(w, "#!/bin/bash\n"+gatewayInlineUpdateCommand(download)+"\n")
	}
}

func writeGatewayScript(w http.ResponseWriter, script string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, script)
}
