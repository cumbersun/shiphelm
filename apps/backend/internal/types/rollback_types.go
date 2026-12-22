package types

// RollbackReason 回滚原因枚举
type RollbackReason string

const (
	RollbackReasonRequirementChange RollbackReason = "REQUIREMENT_CHANGE"
	RollbackReasonMistake           RollbackReason = "MISTAKE"
	RollbackReasonOther             RollbackReason = "OTHER"
)

// RollbackCardRequest 回滚卡片请求
type RollbackCardRequest struct {
	ID             string         `path:"id"`
	CardID         string         `path:"cardId"`
	RollbackReason RollbackReason `json:"rollbackReason"`
	ReasonDetail   string         `json:"reasonDetail"`
}

// RollbackCardResponse 回滚卡片响应
// AffectedCardIds：因依赖被重置的下游已完成卡片（不含本卡）；本卡状态见 requirement.cards。
type RollbackCardResponse struct {
	OK              bool                  `json:"ok"`
	Requirement     *LifecycleRequirement `json:"requirement"`
	AffectedCardIds []string              `json:"affectedCardIds"`
}

// RollbackPreviewRequest 回滚预览请求
type RollbackPreviewRequest struct {
	ID     string `path:"id"`
	CardID string `path:"cardId"`
}

// AffectedCardPreview 受影响卡片预览
type AffectedCardPreview struct {
	CardID      string `json:"cardId"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	StatusText  string `json:"statusText"`
	PhaseCode   string `json:"phaseCode"`
	PhaseName   string `json:"phaseName"`
	IsSamePhase bool   `json:"isSamePhase"`
}

// RollbackPreviewResponse 回滚预览响应
type RollbackPreviewResponse struct {
	HasDownstreamDone bool                    `json:"hasDownstreamDone"`
	AffectedCards     []AffectedCardPreview   `json:"affectedCards"`
}

// TerminateAndCreateRequest 终止并创建关联需求请求
type TerminateAndCreateRequest struct {
	ID              string `path:"id"`
	TerminateReason string `json:"terminateReason"`
}

// TerminateAndCreateResponse 终止并创建关联需求响应
type TerminateAndCreateResponse struct {
	OldRequirementID string                  `json:"oldRequirementId"`
	NewRequirementID string                  `json:"newRequirementId"`
	NewRequirement   *LifecycleRequirement   `json:"newRequirement"`
}

// AuditLogQuery 审计日志查询请求
type AuditLogQuery struct {
	ResourceType   string `form:"resourceType,optional"`
	ResourceID     string `form:"resourceId,optional"`
	ActionType     string `form:"actionType,optional"`
	Page           int    `form:"page,optional"`
	PageSize       int    `form:"pageSize,optional"`
}

// AuditDisplayField 审计日志展示字段
type AuditDisplayField struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Value      any    `json:"value"`
	Type       string `json:"type"`
	IsRichText bool   `json:"isRichText,omitempty"`
}

// AuditLogItem 审计日志列表项
type AuditLogItem struct {
	ID           string                 `json:"id"`
	ResourceType string                 `json:"resourceType"`
	ResourceID   *string                `json:"resourceId"`
	ActionType   string                 `json:"actionType"`
	ActorID      string                 `json:"actorId"`
	ActorName    string                 `json:"actorName"`
	ActorAvatarURL string              `json:"actorAvatarUrl,omitempty"`
	CreatedAt    int64                  `json:"createdAt"`
	PrevState    map[string]interface{} `json:"prevState,omitempty"`
	Context      map[string]interface{} `json:"context,omitempty"`
	DisplayFields []AuditDisplayField   `json:"displayFields"`
}

// AuditLogListData 审计日志列表数据
type AuditLogListData struct {
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
	List     []AuditLogItem `json:"list"`
}
