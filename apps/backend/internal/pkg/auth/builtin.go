package auth

import "net/http"

// IsBuiltinWhitelist returns true for routes that must never require session.
// 与路由注册一致：GET /ping、公开认证探测/登录回调、POST /api/auth/login/local、POST /api/auth/login/sso、飞书质量审查 OAuth 回调免鉴权。
func IsBuiltinWhitelist(method, path string) bool {
	if method == http.MethodGet {
		switch path {
		case "/ping",
			"/api/auth/providers",
			"/api/auth/github/login",
			"/api/auth/github/callback",
			"/api/quality-review/lark/oauth/callback":
			return true
		}
	}
	if method == http.MethodPost {
		switch path {
		case "/api/auth/login/local", "/api/auth/login/sso":
			return true
		}
	}
	return false
}
