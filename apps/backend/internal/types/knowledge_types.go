package types

// GitLabTestConnectionRequest POST /api/gitlab/test-connection
type GitLabTestConnectionRequest struct {
	BaseURL string `json:"baseUrl"`
	Token   string `json:"token"`
}

// SetKnowledgeSourceRequest PATCH /api/projects/:id/knowledge-source
type SetKnowledgeSourceRequest struct {
	RepoURL  string `json:"repoUrl"`
	Branch   string `json:"branch"`
	Provider string `json:"provider"`
}

// KnowledgeSourceResponse 知识源配置响应
type KnowledgeSourceResponse struct {
	ID           string `json:"id"`
	ProjectID    string `json:"projectId"`
	RepoURL      string `json:"repoUrl"`
	Branch       string `json:"branch"`
	Provider     string `json:"provider"`
	SyncStatus   string `json:"syncStatus"`
	LastSyncedAt *int64 `json:"lastSyncedAt"`
	LastCommit   string `json:"lastCommit"`
	CreatedAt    int64  `json:"createdAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// KnowledgeOverviewResponse GET /api/projects/:id/knowledge/overview
type KnowledgeOverviewResponse struct {
	DocumentCount    int64  `json:"documentCount"`
	TraceCount       int64  `json:"traceCount"`
	ActiveTraceCount int64  `json:"activeTraceCount"`
	LastSyncedAt     *int64 `json:"lastSyncedAt"`
	LastCommit       string `json:"lastCommit"`
	SyncStatus       string `json:"syncStatus"`
}

// KnowledgeDocumentListRequest GET /api/projects/:id/knowledge/documents query 参数
type KnowledgeDocumentListRequest struct {
	DocType  string `json:"docType"`
	TraceID  string `json:"traceId"`
	Keyword  string `json:"keyword"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}

// KnowledgeDocumentSummary 列表中单条文档摘要
type KnowledgeDocumentSummary struct {
	ID           string   `json:"id"`
	DocType      string   `json:"docType"`
	TraceID      string   `json:"traceId"`
	Path         string   `json:"path"`
	Title        string   `json:"title"`
	Summary      string   `json:"summary"`
	Tags         []string `json:"tags"`
	SourceCommit string   `json:"sourceCommit"`
	UpdatedAt    int64    `json:"updatedAt"`
}

// KnowledgeDocumentListResponse 文档列表响应
type KnowledgeDocumentListResponse struct {
	List     []KnowledgeDocumentSummary `json:"list"`
	Total    int64                      `json:"total"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"pageSize"`
}

// KnowledgeDocumentDetail 文档详情
type KnowledgeDocumentDetail struct {
	ID              string   `json:"id"`
	ProjectID       string   `json:"projectId"`
	DocType         string   `json:"docType"`
	TraceID         string   `json:"traceId"`
	Path            string   `json:"path"`
	Title           string   `json:"title"`
	Summary         string   `json:"summary"`
	Tags            []string `json:"tags"`
	ContentRaw      string   `json:"contentRaw"`
	ContentRendered string   `json:"contentRendered"`
	SourceCommit    string   `json:"sourceCommit"`
	UpdatedAt       int64    `json:"updatedAt"`
	CreatedAt       int64    `json:"createdAt"`
}

// KnowledgeTraceListRequest GET /api/projects/:id/knowledge/traces query 参数
type KnowledgeTraceListRequest struct {
	Status   string `json:"status"`
	Keyword  string `json:"keyword"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}

// KnowledgeTraceSummary Trace 列表中单条摘要
type KnowledgeTraceSummary struct {
	ID        string   `json:"id"`
	TraceID   string   `json:"traceId"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Roles     []string `json:"roles"`
	TracePath string   `json:"tracePath"`
	UpdatedAt int64    `json:"updatedAt"`
}

// KnowledgeTraceListResponse Trace 列表响应
type KnowledgeTraceListResponse struct {
	List     []KnowledgeTraceSummary `json:"list"`
	Total    int64                   `json:"total"`
	Page     int                     `json:"page"`
	PageSize int                     `json:"pageSize"`
}

// KnowledgeTraceDetail Trace 详情（含聚合的各类文档内容）
type KnowledgeTraceDetail struct {
	ID        string                    `json:"id"`
	ProjectID string                    `json:"projectId"`
	TraceID   string                    `json:"traceId"`
	Title     string                    `json:"title"`
	Status    string                    `json:"status"`
	Roles     []string                  `json:"roles"`
	TracePath string                    `json:"tracePath"`
	StateJSON map[string]any            `json:"stateJson"`
	Documents []KnowledgeDocumentDetail `json:"documents"`
	UpdatedAt int64                     `json:"updatedAt"`
	CreatedAt int64                     `json:"createdAt"`
}
