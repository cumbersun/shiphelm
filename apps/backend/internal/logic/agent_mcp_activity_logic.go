package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// agentActivityObjectTypes 与动态区 normalizeActivityObject 保持一致的四类对象。
var agentActivityObjectTypes = map[string]bool{
	string(types.ActivityObjectTypeFeedback):    true,
	string(types.ActivityObjectTypeMission):     true,
	string(types.ActivityObjectTypeRequirement): true,
	string(types.ActivityObjectTypeTask):        true,
	string(types.ActivityObjectTypeProject):     true,
	string(types.ActivityObjectTypeBug):         true,
}

// agentActivityItemTypes 是允许写入的三类人工条目；system_event 只读不写。
var agentActivityItemTypes = map[string]bool{
	types.ActivityItemTypeComment: true,
	types.ActivityItemTypeTopic:   true,
	types.ActivityItemTypeReply:   true,
}

func normalizeAgentActivityObjectType(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if !agentActivityObjectTypes[value] {
		return "", fmt.Errorf("%w: object_type must be requirement, task, mission, feedback, project or bug", ErrAgentValidation)
	}
	return value, nil
}

// resolveAgentActivityObjectID 让动态区的 object_id 也吃 REQ-XXXX / BUG-XXXX 编号，
// 与 requirement.context / bug.get 的入参口径保持一致——同一个编号在不同工具里
// 时灵时不灵，是比不支持更糟的体验。
func (l *AgentMCPLogic) resolveAgentActivityObjectID(objectType, objectID string) (string, error) {
	switch objectType {
	case string(types.ActivityObjectTypeFeedback):
		return l.resolveAgentFeedbackRef(objectID)
	case string(types.ActivityObjectTypeMission):
		return l.resolveAgentMissionRef(objectID)
	case string(types.ActivityObjectTypeRequirement):
		return l.resolveAgentRequirementRef(objectID)
	case string(types.ActivityObjectTypeBug):
		return l.resolveAgentBugRef(objectID)
	default:
		return strings.TrimSpace(objectID), nil
	}
}

func agentActivityTime(millis int64) string {
	if millis <= 0 {
		return ""
	}
	return time.UnixMilli(millis).UTC().Format(time.RFC3339)
}

func toAgentActivityAttachments(rows []types.ActivityAttachmentData) []types.AgentActivityAttachment {
	// 始终给数组而不是 nil：nil 会序列化成 null，而"没有附件"是最常见情况，
	// 会让调用方的数组校验直接失败。
	items := make([]types.AgentActivityAttachment, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.AgentActivityAttachment{
			ID: row.ID, FileName: row.FileName, FileSize: row.FileSize, ContentType: row.ContentType,
		})
	}
	return items
}

func toAgentActivityMentions(rows []types.ActivityMentionUser) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if id := strings.TrimSpace(row.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func toAgentActivityItemFromTimeline(row types.ActivityTimelineItem) types.AgentActivityItem {
	item := types.AgentActivityItem{
		ID: row.ID, ItemType: row.ItemType,
		ObjectType: row.ObjectType, ObjectID: row.ObjectID,
		Title: row.Title, Status: row.Status,
		MentionedUserIDs: toAgentActivityMentions(row.MentionedUsers),
		Attachments:      toAgentActivityAttachments(row.Attachments),
		ReplyCount:       row.ReplyCount,
		EventType:        row.EventType,
		Edited:           row.Edited,
		Deleted:          row.DeletedAt != nil,
		OccurredAt:       agentActivityTime(row.OccurredAt),
		UpdatedAt:        agentActivityTime(row.UpdatedAt),
	}
	if row.Content != nil {
		item.Content = row.Content.Raw
	}
	// 系统事件没有正文，后端已生成一句脱敏摘要；不回退到它，模型就只能看到一条空白事件。
	if item.Content == "" && strings.TrimSpace(row.Summary) != "" {
		item.Content = strings.TrimSpace(row.Summary)
	}
	actor := row.Author
	if actor == nil {
		actor = row.Actor
	}
	if actor != nil {
		item.AuthorUserID = actor.ID
		item.AuthorName = actor.Name
	}
	return item
}

func toAgentActivityItemFromReply(row types.ActivityReply) types.AgentActivityItem {
	return types.AgentActivityItem{
		ID: row.ID, ItemType: types.ActivityItemTypeReply,
		ObjectType: row.ObjectType, ObjectID: row.ObjectID,
		Content:          row.Content.Raw,
		AuthorUserID:     row.Author.ID,
		AuthorName:       row.Author.Name,
		MentionedUserIDs: toAgentActivityMentions(row.MentionedUsers),
		Attachments:      toAgentActivityAttachments(row.Attachments),
		ParentItemID:     row.ParentItemID,
		ParentItemType:   row.ParentItemType,
		Edited:           row.Edited,
		Deleted:          row.DeletedAt != nil,
		OccurredAt:       agentActivityTime(row.CreatedAt),
		UpdatedAt:        agentActivityTime(row.UpdatedAt),
	}
}

// ListActivity 读动态区：不带 parent_item_id 返回对象时间线（含系统事件），
// 带了则返回该条目下的回复列表。两种形状统一成 AgentActivityItem 数组。
func (l *AgentMCPLogic) ListActivity(req *types.AgentActivityListRequest) (*types.AgentActivityListResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	objectType, err := normalizeAgentActivityObjectType(req.ObjectType)
	if err != nil {
		return nil, err
	}
	objectID, err := l.resolveAgentActivityObjectID(objectType, req.ObjectID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(objectID) == "" {
		return nil, fmt.Errorf("%w: object_id is required", ErrAgentValidation)
	}
	activity := NewActivityLogic(l.ctx, l.svcCtx)

	if parentID := strings.TrimSpace(req.ParentItemID); parentID != "" {
		parentType := strings.TrimSpace(req.ParentItemType)
		if parentType == "" {
			parentType = types.ActivityItemTypeComment
		}
		resp, err := activity.ListReplies(parentType, parentID, &types.ActivityRepliesQuery{
			Cursor: strings.TrimSpace(req.Cursor), PageSize: req.PageSize,
		})
		if err != nil {
			return nil, err
		}
		items := make([]types.AgentActivityItem, 0, len(resp.Replies))
		for _, reply := range resp.Replies {
			items = append(items, toAgentActivityItemFromReply(reply))
		}
		return &types.AgentActivityListResponse{
			ObjectType: objectType, ObjectID: objectID,
			Items: items, NextCursor: resp.NextCursor, HasMore: resp.HasMore,
		}, nil
	}

	query := &types.ActivityTimelineQuery{
		ObjectType: objectType, ObjectID: objectID,
		Cursor: strings.TrimSpace(req.Cursor), PageSize: req.PageSize,
		ItemTypes: strings.Join(req.ItemTypes, ","),
		// 回复预览留给显式的 parent_item_id 查询，避免时间线里同一条回复出现两次。
		IncludeReplyPreview: "false",
	}
	if req.IncludeSystemEvents != nil && !*req.IncludeSystemEvents {
		query.IncludeSystemEvents = "false"
	}
	resp, err := activity.ListTimeline(query)
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentActivityItem, 0, len(resp.Items))
	for _, row := range resp.Items {
		items = append(items, toAgentActivityItemFromTimeline(row))
	}
	return &types.AgentActivityListResponse{
		ObjectType: objectType, ObjectID: objectID,
		Items: items, NextCursor: resp.NextCursor, HasMore: resp.HasMore,
	}, nil
}

// GetActivityAttachmentURL 换取附件的签名下载地址。
func (l *AgentMCPLogic) GetActivityAttachmentURL(attachmentID string) (*types.AgentActivityAttachmentURL, error) {
	id := strings.TrimSpace(attachmentID)
	if id == "" {
		return nil, fmt.Errorf("%w: attachment_id is required", ErrAgentValidation)
	}
	url, err := NewActivityLogic(l.ctx, l.svcCtx).GetAttachmentDownload(id)
	if err != nil {
		return nil, err
	}
	return &types.AgentActivityAttachmentURL{AttachmentID: id, URL: url}, nil
}
