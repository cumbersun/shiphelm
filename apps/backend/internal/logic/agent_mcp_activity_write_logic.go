package logic

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

const (
	// agentActivityMaxAttachmentBytes 是 Agent 侧附件上限，刻意比平台 multipart 的 20MB 更严。
	// 内容要 base64 内联在一次 JSON-RPC 调用里，20MB 编码后约 27MB，塞进单条消息不现实。
	agentActivityMaxAttachmentBytes = 5 << 20
	// agentActivityMaxAttachments 单条动态最多带几个附件，挡住一次请求里塞进几十个文件。
	agentActivityMaxAttachments = 10
	// agentActivityAttachmentCategory 复用动态区内联媒体的既有分类。
	agentActivityAttachmentCategory = "activity_attachment"
)

// agentMultipartFileHeader 把内联的 base64 内容还原成一个真正的 multipart.FileHeader。
//
// 这么绕一圈是为了复用平台既有的上传逻辑（MIME 白名单、体积校验、storage_objects
// draft 落库、24h 孤儿清理），而不是在 Agent 侧另写一份并行实现——两份实现迟早会在
// 允许的文件类型上产生分歧。
func agentMultipartFileHeader(fileName, contentType string, content []byte) (*multipart.FileHeader, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, fileName))
	if trimmed := strings.TrimSpace(contentType); trimmed != "" {
		partHeader.Set("Content-Type", trimmed)
	}
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(content); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	form, err := multipart.NewReader(&buffer, writer.Boundary()).ReadForm(int64(len(content)) + (1 << 20))
	if err != nil {
		return nil, err
	}
	files := form.File["file"]
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: attachment content could not be read", ErrAgentValidation)
	}
	return files[0], nil
}

// uploadAgentActivityAttachments 先把内联附件落成 draft 存储对象，换回 storageObjectId。
// 刻意放在写事务之外：上传是对外部对象存储的 IO，不该占着数据库事务；
// 平台的 pre-upload 两阶段本来也是"先直传拿 id，提交时再绑定"。
func (l *AgentMCPLogic) uploadAgentActivityAttachments(inputs []types.AgentActivityAttachmentInput) ([]types.ActivityAttachmentInput, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) > agentActivityMaxAttachments {
		return nil, fmt.Errorf("%w: at most %d attachments per activity item", ErrAgentValidation, agentActivityMaxAttachments)
	}
	uploaded := make([]types.ActivityAttachmentInput, 0, len(inputs))
	for _, input := range inputs {
		fileName := strings.TrimSpace(input.FileName)
		if fileName == "" {
			return nil, fmt.Errorf("%w: attachment file_name is required", ErrAgentValidation)
		}
		if strings.TrimSpace(input.ContentBase64) == "" {
			return nil, fmt.Errorf("%w: attachment %q has empty content_base64", ErrAgentValidation, fileName)
		}
		content, err := base64.StdEncoding.DecodeString(strings.TrimSpace(input.ContentBase64))
		if err != nil {
			return nil, fmt.Errorf("%w: attachment %q content_base64 is not valid base64", ErrAgentValidation, fileName)
		}
		if len(content) == 0 {
			return nil, fmt.Errorf("%w: attachment %q decodes to an empty file", ErrAgentValidation, fileName)
		}
		if len(content) > agentActivityMaxAttachmentBytes {
			return nil, fmt.Errorf(
				"%w: attachment %q is %d bytes, over the %d byte inline limit; upload it from the web UI instead",
				ErrAgentValidation, fileName, len(content), agentActivityMaxAttachmentBytes)
		}
		header, err := agentMultipartFileHeader(fileName, input.ContentType, content)
		if err != nil {
			return nil, err
		}
		resp, err := l.lifecycle.UploadProjectMaterialStandaloneDraft(agentActivityAttachmentCategory, header)
		if err != nil {
			return nil, err
		}
		uploaded = append(uploaded, types.ActivityAttachmentInput{
			StorageObjectID: resp.StorageObjectID, FileName: resp.FileName,
			FileSize: resp.SizeBytes, ContentType: resp.ContentType,
		})
	}
	return uploaded, nil
}

func decodeAgentActivitySaveArguments(raw []byte) (types.AgentActivitySaveArguments, error) {
	var arguments types.AgentActivitySaveArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.ItemType = strings.ToLower(strings.TrimSpace(arguments.ItemType))
	if !agentActivityItemTypes[arguments.ItemType] {
		return arguments, fmt.Errorf("%w: item_type must be comment, topic or reply", ErrAgentValidation)
	}
	arguments.ID = strings.TrimSpace(arguments.ID)
	arguments.ObjectID = strings.TrimSpace(arguments.ObjectID)
	arguments.ParentItemID = strings.TrimSpace(arguments.ParentItemID)
	arguments.Content = strings.TrimSpace(arguments.Content)
	arguments.Title = strings.TrimSpace(arguments.Title)
	arguments.Status = strings.ToLower(strings.TrimSpace(arguments.Status))

	isCreate := arguments.ID == ""
	if isCreate {
		if arguments.ItemType == types.ActivityItemTypeReply {
			if arguments.ParentItemID == "" {
				return arguments, fmt.Errorf("%w: parent_item_id is required when creating a reply", ErrAgentValidation)
			}
		} else if arguments.ObjectType == "" || arguments.ObjectID == "" {
			return arguments, fmt.Errorf("%w: object_type and object_id are required when creating a %s", ErrAgentValidation, arguments.ItemType)
		}
		if arguments.Content == "" {
			return arguments, fmt.Errorf("%w: content is required", ErrAgentValidation)
		}
		if arguments.ItemType == types.ActivityItemTypeTopic && arguments.Title == "" {
			return arguments, fmt.Errorf("%w: title is required when creating a topic", ErrAgentValidation)
		}
	}
	// 更新话题时允许只改状态（标记已解决），此时正文可以不给；其余更新必须带正文。
	if !isCreate && arguments.Content == "" {
		if arguments.ItemType != types.ActivityItemTypeTopic || arguments.Status == "" {
			return arguments, fmt.Errorf("%w: content is required when updating a %s", ErrAgentValidation, arguments.ItemType)
		}
	}
	if arguments.Status != "" {
		if arguments.ItemType != types.ActivityItemTypeTopic {
			return arguments, fmt.Errorf("%w: status only applies to topics", ErrAgentValidation)
		}
		if arguments.Status != "open" && arguments.Status != "resolved" {
			return arguments, fmt.Errorf("%w: status must be open or resolved", ErrAgentValidation)
		}
	}
	seen := make(map[string]struct{}, len(arguments.MentionedUserIDs))
	for index, raw := range arguments.MentionedUserIDs {
		userID := strings.TrimSpace(raw)
		if userID == "" {
			return arguments, fmt.Errorf("%w: mentioned_user_ids must not contain blank values", ErrAgentValidation)
		}
		if _, duplicated := seen[userID]; duplicated {
			return arguments, fmt.Errorf("%w: mentioned_user_ids must not contain duplicates", ErrAgentValidation)
		}
		seen[userID] = struct{}{}
		arguments.MentionedUserIDs[index] = userID
	}
	return arguments, nil
}

// SaveActivity 建/改动态区的评论、话题或回复。传 id 即更新（对标 Linear save_comment）。
func (l *AgentMCPLogic) SaveActivity(req *types.AgentActivitySaveRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentActivitySaveArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	if arguments.ObjectType != "" {
		objectType, err := normalizeAgentActivityObjectType(arguments.ObjectType)
		if err != nil {
			return nil, err
		}
		arguments.ObjectType = objectType
		resolvedObjectID, err := l.resolveAgentActivityObjectID(objectType, arguments.ObjectID)
		if err != nil {
			return nil, err
		}
		arguments.ObjectID = resolvedObjectID
	}
	actorID, err := l.validateAgentWrite(req, "codrive.activity.save")
	if err != nil {
		return nil, err
	}
	// 附件先落 draft 再进事务：上传打的是对象存储，不该占着数据库事务。
	attachments, err := l.uploadAgentActivityAttachments(arguments.Attachments)
	if err != nil {
		return nil, err
	}
	intent := "activity.create"
	actionType := "AGENT_ACTIVITY_CREATE"
	if arguments.ID != "" {
		intent = "activity.update"
		actionType = "AGENT_ACTIVITY_UPDATE"
	}
	resourceType := strings.ToUpper(arguments.ObjectType)
	if resourceType == "" {
		resourceType = "ACTIVITY"
	}
	resourceID := arguments.ObjectID
	if resourceID == "" {
		resourceID = arguments.ParentItemID
	}
	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.activity.save", Intent: intent,
		ResourceType: resourceType, ResourceID: resourceID, ActionType: actionType,
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.saveActivityWithPlatformLogic(arguments, attachments, actorID, req.MCPContext.ActionID)
	})
}

func (l *AgentMCPLogic) saveActivityWithPlatformLogic(
	arguments types.AgentActivitySaveArguments,
	attachments []types.ActivityAttachmentInput,
	actorID, actionID string,
) (*types.AgentActionResponse, error) {
	activity := NewActivityLogic(l.ctx, l.svcCtx)
	const contentFormat = "markdown"
	var item types.AgentActivityItem
	var beforeContent any

	switch {
	case arguments.ID == "" && arguments.ItemType == types.ActivityItemTypeComment:
		created, err := activity.CreateComment(&types.CreateActivityCommentRequest{
			ObjectType: arguments.ObjectType, ObjectID: arguments.ObjectID,
			Content: arguments.Content, ContentFormat: contentFormat,
			MentionedUserIDs: arguments.MentionedUserIDs, Attachments: attachments,
		})
		if err != nil {
			return nil, err
		}
		item = toAgentActivityItemFromTimeline(*created)
	case arguments.ID == "" && arguments.ItemType == types.ActivityItemTypeTopic:
		created, err := activity.CreateTopic(&types.CreateActivityTopicRequest{
			ObjectType: arguments.ObjectType, ObjectID: arguments.ObjectID,
			Title: arguments.Title, Content: arguments.Content, ContentFormat: contentFormat,
			MentionedUserIDs: arguments.MentionedUserIDs, Attachments: attachments,
		})
		if err != nil {
			return nil, err
		}
		item = toAgentActivityItemFromTimeline(*created)
	case arguments.ID == "" && arguments.ItemType == types.ActivityItemTypeReply:
		parentType := arguments.ParentItemType
		if strings.TrimSpace(parentType) == "" {
			parentType = types.ActivityItemTypeComment
		}
		created, err := activity.CreateReply(parentType, arguments.ParentItemID, &types.CreateActivityReplyRequest{
			Content: arguments.Content, ContentFormat: contentFormat,
			MentionedUserIDs: arguments.MentionedUserIDs, Attachments: attachments,
		})
		if err != nil {
			return nil, err
		}
		item = toAgentActivityItemFromReply(*created)
	case arguments.ItemType == types.ActivityItemTypeComment:
		updated, err := activity.PatchComment(arguments.ID, &types.UpdateActivityCommentRequest{
			Content: arguments.Content, ContentFormat: contentFormat,
			MentionedUserIDs: arguments.MentionedUserIDs, Attachments: attachments,
			RetainedAttachmentIDs: arguments.RetainedAttachmentIDs,
		})
		if err != nil {
			return nil, err
		}
		item = toAgentActivityItemFromTimeline(*updated)
	case arguments.ItemType == types.ActivityItemTypeTopic:
		request := &types.UpdateActivityTopicRequest{
			MentionedUserIDs: arguments.MentionedUserIDs,
		}
		if arguments.Title != "" {
			request.Title = &arguments.Title
		}
		if arguments.Content != "" {
			request.Content = &arguments.Content
			request.ContentFormat = contentFormat
		}
		if arguments.Status != "" {
			request.Status = &arguments.Status
		}
		updated, err := activity.PatchTopic(arguments.ID, request)
		if err != nil {
			return nil, err
		}
		item = toAgentActivityItemFromTimeline(*updated)
	default:
		updated, err := activity.PatchReply(arguments.ID, &types.UpdateActivityReplyRequest{
			Content: arguments.Content, ContentFormat: contentFormat,
			MentionedUserIDs: arguments.MentionedUserIDs, Attachments: attachments,
			RetainedAttachmentIDs: arguments.RetainedAttachmentIDs,
		})
		if err != nil {
			return nil, err
		}
		item = toAgentActivityItemFromReply(*updated)
	}

	if strings.TrimSpace(item.AuthorUserID) == "" {
		item.AuthorUserID = strings.TrimSpace(actorID)
	}
	if arguments.ID != "" {
		beforeContent = "(previous revision)"
	}
	return &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID,
		Result:    item,
		ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID),
		ChangeRecords: []types.AgentChangeRecord{{
			Field: fmt.Sprintf("activity.%s", item.ItemType), Before: beforeContent, After: item.Content,
		}},
	}, nil
}
