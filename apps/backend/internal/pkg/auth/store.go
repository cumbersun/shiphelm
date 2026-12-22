package auth

import "context"

// AuthUser is a minimal user row for session issuance (AICP users table).
type AuthUser struct {
	ID            string
	SSOUsername   string
	Department    string
	Status        string
}

// AuthUserStore persists SSO-linked users for Center.Login / TouchLastAuthAt.
// SSO 身份存 user_key（= 规范化后的 ssoUsername，截断 64）；username/department 不由 SSO 登录写入。
type AuthUserStore interface {
	FindBySSOUsername(ctx context.Context, ssoUsername string) (*AuthUser, error)
	Create(ctx context.Context, ssoUsername string) (*AuthUser, error)
	FindOne(ctx context.Context, userID string) (*AuthUser, error)
	TouchLastAuthAt(ctx context.Context, userID string) error
}
