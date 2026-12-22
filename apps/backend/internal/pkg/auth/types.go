package auth

// Session is stored as JSON in Redis hash field (per inner pkg/auth).
type Session struct {
	SsoUserName string `json:"sso_user_name"`
	UserID      string `json:"user_id"`
	SessionID   string `json:"session_id"`
	CreatedAt   int64  `json:"created_at"`
	ExpiredAt   int64  `json:"expired_at"`
	// Source 非空表示委托会话（如 "lark"：Lark 渠道为反查到的用户签发的短期会话），
	// 不是用户本人经 SSO 登录得到的。委托会话不续期，可按 Source 全量吊销。
	Source string `json:"source,omitempty"`
}
