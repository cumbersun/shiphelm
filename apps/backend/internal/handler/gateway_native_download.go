package handler

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
)

// Expand after configuration loading so UseEnv cannot consume shell variables.
// DownloadCommand is a standalone bash block, not a URL or a quoted argument.
// Keep legacy ZipURL templates unchanged for non-shell consumers.
func buildGatewayNativeDownload(cfg config.GatewayConf) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.InstallZipURL), "/")
	if base == "" {
		root := strings.TrimRight(strings.TrimSpace(cfg.S3Root), "/")
		if root == "" {
			return "", fmt.Errorf("Gateway.InstallZipURL or Gateway.S3Root is required for DownloadCommand")
		}
		base = root + "/install"
	}
	return `case "$(uname -s)" in
  Darwin) codriver_install_os=darwin ;;
  Linux) codriver_install_os=linux ;;
  *) echo "[失败] 当前操作系统不受支持，请使用 macOS 或 Linux" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  arm64|aarch64) codriver_install_arch=arm64 ;;
  x86_64|amd64)
    codriver_install_arch=amd64
    # Rosetta reports x86_64; query the hardware before selecting the package.
    if [ "$codriver_install_os" = darwin ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = 1 ]; then
      codriver_install_arch=arm64
    fi ;;
  *) echo "[失败] 当前 CPU 架构不受支持，请使用 arm64 或 amd64" >&2; exit 1 ;;
esac
codriver_install_prefix=` + shellQuote(base+"/codriver-gateway-") + `
printf '[进行中] 正在下载安装包…\n  本机平台：%s-%s\n' "$codriver_install_os" "$codriver_install_arch"
curl -fL --progress-bar --retry 3 "${codriver_install_prefix}${codriver_install_os}-${codriver_install_arch}.zip" -o gateway.zip || {
  echo "[失败] 安装包下载未完成，请检查网络后重试" >&2
  exit 1
}
echo "[完成] 安装包下载完成"`, nil
}

func buildGatewayWebUpdateCommand(cfg config.GatewayConf) string {
	if strings.TrimSpace(cfg.WebInstallScriptURL) != "" {
		return cfg.WebInstallScriptURL
	}
	return buildGatewayUpdateCommand(cfg)
}

// Updating an existing installation must not switch its backend or browser origins.
// Reuse native architecture detection and the target environment's release source.
func buildGatewayUpdateCommand(cfg config.GatewayConf) string {
	download, err := buildGatewayNativeDownload(cfg)
	if err != nil {
		return ""
	}
	if base := strings.TrimRight(strings.TrimSpace(cfg.ConversationBackendURL), "/"); base != "" {
		return "(set -o pipefail; curl -fsSL " + shellQuote(base+"/internal/v1/gateway/update.sh") + " | /bin/bash)"
	}
	// Older configurations without an Inner URL still support inline updates.
	return gatewayInlineUpdateCommand(download)
}

func gatewayInlineUpdateCommand(download string) string {
	script := `set -e
unset CODRIVER_BACKEND_URL CODRIVER_ALLOWED_ORIGINS CODRIVER_CONVERSATION_ORIGINS CODRIVER_GATEWAY_PORT
[ -f "$HOME/.gate-codriver/config.json" ] || { echo "请先安装本机服务，再执行更新" >&2; exit 1; }
cd "$(mktemp -d /tmp/codriver-gateway-install.XXXXXX)"
` + download + `
unzip -oq gateway.zip -d gateway
bash gateway/install.sh`
	return "(set -o pipefail; /bin/bash -c " + shellQuote(script) + " 2>&1 | tee /tmp/codriver-gateway-install.log)"
}
