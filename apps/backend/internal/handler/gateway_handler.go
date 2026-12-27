package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gateai_aicp/packages/local-conversation-contract/protocol"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
)

// GetGatewayConfigHandler 获取网关配置（GET /api/gateway/config）。
func GetGatewayConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(ctxkey.UserIDKey).(string)
		if !ok || userID == "" {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusUnauthorized, Message: "未获取到用户信息"})
			return
		}

		cfg, err := svcCtx.GatewayConfigsModel.FindOneByUserID(r.Context(), userID)
		if err != nil && err != model.ErrNotFound {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusInternalServerError, Message: "查询网关配置失败"})
			return
		}

		gatewayURL := "http://127.0.0.1:18082"
		if cfg != nil {
			gatewayURL = cfg.GatewayUrl
		}

		// 解析客户端平台信息
		platform := detectPlatform(r.UserAgent(), r.Header.Get("X-Client-Arch"))

		// 优先使用配置中的命令模板，后端只替换平台特定的 URL
		gatewayConfig := svcCtx.Conf().Gateway
		installCmd, err := buildGatewayWebInstallCommand(gatewayConfig, platform)
		if err != nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_install_config_invalid", err.Error())
			return
		}
		uninstallCmd := buildCommandFromTemplate(gatewayConfig.UninstallCommand, platform, gatewayConfig.S3Root)
		startCmd := buildCommandFromTemplate(gatewayConfig.StartCommand, platform, gatewayConfig.S3Root)

		installZipURL := buildInstallZipURL(gatewayConfig.InstallZipURL, platform, gatewayConfig.S3Root)

		httpx.OkJsonCtx(r.Context(), w, types.GatewayConfigResp{
			Code:    http.StatusOK,
			Message: "success",
			Data: types.GatewayConfigData{
				Environment:      gatewayEnvironmentConfig(gatewayConfig),
				LatestVersion:    gatewayConfig.CliInfoConf.LatestVersion,
				FatalVersion:     gatewayConfig.CliInfoConf.FatalVersion,
				UpdateCommand:    buildGatewayWebUpdateCommand(gatewayConfig),
				GatewayURL:       gatewayURL,
				InstallCommand:   installCmd,
				UninstallCommand: uninstallCmd,
				StartCommand:     startCmd,
				Platform:         platform.OS,
				Arch:             platform.Arch,
				InstallZipURL:    installZipURL,
			},
		})
	}
}

// GetInternalGatewayConfigHandler 获取本地网关内部配置（GET /internal/v1/gateway/config）。
// local-gateway 自升级时没有用户上下文，只需要服务级安装/卸载命令。
func GetInternalGatewayConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		platform := detectPlatform(r.UserAgent(), r.Header.Get("X-Client-Arch"))
		gatewayConfig := svcCtx.Conf().Gateway
		installCmd, err := buildGatewayInstallCommand(gatewayConfig, platform)
		if err != nil {
			writeExecutionError(r, w, http.StatusServiceUnavailable, "gateway_install_config_invalid", err.Error())
			return
		}
		uninstallCmd := buildCommandFromTemplate(gatewayConfig.UninstallCommand, platform, gatewayConfig.S3Root)
		startCmd := buildCommandFromTemplate(gatewayConfig.StartCommand, platform, gatewayConfig.S3Root)
		installZipURL := buildInstallZipURL(gatewayConfig.InstallZipURL, platform, gatewayConfig.S3Root)

		httpx.OkJsonCtx(r.Context(), w, types.GatewayConfigResp{
			Code:    http.StatusOK,
			Message: "success",
			Data: types.GatewayConfigData{
				Environment:      gatewayEnvironmentConfig(gatewayConfig),
				LatestVersion:    gatewayConfig.CliInfoConf.LatestVersion,
				FatalVersion:     gatewayConfig.CliInfoConf.FatalVersion,
				UpdateCommand:    buildGatewayUpdateCommand(gatewayConfig),
				GatewayURL:       "http://127.0.0.1:18082",
				InstallCommand:   installCmd,
				UninstallCommand: uninstallCmd,
				StartCommand:     startCmd,
				Platform:         platform.OS,
				Arch:             platform.Arch,
				InstallZipURL:    installZipURL,
			},
		})
	}
}

// PlatformInfo 客户端平台信息。
type PlatformInfo struct {
	OS   string // darwin / linux / windows / unknown
	Arch string // amd64 / arm64
}

// detectPlatform 从 User-Agent 和可选 header 中检测客户端平台和架构。
func detectPlatform(userAgent string, clientArch string) PlatformInfo {
	ua := strings.ToLower(userAgent)
	var os, arch string

	// 检测操作系统
	switch {
	case strings.Contains(ua, "macintosh") || strings.Contains(ua, "mac os") || strings.Contains(ua, "darwin"):
		os = "darwin"
	case strings.Contains(ua, "linux"):
		os = "linux"
	case strings.Contains(ua, "windows") || strings.Contains(ua, "win"):
		os = "windows"
	default:
		os = "unknown"
	}

	// 检测架构（优先使用前端传递的 header）
	if clientArch != "" {
		arch = strings.ToLower(strings.TrimSpace(clientArch))
		// 规范化
		switch arch {
		case "x86_64":
			arch = "amd64"
		case "aarch64":
			arch = "arm64"
		}
	} else if strings.Contains(ua, "arm") || strings.Contains(ua, "aarch64") {
		arch = "arm64"
	} else {
		arch = "amd64"
	}

	return PlatformInfo{OS: os, Arch: arch}
}

// buildCommandFromTemplate 将命令模板中的 {{.ZipURL}} 替换为平台特定的安装包 URL。
// 如果模板为空或未包含占位符，直接返回原始模板。
func buildCommandFromTemplate(template string, p PlatformInfo, s3Root string) string {
	if template == "" {
		return ""
	}

	s3Root = strings.TrimRight(s3Root, "/")
	binaryName := "codriver-gateway"
	zipURL := fmt.Sprintf("%s/install/%s-%s-%s.zip", s3Root, binaryName, p.OS, p.Arch)

	return strings.ReplaceAll(template, "{{.ZipURL}}", zipURL)
}

// Configuration placeholders are shell-quoted here; templates must not quote them again.
func buildGatewayInstallCommand(cfg config.GatewayConf, p PlatformInfo) (string, error) {
	command := buildCommandFromTemplate(cfg.InstallCommand, p, cfg.S3Root)
	if strings.Contains(command, "{{.DownloadCommand}}") {
		download, err := buildGatewayNativeDownload(cfg)
		if err != nil {
			return "", err
		}
		command = strings.ReplaceAll(command, "{{.DownloadCommand}}", download)
	}
	// Legacy templates remain supported; environment-aware templates must be complete.
	if strings.Contains(command, "{{.BackendURL}}") && strings.TrimSpace(cfg.ConversationBackendURL) == "" {
		return "", fmt.Errorf("Gateway.ConversationBackendURL is required")
	}
	if strings.Contains(command, "{{.ConversationAllowedOrigins}}") {
		origins, err := protocol.NormalizeConversationOrigins(cfg.ConversationAllowedOrigins)
		if err != nil || len(origins) == 0 {
			return "", fmt.Errorf("Gateway.ConversationAllowedOrigins must contain explicit frontend origins")
		}
		cfg.ConversationAllowedOrigins = origins
	}
	allowed := cfg.AllowedOrigins
	if len(allowed) == 0 {
		allowed = cfg.ConversationAllowedOrigins
	}
	return strings.NewReplacer(
		"{{.BackendURL}}", shellQuote(strings.TrimRight(strings.TrimSpace(cfg.ConversationBackendURL), "/")),
		"{{.AllowedOrigins}}", shellQuote(strings.Join(allowed, ",")),
		"{{.ConversationAllowedOrigins}}", shellQuote(strings.Join(cfg.ConversationAllowedOrigins, ",")),
	).Replace(command), nil
}

// buildInstallZipURL 构造平台特定的安装包 ZIP 下载地址。
// 优先使用 Nacos 配置的 InstallZipURL 基址，为空时回退到 S3Root/install/ 路径。
func buildInstallZipURL(installZipURL string, p PlatformInfo, s3Root string) string {
	const binaryName = "codriver-gateway"
	if installZipURL != "" {
		base := strings.TrimRight(installZipURL, "/")
		return fmt.Sprintf("%s/%s-%s-%s.zip", base, binaryName, p.OS, p.Arch)
	}
	if s3Root != "" {
		base := strings.TrimRight(s3Root, "/")
		return fmt.Sprintf("%s/install/%s-%s-%s.zip", base, binaryName, p.OS, p.Arch)
	}
	return ""
}

// UpdateGatewayConfigHandler 设置代理地址（PUT /api/gateway/config）。
func UpdateGatewayConfigHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(ctxkey.UserIDKey).(string)
		if !ok || userID == "" {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusUnauthorized, Message: "未获取到用户信息"})
			return
		}

		var req types.UpdateGatewayConfigReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusBadRequest, Message: "请求体解析失败"})
			return
		}

		if req.GatewayURL == "" {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusBadRequest, Message: "gateway_url 不能为空"})
			return
		}

		// 基础 URL 校验
		if !isValidURL(req.GatewayURL) {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusBadRequest, Message: "gateway_url 格式不正确"})
			return
		}

		// Upsert: 存在则更新，不存在则插入
		now := time.Now()
		data := &model.GatewayConfigs{
			Id:         uuid.New().String(),
			UserId:     userID,
			GatewayUrl: req.GatewayURL,
			Enabled:    true,
			CreatedAt:  now,
			UpdatedAt:  now,
		}

		if err := svcCtx.GatewayConfigsModel.Upsert(r.Context(), data); err != nil {
			httpx.ErrorCtx(r.Context(), w, &types.ErrorResp{Code: http.StatusInternalServerError, Message: "保存网关配置失败"})
			return
		}

		httpx.OkJsonCtx(r.Context(), w, types.UpdateGatewayConfigResp{
			Code:    http.StatusOK,
			Message: "success",
			Data: types.UpdateGatewayData{
				Success: true,
			},
		})
	}
}

func isValidURL(raw string) bool {
	if raw == "" {
		return false
	}
	if len(raw) < 8 {
		return false
	}
	if raw[:7] != "http://" && raw[:8] != "https://" {
		return false
	}
	return true
}

// Developer -f processes are intentionally excluded from installed-service switching.
func gatewayEnvironmentConfig(cfg config.GatewayConf) *protocol.GatewayEnvironment {
	if cfg.BindConfigFile != "" {
		return nil
	}
	env, ok := protocol.GatewayEnvironmentForBackend(cfg.Environments, cfg.ConversationBackendURL)
	if !ok {
		return nil
	}
	return &env
}
