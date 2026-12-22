package types

import bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"

// ActivityObjectType identifies the business object that owns a Moments timeline.
type ActivityObjectType string

const (
	ActivityObjectTypeRequirement ActivityObjectType = "requirement"
	ActivityObjectTypeTask        ActivityObjectType = "task"
	ActivityObjectTypeProject     ActivityObjectType = "project"
	ActivityObjectTypeBug         ActivityObjectType = "bug"
	ActivityObjectTypeMission     ActivityObjectType = "mission"
	ActivityObjectTypeFeedback    ActivityObjectType = "feedback"
)

// Activity item discriminators used by the unified timeline.
const (
	ActivityItemTypeComment     = "comment"
	ActivityItemTypeTopic       = "topic"
	ActivityItemTypeReply       = "reply"
	ActivityItemTypeSystemEvent = "system_event"
)

const (
	ActivityContentFormatMarkdown     = "markdown"
	ActivityContentFormatHTML         = "html"
	ActivityCommentPlainTextMaxLength = 5000
	ActivityTopicPlainTextMaxLength   = 5000
	ActivityTopicTitleMaxLength       = 100
	ActivityDefaultPageSize           = 20
	ActivityMaxPageSize               = 50
	ActivityDefaultReplyPreviewLimit  = 2
	ActivityMaxReplyPreviewLimit      = 5

	// Topic subType values
	ActivityTopicSubTypeProgress = "progress"
)

type ActivityTimelineQuery struct {
	ObjectType          string `form:"objectType"`
	ObjectID            string `form:"objectId"`
	IncludeSystemEvents string `form:"includeSystemEvents,optional"`
	IncludeReplyPreview string `form:"includeReplyPreview,optional"`
	ReplyPreviewLimit   int    `form:"replyPreviewLimit,optional"`
	ItemTypes           string `form:"itemTypes,optional"`
	Cursor              string `form:"cursor,optional"`
	PageSize            int    `form:"pageSize,optional"`

	IncludeCollabSyncTargets bool `form:"includeCollabSyncTargets,optional"`
}

type ActivityRepliesQuery struct {
	Cursor   string `form:"cursor,optional"`
	PageSize int    `form:"pageSize,optional"`
}

type CreateActivityCommentRequest struct {
	ClientRequestID string                       `json:"clientRequestId,omitempty"`
	CollabSync      *ActivityCollabSyncOnPublish `json:"collabSync,omitempty"`

	ObjectType       string                    `json:"objectType"`
	ObjectID         string                    `json:"objectId"`
	Content          string                    `json:"content"`
	ContentFormat    string                    `json:"contentFormat"`
	MentionedUserIDs []string                  `json:"mentionedUserIds,omitempty"`
	Attachments      []ActivityAttachmentInput `json:"attachments,omitempty"`
	// UserType 可选；为 "abee" 时评论作者记为系统角色 Abee。
	UserType string `json:"userType,omitempty"`
}

type CreateActivityTopicRequest struct {
	ObjectType       string                    `json:"objectType"`
	ObjectID         string                    `json:"objectId"`
	Title            string                    `json:"title"`
	Content          string                    `json:"content"`
	ContentFormat    string                    `json:"contentFormat"`
	MentionedUserIDs []string                  `json:"mentionedUserIds,omitempty"`
	Attachments      []ActivityAttachmentInput `json:"attachments,omitempty"`
	// SubType topic 业务子分类，如 "progress"（最新进展）、"meeting"（会议纪要）等。
	SubType string `json:"subType,omitempty"`
	// RiskType 健康度风险，仅 subType=progress 时有效，值须为 normal/at_risk/off_track。
	RiskType string `json:"riskType,omitempty"`
}

type CreateActivityReplyRequest struct {
	// Recognize an obsolete sync request so the handler can reject it explicitly.
	CollabSync *ActivityCollabSyncOnPublish `json:"collabSync,omitempty"`

	// Optional retry identity; scoped to the authenticated author.
	ClientRequestID  string                    `json:"clientRequestId,omitempty"`
	Content          string                    `json:"content"`
	ContentFormat    string                    `json:"contentFormat"`
	MentionedUserIDs []string                  `json:"mentionedUserIds,omitempty"`
	Attachments      []ActivityAttachmentInput `json:"attachments,omitempty"`
	// UserType 可选；为 "abee" 时回复作者记为系统角色 Abee。
	UserType string `json:"userType,omitempty"`
}

type UpdateActivityCommentRequest struct {
	Content               string                    `json:"content"`
	ContentFormat         string                    `json:"contentFormat"`
	MentionedUserIDs      []string                  `json:"mentionedUserIds,omitempty"`
	Attachments           []ActivityAttachmentInput `json:"attachments,omitempty"`
	RetainedAttachmentIDs *[]string                 `json:"retainedAttachmentIds,omitempty"`
}

type UpdateActivityTopicRequest struct {
	Title            *string  `json:"title,omitempty"`
	Content          *string  `json:"content,omitempty"`
	ContentFormat    string   `json:"contentFormat"`
	MentionedUserIDs []string `json:"mentionedUserIds,omitempty"`
	Status           *string  `json:"status,omitempty"`
	// RiskType 健康度风险，仅 subType=progress 时可传，传则校验后更新 detail。
	RiskType *string `json:"riskType,omitempty"`
}

type UpdateActivityReplyRequest struct {
	Content               string                    `json:"content"`
	ContentFormat         string                    `json:"contentFormat"`
	MentionedUserIDs      []string                  `json:"mentionedUserIds,omitempty"`
	Attachments           []ActivityAttachmentInput `json:"attachments,omitempty"`
	RetainedAttachmentIDs *[]string                 `json:"retainedAttachmentIds,omitempty"`
}

type ActivityTimelineResponse struct {
	ObjectType    string                      `json:"objectType"`
	ObjectID      string                      `json:"objectId"`
	RequirementID string                      `json:"requirementId,omitempty"`
	SpaceID       string                      `json:"spaceId,omitempty"`
	Items         []ActivityTimelineItem      `json:"items"`
	NextCursor    string                      `json:"nextCursor,omitempty"`
	HasMore       bool                        `json:"hasMore"`
	Permissions   ActivityTimelinePermissions `json:"permissions"`
	ServerTime    int64                       `json:"serverTime"`

	CollabSyncTargets *ActivityCollabSyncTargets `json:"collabSyncTargets,omitempty"`
}

type ActivityCollabSyncTargets struct {
	State  string                    `json:"state"`
	Groups []ActivityCollabSyncGroup `json:"groups"`
}

type ActivityCollabSyncGroup struct {
	ChatID string `json:"chatId"`
	Name   string `json:"name"`
}

type ActivityCollabSyncOnPublish struct {
	TargetChatIDs []string `json:"targetChatIds"`
}

type ActivityCollabSyncRequest struct {
	TargetChatIDs    []string         `json:"targetChatIds"`
	RetryGenerations map[string]int64 `json:"retryGenerations,optional"`
}

type ActivityCollabReconcileRequest struct {
	ChatID     string `json:"chatId"`
	Generation int64  `json:"generation"`
	Outcome    string `json:"outcome"`
	MessageID  string `json:"messageId,omitempty"`
	SentAt     int64  `json:"sentAt,omitempty"`
	Evidence   string `json:"evidence"`
}

type ActivityCollabSyncStatus struct {
	Failure string                      `json:"failure,omitempty"`
	Targets []ActivityCollabSyncReceipt `json:"targets"`
}

type ActivityCollabSyncReceipt struct {
	ChatID     string `json:"chatId"`
	Name       string `json:"name"`
	State      string `json:"state"`
	Generation int64  `json:"generation"`
	SentAt     int64  `json:"sentAt,omitempty"`
	Failure    string `json:"failure,omitempty"`
}

type ActivityTimelinePermissions struct {
	CanView             bool `json:"canView"`
	CanComment          bool `json:"canComment"`
	CanCreateTopic      bool `json:"canCreateTopic"`
	CanReply            bool `json:"canReply"`
	CanMention          bool `json:"canMention"`
	CanViewSystemEvents bool `json:"canViewSystemEvents"`
}

type ActivityItemVisibility struct {
	Visible      bool   `json:"visible"`
	HiddenReason string `json:"hiddenReason,omitempty"`
}

type ActivityItemPermissions struct {
	CanReply  bool `json:"canReply"`
	CanEdit   bool `json:"canEdit"`
	CanDelete bool `json:"canDelete"`
}

type ActivityActor struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatarUrl,omitempty"`
	UserKey   string `json:"userKey,omitempty"`
	SystemKey string `json:"systemKey,omitempty"`
}

type ActivityMentionUser struct {
	ID        string `json:"id"`
	UserKey   string `json:"userKey,omitempty"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type ActivityRichTextContent struct {
	Format string `json:"format"`
	Raw    string `json:"raw"`
}

type ActivityOrigin struct {
	Type  string `json:"type" bson:"type"`
	RefID string `json:"refId" bson:"ref_id"`
}

type TaskProgressActivityData struct {
	ResultID           string   `json:"resultId" bson:"result_id"`
	ResultType         string   `json:"resultType" bson:"result_type"`
	Urgency            string   `json:"urgency" bson:"urgency"`
	NextHandlerUserID  string   `json:"nextHandlerUserId" bson:"next_handler_user_id"`
	ActionRequired     bool     `json:"actionRequired" bson:"action_required"`
	ActionCode         string   `json:"actionCode" bson:"action_code"`
	ActionText         string   `json:"actionText" bson:"action_text"`
	ReasonText         string   `json:"reasonText" bson:"reason_text"`
	EvidenceCommentIDs []string `json:"evidenceCommentIds" bson:"evidence_comment_ids"`
	EvaluatedAt        string   `json:"evaluatedAt" bson:"evaluated_at"`
	TriggerLocalDate   string   `json:"triggerLocalDate,omitempty" bson:"trigger_local_date,omitempty"`
	AIPluginStatus     string   `json:"aiPluginStatus" bson:"ai_plugin_status"`
	Feedback           *string  `json:"feedback,omitempty" bson:"-"`
}

type BugProgressActivityData struct {
	ResultID           string             `json:"resultId" bson:"result_id"`
	ResultType         string             `json:"resultType" bson:"result_type"`
	Urgency            string             `json:"urgency" bson:"urgency"`
	NextHandlerUserIDs []string           `json:"nextHandlerUserIds" bson:"next_handler_user_ids"`
	ActionRequired     bool               `json:"actionRequired" bson:"action_required"`
	ActionCode         string             `json:"actionCode" bson:"action_code"`
	ActionText         string             `json:"actionText" bson:"action_text"`
	ActionParams       bugv1.ActionParams `json:"actionParams" bson:"action_params"`
	ReasonText         string             `json:"reasonText" bson:"reason_text"`
	Sources            map[string]string  `json:"sources" bson:"sources"`
	EvaluatedAt        string             `json:"evaluatedAt" bson:"evaluated_at"`
	Feedback           *string            `json:"feedback,omitempty" bson:"-"`
}

type ActivityAttachmentInput struct {
	StorageObjectID string `json:"storageObjectId"`
	FileName        string `json:"fileName"`
	FileSize        int64  `json:"fileSize"`
	ContentType     string `json:"contentType"`
}

type ActivityAttachmentData struct {
	ID              string `json:"id"`
	StorageObjectID string `json:"storageObjectId,omitempty"`
	FileName        string `json:"fileName"`
	FileURL         string `json:"fileUrl,omitempty"`
	FileSize        int64  `json:"fileSize"`
	ContentType     string `json:"contentType"`
	CreatedAt       int64  `json:"createdAt"`
}

type ActivityTimelineItem struct {
	ID           string                  `json:"id"`
	ObjectType   string                  `json:"objectType"`
	ObjectID     string                  `json:"objectId"`
	ItemType     string                  `json:"itemType"`
	SubType      string                  `json:"subType,omitempty"`
	OccurredAt   int64                   `json:"occurredAt"`
	CreatedAt    int64                   `json:"createdAt"`
	Sequence     int64                   `json:"sequence"`
	Visibility   ActivityItemVisibility  `json:"visibility"`
	Permissions  ActivityItemPermissions `json:"permissions"`
	ReplyCount   int                     `json:"replyCount"`
	ReplyPreview []ActivityReply         `json:"replyPreview"`

	Author         *ActivityActor           `json:"author,omitempty"`
	Content        *ActivityRichTextContent `json:"content,omitempty"`
	MentionedUsers []ActivityMentionUser    `json:"mentionedUsers,omitempty"`
	Attachments    []ActivityAttachmentData `json:"attachments,omitempty"`
	UpdatedAt      int64                    `json:"updatedAt,omitempty"`
	Edited         bool                     `json:"edited,omitempty"`
	DeletedAt      *int64                   `json:"deletedAt,omitempty"`
	Title          string                   `json:"title,omitempty"`
	Status         string                   `json:"status,omitempty"`

	EventType    string                    `json:"eventType,omitempty"`
	ActionType   string                    `json:"actionType,omitempty"`
	Actor        *ActivityActor            `json:"actor,omitempty"`
	Summary      string                    `json:"summary,omitempty"`
	Detail       any                       `json:"detail,omitempty"`
	DetailTarget any                       `json:"detailTarget,omitempty"`
	Reason       string                    `json:"reason,omitempty"`
	Source       string                    `json:"source,omitempty"`
	Origin       *ActivityOrigin           `json:"origin,omitempty"`
	TaskProgress *TaskProgressActivityData `json:"taskProgress,omitempty"`
	BugProgress  *BugProgressActivityData  `json:"bugProgress,omitempty"`

	CollabSync *ActivityCollabSyncStatus `json:"collabSync,omitempty"`
}

type ActivityReplyTarget struct {
	ID     string        `json:"id"`
	Author ActivityActor `json:"author"`
}

type ActivityReply struct {
	ID             string                   `json:"id"`
	ParentItemID   string                   `json:"parentItemId"`
	ParentItemType string                   `json:"parentItemType"`
	ObjectType     string                   `json:"objectType"`
	ObjectID       string                   `json:"objectId"`
	Author         ActivityActor            `json:"author"`
	Content        ActivityRichTextContent  `json:"content"`
	MentionedUsers []ActivityMentionUser    `json:"mentionedUsers,omitempty"`
	Attachments    []ActivityAttachmentData `json:"attachments,omitempty"`
	CreatedAt      int64                    `json:"createdAt"`
	UpdatedAt      int64                    `json:"updatedAt"`
	Edited         bool                     `json:"edited,omitempty"`
	DeletedAt      *int64                   `json:"deletedAt,omitempty"`
	ReplyTo        *ActivityReplyTarget     `json:"replyTo,omitempty"`
	Permissions    ActivityItemPermissions  `json:"permissions"`
}

type CreateActivityCommentResponse struct {
	Item ActivityTimelineItem `json:"item"`
}

type CreateActivityTopicResponse struct {
	Item ActivityTimelineItem `json:"item"`
}

type CreateActivityReplyResponse struct {
	Reply ActivityReply `json:"reply"`
}

type ActivityRepliesResponse struct {
	ParentItemType string          `json:"parentItemType"`
	ItemID         string          `json:"itemId"`
	Replies        []ActivityReply `json:"replies"`
	NextCursor     string          `json:"nextCursor,omitempty"`
	HasMore        bool            `json:"hasMore"`
}

type ActivityAttachmentURLResponse struct {
	URL string `json:"url"`
}

type ActivityAttachmentPathRequest struct {
	AttachmentID string `path:"attachmentId"`
}

type ActivityStorageObjectPathRequest struct {
	StorageObjectID string `path:"storageObjectId"`
}

// ActivityStorageObjectStatusResponse is used by the composer to detect already-bound
// (non-draft) objects and re-run pre-upload before create/update.
type ActivityStorageObjectStatusResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type ActivityCommentPathRequest struct {
	CommentID string `path:"commentId"`
}

type ActivityTopicPathRequest struct {
	TopicID string `path:"topicId"`
}

type ActivityReplyPathRequest struct {
	ReplyID string `path:"replyId"`
}

type AdminAuditLogsQuery struct {
	ResourceType string `form:"resourceType,optional"`
	ResourceID   string `form:"resourceId,optional"`
	ActionType   string `form:"actionType,optional"`
	Page         int    `form:"page,optional"`
	PageSize     int    `form:"pageSize,optional"`
}

type AdminAuditLogPathRequest struct {
	AuditID string `path:"id"`
}

type AdminAuditLogItem struct {
	AuditID        string         `json:"auditId"`
	ResourceType   string         `json:"resourceType"`
	ResourceID     string         `json:"resourceId"`
	ActionType     string         `json:"actionType"`
	Actor          ActivityActor  `json:"actor"`
	Source         string         `json:"source"`
	RequestID      string         `json:"requestId,omitempty"`
	OperationID    string         `json:"operationId,omitempty"`
	DedupeKey      string         `json:"dedupeKey,omitempty"`
	OccurredAt     int64          `json:"occurredAt"`
	CreatedAt      int64          `json:"createdAt"`
	BeforeSnapshot map[string]any `json:"beforeSnapshot,omitempty"`
	AfterSnapshot  map[string]any `json:"afterSnapshot,omitempty"`
	Changes        []any          `json:"changes,omitempty"`
}

type AdminAuditLogsResponse struct {
	Items    []AdminAuditLogItem `json:"items"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
}

type CreateInternalActivityEventRequest struct {
	ObjectType  string         `json:"objectType"`
	ObjectID    string         `json:"objectId"`
	EventType   string         `json:"eventType"`
	ActionType  string         `json:"actionType"`
	ActorType   string         `json:"actorType,omitempty"`
	ActorUserID string         `json:"actorUserId,omitempty"`
	SystemKey   string         `json:"systemKey,omitempty"`
	OccurredAt  int64          `json:"occurredAt,omitempty"`
	Source      string         `json:"source,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	Reason      string         `json:"reason,omitempty"`
	DedupeKey   string         `json:"dedupeKey"`
	OperationID string         `json:"operationId,omitempty"`
	Detail      map[string]any `json:"detail,omitempty"`
}

type CreateInternalAuditLogRequest struct {
	ResourceType   string         `json:"resourceType"`
	ResourceID     string         `json:"resourceId"`
	ActionType     string         `json:"actionType"`
	ActorType      string         `json:"actorType,omitempty"`
	ActorUserID    string         `json:"actorUserId,omitempty"`
	SystemKey      string         `json:"systemKey,omitempty"`
	OccurredAt     int64          `json:"occurredAt,omitempty"`
	Source         string         `json:"source,omitempty"`
	RequestID      string         `json:"requestId,omitempty"`
	OperationID    string         `json:"operationId,omitempty"`
	DedupeKey      string         `json:"dedupeKey,omitempty"`
	BeforeSnapshot map[string]any `json:"beforeSnapshot,omitempty"`
	AfterSnapshot  map[string]any `json:"afterSnapshot,omitempty"`
}

type InternalWriteResponse struct {
	OK bool   `json:"ok"`
	ID string `json:"id,omitempty"`
}

type ActivityItemPathRequest struct {
	ParentItemType string `path:"parentItemType"`
	ItemID         string `path:"itemId"`
}

// ActivityDeletedItemRef 删除动态区条目后回给调用方的最小引用。
//
// 前端不消费它（删除后用本地已有的 objectType / objectId 失效缓存即可）。
// 它存在的理由在下游：event-consumer 的 activity payload builder 从响应体里取
// objectType / objectId，而删除接口原先返回 204 空响应，导致
// activity.comment.deleted / activity.reply.deleted 事件的宿主字段是空串——
// webhook 扇出因此判不出该推给谁，用户订了"评论变更"却收不到删除通知。
// 2026-09-18 在 pre 实测：近 30 天 1655 条删除事件，宿主字段无一例外为空。
type ActivityDeletedItemRef struct {
	ID         string `json:"id"`
	ItemType   string `json:"itemType"`
	ObjectType string `json:"objectType"`
	ObjectID   string `json:"objectId"`
}

// DeleteActivityItemResponse 删除动态区条目的响应体。
// 外层 item 这一层是给 payload builder 认的（它按 data.item / data.reply 取值）。
type DeleteActivityItemResponse struct {
	Item ActivityDeletedItemRef `json:"item"`
}
