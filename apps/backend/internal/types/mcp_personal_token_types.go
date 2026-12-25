package types

import "time"

type MCPPersonalTokenCreateRequest struct {
	Name          string   `json:"name"`
	SpaceIDs      []string `json:"space_ids,omitempty"`
	ExpiresInDays int      `json:"expires_in_days,omitempty"`
}

type MCPPersonalTokenRotateRequest struct {
	ExpiresInDays int `json:"expires_in_days,omitempty"`
}

type MCPPersonalTokenItem struct {
	ID            string     `json:"id"`
	UserID        string     `json:"user_id"`
	Name          string     `json:"name"`
	TokenPrefix   string     `json:"token_prefix"`
	SpaceIDs      []string   `json:"space_ids"`
	Status        string     `json:"status"`
	RotatedFromID string     `json:"rotated_from_id,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type MCPPersonalTokenListResponse struct {
	Items []MCPPersonalTokenItem `json:"items"`
	Total int                    `json:"total"`
}

type MCPPersonalTokenSecretResponse struct {
	Item           MCPPersonalTokenItem `json:"item"`
	Token          string               `json:"token"`
	RevokedTokenID string               `json:"revoked_token_id,omitempty"`
}

type MCPPersonalTokenRevokeResponse struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}
