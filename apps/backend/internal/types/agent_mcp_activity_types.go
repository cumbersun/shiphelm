package types

// AgentActivityAttachment 是动态区附件的 Agent 侧受控投影。
// 不下发存储 URL：签名地址走 codrive.activity.attachment.get 单独换取，
// 免得整份列表里散落一堆长期有效的直链。
type AgentActivityAttachment struct {
	ID          string `json:"id"`
	FileName    string `json:"file_name"`
	FileSize    int64  `json:"file_size"`
	ContentType string `json:"content_type"`
}

// AgentActivityItem 把动态区的四类条目（评论/话题/回复/系统事件）压成同一种形状。
//
// 刻意不按类型分成四个结构：模型每多认一种返回形状就多一分挑错字段的机会，
// 而这四类在阅读时的语义高度重合——谁、什么时候、说了什么/做了什么。
// 差异用 item_type 表达，类型专属字段（话题的 title/status、回复的 parent_*、
// 系统事件的 event_type）按需出现。
type AgentActivityItem struct {
	ID         string `json:"id"`
	ItemType   string `json:"item_type"`
	ObjectType string `json:"object_type"`
	ObjectID   string `json:"object_id"`
	// Content 对评论/话题/回复是 markdown 正文；对系统事件是后端已脱敏的一句话摘要。
	Content          string                    `json:"content"`
	Title            string                    `json:"title,omitempty"`
	Status           string                    `json:"status,omitempty"`
	AuthorUserID     string                    `json:"author_user_id,omitempty"`
	AuthorName       string                    `json:"author_name,omitempty"`
	MentionedUserIDs []string                  `json:"mentioned_user_ids"`
	Attachments      []AgentActivityAttachment `json:"attachments"`
	ReplyCount       int                       `json:"reply_count"`
	ParentItemID     string                    `json:"parent_item_id,omitempty"`
	ParentItemType   string                    `json:"parent_item_type,omitempty"`
	EventType        string                    `json:"event_type,omitempty"`
	Edited           bool                      `json:"edited,omitempty"`
	Deleted          bool                      `json:"deleted,omitempty"`
	OccurredAt       string                    `json:"occurred_at"`
	UpdatedAt        string                    `json:"updated_at,omitempty"`
}

// AgentActivityListRequest 读动态区。不传 parent_item_id 时返回对象时间线，
// 传了则返回该条目下的回复列表——与 codrive.comment.list 的 parent_id 设计同构。
type AgentActivityListRequest struct {
	ObjectType          string   `json:"object_type"`
	ObjectID            string   `json:"object_id"`
	ParentItemType      string   `json:"parent_item_type,omitempty"`
	ParentItemID        string   `json:"parent_item_id,omitempty"`
	ItemTypes           []string `json:"item_types,omitempty"`
	IncludeSystemEvents *bool    `json:"include_system_events,omitempty"`
	Cursor              string   `json:"cursor,omitempty"`
	PageSize            int      `json:"page_size,omitempty"`
}

type AgentActivityListResponse struct {
	ObjectType string              `json:"object_type"`
	ObjectID   string              `json:"object_id"`
	Items      []AgentActivityItem `json:"items"`
	NextCursor string              `json:"next_cursor,omitempty"`
	HasMore    bool                `json:"has_more"`
}

// AgentActivityAttachmentInput 是随动态一起提交的附件。
// 走 base64 内联而不是"先传附件拿 id、再引用"两步：对标 Linear create_attachment
// 的一步到位，少一次往返，也少一类"传了附件忘引用/引用错 id"的模型失败模式。
type AgentActivityAttachmentInput struct {
	FileName      string `json:"file_name"`
	ContentBase64 string `json:"content_base64"`
	ContentType   string `json:"content_type,omitempty"`
}

// AgentActivitySaveArguments 建/改动态区条目。传 id 即更新（Linear save_comment 同款语义）。
type AgentActivitySaveArguments struct {
	ID               string                         `json:"id,omitempty"`
	ItemType         string                         `json:"item_type"`
	ObjectType       string                         `json:"object_type,omitempty"`
	ObjectID         string                         `json:"object_id,omitempty"`
	ParentItemType   string                         `json:"parent_item_type,omitempty"`
	ParentItemID     string                         `json:"parent_item_id,omitempty"`
	Title            string                         `json:"title,omitempty"`
	Content          string                         `json:"content,omitempty"`
	Status           string                         `json:"status,omitempty"`
	MentionedUserIDs []string                       `json:"mentioned_user_ids,omitempty"`
	Attachments      []AgentActivityAttachmentInput `json:"attachments,omitempty"`
	// RetainedAttachmentIDs 只在更新时有意义：列出要保留的既有附件 ID，
	// 未列出的会被摘除。用指针区分"没传这个字段"（保持原样）与"传了空数组"（全部摘除）。
	RetainedAttachmentIDs *[]string `json:"retained_attachment_ids,omitempty"`
}

type AgentActivitySaveRequest = AgentWriteRequest

// AgentActivityAttachmentURL 是附件签名下载地址。
type AgentActivityAttachmentURL struct {
	AttachmentID string `json:"attachment_id"`
	URL          string `json:"url"`
}
