package types

import "time"

type AgentAPICredentialCreateRequest struct {
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
	// ExpiresInDays 只接受 30 / 90 / 180；缺省按 90 天。到期时刻由服务端计算，
	// 客户端不能提交绝对时间，也没有续期入口。
	ExpiresInDays int `json:"expires_in_days,omitempty"`
	// Deprecated: 旧前端仍会发这两个字段，服务端一律忽略——个人凭证固定不限客户端、
	// 有效期只由 ExpiresInDays 决定。保留声明是为了 backend 先发版、frontend 后发版
	// 的窗口期内，旧请求不会被 DisallowUnknownFields 打成 400。
	AllowedClients []string   `json:"allowed_clients,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

type AgentAPICredentialRenameRequest struct {
	Name string `json:"name"`
}

type AgentAPICredentialItem struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	SecretPrefix   string     `json:"secret_prefix"`
	Scopes         []string   `json:"scopes"`
	AllowedClients []string   `json:"allowed_clients"`
	Status         string     `json:"status"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	CreatedBy      string     `json:"created_by,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type AgentAPICredentialListResponse struct {
	Items []AgentAPICredentialItem `json:"items"`
	Total int                      `json:"total"`
}

type AgentAPICredentialSecretResponse struct {
	Credential AgentAPICredentialItem `json:"credential"`
	Secret     string                 `json:"secret"`
}

type AgentAPICredentialMutationResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type AgentMCPSessionResponse struct {
	PersonalCredential bool     `json:"personal_credential,omitempty"`
	UserID             string   `json:"user_id"`
	AuthMode           string   `json:"auth_mode"`
	CredentialID       string   `json:"credential_id,omitempty"`
	Scopes             []string `json:"scopes"`
	// CaseCapabilities 用例管理能力位（§4.0-5）：agent-mcp 据此过滤 case 工具。
	CaseCapabilities *AgentCaseCapabilities `json:"case_capabilities,omitempty"`
}

// AgentCaseCapabilities 用例域放量能力位。
type AgentCaseCapabilities struct {
	Enabled              bool     `json:"enabled"`
	AvailableBusinessIDs []string `json:"available_business_ids"`
}
