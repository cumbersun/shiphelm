package types

type PingResp struct {
	Message string `json:"message"`
}

type InnerPingData struct {
	Message string `json:"message"`
}

type InnerPingResp struct {
	Code    int           `json:"code"`
	Message string        `json:"message"`
	Data    InnerPingData `json:"data"`
}

type TaskSkillSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SkillKey string `json:"skill_key"`
}

type TaskNexusKnowledge struct {
	WikiID           string `json:"wiki_id"`
	WikiName         string `json:"wiki_name,omitempty"`
	Enabled          bool   `json:"enabled"`
	DocumentEndpoint string `json:"document_endpoint,omitempty"`
}

type TaskNexusContext struct {
	Provider            string                 `json:"provider"`
	ExternalID          string                 `json:"external_id"`
	FallbackExternalIDs []string               `json:"fallback_external_ids,omitempty"`
	Mode                string                 `json:"mode"`
	QueryHints          map[string]string      `json:"query_hints,omitempty"`
	Metadata            map[string]interface{} `json:"metadata,omitempty"`
}

type TaskBusinessObjectRef struct {
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
}

type TaskBusinessRelation struct {
	SourceType string `json:"source_type"`
	SourceID   string `json:"source_id"`
	Type       string `json:"type"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
}

type TaskBusinessContext struct {
	ObjectType        string                  `json:"object_type"`
	ObjectID          string                  `json:"object_id"`
	PrimaryObjectType string                  `json:"primary_object_type,omitempty"`
	PrimaryObjectID   string                  `json:"primary_object_id,omitempty"`
	WorkItemID        string                  `json:"work_item_id,omitempty"`
	BugID             string                  `json:"bug_id,omitempty"`
	RequirementID     string                  `json:"requirement_id,omitempty"`
	RequirementNodeID string                  `json:"requirement_node_id,omitempty"`
	ProjectID         string                  `json:"project_id,omitempty"`
	SpaceID           string                  `json:"space_id,omitempty"`
	SpaceName         string                  `json:"space_name,omitempty"`
	ParentObjectType  string                  `json:"parent_object_type,omitempty"`
	ParentObjectID    string                  `json:"parent_object_id,omitempty"`
	RelatedObjects    []TaskBusinessObjectRef `json:"related_objects,omitempty"`
	Relations         []TaskBusinessRelation  `json:"relations,omitempty"`
	Metadata          map[string]interface{}  `json:"metadata,omitempty"`
}

// Task API 负载；时间字段均为自 1970-01-01 UTC 起的 Unix 秒。
type Task struct {
	ID                     string               `json:"id"`
	RequirementID          string               `json:"requirement_id"`
	RequirementNodeID      string               `json:"requirement_node_id"`
	WorkItemID             string               `json:"work_item_id"`
	CardID                 string               `json:"card_id"`
	RequirementTitle       string               `json:"requirement_title"`
	RequirementDescription string               `json:"requirement_description"`
	SkillID                string               `json:"skill_id"`
	SkillIDs               []string             `json:"skill_ids"`
	AgentID                string               `json:"agent_id"`
	Skills                 []TaskSkillSummary   `json:"skills"`
	SkillKey               string               `json:"skill_key"`
	SkillName              string               `json:"skill_name"`
	SkillDisplayName       string               `json:"skill_display_name"`
	SkillDownloadURL       string               `json:"skill_download_url"`
	PromptTemplate         string               `json:"prompt_template"`
	RenderedPrompt         string               `json:"rendered_prompt,omitempty"`
	ContextText            string               `json:"context_text"`
	ExpectedOutput         string               `json:"expected_output"`
	Status                 string               `json:"status"`
	StatusNote             string               `json:"status_note"`
	ResultText             string               `json:"result_text"`
	Summary                string               `json:"summary"`
	CreatedAt              int64                `json:"created_at"`   // unix seconds
	UpdatedAt              int64                `json:"updated_at"`   // unix seconds
	OpenedAt               int64                `json:"opened_at"`    // unix seconds
	StartedAt              int64                `json:"started_at"`   // unix seconds
	CompletedAt            int64                `json:"completed_at"` // unix seconds
	FailedAt               int64                `json:"failed_at"`    // unix seconds
	Metadata               map[string]any       `json:"metadata"`
	Attachments            []TaskAttachment     `json:"attachments"`
	WorkspaceHint          string               `json:"workspace_hint"`
	Documents              []TaskDocument       `json:"documents"`
	Materials              []TaskMaterial       `json:"materials"`
	NexusKnowledge         *TaskNexusKnowledge  `json:"nexus_knowledge,omitempty"`
	NexusContext           *TaskNexusContext    `json:"nexus_context,omitempty"`
	BusinessContext        *TaskBusinessContext `json:"business_context,omitempty"`
	InputMaterialIDs       []string             `json:"-"`
	TraceID                string               `json:"trace_id"`
	TraceDocPath           string               `json:"trace_doc_path"`
	TraceDocsBranch        string               `json:"trace_docs_branch"`
	TraceStatus            string               `json:"trace_status"`
	TraceStatusText        string               `json:"trace_status_text"`
}

type TaskSummary struct {
	ID            string `json:"id"`
	TaskNo        string `json:"task_no"`
	WorkItemID    string `json:"work_item_id"`
	Status        string `json:"status"`
	ResultSummary string `json:"result_summary,omitempty"`
	ExternalRunID string `json:"external_run_id,omitempty"`
	StartedAt     int64  `json:"started_at,omitempty"`
	FinishedAt    int64  `json:"finished_at,omitempty"`
	ErrorMessage  string `json:"error_message,omitempty"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

type TaskAttachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	DownloadURL string `json:"download_url"`
}

type TaskDocument struct {
	DocumentID string `json:"document_id"`
	Title      string `json:"title"`
	Body       string `json:"body"`
}

type TaskMaterial struct {
	ArtifactID string `json:"artifact_id"`
	TaskID     string `json:"task_id,omitempty"`
	Name       string `json:"name"`
	FileName   string `json:"file_name,omitempty"`
	Format     string `json:"format,omitempty"`
	MimeType   string `json:"mime_type,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
}

type TaskPathRequest struct {
	TaskID string `path:"task_id"`
}

type UpdateTaskStatusRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

type TaskStatusResponse struct {
	TaskID string `json:"task_id"`
	Status string `json:"status"`
}

type SubmitTaskResultRequest struct {
	ResultText  string         `json:"result_text"`
	Summary     string         `json:"summary"`
	ArtifactIDs []string       `json:"artifact_ids"`
	Metadata    map[string]any `json:"metadata"`
}

type TaskResultResponse struct {
	TaskID        string `json:"task_id"`
	Status        string `json:"status"`
	ArtifactCount int    `json:"artifact_count"`
}

type NexusMappingData struct {
	ID              string         `json:"id"`
	ProjectID       string         `json:"projectId"`
	WikiID          string         `json:"wikiId"`
	WikiName        string         `json:"wikiName"`
	RetrievalPolicy map[string]any `json:"retrievalPolicy"`
	MaterialPolicy  map[string]any `json:"materialPolicy"`
	Enabled         bool           `json:"enabled"`
	UpdatedAt       int64          `json:"updatedAt"`
}

type NexusMappingResp struct {
	Code    int              `json:"code"`
	Message string           `json:"message"`
	Data    NexusMappingData `json:"data"`
}

type NexusWikiData struct {
	ID            string             `json:"id"`
	Name          string             `json:"name"`
	Description   string             `json:"description"`
	BusinessIDs   []string           `json:"businessIds,omitempty"`
	BusinessLines []NexusBusinessRef `json:"businessLines,omitempty"`
}

type NexusBusinessRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type NexusDocumentSummaryData struct {
	ID        string `json:"id,omitempty"`
	Title     string `json:"title"`
	Path      string `json:"path"`
	Summary   string `json:"summary,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type NexusDocumentListData struct {
	Items []NexusDocumentSummaryData `json:"items"`
}

type NexusDocumentData struct {
	ID              string `json:"id,omitempty"`
	Title           string `json:"title"`
	Path            string `json:"path"`
	ContentRaw      string `json:"contentRaw"`
	ContentRendered string `json:"contentRendered,omitempty"`
	UpdatedAt       string `json:"updatedAt,omitempty"`
}

type NexusContextDocumentData struct {
	WikiID    string `json:"wikiId"`
	Status    string `json:"status"`
	State     string `json:"state,omitempty"`
	Document  string `json:"document"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type CreateNexusWikiReq struct {
	DisplayName    string   `json:"displayName"`
	Classification string   `json:"classification"`
	BusinessIDs    []string `json:"businessIds,omitempty"`
}

type CreateNexusWikiRespData struct {
	ID             string `json:"id"`
	DisplayName    string `json:"displayName"`
	Classification string `json:"classification,omitempty"`
}

type NexusMaterialItemReq struct {
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	Slug  string `json:"slug,omitempty"`
}

type UploadNexusMaterialsReq struct {
	Items []NexusMaterialItemReq `json:"items"`
}

type NexusMaterialUploadItemData struct {
	Index  int            `json:"index"`
	Status string         `json:"status"`
	Result map[string]any `json:"result,omitempty"`
	Error  map[string]any `json:"error,omitempty"`
}

type UploadNexusMaterialsRespData struct {
	WikiID    string                        `json:"wikiId"`
	Total     int                           `json:"total"`
	Succeeded int                           `json:"succeeded"`
	Failed    int                           `json:"failed"`
	Items     []NexusMaterialUploadItemData `json:"items"`
}

type GrantNexusWikiUsersReq struct {
	Identity   string                         `json:"identity,omitempty"`
	Permission string                         `json:"permission,omitempty"`
	Users      []GrantNexusWikiUserPermission `json:"users,omitempty"`
}

type GrantNexusWikiUserPermission struct {
	Identity   string `json:"identity"`
	Permission string `json:"permission"`
}

type GrantNexusWikiBusinessLinesReq struct {
	BusinessIDs []string `json:"businessIds"`
	Permission  string   `json:"permission,omitempty"`
}

type GrantNexusWikiBusinessLinesRespData struct {
	GrantedCount int `json:"grantedCount"`
}

// GrantKnowledgeBaseBusinessLinesReq 是 POST /api/knowledge-bases/:id/permissions/business-lines 的请求体。
// BusinessIDs 是完整期望集合，server 端做 diff：缺的加、多的软删。
// Permission 预留扩展位（V023 的 CHECK 约束锁死为 WRITE），传空即可。
type GrantKnowledgeBaseBusinessLinesReq struct {
	BusinessIDs []string `json:"businessIds"`
	Permission  string   `json:"permission,omitempty"`
}

// GrantKnowledgeBaseBusinessLinesRespData 反映本次操作的 diff 结果。
// ActiveCount 是该 KB 在操作后 active 的 BUSINESS grant 总数。
type GrantKnowledgeBaseBusinessLinesRespData struct {
	GrantedCount int `json:"grantedCount"`
	RevokedCount int `json:"revokedCount"`
	ActiveCount  int `json:"activeCount"`
}

type NexusUserData struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Email     string `json:"email,omitempty"`
	Identity  string `json:"identity,omitempty"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type NexusUserListData struct {
	Items []NexusUserData `json:"items"`
}

type NexusWikiPermissionUserData struct {
	Identity    string `json:"identity"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	Status      string `json:"status"`
	Permission  string `json:"permission"`
	GrantedAt   string `json:"grantedAt"`
}

type NexusWikiUsersData struct {
	WikiID string                        `json:"wikiId"`
	Users  []NexusWikiPermissionUserData `json:"users"`
}

type NexusWikiListResp struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    []NexusWikiData `json:"data"`
}

type PatchProjectNexusMappingReq struct {
	WikiID          string         `json:"wikiId"`
	WikiName        string         `json:"wikiName"`
	RetrievalPolicy map[string]any `json:"retrievalPolicy"`
	MaterialPolicy  map[string]any `json:"materialPolicy"`
	Enabled         bool           `json:"enabled"`
}

// Inner API 成功响应信封（见 docs/api/frontend-backend-contract.md）。
type GetTaskResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    Task   `json:"data"`
}

type TaskStatusResp struct {
	Code    int                `json:"code"`
	Message string             `json:"message"`
	Data    TaskStatusResponse `json:"data"`
}

type TaskResultResp struct {
	Code    int                `json:"code"`
	Message string             `json:"message"`
	Data    TaskResultResponse `json:"data"`
}

type ArtifactPathRequest struct {
	TaskID     string `path:"task_id"`
	ArtifactID string `path:"artifact_id"`
}

type ArtifactIDPathRequest struct {
	ArtifactID string `path:"artifact_id"`
}

type TaskArtifactData struct {
	ArtifactID      string `json:"artifact_id"`
	TaskID          string `json:"task_id,omitempty"`
	StorageObjectID string `json:"storage_object_id,omitempty"`
	ObjectKey       string `json:"object_key,omitempty"`
	FileName        string `json:"file_name"`
	Format          string `json:"format"`
	MimeType        string `json:"mime_type"`
	Title           string `json:"title,omitempty"`
	SizeBytes       int64  `json:"size_bytes"`
	ChecksumSHA256  string `json:"checksum_sha256,omitempty"`
	CreatedAt       int64  `json:"created_at,omitempty"`
	CreatedBy       string `json:"created_by,omitempty"`
	ArtifactKind    string `json:"artifact_kind,omitempty"`
	SourceURL       string `json:"source_url,omitempty"`
}

type UploadTaskArtifactResponse struct {
	ArtifactID      string                        `json:"artifact_id"`
	StorageObjectID string                        `json:"storage_object_id"`
	ObjectKey       string                        `json:"object_key"`
	FileName        string                        `json:"file_name"`
	Format          string                        `json:"format"`
	MimeType        string                        `json:"mime_type"`
	SizeBytes       int64                         `json:"size_bytes"`
	ChecksumSHA256  string                        `json:"checksum_sha256"`
	ArtifactType    string                        `json:"artifact_type,omitempty"`
	Nexus           *UploadNexusMaterialsRespData `json:"nexus,omitempty"`
	// ReferencedArtifacts lists each local file reference that was
	// extracted from the primary artifact and either uploaded to the
	// image bed (Found=true) or rejected with a SkipReason. Only
	// populated when the upload carried --workdir / input_materials.
	ReferencedArtifacts []ReferencedArtifact `json:"referenced_artifacts,omitempty"`
	// RefReplaceNote summarizes the resolver outcome for the platform
	// status row, e.g. "replaced 3 local refs; 1 skipped (mime)".
	RefReplaceNote string `json:"ref_replace_note,omitempty"`
}

// ReferencedArtifact is a single side artifact produced by the
// ref-replace pipeline. Found == true indicates the bytes were uploaded
// to the image bed and a public URL replaced the original path; Skipped
// == true means the agent's input was rejected and the original path
// is kept verbatim in the primary artifact.
type ReferencedArtifact struct {
	OriginalPath   string `json:"original_path"`
	Found          bool   `json:"found"`
	Skipped        bool   `json:"skipped"`
	SkipReason     string `json:"skip_reason,omitempty"`
	ArtifactID     string `json:"artifact_id,omitempty"`
	PublicURL      string `json:"public_url,omitempty"`
	ObjectKey      string `json:"object_key,omitempty"`
	MimeType       string `json:"mime_type,omitempty"`
	SizeBytes      int64  `json:"size_bytes,omitempty"`
	ChecksumSHA256 string `json:"checksum_sha256,omitempty"`
}

// UploadArtifactRequest is the multipart form fields accepted by the
// upload endpoint. WorkDir and InputMaterials trigger the ref-replace
// pipeline; their absence falls back to the legacy upload-and-forget.
const (
	ArtifactTypeWorkItemInput = "WORK_ITEM_INPUT"
	ArtifactTypeDraft         = "DRAFT"
	ArtifactTypeFinal         = "FINAL"
)

type UploadArtifactRequest struct {
	LocalArtifactID string // Optional owned local artifact association; never a client-supplied published flag.
	RequirementID   string // internal use only; requirement-level uploads have no node or work item
	NodeID          string
	TaskID          string // internal use only; set by logic layer, not from external API
	CreatedBy       string // internal use only; actor user id resolved from auth context by the logic layer
	WorkItemID      string // work-item 上传场景必填（同一 node 可对应多个 work-item）
	ArtifactType    string // WORK_ITEM_INPUT | FINAL，默认 FINAL；DRAFT 仅用于历史数据读取
	BugFinalMode    bool   // internal use only; Bug Agent artifact uploads are always FINAL
	Format          string
	Title           string
	WorkDir         string
	InputMaterials  string
	ArtifactID      string
}

type TaskArtifactsListResponse struct {
	Artifacts        []TaskArtifactData `json:"artifacts"`
	LegacyResultText string             `json:"legacy_result_text,omitempty"`
}

type NodeArtifactsListResponse struct {
	Artifacts []TaskArtifactData `json:"artifacts"`
}

// UploadProjectMaterialResponse 富文本物料上传响应。
// URL / object_key use a timestamped storage filename to avoid collisions.
// Dynamic activity pre-upload responses keep file_name as the sanitized original client filename for display/download.
type UploadProjectMaterialResponse struct {
	URL             string `json:"url"`
	ObjectKey       string `json:"object_key"`
	Bucket          string `json:"bucket"`
	FileName        string `json:"file_name"`
	ContentType     string `json:"content_type"`
	SizeBytes       int64  `json:"size_bytes"`
	Checksum        string `json:"checksum"`
	StorageObjectID string `json:"storage_object_id"`
	ProjectID       string `json:"project_id"`
	EntityType      string `json:"entity_type,omitempty"`
	EntityID        string `json:"entity_id,omitempty"`
	// FormulaNeutralized 为 true 表示这份 CSV 里有会被表格工具当公式求值的单元格，
	// 已加前导单引号中和（见 logic/csv_formula_neutralize.go）。
	// 必须如实回传：中和改动了用户上传的内容，不能悄悄改完当没发生。
	FormulaNeutralized bool `json:"formula_neutralized,omitempty"`
}

type ArtifactURLResponse struct {
	ArtifactID   string `json:"artifact_id"`
	FileName     string `json:"file_name"`
	Format       string `json:"format"`
	MimeType     string `json:"mime_type"`
	PresignedURL string `json:"presigned_url"`
	ExpiresAt    int64  `json:"expires_at"`
}

type ResolveArtifactRefsRequest struct {
	FileNames []string `json:"file_names"`
}

type ResolvedArtifactRef struct {
	FileName     string `json:"file_name"`
	Found        bool   `json:"found"`
	ArtifactID   string `json:"artifact_id"`
	PresignedURL string `json:"presigned_url"`
	ExpiresAt    int64  `json:"expires_at"`
}

type ResolveArtifactRefsResponse struct {
	Resolved []ResolvedArtifactRef `json:"resolved"`
}

type PatchArtifactRequest struct {
	Content string `json:"content"`
	Format  string `json:"format"`
	Title   string `json:"title,omitempty"`
}

type PatchArtifactResponse struct {
	ArtifactID     string `json:"artifact_id"`
	FileName       string `json:"file_name"`
	Format         string `json:"format"`
	MimeType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	ChecksumSHA256 string `json:"checksum_sha256"`
	UpdatedAt      int64  `json:"updated_at"`
}

// RequirementArtifactFinalizationResponse 设终稿接口响应（POST .../artifacts/:artifactId/finalization）。
type RequirementArtifactFinalizationResponse struct {
	ArtifactID   string `json:"artifact_id"`
	FileName     string `json:"file_name"`
	Format       string `json:"format"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	ArtifactType string `json:"artifact_type"`
	UpdatedAt    int64  `json:"updated_at"`
}

type RequirementArtifactsListResponse struct {
	CanUpload bool                      `json:"canUpload"`
	Artifacts []LifecycleDocumentOutput `json:"artifacts"`
}

type ListRequirementArtifactsQuery struct {
	WorkItemID   string `form:"work_item_id,optional"`
	ArtifactType string `form:"artifact_type,optional"`
	Scope        string `form:"scope,optional"` // requirement returns only node-free requirement documents
}

// ---- Task Components (for local-gateway pre-execution setup) ----

type SkillComponent struct {
	ID          string `json:"id"`
	SkillKey    string `json:"skill_key"`
	Name        string `json:"name"`
	Checksum    string `json:"checksum"`
	DownloadURL string `json:"download_url"`
}

type MCPComponent struct {
	Name    string            `json:"name"`
	Config  map[string]any    `json:"config,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// PluginComponent 代表一个 Plugin 组件的配置信息。
type PluginComponent struct {
	Name   string         `json:"name"`
	Config map[string]any `json:"config"`
}

// MCPConfigTarget 定义一个 MCP 配置文件目标。
type MCPConfigTarget struct {
	Type  string   `json:"type"`
	Paths []string `json:"paths"`
}

type TaskComponentsData struct {
	ExecutionMode    string              `json:"execution_mode"` // "agent" or "skill"
	Agent            *AgentInfo          `json:"agent,omitempty"`
	Skills           []SkillComponent    `json:"skills"`
	MCPServers       []MCPComponent      `json:"mcp_servers"`
	MCPConfigTargets []MCPConfigTarget   `json:"mcp_config_targets,omitempty"`
	PluginServers    []PluginComponent   `json:"plugin_servers,omitempty"`
	PromptTemplate   string              `json:"prompt_template"`
	DeprecatedPaths  map[string][]string `json:"deprecated_paths,omitempty"`
}

type AgentInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Instruction string `json:"instruction"`
}

type GetTaskComponentsResp struct {
	Code    int                `json:"code"`
	Message string             `json:"message"`
	Data    TaskComponentsData `json:"data"`
}

// ---- Common ----

type DeleteResponse struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// ---- User types ----

type CreateUserRequest struct {
	UserKey    string `json:"user_key"`
	Username   string `json:"username"`
	Department string `json:"department,omitempty"`
	Status     string `json:"status"` // ACTIVE | INACTIVE
}

type UpdateUserRequest struct {
	Username   string `json:"username,omitempty"`
	Department string `json:"department,omitempty"`
	Status     string `json:"status,omitempty"`
}

type UserResponse struct {
	ID          string `json:"id"`
	UserKey     string `json:"user_key"`
	Username    string `json:"username"`
	Department  string `json:"department,omitempty"`
	Status      string `json:"status"`
	LastLoginAt string `json:"last_login_at,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type ListUsersRequest struct {
	Status   string `form:"status,optional"`
	Page     int    `form:"page,optional"`
	PageSize int    `form:"page_size,optional"`
}

type ListUsersResponse struct {
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	List     []UserResponse `json:"list"`
}

type UserPathRequest struct {
	UserID string `path:"user_id"`
}

// ---- Role types ----

type CreateRoleRequest struct {
	RoleKey     string `json:"role_key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"` // ACTIVE | INACTIVE
	SortOrder   int    `json:"sort_order,omitempty"`
}

type UpdateRoleRequest struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status,omitempty"`
	SortOrder   int    `json:"sort_order,omitempty"`
}

type RoleResponse struct {
	ID          string `json:"id"`
	RoleKey     string `json:"role_key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"`
	SortOrder   int    `json:"sort_order"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type ListRolesRequest struct {
	Status   string `form:"status,optional"`
	Page     int    `form:"page,optional"`
	PageSize int    `form:"page_size,optional"`
}

type ListRolesResponse struct {
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	List     []RoleResponse `json:"list"`
}

type RolePathRequest struct {
	RoleID string `path:"role_id"`
}

// ---- Skill types ----

type CreateSkillRequest struct {
	SkillKey              string `json:"skill_key"`
	Name                  string `json:"name"`
	DisplayName           string `json:"display_name,omitempty"`
	Category              string `json:"category,omitempty"`
	Description           string `json:"description,omitempty"`
	Version               string `json:"version,omitempty"`
	Status                string `json:"status"` // ACTIVE | INACTIVE
	InputSchema           string `json:"input_schema,omitempty"`
	OutputSchema          string `json:"output_schema,omitempty"`
	DefaultPromptTemplate string `json:"default_prompt_template,omitempty"`
	TimeoutSeconds        int    `json:"timeout_seconds,omitempty"`
}

type UpdateSkillRequest struct {
	Name                  string `json:"name,omitempty"`
	DisplayName           string `json:"display_name,omitempty"`
	Category              string `json:"category,omitempty"`
	Description           string `json:"description,omitempty"`
	Version               string `json:"version,omitempty"`
	Status                string `json:"status,omitempty"`
	DefaultPromptTemplate string `json:"default_prompt_template,omitempty"`
	TimeoutSeconds        int    `json:"timeout_seconds,omitempty"`
}

type SkillResponse struct {
	ID                    string `json:"id"`
	SkillKey              string `json:"skill_key"`
	Name                  string `json:"name"`
	DisplayName           string `json:"display_name,omitempty"`
	Category              string `json:"category,omitempty"`
	Description           string `json:"description,omitempty"`
	Version               string `json:"version"`
	Status                string `json:"status"`
	TimeoutSeconds        int    `json:"timeout_seconds"`
	DefaultPromptTemplate string `json:"default_prompt_template,omitempty"`
	CreatedAt             string `json:"created_at"`
	UpdatedAt             string `json:"updated_at"`
}

type ListSkillsRequest struct {
	Status   string `form:"status,optional"`
	Category string `form:"category,optional"`
	Page     int    `form:"page,optional"`
	PageSize int    `form:"page_size,optional"`
}

type ListSkillsResponse struct {
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	List     []SkillResponse `json:"list"`
}

type SkillPathRequest struct {
	SkillID string `path:"skill_id"`
}

type SkillContentResponse struct {
	SkillID  string `json:"skillId"`
	SkillKey string `json:"skillKey"`
	Content  string `json:"content"`
	Source   string `json:"source,omitempty"`
}

// ---- Vibe catalog types ----

type VibeToolItem struct {
	ID                string `json:"id"`
	SkillKey          string `json:"skillKey"`
	Name              string `json:"name"`
	DisplayName       string `json:"displayName,omitempty"`
	ToolType          string `json:"toolType"`
	FunctionGroup     string `json:"functionGroup"`
	StageLabel        string `json:"stageLabel"`
	Owner             string `json:"owner,omitempty"`
	Business          string `json:"business,omitempty"`
	ProjectExamples   string `json:"projectExamples,omitempty"`
	OneLineCapability string `json:"oneLineCapability,omitempty"`
	Advantages        string `json:"advantages,omitempty"`
	Disadvantages     string `json:"disadvantages,omitempty"`
	Status            string `json:"status"`
}

type VibeToolListData struct {
	List []VibeToolItem `json:"list"`
}

type VibeToolGroup struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Count       int            `json:"count"`
	Items       []VibeToolItem `json:"items"`
}

type VibeToolLandscapeSummary struct {
	Total                int `json:"total"`
	AgentSkillRuleCount  int `json:"agentSkillRuleCount"`
	ToolPlatformMcpCount int `json:"toolPlatformMcpCount"`
}

type VibeToolLandscapeData struct {
	Summary          VibeToolLandscapeSummary `json:"summary"`
	GroupsByFunction []VibeToolGroup          `json:"groupsByFunction"`
	GroupsByStage    []VibeToolGroup          `json:"groupsByStage"`
	GroupsByType     []VibeToolGroup          `json:"groupsByType"`
}

// ---- Document types ----

type CreateDocumentRequest struct {
	DocKey       string `json:"doc_key,omitempty"`
	BizType      string `json:"biz_type"` // PROJECT | REQUIREMENT | PHASE | NODE | REQUIREMENT_TASK
	BizID        string `json:"biz_id"`
	DocType      string `json:"doc_type"` // PRD | RESEARCH | ANALYSIS | UI_SPEC | TECH_SPEC | TEST_PLAN | TASK_OUTPUT | MEETING_NOTE | GENERIC
	Title        string `json:"title"`
	Format       string `json:"format,omitempty"`
	Content      string `json:"content,omitempty"`
	Summary      string `json:"summary,omitempty"`
	AuthorUserID string `json:"author_user_id,omitempty"`
}

type UpdateDocumentRequest struct {
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
	Summary string `json:"summary,omitempty"`
}

type DocumentResponse struct {
	ID           string `json:"id"`
	DocKey       string `json:"doc_key"`
	VersionNo    int    `json:"version_no"`
	BizType      string `json:"biz_type"`
	BizID        string `json:"biz_id"`
	DocType      string `json:"doc_type"`
	Title        string `json:"title"`
	Format       string `json:"format"`
	Content      string `json:"content,omitempty"`
	Summary      string `json:"summary,omitempty"`
	AuthorUserID string `json:"author_user_id,omitempty"`
	PublishedAt  string `json:"published_at,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type ListDocumentsRequest struct {
	BizType  string `form:"biz_type,optional"`
	BizID    string `form:"biz_id,optional"`
	DocType  string `form:"doc_type,optional"`
	Page     int    `form:"page,optional"`
	PageSize int    `form:"page_size,optional"`
}

type ListDocumentsResponse struct {
	Total    int64              `json:"total"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	List     []DocumentResponse `json:"list"`
}

type DocumentPathRequest struct {
	DocumentID string `path:"document_id"`
}

// ---- Document History types ----

type DocumentHistoryResponse struct {
	ID         string `json:"id"`
	DocumentID string `json:"document_id"`
	Action     string `json:"action"`
	Snapshot   string `json:"snapshot"`
	Remark     string `json:"remark,omitempty"`
	CreatedAt  string `json:"created_at"`
}

type ListDocumentHistoriesRequest struct {
	Page     int `form:"page,optional"`
	PageSize int `form:"page_size,optional"`
}

type ListDocumentHistoriesResponse struct {
	Total    int64                     `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"page_size"`
	List     []DocumentHistoryResponse `json:"list"`
}

// ---- Project types ----

type CreateProjectRequest struct {
	ProjectKey  string `json:"project_key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	OwnerUserID string `json:"owner_user_id,omitempty"`
	StartDate   string `json:"start_date,omitempty"` // YYYY-MM-DD
	EndDate     string `json:"end_date,omitempty"`   // YYYY-MM-DD
}

type UpdateProjectRequest struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	OwnerUserID string `json:"owner_user_id,omitempty"`
	Status      string `json:"status,omitempty"`     // ACTIVE | ARCHIVED
	StartDate   string `json:"start_date,omitempty"` // YYYY-MM-DD
	EndDate     string `json:"end_date,omitempty"`   // YYYY-MM-DD
}

type ProjectResponse struct {
	ID          string `json:"id"`
	ProjectKey  string `json:"project_key"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"`
	OwnerUserID string `json:"owner_user_id,omitempty"`
	StartDate   string `json:"start_date,omitempty"`
	EndDate     string `json:"end_date,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type ListProjectsRequest struct {
	Status   string `form:"status,optional"`
	Page     int    `form:"page,optional"`
	PageSize int    `form:"page_size,optional"`
}

type ListProjectsResponse struct {
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	List     []ProjectResponse `json:"list"`
}

type ProjectPathRequest struct {
	ProjectID string `path:"project_id"`
}

// ---- Requirement types ----

type CreateRequirementRequest struct {
	ProjectID         string `json:"project_id"`
	Title             string `json:"title"`
	Description       string `json:"description"`
	Priority          string `json:"priority,optional"` // P0 P1 P2 P3
	PmUserID          string `json:"pm_user_id,omitempty"`
	ProposerUserID    string `json:"proposer_user_id,omitempty"`
	ExpectedReleaseAt string `json:"expected_release_at,omitempty"` // RFC3339
}

type UpdateRequirementRequest struct {
	ProjectID         string `json:"project_id,omitempty"`
	Title             string `json:"title,omitempty"`
	Description       string `json:"description,omitempty"`
	Priority          string `json:"priority,omitempty"`
	PmUserID          string `json:"pm_user_id,omitempty"`
	ProposerUserID    string `json:"proposer_user_id,omitempty"`
	ExpectedReleaseAt string `json:"expected_release_at,omitempty"`
}

type RequirementResponse struct {
	ID                string                      `json:"id"`
	RequirementNo     string                      `json:"requirement_no"`
	ProjectID         string                      `json:"project_id,omitempty"`
	PmUserID          string                      `json:"pm_user_id,omitempty"`
	ProposerUserID    string                      `json:"proposer_user_id,omitempty"`
	Title             string                      `json:"title"`
	Description       string                      `json:"description"`
	Priority          string                      `json:"priority"`
	Status            string                      `json:"status"`
	CurrentPhaseCode  string                      `json:"current_phase_code"`
	Members           []LifecycleProjectRoleGroup `json:"members"`
	Summary           string                      `json:"summary"`
	ExpectedReleaseAt string                      `json:"expected_release_at,omitempty"`
	StartedAt         string                      `json:"started_at,omitempty"`
	CompletedAt       string                      `json:"completed_at,omitempty"`
	TerminatedAt      string                      `json:"terminated_at,omitempty"`
	CreatedAt         string                      `json:"created_at"`
	UpdatedAt         string                      `json:"updated_at"`
}

type ListRequirementsRequest struct {
	ProjectID string `form:"project_id,optional"`
	Status    string `form:"status,optional"`
	Priority  string `form:"priority,optional"`
	Page      int    `form:"page,optional"`
	PageSize  int    `form:"page_size,optional"`
}

type ListRequirementsResponse struct {
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	List     []RequirementResponse `json:"list"`
}

type RequirementPathRequest struct {
	RequirementID string `path:"requirement_id"`
}

type UpdateRequirementStatusRequest struct {
	Status string `json:"status"` // PENDING ACTIVE DONE TERMINATED
}

type UpdateRequirementStatusResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// ---- Requirement Participant types ----

type AddParticipantRequest struct {
	UserID    string `json:"user_id"`
	RoleID    string `json:"role_id"`
	IsPrimary bool   `json:"is_primary,omitempty"`
	SortOrder int    `json:"sort_order,omitempty"`
}

type ParticipantResponse struct {
	ID            string `json:"id"`
	RequirementID string `json:"requirement_id"`
	UserID        string `json:"user_id"`
	RoleID        string `json:"role_id"`
	IsPrimary     bool   `json:"is_primary"`
	SortOrder     int    `json:"sort_order"`
	JoinedAt      string `json:"joined_at,omitempty"`
	CreatedAt     string `json:"created_at"`
}

type ListParticipantsResponse struct {
	List []ParticipantResponse `json:"list"`
}

type ParticipantPathRequest struct {
	RequirementID string `path:"requirement_id"`
	ParticipantID string `path:"participant_id"`
}

// ---- Requirement Phase types ----

type CreatePhaseRequest struct {
	PhaseCode   string `json:"phase_code"` // START|RESEARCH|DESIGN|IMPLEMENT|ACCEPTANCE|TEST|PRE_RELEASE|RELEASE
	PhaseName   string `json:"phase_name"`
	PhaseOrder  int    `json:"phase_order"` // 1-6
	OwnerRoleID string `json:"owner_role_id,omitempty"`
	Status      string `json:"status,omitempty"`
}

type UpdatePhaseRequest struct {
	Status          string  `json:"status,omitempty"`
	ProgressPercent float64 `json:"progress_percent,omitempty"`
	Summary         string  `json:"summary,omitempty"`
	OwnerRoleID     string  `json:"owner_role_id,omitempty"`
}

type PhaseResponse struct {
	ID              string  `json:"id"`
	RequirementID   string  `json:"requirement_id"`
	PhaseCode       string  `json:"phase_code"`
	PhaseName       string  `json:"phase_name"`
	PhaseOrder      int     `json:"phase_order"`
	Status          string  `json:"status"`
	ProgressPercent float64 `json:"progress_percent"`
	OwnerRoleID     string  `json:"owner_role_id,omitempty"`
	StartedAt       string  `json:"started_at,omitempty"`
	CompletedAt     string  `json:"completed_at,omitempty"`
	Summary         string  `json:"summary,omitempty"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

type ListPhasesResponse struct {
	List []PhaseResponse `json:"list"`
}

type PhasePathRequest struct {
	RequirementID string `path:"requirement_id"`
	PhaseID       string `path:"phase_id"`
}

// ---- Requirement Node types ----

type CreateNodeRequest struct {
	RequirementPhaseID string `json:"requirement_phase_id"`
	RoleID             string `json:"role_id"`
	NodeCode           string `json:"node_code"`
	Title              string `json:"title"`
	NodeType           string `json:"node_type"`
	SortOrder          int    `json:"sort_order"`
	CanSkip            bool   `json:"can_skip,omitempty"`
	SkillID            string `json:"skill_id,omitempty"`
	AssigneeUserID     string `json:"assignee_user_id,omitempty"`
	PromptTemplate     string `json:"prompt_template,omitempty"`
}

type UpdateNodeRequest struct {
	Title          string `json:"title,omitempty"`
	Status         string `json:"status,omitempty"` // pending|active|done|skipped
	AssigneeUserID string `json:"assignee_user_id,omitempty"`
	PromptTemplate string `json:"prompt_template,omitempty"`
	InputContext   string `json:"input_context,omitempty"`
	OutputSummary  string `json:"output_summary,omitempty"`
}

type NodeResponse struct {
	ID                 string `json:"id"`
	RequirementID      string `json:"requirement_id"`
	RequirementPhaseID string `json:"requirement_phase_id"`
	RoleID             string `json:"role_id"`
	NodeCode           string `json:"node_code"`
	Title              string `json:"title"`
	NodeType           string `json:"node_type"`
	Status             string `json:"status"`
	SortOrder          int    `json:"sort_order"`
	CanSkip            bool   `json:"can_skip"`
	SkillID            string `json:"skill_id,omitempty"`
	AssigneeUserID     string `json:"assignee_user_id,omitempty"`
	StartedAt          string `json:"started_at,omitempty"`
	CompletedAt        string `json:"completed_at,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

type ListNodesResponse struct {
	List []NodeResponse `json:"list"`
}

type NodePathRequest struct {
	PhaseID string `path:"phase_id"`
	NodeID  string `path:"node_id"`
}

// ---- Requirement Task (requirement_tasks table) types ----

type CreateRequirementTaskRequest struct {
	RequirementID     string `json:"requirement_id"`
	RequirementNodeID string `json:"requirement_node_id"`
	SkillID           string `json:"skill_id,omitempty"`
	Prompt            string `json:"prompt"`
	InputPayload      string `json:"input_payload,omitempty"`
	TaskType          string `json:"task_type,omitempty"`
	TriggerSource     string `json:"trigger_source,omitempty"`
}

type UpdateRequirementTaskRequest struct {
	Status            string `json:"status,omitempty"` // pending|running|success|failed|cancelled
	ResultSummary     string `json:"result_summary,omitempty"`
	GeneratedMaterial string `json:"generated_material,omitempty"`
	ErrorMessage      string `json:"error_message,omitempty"`
}

type RequirementTaskResponse struct {
	ID                string `json:"id"`
	TaskNo            string `json:"task_no"`
	RequirementID     string `json:"requirement_id"`
	RequirementNodeID string `json:"requirement_node_id"`
	SkillID           string `json:"skill_id,omitempty"`
	TaskType          string `json:"task_type"`
	Status            string `json:"status"`
	TriggerSource     string `json:"trigger_source"`
	StartedAt         string `json:"started_at,omitempty"`
	FinishedAt        string `json:"finished_at,omitempty"`
	ErrorMessage      string `json:"error_message,omitempty"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type ListRequirementTasksRequest struct {
	RequirementID     string `form:"requirement_id,optional"`
	RequirementNodeID string `form:"requirement_node_id,optional"`
	Status            string `form:"status,optional"`
	Page              int    `form:"page,optional"`
	PageSize          int    `form:"page_size,optional"`
}

type ListRequirementTasksResponse struct {
	Total    int64                     `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"page_size"`
	List     []RequirementTaskResponse `json:"list"`
}

type RequirementTaskPathRequest struct {
	TaskID string `path:"task_id"`
}

// ---- Requirement Asset types ----

type CreateAssetRequest struct {
	RequirementID      string `json:"requirement_id"`
	ProjectID          string `json:"project_id,omitempty"`
	RequirementPhaseID string `json:"requirement_phase_id,omitempty"`
	RequirementNodeID  string `json:"requirement_node_id,omitempty"`
	RequirementTaskID  string `json:"requirement_task_id,omitempty"`
	DocumentID         string `json:"document_id,omitempty"`
	AssetType          string `json:"asset_type"` // DOCUMENT|ATTACHMENT|LINK|IMAGE|ARCHIVE|TASK_OUTPUT
	Title              string `json:"title"`
	Description        string `json:"description,omitempty"`
	StorageURL         string `json:"storage_url,omitempty"`
	MimeType           string `json:"mime_type,omitempty"`
	SizeBytes          int64  `json:"size_bytes,omitempty"`
	SourceType         string `json:"source_type,omitempty"`
	SortOrder          int    `json:"sort_order,omitempty"`
	Tags               string `json:"tags,omitempty"`
}

type UpdateAssetRequest struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	StorageURL  string `json:"storage_url,omitempty"`
	IsLatest    *bool  `json:"is_latest,omitempty"`
}

type AssetResponse struct {
	ID                 string `json:"id"`
	RequirementID      string `json:"requirement_id"`
	ProjectID          string `json:"project_id,omitempty"`
	RequirementPhaseID string `json:"requirement_phase_id,omitempty"`
	RequirementNodeID  string `json:"requirement_node_id,omitempty"`
	RequirementTaskID  string `json:"requirement_task_id,omitempty"`
	DocumentID         string `json:"document_id,omitempty"`
	AssetType          string `json:"asset_type"`
	Title              string `json:"title"`
	Description        string `json:"description,omitempty"`
	StorageURL         string `json:"storage_url,omitempty"`
	MimeType           string `json:"mime_type,omitempty"`
	SizeBytes          int64  `json:"size_bytes,omitempty"`
	SourceType         string `json:"source_type"`
	SortOrder          int    `json:"sort_order"`
	IsLatest           bool   `json:"is_latest"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

type ListAssetsRequest struct {
	RequirementID      string `form:"requirement_id,optional"`
	RequirementPhaseID string `form:"requirement_phase_id,optional"`
	AssetType          string `form:"asset_type,optional"`
	Page               int    `form:"page,optional"`
	PageSize           int    `form:"page_size,optional"`
}

type ListAssetsResponse struct {
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	List     []AssetResponse `json:"list"`
}

type AssetPathRequest struct {
	AssetID string `path:"asset_id"`
}

// ===== 通用 Task 类型 =====

type CreateTaskReq struct {
	WorkItemId     string   `json:"workItemId"`
	SkillIDs       []string `json:"skillIds,optional"`
	AgentIDs       []string `json:"agentIds,optional"`
	Prompt         string   `json:"prompt,optional"`
	TriggerSource  string   `json:"triggerSource,optional"`
	LaunchPlatform string   `json:"launchPlatform,optional"`
}

type CreateTaskResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    CreateTaskData `json:"data"`
}

type CreateTaskData struct {
	Id     string `json:"id"`
	TaskNo string `json:"taskNo"`
	Status string `json:"status"`
}
