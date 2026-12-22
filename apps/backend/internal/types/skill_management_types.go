package types

// Skill 管理 v1.0.0 — 合约类型定义
// 来源: docs/api/v1.0.0/18-Skill管理.md
// trace: d91f81e2-9ac8-4c71-85d5-33ca91a10afe

// === 常量 ===

const (
	SkillVisibilityPrivate     = "PRIVATE"
	SkillVisibilityUsersGrants = "USERS_GRANTS"
	SkillVisibilityPublic      = "PUBLIC"
)

const (
	SkillStatusActive   = "ACTIVE"
	SkillStatusInactive = "INACTIVE"
)

// === 请求体 ===

// BatchPatchSkillsRequest PATCH /skills
type BatchPatchSkillsRequest struct {
	SpaceID string           `json:"spaceId"`
	Skills  []PatchSkillItem `json:"skills"`
}

type PatchSkillItem struct {
	SkillID                     string         `json:"skillId"`
	Name                        string         `json:"name,omitempty"`
	DisplayName                 string         `json:"displayName,omitempty"`
	Description                 string         `json:"description,omitempty"`
	Version                     string         `json:"version,omitempty"`
	ChangeLog                   string         `json:"changeLog,omitempty"`
	Category                    string         `json:"category,omitempty"`
	ApplicableAudienceScenarios string         `json:"applicableAudienceScenarios,omitempty"`
	UsageFlows                  []string       `json:"usageFlows,omitempty"`
	SkillResourceURL            string         `json:"skillResourceUrl,omitempty"`
	TemplateNodeIDs             []string       `json:"templateNodeIds,omitempty"`
	Overview                    *SkillOverview `json:"overview,omitempty"`
}

// PatchSkillVisibilityRequest PATCH /skills/:skillId/visibility
type PatchSkillVisibilityRequest struct {
	Visibility string `json:"visibility"`
}

// BatchCreateSkillsRequest POST /skills
type BatchCreateSkillsRequest struct {
	SpaceID string            `json:"spaceId"`
	Skills  []CreateSkillItem `json:"skills"`
}

type ImportSkillsManifest struct {
	SpaceID string            `json:"spaceId"`
	RootDir string            `json:"rootDir,omitempty"`
	Skills  []CreateSkillItem `json:"skills"`
}

type CreateSkillItem struct {
	SkillKey                    string         `json:"skillKey"`
	Name                        string         `json:"name"`
	DisplayName                 string         `json:"displayName,omitempty"`
	Description                 string         `json:"description,omitempty"`
	Version                     string         `json:"version,omitempty"`
	ChangeLog                   string         `json:"changeLog,omitempty"`
	Category                    string         `json:"category,omitempty"`
	ApplicableAudienceScenarios string         `json:"applicableAudienceScenarios,omitempty"`
	UsageFlows                  []string       `json:"usageFlows,omitempty"`
	Visibility                  string         `json:"visibility,omitempty"`
	SkillResourceURL            string         `json:"skillResourceUrl,omitempty"`
	TemplateNodeIDs             []string       `json:"templateNodeIds,omitempty"`
	ExtraFolder                 string         `json:"extraFolder,omitempty"`
	ExtraSource                 string         `json:"extraSource,omitempty"`
	ExtraFrontmatterName        string         `json:"extraFrontmatterName,omitempty"`
	SkillDir                    string         `json:"skillDir,omitempty"`
	SkillPath                   string         `json:"skillPath,omitempty"`
	Overview                    *SkillOverview `json:"overview,omitempty"`
}

// SkillOverview 保存创建向导「生成概览」步骤的结构化结果。
// 该结构存入 skills.extra，避免为可扩展展示元数据增加固定表字段。
type SkillOverview struct {
	OneLineOverview     string              `json:"oneLineOverview,omitempty"`
	Capabilities        []SkillOverviewCard `json:"capabilities,omitempty"`
	Outcomes            []SkillOverviewCard `json:"outcomes,omitempty"`
	SuitableScenarios   []string            `json:"suitableScenarios,omitempty"`
	UnsuitableScenarios []string            `json:"unsuitableScenarios,omitempty"`
	RequiredInputs      []string            `json:"requiredInputs,omitempty"`
	ExpectedOutputs     []string            `json:"expectedOutputs,omitempty"`
}

type SkillOverviewCard struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// === 响应体 ===

// CardListResponse GET /cards?withSkills=false
type CardListResponse struct {
	List []CardListItem `json:"list"`
}

type CardListItem struct {
	TemplateID     string `json:"templateId"`
	TemplateName   string `json:"templateName"`
	TemplateNodeID string `json:"templateNodeId"`
	NodeCode       string `json:"nodeCode"`
	CardTitle      string `json:"cardTitle"`
	RoleID         string `json:"roleId"`
	RoleName       string `json:"roleName"`
	Series         string `json:"series"`
}

// CardWithSkillsResponse GET /cards?withSkills=true
type CardWithSkillsResponse struct {
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
	List     []CardWithSkills `json:"list"`
}

type CardWithSkills struct {
	TemplateID     string          `json:"templateId"`
	TemplateName   string          `json:"templateName"`
	TemplateNodeID string          `json:"templateNodeId"`
	NodeCode       string          `json:"nodeCode"`
	CardTitle      string          `json:"cardTitle"`
	RoleID         string          `json:"roleId"`
	RoleName       string          `json:"roleName"`
	Skills         []SkillListItem `json:"skills"`
}

type SkillListItem struct {
	SkillID                     string   `json:"skillId"`
	SkillKey                    string   `json:"skillKey"`
	Name                        string   `json:"name"`
	DisplayName                 string   `json:"displayName"`
	Description                 string   `json:"description"`
	ApplicableAudienceScenarios string   `json:"applicableAudienceScenarios"`
	UsageFlows                  []string `json:"usageFlows"`
	Visibility                  string   `json:"visibility"`
	CanEdit                     bool     `json:"canEdit"`
}

// BatchPatchSkillsResponse PATCH /skills
type BatchPatchSkillsResponse struct {
	Updated []UpdatedSkillInfo `json:"updated"`
	Failed  []FailedSkillInfo  `json:"failed"`
}

type UpdatedSkillInfo struct {
	SkillID   string `json:"skillId"`
	Name      string `json:"name"`
	UpdatedAt int64  `json:"updatedAt"`
}

type FailedSkillInfo struct {
	SkillID string `json:"skillId"`
	Reason  string `json:"reason"`
}

// PatchVisibilityResponse PATCH /skills/:skillId/visibility
type PatchVisibilityResponse struct {
	SkillID    string `json:"skillId"`
	Visibility string `json:"visibility"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// BatchCreateSkillsResponse POST /skills
type BatchCreateSkillsResponse struct {
	Created []CreatedSkillInfo `json:"created"`
	Failed  []FailedSkillInfo  `json:"failed"`
}

type CreatedSkillInfo struct {
	SkillID    string `json:"skillId"`
	Name       string `json:"name"`
	Visibility string `json:"visibility"`
	CreatedAt  int64  `json:"createdAt"`
}

// UploadFileResponse POST /skills/upload
type UploadFileResponse struct {
	ResourceURL        string `json:"resourceUrl"`
	StorageObjectID    string `json:"storageObjectId,omitempty"`
	StorageResourceURL string `json:"storageResourceUrl,omitempty"`
	FileName           string `json:"fileName"`
	FileSize           int64  `json:"fileSize"`
	MimeType           string `json:"mimeType"`
	RootDir            string `json:"rootDir,omitempty"`
	SkillDir           string `json:"skillDir,omitempty"`
	SkillPath          string `json:"skillPath,omitempty"`
	ParsedName         string `json:"parsedName,omitempty"`
	ParsedDescription  string `json:"parsedDescription,omitempty"`
}

type SkillDownloadResponse struct {
	FileName    string `json:"fileName"`
	DownloadURL string `json:"downloadUrl"`
}

// SkillDetailResponse GET /skills/:skillId
type SkillDetailResponse struct {
	SkillID                     string                         `json:"skillId"`
	SkillKey                    string                         `json:"skillKey"`
	Name                        string                         `json:"name"`
	CallCount                   int64                          `json:"callCount"`
	FavoriteCount               int64                          `json:"favoriteCount"`
	IsFavorited                 bool                           `json:"isFavorited"`
	DisplayName                 string                         `json:"displayName"`
	Description                 string                         `json:"description"`
	Category                    string                         `json:"category"`
	Version                     string                         `json:"version"`
	Status                      string                         `json:"status"`
	Visibility                  string                         `json:"visibility"`
	ApplicableAudienceScenarios string                         `json:"applicableAudienceScenarios"`
	UsageFlows                  []string                       `json:"usageFlows"`
	CreatedBy                   string                         `json:"createdBy"`
	CreatedAt                   int64                          `json:"createdAt"`
	UpdatedAt                   int64                          `json:"updatedAt"`
	SpaceID                     string                         `json:"spaceId,omitempty"`
	Grants                      []GrantRule                    `json:"grants"`
	LinkedTemplateNodes         []TemplateNodeRef              `json:"linkedTemplateNodes"`
	CreatedByName               string                         `json:"createdByName,omitempty"`
	CreatedByAvatarURL          string                         `json:"createdByAvatarUrl,omitempty"`
	Overview                    *SkillOverview                 `json:"overview,omitempty"`
	VisibilityChangeLogs        []SkillVisibilityChangeLogItem `json:"visibilityChangeLogs"`
	UsageRecords                []SkillUsageRecordItem         `json:"usageRecords"`
}

type SkillVisibilityChangeLogItem struct {
	FromVisibility string `json:"fromVisibility"`
	ToVisibility   string `json:"toVisibility"`
	ChangedAt      int64  `json:"changedAt"`
	ChangedBy      string `json:"changedBy"`
	ChangedByName  string `json:"changedByName,omitempty"`
}

type SkillUsageRecordItem struct {
	TaskID        string `json:"taskId"`
	WorkItemID    string `json:"workItemId,omitempty"`
	TaskTitle     string `json:"taskTitle,omitempty"`
	UserID        string `json:"userId"`
	UserName      string `json:"userName,omitempty"`
	UserAvatarURL string `json:"userAvatarUrl,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
}

type GrantRule struct {
	SpaceID    string `json:"spaceId"`
	BusinessID string `json:"businessId"`
	UserID     string `json:"userId"`
}

type TemplateNodeRef struct {
	TemplateNodeID string `json:"templateNodeId"`
	NodeCode       string `json:"nodeCode"`
	CardTitle      string `json:"cardTitle"`
}

// SkillCardRef 单个关联卡片信息（用于 SkillWithCardsItem）
type SkillCardRef struct {
	TemplateNodeID string `json:"templateNodeId"`
	TemplateName   string `json:"templateName"`
	CardTitle      string `json:"cardTitle"`
	RoleName       string `json:"roleName"`
	Series         string `json:"series,omitempty"`
}

// SkillGrantedUser 授权用户简要信息（列表接口内嵌）
type SkillGrantedUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Department string `json:"department"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
}

type SkillChangeLogItem struct {
	Version            string `json:"version"`
	Note               string `json:"note"`
	CreatedAt          int64  `json:"createdAt,omitempty"`
	CreatedBy          string `json:"createdBy,omitempty"`
	CreatedByName      string `json:"createdByName,omitempty"`
	CreatedByAvatarURL string `json:"createdByAvatarUrl,omitempty"`
}

// SkillWithCardsItem GET /skills — 以 skill 为主体，附带关联卡片
type SkillWithCardsItem struct {
	SkillID                     string               `json:"skillId"`
	SkillKey                    string               `json:"skillKey"`
	Name                        string               `json:"name"`
	CallCount                   int64                `json:"callCount"`
	FavoriteCount               int64                `json:"favoriteCount"`
	IsFavorited                 bool                 `json:"isFavorited"`
	DisplayName                 string               `json:"displayName"`
	Description                 string               `json:"description"`
	Category                    string               `json:"category"`
	Version                     string               `json:"version"`
	ChangeLogs                  []SkillChangeLogItem `json:"changeLogs"`
	ApplicableAudienceScenarios string               `json:"applicableAudienceScenarios"`
	UsageFlows                  []string             `json:"usageFlows"`
	Visibility                  string               `json:"visibility"`
	CanEdit                     bool                 `json:"canEdit"`
	LinkedCards                 []SkillCardRef       `json:"linkedCards"`
	SpaceID                     string               `json:"spaceId"`
	CreatedBy                   string               `json:"createdBy"`
	CreatedByName               string               `json:"createdByName"`
	CreatedByAvatarURL          string               `json:"createdByAvatarUrl,omitempty"`
	CreatedAt                   int64                `json:"createdAt"`
	UpdatedAt                   int64                `json:"updatedAt"`
	GrantedUserIDs              []string             `json:"grantedUserIds"`
	GrantedUsers                []SkillGrantedUser   `json:"grantedUsers"`
	Overview                    *SkillOverview       `json:"overview,omitempty"`
}

type SkillFavoriteResponse struct {
	SkillID       string `json:"skillId"`
	IsFavorited   bool   `json:"isFavorited"`
	FavoriteCount int64  `json:"favoriteCount"`
}

// SkillWithCardsResponse GET /skills
type SkillWithCardsResponse struct {
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
	List     []SkillWithCardsItem `json:"list"`
}

// DisableSkillResponse PATCH /skills/:skillId/disable
type DisableSkillResponse struct {
	SkillID    string `json:"skillId"`
	Status     string `json:"status"`
	DisabledAt int64  `json:"disabledAt"`
}

// EnableSkillResponse PATCH /skills/:skillId/enable
type EnableSkillResponse struct {
	SkillID   string `json:"skillId"`
	Status    string `json:"status"`
	EnabledAt int64  `json:"enabledAt"`
}
