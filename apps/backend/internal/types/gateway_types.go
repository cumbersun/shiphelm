package types

import "gateai_aicp/packages/local-conversation-contract/protocol"

// ErrorResp 通用错误响应。
type ErrorResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *ErrorResp) Error() string {
	return e.Message
}

// GatewayConfigData 网关配置数据。
type GatewayConfigData struct {
	FatalVersion     string                       `json:"fatal_version"`
	UpdateCommand    string                       `json:"update_command,omitempty"`
	Environment      *protocol.GatewayEnvironment `json:"environment,omitempty"`
	LatestVersion    string                       `json:"latest_version"`
	GatewayURL       string                       `json:"gateway_url"`
	InstallCommand   string                       `json:"install_command"`
	UninstallCommand string                       `json:"uninstall_command"`
	StartCommand     string                       `json:"start_command"`
	// Platform 客户端操作系统（darwin / linux / windows）。
	Platform string `json:"platform"`
	// Arch 客户端 CPU 架构（amd64 / arm64）。
	Arch string `json:"arch"`
	// InstallZipURL 安装包 ZIP 下载地址（Nacos 配置，按平台动态拼接）。
	InstallZipURL string `json:"install_zip_url"`
}

// GatewayConfigResp 网关配置响应（GET /api/gateway/config）。
type GatewayConfigResp struct {
	Code    int               `json:"code"`
	Message string            `json:"message"`
	Data    GatewayConfigData `json:"data"`
}

// UpdateGatewayConfigReq 设置代理地址请求（PUT /api/gateway/config）。
type UpdateGatewayConfigReq struct {
	GatewayURL string `json:"gateway_url"`
}

// UpdateGatewayConfigResp 设置代理地址响应（PUT /api/gateway/config）。
type UpdateGatewayConfigResp struct {
	Code    int               `json:"code"`
	Message string            `json:"message"`
	Data    UpdateGatewayData `json:"data"`
}

// UpdateGatewayData 设置代理地址数据。
type UpdateGatewayData struct {
	Success bool `json:"success"`
}

// GatewayVersionData 网关最新版本数据。
type GatewayVersionData struct {
	DownloadDir    string `json:"download_dir,omitempty"`
	LatestVersion  string `json:"latest_version"`
	WarnVersion    string `json:"warn_version"`
	FatalVersion   string `json:"fatal_version"`
	WarnMessageZH  string `json:"warn_message_zh"`
	FatalMessageZH string `json:"fatal_message_zh"`
}

// GatewayVersionLatestResp 获取最新版本响应。
type GatewayVersionLatestResp struct {
	Code    int                `json:"code"`
	Message string             `json:"message"`
	Data    GatewayVersionData `json:"data"`
}
