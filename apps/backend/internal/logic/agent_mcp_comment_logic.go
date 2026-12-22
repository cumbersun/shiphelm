package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// agentCommentEntityTypes 是本批 N1 支持的评论挂载实体范围；card/issue 目前产品和数据库都没有真实数据
// （2026-08-14 全仓核实），先不放行，避免放行一个查不到数据、也没人真正用的类型。
var agentCommentEntityTypes = map[string]bool{"bug": true, "requirement": true, "project": true}

func normalizeAgentCommentEntityType(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if !agentCommentEntityTypes[value] {
		return "", fmt.Errorf("%w: entity_type must be bug, requirement or project", ErrAgentValidation)
	}
	return value, nil
}

// SearchComments 查询指定实体下的顶层评论；可见性校验复用 CommentLogic.ListCommentsByEntity 内的
// ensureEntityReadable（同一份校验，人用/Agent 两条路径不允许出现两套可见性规则）。
func (l *AgentMCPLogic) SearchComments(req *types.AgentCommentSearchRequest) (*types.AgentCommentSearchResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	entityType, err := normalizeAgentCommentEntityType(req.EntityType)
	if err != nil {
		return nil, err
	}
	entityID := strings.TrimSpace(req.EntityID)
	if entityID == "" {
		return nil, fmt.Errorf("%w: entity_id is required", ErrAgentValidation)
	}
	resp, err := NewCommentLogic(l.ctx, l.svcCtx).ListCommentsByEntity(&types.ListCommentsQuery{
		EntityType: entityType, EntityID: entityID, ParentID: strings.TrimSpace(req.ParentID),
		Page: req.Page, PageSize: req.PageSize,
	})
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentCommentListItem, 0, len(resp.List))
	for _, c := range resp.List {
		// mentioned_user_ids 必须始终是数组：nil slice 会被序列化成 null，
		// 而没有 @ 任何人的评论是最常见情况，会让调用方的数组校验直接失败。
		item := types.AgentCommentListItem{
			ID: c.ID, EntityType: entityType, EntityID: entityID,
			Content: c.Content, ReplyCount: c.ReplyCount,
			CreatedAt:        time.Unix(c.CreatedAt, 0).UTC().Format(time.RFC3339),
			MentionedUserIDs: []string{},
		}
		if c.ParentID != nil {
			item.ParentID = *c.ParentID
		}
		if c.Author != nil {
			item.AuthorUserID = c.Author.ID
			item.AuthorName = c.Author.Username
		}
		for _, u := range c.MentionedUsers {
			if u.ID != "" {
				item.MentionedUserIDs = append(item.MentionedUserIDs, u.ID)
			}
		}
		items = append(items, item)
	}
	return &types.AgentCommentSearchResponse{Items: items, Total: resp.Total, Page: resp.Page, PageSize: resp.PageSize}, nil
}

func decodeAgentCommentSaveArguments(raw []byte) (types.AgentCommentSaveArguments, error) {
	var arguments types.AgentCommentSaveArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	entityType, err := normalizeAgentCommentEntityType(arguments.EntityType)
	if err != nil {
		return arguments, err
	}
	arguments.EntityType = entityType
	arguments.EntityID = strings.TrimSpace(arguments.EntityID)
	arguments.Content = strings.TrimSpace(arguments.Content)
	if arguments.EntityID == "" || arguments.Content == "" {
		return arguments, fmt.Errorf("%w: entity_id and content are required", ErrAgentValidation)
	}
	seen := make(map[string]struct{}, len(arguments.MentionedUserIDs))
	for index, rawID := range arguments.MentionedUserIDs {
		userID := strings.TrimSpace(rawID)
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

// SaveComment 给 bug/requirement/project 三类实体之一新增一条顶层评论（本批不做编辑/删除，
// 名字延续 .save 家族命名，但目前语义等价于旧版 bug.comment.create 的泛化版）。
func (l *AgentMCPLogic) SaveComment(req *types.AgentCommentSaveRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentCommentSaveArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	actorID, err := l.validateAgentWrite(req, "codrive.comment.save")
	if err != nil {
		return nil, err
	}
	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.comment.save", Intent: "comment.save",
		ResourceType: strings.ToUpper(arguments.EntityType), ResourceID: arguments.EntityID, ActionType: "AGENT_COMMENT_SAVE",
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.saveCommentWithPlatformLogic(arguments, actorID, req.MCPContext.ActionID)
	})
}

func (l *AgentMCPLogic) saveCommentWithPlatformLogic(arguments types.AgentCommentSaveArguments, actorID, actionID string) (*types.AgentActionResponse, error) {
	request := &types.CreateCommentRequest{
		Content: arguments.Content, EntityType: arguments.EntityType,
		EntityID: arguments.EntityID, MentionedUserIDs: append([]string(nil), arguments.MentionedUserIDs...),
	}
	var comment *types.Comment
	var err error
	if l.commentSaveOverride != nil {
		comment, err = l.commentSaveOverride(request)
	} else {
		comment, err = NewCommentLogic(l.ctx, l.svcCtx).CreateCommentByEntity(request)
	}
	if err != nil {
		return nil, err
	}
	if comment == nil {
		return nil, fmt.Errorf("%w: platform comment response is required", ErrAgentActionContract)
	}
	mentionedUserIDs := make([]string, 0, len(comment.MentionedUsers))
	for _, user := range comment.MentionedUsers {
		if userID := strings.TrimSpace(user.ID); userID != "" {
			mentionedUserIDs = append(mentionedUserIDs, userID)
		}
	}
	createdBy := strings.TrimSpace(actorID)
	if comment.Author != nil && strings.TrimSpace(comment.Author.ID) != "" {
		createdBy = strings.TrimSpace(comment.Author.ID)
	}
	createdAt := time.Unix(comment.CreatedAt, 0).UTC()
	if comment.CreatedAt <= 0 {
		createdAt = l.now().UTC()
	}
	return &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID,
		Result: map[string]any{
			"id": comment.ID, "entity_type": arguments.EntityType, "entity_id": arguments.EntityID,
			"content": comment.Content, "mentioned_user_ids": mentionedUserIDs, "created_by_user_id": createdBy,
			"created_at": createdAt.Format(time.RFC3339),
		},
		ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID),
		ChangeRecords: []types.AgentChangeRecord{{
			Field: fmt.Sprintf("%s.comment", arguments.EntityType), Before: nil, After: comment.Content,
		}},
	}, nil
}
