package types

import "time"

// PutInspectionUserRequest creates an ordinary user or issues a fresh credential for the same key.
type PutInspectionUserRequest struct {
	DisplayName string  `json:"displayName"`
	UpdateToken *bool   `json:"updateToken,omitempty"`
	RoleKey     *string `json:"roleKey,omitempty"`
}

type InspectionUserResult struct {
	CredentialID string `json:"credentialId"`
	Enabled      bool   `json:"enabled"`
	Key          string `json:"key"`
	UserID       string `json:"userId"`
	DisplayName  string `json:"displayName"`
	Created      bool   `json:"created"`
	Token        string `json:"token"`
	TokenHash    string `json:"tokenHash"`
}

type UpdateInspectionCredentialRequest struct {
	Enabled *bool `json:"enabled"`
}
type InspectionCredentialData struct {
	ID          string    `json:"id"`
	Key         string    `json:"key"`
	UserID      string    `json:"userId"`
	DisplayName string    `json:"displayName"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// InspectionCredentialListItem preserves an empty token field for compatibility; secrets are issuance-only.
type InspectionCredentialListItem struct {
	InspectionCredentialData
	Token string           `json:"token"`
	Roles []InspectionRole `json:"roles"`
}
type InspectionCredentialList struct {
	Items []InspectionCredentialListItem `json:"items"`
	Total int                            `json:"total"`
}

type InspectionRole struct {
	RoleKey  string `json:"roleKey"`
	RoleName string `json:"roleName"`
}
