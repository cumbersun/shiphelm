package types

// AgentCommentSearchRequest 是 Agent 查询指定实体顶层评论的受控参数，覆盖 bug/requirement/project 三类实体。
type AgentCommentSearchRequest struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	ParentID   string `json:"parent_id,omitempty"`
	Page       int    `json:"page,omitempty"`
	PageSize   int    `json:"page_size,omitempty"`
}

// AgentCommentListItem 是评论列表条目的 Agent 侧受控投影。
type AgentCommentListItem struct {
	ID               string   `json:"id"`
	EntityType       string   `json:"entity_type"`
	EntityID         string   `json:"entity_id"`
	ParentID         string   `json:"parent_id,omitempty"`
	Content          string   `json:"content"`
	AuthorUserID     string   `json:"author_user_id"`
	AuthorName       string   `json:"author_name"`
	MentionedUserIDs []string `json:"mentioned_user_ids"`
	ReplyCount       int      `json:"reply_count"`
	CreatedAt        string   `json:"created_at"`
}

// AgentCommentSearchResponse 是评论查询的 Agent 侧响应。
type AgentCommentSearchResponse struct {
	Items    []AgentCommentListItem `json:"items"`
	Total    int                    `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"page_size"`
}

// AgentCommentSaveArguments 为 Agent 新增顶层评论的受控参数，覆盖 bug/requirement/project 三类实体。
type AgentCommentSaveArguments struct {
	EntityType       string   `json:"entity_type"`
	EntityID         string   `json:"entity_id"`
	Content          string   `json:"content"`
	MentionedUserIDs []string `json:"mentioned_user_ids,omitempty"`
}

type AgentCommentSaveRequest = AgentWriteRequest
