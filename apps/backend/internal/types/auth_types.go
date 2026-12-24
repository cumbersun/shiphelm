package types

// AuthLoginSSOData is returned by POST /api/auth/login/sso on success.
type AuthLoginSSOData struct {
	Token string `json:"token"`
}

// AuthLoginLocalRequest is the JSON body for POST /api/auth/login/local.
type AuthLoginLocalRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// AuthLoginLocalData is returned by POST /api/auth/login/local on success (session is issued via HttpOnly Cookie).
type AuthLoginLocalData struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
}

// AuthGitHubProviderInfo describes GitHub OAuth availability for GET /api/auth/providers.
type AuthGitHubProviderInfo struct {
	Enabled  bool   `json:"enabled"`
	LoginURL string `json:"login_url,omitempty"`
}

// AuthBasicProviderInfo describes boolean provider availability for GET /api/auth/providers.
type AuthBasicProviderInfo struct {
	Enabled bool `json:"enabled"`
}

// AuthProvidersData is returned by GET /api/auth/providers without exposing secrets.
type AuthProvidersData struct {
	GitHub AuthGitHubProviderInfo `json:"github"`
	Local  AuthBasicProviderInfo  `json:"local"`
	SSO    AuthBasicProviderInfo  `json:"sso"`
}

// AuthMeFeatures holds feature flag data returned in AuthMeData.
type AuthMeFeatures struct {
	// McpSkillMenuVisible controls visibility of "MCP&Skill配置" menu; defaults true for backward compatibility.
	McpSkillMenuVisible bool `json:"mcpSkillConfig"`
}

// AuthMeData is returned by GET /api/user/me (spec §7.3 首期)。
type AuthMeData struct {
	UserID       string   `json:"userId"`
	UserKey      string   `json:"user_key,omitempty"`
	Username     string   `json:"username"`
	AvatarURL    string   `json:"avatarUrl,omitempty"`
	Department   string   `json:"department,omitempty"`
	Roles        []string `json:"roles"`
	IsSuperAdmin bool     `json:"is_super_admin"`
	// IsHrOrPmo 表示系统管理员、资源池 HR/PMO 或命中白名单；
	// 用于「系统管理 → 资源池」菜单可见性（REQ-5211 §4.1 菜单权限）。
	IsHrOrPmo bool `json:"is_hr_or_pmo"`
	// CanCreateProject 表示当前用户能否创建项目：系统管理员或资源池 PMO（REQ-9603）。
	// 与后端创建项目的拦截是同一个判定函数；前端只读这个标记，不自己拼规则。
	CanCreateProject bool     `json:"can_create_project"`
	AdminSpaceIDs    []string `json:"admin_space_ids"`
	OwnerSpaceIDs    []string `json:"owner_space_ids"`
	// LastUsedAt 对应 users.last_login_at（RFC3339）；无记录时为 null。
	LastUsedAt *string `json:"last_used_at,omitempty"`
	// Features 功能特性开关。
	Features AuthMeFeatures `json:"features"`
}
