package types

// ──────────────────────────────────────────────────
// 评论/备注 & @提及 — 类型定义
// 来源：需求【7期】增加评论/备注，可以@对应同学 (V2)
// Spec：docs/specs/FUNC-c0m7-comment-mention.spec.md
// ──────────────────────────────────────────────────

// CommentEntityType 评论挂载实体类型。
type CommentEntityType string

const (
	// CommentEntityTypeRequirement 挂载在需求上（当前唯一支持）。
	CommentEntityTypeRequirement CommentEntityType = "requirement"
	// CommentEntityTypeCard 挂载在卡片上（预留扩展）。
	CommentEntityTypeCard CommentEntityType = "card"

	// 项目
	CommentEntityTypeProject CommentEntityType = "project"

	// bug / issue
	CommentEntityTypeBug   CommentEntityType = "bug"
	CommentEntityTypeIssue CommentEntityType = "issue"
)

// 评论内容约束。
const (
	CommentContentMaxLength = 5000
	CommentMaxReplyDepth    = 1
	CommentDefaultPageSize  = 20
	CommentMaxPageSize      = 100
)

// ──────────────────────────────────────────────────
// 请求类型
// ──────────────────────────────────────────────────

// CreateCommentRequest 发表评论请求。
// RequirementID 从 URL path 获取，不在 body 中重复。
type CreateCommentRequest struct {
	Content          string   `json:"content"`                    // 必填，trim 后 1~5000 字符
	EntityType       string   `json:"entityType,omitempty"`       // 可选，requirement/card/project/issue
	EntityID         string   `json:"entityId,omitempty"`         // 可选，挂载实体 ID
	ParentID         *string  `json:"parentId,omitempty"`         // 可选，回复某条评论
	MentionedUserIDs []string `json:"mentionedUserIds,omitempty"` // 可选，被@的用户 ID
}

// PatchCommentRequest 编辑评论请求。
type PatchCommentRequest struct {
	Content          *string  `json:"content,omitempty"`          // 可选，更新内容
	MentionedUserIDs []string `json:"mentionedUserIds,omitempty"` // 可选，更新@列表
}

// ListCommentsQuery 评论列表查询参数。
type ListCommentsQuery struct {
	EntityType string `form:"entityType,optional"` // requirement/card/project/issue
	EntityID   string `form:"entityId,optional"`   // 挂载实体 ID
	Page       int    `form:"page,optional"`
	PageSize   int    `form:"pageSize,optional"`
	ParentID   string `form:"parentId,optional"` // 空=顶层评论；传 comment id 查楼中楼
}

// CommentPathRequest URL 路径参数：需求 ID + 评论 ID。
type CommentPathRequest struct {
	RequirementID string `path:"id"`
	CommentID     string `path:"commentId"`
}

type GenericCommentPathRequest struct {
	CommentID string `path:"commentId"`
}

// RequirementCommentPathRequest 仅需需求 ID 的路径参数（创建/列表）。
type RequirementCommentPathRequest struct {
	RequirementID string `path:"id"`
}

// ──────────────────────────────────────────────────
// 响应类型
// ──────────────────────────────────────────────────

// Comment 单条评论响应对象。
type Comment struct {
	ID             string                 `json:"id"`
	RequirementID  string                 `json:"requirementId"`            // 所属需求 ID
	EntityType     CommentEntityType      `json:"entityType"`               // 挂载类型（当前固定 "requirement"）
	ParentID       *string                `json:"parentId"`                 // 父评论 ID，nil=顶层
	Content        string                 `json:"content"`                  // 评论内容
	Author         *LifecycleUserSummary  `json:"author"`                   // 评论者
	MentionedUsers []LifecycleUserSummary `json:"mentionedUsers,omitempty"` // 被@的用户
	ReplyCount     int                    `json:"replyCount"`               // 直接子评论数（仅顶层评论）
	CreatedAt      int64                  `json:"createdAt"`
	UpdatedAt      int64                  `json:"updatedAt"`
}

// CommentsResponse 评论列表响应。
type CommentsResponse struct {
	RequirementID string    `json:"requirementId"`
	List          []Comment `json:"list"`
	Total         int       `json:"total"`
	Page          int       `json:"page"`
	PageSize      int       `json:"pageSize"`
}

type GeneralCommentsResponse struct {
	List     []GeneralComment `json:"list"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}
type GeneralComment struct {
	ID             string                 `json:"id"`
	EntityId       string                 `json:"entityId"`                 // 所属需求 ID
	EntityType     CommentEntityType      `json:"entityType"`               // 挂载类型（当前固定 "requirement"）
	ParentID       *string                `json:"parentId"`                 // 父评论 ID，nil=顶层
	Content        string                 `json:"content"`                  // 评论内容
	Author         *LifecycleUserSummary  `json:"author"`                   // 评论者
	MentionedUsers []LifecycleUserSummary `json:"mentionedUsers,omitempty"` // 被@的用户
	ReplyCount     int                    `json:"replyCount"`               // 直接子评论数（仅顶层评论）
	CreatedAt      int64                  `json:"createdAt"`
	UpdatedAt      int64                  `json:"updatedAt"`
}
