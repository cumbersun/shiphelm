package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// CommentLogic 评论业务逻辑。
type CommentLogic struct {
	logx.Logger
	ctx       context.Context
	svcCtx    *svc.ServiceContext
	lifecycle *LifecycleAPILogic
}

// NewCommentLogic 创建评论 Logic。
func NewCommentLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CommentLogic {
	return &CommentLogic{
		Logger:    logx.WithContext(ctx),
		ctx:       ctx,
		svcCtx:    svcCtx,
		lifecycle: NewLifecycleAPILogic(ctx, svcCtx),
	}
}

// ─── 列表 ─────────────────────────────────────────

// ListComments 获取需求下的评论列表。
func (l *CommentLogic) ListComments(requirementID string, query *types.ListCommentsQuery) (*types.CommentsResponse, error) {
	if l.svcCtx.CommentRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// 校验需求存在 + 当前用户可见
	if _, err := l.getRequirement(requirementID); err != nil {
		return nil, err
	}
	if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
		return nil, err
	}

	// 分页参数
	page := query.Page
	if page < 1 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize < 1 {
		pageSize = types.CommentDefaultPageSize
	}
	if pageSize > types.CommentMaxPageSize {
		pageSize = types.CommentMaxPageSize
	}

	records, total, err := l.svcCtx.CommentRepo.List(l.ctx, repo.CommentListFilter{
		EntityType: string(types.CommentEntityTypeRequirement),
		EntityID:   requirementID,
		ParentID:   query.ParentID,
		Offset:     (page - 1) * pageSize,
		Limit:      pageSize,
	})
	if err != nil {
		return nil, err
	}

	// 批量收集所有用户 ID（author + mentioned）
	userIDSet := make(map[string]struct{})
	for _, rec := range records {
		userIDSet[rec.CreatedBy] = struct{}{}
		for _, id := range rec.MentionedUserIDs {
			userIDSet[id] = struct{}{}
		}
	}

	// 批量查用户
	userMap := make(map[string]*model.Users)
	if len(userIDSet) > 0 && l.svcCtx.UsersModel != nil {
		ids := make([]string, 0, len(userIDSet))
		for id := range userIDSet {
			ids = append(ids, id)
		}
		if users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids); err == nil {
			for _, u := range users {
				userMap[u.Id] = u
			}
		}
	}

	// 构建响应
	comments := make([]types.Comment, 0, len(records))
	for _, rec := range records {
		c := l.recordToComment(rec)
		if u, ok := userMap[rec.CreatedBy]; ok {
			author := userToLifecycleSummary(u)
			c.Author = &author
		}
		if len(rec.MentionedUserIDs) > 0 {
			c.MentionedUsers = make([]types.LifecycleUserSummary, 0, len(rec.MentionedUserIDs))
			for _, id := range rec.MentionedUserIDs {
				if u, ok := userMap[id]; ok {
					c.MentionedUsers = append(c.MentionedUsers, userToLifecycleSummary(u))
				}
			}
		}
		comments = append(comments, c)
	}

	return &types.CommentsResponse{
		RequirementID: requirementID,
		List:          comments,
		Total:         total,
		Page:          page,
		PageSize:      pageSize,
	}, nil
}

// ListCommentsByEntity 获取通用实体评论列表（/api/comments）。
func (l *CommentLogic) ListCommentsByEntity(query *types.ListCommentsQuery) (*types.CommentsResponse, error) {
	if l.svcCtx.CommentRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	entityType, err := normalizeCommentEntityType(query.EntityType)
	if err != nil {
		return nil, err
	}

	page := query.Page
	if page < 1 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize < 1 {
		pageSize = types.CommentDefaultPageSize
	}
	if pageSize > types.CommentMaxPageSize {
		pageSize = types.CommentMaxPageSize
	}

	records, total, err := l.svcCtx.CommentRepo.List(l.ctx, repo.CommentListFilter{
		EntityType: entityType,
		EntityID:   strings.TrimSpace(query.EntityID),
		ParentID:   strings.TrimSpace(query.ParentID),
		Offset:     (page - 1) * pageSize,
		Limit:      pageSize,
	})
	if err != nil {
		return nil, err
	}

	userIDSet := make(map[string]struct{})
	for _, rec := range records {
		userIDSet[rec.CreatedBy] = struct{}{}
		for _, id := range rec.MentionedUserIDs {
			userIDSet[id] = struct{}{}
		}
	}
	userMap := make(map[string]*model.Users)
	if len(userIDSet) > 0 && l.svcCtx.UsersModel != nil {
		ids := make([]string, 0, len(userIDSet))
		for id := range userIDSet {
			ids = append(ids, id)
		}
		if users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids); err == nil {
			for _, u := range users {
				userMap[u.Id] = u
			}
		}
	}

	comments := make([]types.Comment, 0, len(records))
	for _, rec := range records {
		c := l.recordToComment(rec)
		if u, ok := userMap[rec.CreatedBy]; ok {
			author := userToLifecycleSummary(u)
			c.Author = &author
		}
		if len(rec.MentionedUserIDs) > 0 {
			c.MentionedUsers = make([]types.LifecycleUserSummary, 0, len(rec.MentionedUserIDs))
			for _, id := range rec.MentionedUserIDs {
				if u, ok := userMap[id]; ok {
					c.MentionedUsers = append(c.MentionedUsers, userToLifecycleSummary(u))
				}
			}
		}
		comments = append(comments, c)
	}

	return &types.CommentsResponse{
		RequirementID: strings.TrimSpace(query.EntityID),
		List:          comments,
		Total:         total,
		Page:          page,
		PageSize:      pageSize,
	}, nil
}

// ─── 创建 ─────────────────────────────────────────

// CreateComment 发表评论。
func (l *CommentLogic) CreateComment(requirementID string, req *types.CreateCommentRequest) (*types.Comment, error) {
	if l.svcCtx.CommentRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// 校验需求存在 + 当前用户可见
	requirement, err := l.getRequirement(requirementID)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
		return nil, err
	}

	// 校验 content
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return nil, fmt.Errorf("content must not be blank")
	}
	if len(content) > types.CommentContentMaxLength {
		return nil, fmt.Errorf("content exceeds maximum length of %d", types.CommentContentMaxLength)
	}

	// 校验 parent
	if req.ParentID != nil && *req.ParentID != "" {
		if _, err := uuid.Parse(*req.ParentID); err != nil {
			return nil, fmt.Errorf("invalid parentId format")
		}
		parent, err := l.svcCtx.CommentRepo.Get(l.ctx, *req.ParentID)
		if err != nil {
			if errors.Is(err, repo.ErrCommentNotFound) {
				return nil, fmt.Errorf("parent comment not found")
			}
			return nil, err
		}
		if parent.EntityID != requirementID {
			return nil, fmt.Errorf("parent comment does not belong to this requirement")
		}
		if parent.ParentID != "" {
			return nil, fmt.Errorf("cannot reply to a non-top-level comment")
		}
	}

	currentUserID := l.currentUserID()

	// 合并前端 mentionedUserIds + content 中解析出的 @userKey
	validMentionedIDs, validMentionedUsers := l.mergeMentionUserIDs(req.MentionedUserIDs, content)

	// 创建
	record, err := l.svcCtx.CommentRepo.Create(l.ctx, repo.CreateCommentInput{
		EntityType:       string(types.CommentEntityTypeRequirement),
		EntityID:         requirementID,
		ParentID:         derefString(req.ParentID),
		Content:          content,
		MentionedUserIDs: validMentionedIDs,
		CreatedBy:        currentUserID,
	})
	if err != nil {
		return nil, err
	}

	resp := l.recordToComment(record)
	resp.Author = l.buildCurrentUserSummary()
	resp.MentionedUsers = validMentionedUsers

	// 异步飞书通知
	l.triggerCommentMentionNotification(requirement, record, resp.Author, validMentionedIDs)
	if err := publishCommentWebhookEvent(l.ctx, l.svcCtx, record, currentUserID); err != nil {
		logx.WithContext(l.ctx).Errorf("[comment] publish webhook failed: commentID=%s entityType=%s entityID=%s err=%v", record.ID, record.EntityType, record.EntityID, err)
	}

	publishRequirementCommentWebhookEventAsync(l.ctx, l.svcCtx, requirement, nil, record.ID, currentUserID, record.Content, "created", record.CreatedAt)
	return &resp, nil
}

// CreateCommentByEntity 创建通用实体评论（/api/comments）。
func (l *CommentLogic) CreateCommentByEntity(req *types.CreateCommentRequest) (*types.Comment, error) {
	if l.svcCtx.CommentRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("invalid request")
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return nil, fmt.Errorf("content must not be blank")
	}
	if len(content) > types.CommentContentMaxLength {
		return nil, fmt.Errorf("content exceeds maximum length of %d", types.CommentContentMaxLength)
	}

	entityType, err := normalizeCommentEntityType(req.EntityType)
	if err != nil {
		return nil, err
	}
	if entityType == "" {
		entityType = string(types.CommentEntityTypeRequirement)
	}
	entityID := strings.TrimSpace(req.EntityID)

	if req.ParentID != nil && *req.ParentID != "" {
		if _, err := uuid.Parse(*req.ParentID); err != nil {
			return nil, fmt.Errorf("invalid parentId format")
		}
		parent, err := l.svcCtx.CommentRepo.Get(l.ctx, *req.ParentID)
		if err != nil {
			if errors.Is(err, repo.ErrCommentNotFound) {
				return nil, fmt.Errorf("parent comment not found")
			}
			return nil, err
		}
		if parent.ParentID != "" {
			return nil, fmt.Errorf("cannot reply to a non-top-level comment")
		}
		if entityID != "" && !strings.EqualFold(entityID, parent.EntityID) {
			return nil, fmt.Errorf("parent comment entity mismatch")
		}
		if entityType != "" && !strings.EqualFold(entityType, parent.EntityType) {
			return nil, fmt.Errorf("parent comment entity mismatch")
		}
		entityID = parent.EntityID
		entityType = parent.EntityType
	}
	if entityID == "" {
		return nil, fmt.Errorf("entityId is required for top-level comment")
	}

	currentUserID := l.currentUserID()
	validMentionedIDs, validMentionedUsers := l.mergeMentionUserIDs(req.MentionedUserIDs, content)
	record, err := l.svcCtx.CommentRepo.Create(l.ctx, repo.CreateCommentInput{
		EntityType:       entityType,
		EntityID:         entityID,
		ParentID:         derefString(req.ParentID),
		Content:          content,
		MentionedUserIDs: validMentionedIDs,
		CreatedBy:        currentUserID,
	})
	if err != nil {
		return nil, err
	}
	resp := l.recordToComment(record)
	resp.Author = l.buildCurrentUserSummary()
	resp.MentionedUsers = validMentionedUsers

	// 发送项目评论飞书通知
	if strings.EqualFold(entityType, string(types.CommentEntityTypeProject)) {
		if project, projectErr := l.getProject(entityID); projectErr == nil {
			l.triggerProjectCommentNotification(project, record, resp.Author, validMentionedIDs)
		}
	}

	if strings.EqualFold(entityType, string(types.CommentEntityTypeRequirement)) {
		if requirement, reqErr := l.getRequirement(entityID); reqErr == nil {
			l.triggerCommentMentionNotification(requirement, record, resp.Author, validMentionedIDs)
		}
	}
	if strings.EqualFold(entityType, string(types.CommentEntityTypeBug)) {
		l.triggerBugCommentNotification(entityID, record, resp.Author, validMentionedIDs)
	}
	if err := publishCommentWebhookEvent(l.ctx, l.svcCtx, record, currentUserID); err != nil {
		logx.WithContext(l.ctx).Errorf("[comment] publish webhook failed: commentID=%s entityType=%s entityID=%s err=%v", record.ID, record.EntityType, record.EntityID, err)
	}
	return &resp, nil
}

// ─── 编辑 ─────────────────────────────────────────

// PatchComment 编辑评论（仅作者）。
func (l *CommentLogic) PatchComment(requirementID, commentID string, req *types.PatchCommentRequest) (*types.Comment, error) {
	if l.svcCtx.CommentRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}

	existing, err := l.svcCtx.CommentRepo.Get(l.ctx, commentID)
	if err != nil {
		if errors.Is(err, repo.ErrCommentNotFound) {
			return nil, fmt.Errorf("comment not found")
		}
		return nil, err
	}

	currentUserID := l.currentUserID()

	// 仅作者可编辑
	if existing.CreatedBy != currentUserID {
		return nil, fmt.Errorf("forbidden")
	}
	if existing.EntityID != requirementID {
		return nil, fmt.Errorf("comment not found")
	}
	requirement, err := l.getRequirement(requirementID)
	if err != nil {
		return nil, err
	}

	// 校验 content（如果提供）
	updateContent := ""
	if req.Content != nil {
		c := strings.TrimSpace(*req.Content)
		if c == "" {
			return nil, fmt.Errorf("content must not be blank")
		}
		if len(c) > types.CommentContentMaxLength {
			return nil, fmt.Errorf("content exceeds maximum length of %d", types.CommentContentMaxLength)
		}
		updateContent = c
	}

	// 确定用于解析 @提及 的有效内容：更新后的 content 或原有 content
	effectiveContent := existing.Content
	if updateContent != "" {
		effectiveContent = updateContent
	}

	// 处理 mentionedUserIds：合并前端传入 + content 解析出的 @userKey
	explicitIDs := req.MentionedUserIDs // nil 表示前端未传此字段
	if explicitIDs == nil {
		explicitIDs = []string{}
	}
	updateMentionedIDs, newMentionedUsers := l.mergeMentionUserIDs(explicitIDs, effectiveContent)

	// 计算新增被@的用户（与旧列表差集），用于触发通知
	var newlyMentionedIDs []string
	oldSet := make(map[string]bool, len(existing.MentionedUserIDs))
	for _, id := range existing.MentionedUserIDs {
		oldSet[id] = true
	}
	for _, id := range updateMentionedIDs {
		if !oldSet[id] {
			newlyMentionedIDs = append(newlyMentionedIDs, id)
		}
	}

	// 更新
	record, err := l.svcCtx.CommentRepo.Update(l.ctx, repo.UpdateCommentInput{
		ID:               commentID,
		Content:          updateContent,
		MentionedUserIDs: updateMentionedIDs,
		UpdatedBy:        currentUserID,
	})
	if err != nil {
		return nil, err
	}

	resp := l.recordToComment(record)
	resp.Author = l.buildCurrentUserSummary()
	resp.MentionedUsers = newMentionedUsers

	// 异步通知新增被@的用户
	if len(newlyMentionedIDs) > 0 {
		l.triggerCommentMentionNotification(requirement, record, resp.Author, newlyMentionedIDs)
	}
	if err := publishCommentWebhookEvent(l.ctx, l.svcCtx, record, currentUserID); err != nil {
		logx.WithContext(l.ctx).Errorf("[comment] publish update webhook failed: commentID=%s entityType=%s entityID=%s err=%v", record.ID, record.EntityType, record.EntityID, err)
	}

	publishRequirementCommentWebhookEventAsync(l.ctx, l.svcCtx, requirement, nil, record.ID, currentUserID, record.Content, "updated", record.UpdatedAt)

	return &resp, nil
}

func (l *CommentLogic) PatchCommentByID(commentID string, req *types.PatchCommentRequest) (*types.Comment, error) {
	if l.svcCtx.CommentRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	existing, err := l.svcCtx.CommentRepo.Get(l.ctx, commentID)
	if err != nil {
		if errors.Is(err, repo.ErrCommentNotFound) {
			return nil, fmt.Errorf("comment not found")
		}
		return nil, err
	}
	if !strings.EqualFold(existing.EntityType, string(types.CommentEntityTypeRequirement)) {
		return l.patchCommentByEntityRecord(existing, commentID, req)
	}
	return l.PatchComment(existing.EntityID, commentID, req)
}

func (l *CommentLogic) patchCommentByEntityRecord(existing repo.CommentRecord, commentID string, req *types.PatchCommentRequest) (*types.Comment, error) {
	currentUserID := l.currentUserID()
	if existing.CreatedBy != currentUserID {
		return nil, fmt.Errorf("forbidden")
	}

	updateContent := ""
	if req.Content != nil {
		c := strings.TrimSpace(*req.Content)
		if c == "" {
			return nil, fmt.Errorf("content must not be blank")
		}
		if len(c) > types.CommentContentMaxLength {
			return nil, fmt.Errorf("content exceeds maximum length of %d", types.CommentContentMaxLength)
		}
		updateContent = c
	}

	effectiveContent := existing.Content
	if updateContent != "" {
		effectiveContent = updateContent
	}
	explicitIDs := req.MentionedUserIDs
	if explicitIDs == nil {
		explicitIDs = []string{}
	}
	updateMentionedIDs, newMentionedUsers := l.mergeMentionUserIDs(explicitIDs, effectiveContent)

	oldSet := make(map[string]bool, len(existing.MentionedUserIDs))
	for _, id := range existing.MentionedUserIDs {
		oldSet[id] = true
	}
	var newlyMentionedIDs []string
	for _, id := range updateMentionedIDs {
		if !oldSet[id] {
			newlyMentionedIDs = append(newlyMentionedIDs, id)
		}
	}

	record, err := l.svcCtx.CommentRepo.Update(l.ctx, repo.UpdateCommentInput{
		ID:               commentID,
		Content:          updateContent,
		MentionedUserIDs: updateMentionedIDs,
		UpdatedBy:        currentUserID,
	})
	if err != nil {
		return nil, err
	}

	resp := l.recordToComment(record)
	resp.Author = l.buildCurrentUserSummary()
	resp.MentionedUsers = newMentionedUsers

	if len(newlyMentionedIDs) > 0 {
		if strings.EqualFold(record.EntityType, string(types.CommentEntityTypeBug)) {
			l.triggerBugCommentNotification(record.EntityID, record, resp.Author, newlyMentionedIDs)
		}
		if strings.EqualFold(record.EntityType, string(types.CommentEntityTypeProject)) {
			if project, projectErr := l.getProject(record.EntityID); projectErr == nil {
				l.triggerProjectCommentNotification(project, record, resp.Author, newlyMentionedIDs)
			}
		}
	}
	if err := publishCommentWebhookEvent(l.ctx, l.svcCtx, record, currentUserID); err != nil {
		logx.WithContext(l.ctx).Errorf("[comment] publish update webhook failed: commentID=%s entityType=%s entityID=%s err=%v", record.ID, record.EntityType, record.EntityID, err)
	}
	return &resp, nil
}

// ─── 删除 ─────────────────────────────────────────

// DeleteComment 删除评论（作者本人 或 空间管理员）。
func (l *CommentLogic) DeleteComment(commentID string) error {
	if l.svcCtx.CommentRepo == nil {
		return fmt.Errorf("database not configured")
	}

	existing, err := l.svcCtx.CommentRepo.Get(l.ctx, commentID)
	if err != nil {
		if errors.Is(err, repo.ErrCommentNotFound) {
			return fmt.Errorf("comment not found")
		}
		return err
	}

	currentUserID := l.currentUserID()

	if existing.CreatedBy != currentUserID {
		// 检查是否为空间管理员（通过角色授权）
		if !l.isSpaceAdmin(currentUserID) {
			return fmt.Errorf("forbidden")
		}
	}
	deletedAt := time.Now().UTC()
	if err := l.svcCtx.CommentRepo.SoftDelete(l.ctx, commentID, currentUserID); err != nil {
		return err
	}
	existing.UpdatedBy = currentUserID
	existing.UpdatedAt = deletedAt
	if err := publishCommentWebhookEventWithAction(l.ctx, l.svcCtx, existing, currentUserID, "deleted", deletedAt); err != nil {
		logx.WithContext(l.ctx).Errorf("[comment] publish delete webhook failed: commentID=%s entityType=%s entityID=%s err=%v", existing.ID, existing.EntityType, existing.EntityID, err)
	}
	return nil
}

func normalizeCommentEntityType(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	switch value {
	case string(types.CommentEntityTypeRequirement),
		string(types.CommentEntityTypeCard),
		string(types.CommentEntityTypeProject),
		string(types.CommentEntityTypeBug),
		string(types.CommentEntityTypeIssue):
		return value, nil
	default:
		return "", fmt.Errorf("entityType must be requirement, card, project, bug or issue")
	}
}

// ─── 内部方法 ─────────────────────────────────────────

func (l *CommentLogic) currentUserID() string {
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		return v
	}
	return ""
}

func (l *CommentLogic) getRequirement(id string) (*model.Requirements, error) {
	if l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	req, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("requirement not found")
		}
		return nil, err
	}
	return req, nil
}

func (l *CommentLogic) getBug(id string) (*model.Bugs, error) {
	if l.svcCtx.BugsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("bug not found")
		}
		return nil, err
	}
	return bug, nil
}

func (l *CommentLogic) getProject(id string) (*repo.ProjectRecord, error) {
	if l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, id)
	if err != nil {
		if errors.Is(err, repo.ErrProjectNotFound) {
			return nil, fmt.Errorf("project not found")
		}
		return nil, err
	}
	return &project, nil
}

// buildRequirementDetailURL 构造需求详情抽屉深链 URL。
func (l *CommentLogic) buildRequirementDetailURL(requirement *model.Requirements) string {
	if requirement == nil {
		return ""
	}
	link := larknotify.ActivityObjectLink{
		ObjectType:    string(types.ActivityObjectTypeRequirement),
		ObjectID:      requirement.Id,
		RequirementID: requirement.Id,
	}
	if requirement.ProjectId.Valid {
		link.SpaceID = requirement.ProjectId.String
	}
	if link.SpaceID == "" && l.svcCtx.RequirementsModel != nil {
		if spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, requirement.Id); err == nil {
			link.SpaceID = spaceID
		}
	}
	return larknotify.ActivityObjectURL(l.svcCtx.ConfPtr(), link)
}

func commentMentionAnchorFromRecord(record repo.CommentRecord) larknotify.ActivityItemAnchor {
	anchor := larknotify.ActivityItemAnchor{
		ItemType: types.ActivityItemTypeComment,
		ItemID:   record.ID,
	}
	if parentID := strings.TrimSpace(record.ParentID); parentID != "" {
		anchor.ItemType = types.ActivityItemTypeReply
		anchor.ParentItemType = types.ActivityItemTypeComment
		anchor.ParentItemID = parentID
	}
	return anchor
}

// 格式：{BoardBaseURL}/project-space/bugs/{bugId}?spaceId={spaceId}
// spaceId 优先取 bug.ProjectId，其次从关联需求的 ProjectId 兜底。
// spaceId 为空时返回不带参数的路径，保证通知卡片始终渲染「查看 Bug」按钮。
func (l *CommentLogic) buildBugDetailURL(bug *model.Bugs) string {
	cfg := l.svcCtx.ConfPtr()
	if cfg == nil {
		return ""
	}
	base := cfg.LarkNotify.BoardBaseURL
	if base == "" {
		return ""
	}
	base = strings.TrimSuffix(base, "/")

	spaceID := ""
	if bug.ProjectId.Valid {
		spaceID = bug.ProjectId.String
	} else if bug.RequirementId.Valid && l.svcCtx.RequirementsModel != nil {
		req, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, bug.RequirementId.String)
		if err == nil && req != nil && req.ProjectId.Valid {
			spaceID = req.ProjectId.String
		}
	}
	if spaceID == "" {
		return fmt.Sprintf("%s/project-space/bugs/%s", base, bug.Id)
	}
	return fmt.Sprintf("%s/project-space/bugs/%s?spaceId=%s", base, bug.Id, spaceID)
}

// buildProjectDetailURL 构造 Project 详情页跳转 URL。
// 格式：{BoardBaseURL}/project-space/projects/{projectId}?spaceId={spaceId}
func (l *CommentLogic) buildProjectDetailURL(project *repo.ProjectRecord) string {
	if project == nil {
		return ""
	}
	base := strings.TrimSuffix(strings.TrimSpace(l.svcCtx.Conf().LarkNotify.BoardBaseURL), "/")
	if base == "" {
		return ""
	}
	projectID := strings.TrimSpace(project.ID)
	spaceID := strings.TrimSpace(project.SpaceID)
	if projectID == "" || spaceID == "" {
		return ""
	}
	return fmt.Sprintf("%s/project-space/projects/%s?spaceId=%s", base, projectID, spaceID)
}

// resolveValidMentionedUsers 过滤有效用户，返回去重后的 ID 列表和用户摘要列表。
// excludeUserID 通常为评论者自身（正常存储但不给自己发通知，过滤在此处不做，通知时排除）。
func (l *CommentLogic) resolveValidMentionedUsers(userIDs []string, excludeUserID string) ([]string, []types.LifecycleUserSummary) {
	if len(userIDs) == 0 || l.svcCtx.UsersModel == nil {
		return []string{}, nil
	}

	// 去重
	seen := make(map[string]struct{})
	var deduped []string
	for _, id := range userIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		deduped = append(deduped, id)
	}

	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, deduped)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[mention] resolveValidMentionedUsers FindByIDs failed: ids=%v, err=%v — mentions will be empty", deduped, err)
		return []string{}, nil
	}

	userMap := make(map[string]*model.Users, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}

	var validIDs []string
	var summaries []types.LifecycleUserSummary
	for _, id := range deduped {
		if u, ok := userMap[id]; ok {
			validIDs = append(validIDs, id)
			summaries = append(summaries, userToLifecycleSummary(u))
		}
		// 忽略不存在的用户（防御性写入）
	}

	if validIDs == nil {
		validIDs = []string{}
	}
	return validIDs, summaries
}

func (l *CommentLogic) buildCurrentUserSummary() *types.LifecycleUserSummary {
	uid := l.currentUserID()
	if uid == "" || l.svcCtx.UsersModel == nil {
		return nil
	}
	u, err := l.svcCtx.UsersModel.FindOne(l.ctx, uid)
	if err != nil {
		return nil
	}
	s := userToLifecycleSummary(u)
	return &s
}

func (l *CommentLogic) recordToComment(rec repo.CommentRecord) types.Comment {
	c := types.Comment{
		ID:            rec.ID,
		RequirementID: rec.EntityID,
		EntityType:    types.CommentEntityType(rec.EntityType),
		Content:       rec.Content,
		ReplyCount:    rec.ReplyCount,
		CreatedAt:     rec.CreatedAt.Unix(),
		UpdatedAt:     rec.UpdatedAt.Unix(),
	}
	if rec.ParentID != "" {
		pid := rec.ParentID
		c.ParentID = &pid
	}
	// Author 和 MentionedUsers 由调用方填充
	return c
}

// isSpaceAdmin 简易判断：用户是否拥有任何角色授权（作为空间管理员兜底检查）。
// TODO: 精确匹配空间管理员角色类型和对应的 space resource_id。
func (l *CommentLogic) isSpaceAdmin(userID string) bool {
	if l.svcCtx.RoleAssignmentRepo == nil {
		return false
	}
	records, err := l.svcCtx.RoleAssignmentRepo.ListByUserID(l.ctx, userID)
	if err != nil || len(records) == 0 {
		return false
	}
	// 有任何角色授权记录即视为有管理权限（简化判断）
	for _, r := range records {
		rt := strings.ToLower(r.RoleType)
		if strings.Contains(rt, "admin") || strings.Contains(rt, "manager") || strings.Contains(rt, "owner") {
			return true
		}
	}
	return false
}

// triggerCommentMentionNotification 异步发送评论 @提及 飞书通知。
func (l *CommentLogic) triggerCommentMentionNotification(
	requirement *model.Requirements,
	record repo.CommentRecord,
	author *types.LifecycleUserSummary,
	mentionedUserIDs []string,
) {
	if len(mentionedUserIDs) == 0 {
		return
	}

	commenterName := ""
	if author != nil {
		commenterName = author.Username
	}

	anchor := commentMentionAnchorFromRecord(record)
	push := larknotify.CommentMentionPush{
		EntityID:         requirement.Id,
		EntityURL:        l.buildRequirementDetailURL(requirement),
		EntityNo:         requirement.RequirementNo,
		EntityTitle:      activityNotifyTypedTitle(string(types.ActivityObjectTypeRequirement), requirement.Title),
		CommentID:        record.ID,
		ItemType:         anchor.ItemType,
		ParentItemType:   anchor.ParentItemType,
		ParentItemID:     anchor.ParentItemID,
		CommenterUserID:  record.CreatedBy,
		CommenterName:    commenterName,
		Content:          record.Content,
		CommentTime:      record.CreatedAt,
		MentionedUserIDs: mentionedUserIDs,
	}

	// 同步预计算 DM targets（飞书 open_id），避免 goroutine 内查库失败导致通知静默丢失
	var dmTargets []string
	if l.svcCtx.UsersModel != nil {
		dmTargets = larknotify.ResolveCommentMentionDMTargets(l.ctx, push, l.svcCtx.UsersModel)
	}
	logx.WithContext(l.ctx).Infof("[mention] triggerNotification: commenterUserID=%q, mentionedUserIDs=%v, dmTargets=%v",
		record.CreatedBy, mentionedUserIDs, dmTargets)

	larknotify.SendCommentMentionAsync(l.ctx, l.svcCtx.ConfPtr(), push, l.svcCtx.UsersModel, l.svcCtx.LarkOpenAPIClient, dmTargets)
}

// triggerBugCommentNotification 发送 Bug 评论的 @提及 飞书通知。
func (l *CommentLogic) triggerBugCommentNotification(bugID string, record repo.CommentRecord, author *types.LifecycleUserSummary, mentionedUserIDs []string) {
	bug, err := l.getBug(bugID)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[bug-comment] getBug failed: bugID=%s, err=%v", bugID, err)
		return
	}

	commenterName := ""
	if author != nil {
		commenterName = author.Username
	}

	// Bug 评论通知发给：被 @ 的人 + Bug 指派人（如果指派人不在 mentionedUserIDs 中）
	targetIDs := make([]string, 0, len(mentionedUserIDs)+1)
	mentionSet := make(map[string]bool)
	for _, id := range mentionedUserIDs {
		targetIDs = append(targetIDs, id)
		mentionSet[id] = true
	}
	if bug.AssigneeUserId.Valid && !mentionSet[bug.AssigneeUserId.String] {
		targetIDs = append(targetIDs, bug.AssigneeUserId.String)
	}
	if len(targetIDs) == 0 {
		return
	}

	anchor := commentMentionAnchorFromRecord(record)
	push := larknotify.CommentMentionPush{
		EntityID:         bug.Id,
		EntityURL:        l.buildBugDetailURL(bug),
		EntityNo:         bug.BugNo,
		EntityTitle:      activityNotifyTypedTitle(string(types.ActivityObjectTypeBug), bug.Title),
		CommentID:        record.ID,
		ItemType:         anchor.ItemType,
		ParentItemType:   anchor.ParentItemType,
		ParentItemID:     anchor.ParentItemID,
		CommenterUserID:  record.CreatedBy,
		CommenterName:    commenterName,
		Content:          record.Content,
		CommentTime:      record.CreatedAt,
		MentionedUserIDs: targetIDs,
	}

	var dmTargets []string
	if l.svcCtx.UsersModel != nil {
		dmTargets = larknotify.ResolveCommentMentionDMTargets(l.ctx, push, l.svcCtx.UsersModel)
	}
	logx.WithContext(l.ctx).Infof("[bug-comment] triggerNotification: bugID=%s, commenter=%s, targets=%v, dmTargets=%v",
		bugID, record.CreatedBy, targetIDs, dmTargets)

	larknotify.SendCommentMentionAsync(l.ctx, l.svcCtx.ConfPtr(), push, l.svcCtx.UsersModel, l.svcCtx.LarkOpenAPIClient, dmTargets)
}

// triggerProjectCommentNotification 发送项目评论 @提及 飞书通知。
func (l *CommentLogic) triggerProjectCommentNotification(project *repo.ProjectRecord, record repo.CommentRecord, author *types.LifecycleUserSummary, mentionedUserIDs []string) {
	if project == nil || len(mentionedUserIDs) == 0 {
		return
	}

	commenterName := ""
	if author != nil {
		commenterName = author.Username
	}

	entityNo := strings.TrimSpace(project.ProjectCode)
	if entityNo == "" {
		entityNo = strings.TrimSpace(project.ProjectKey)
	}

	push := larknotify.CommentMentionPush{
		EntityID:         project.ID,
		EntityNo:         entityNo,
		EntityURL:        l.buildProjectDetailURL(project),
		EntityTitle:      activityNotifyTypedTitle(string(types.ActivityObjectTypeProject), project.Name),
		CommentID:        record.ID,
		CommenterUserID:  record.CreatedBy,
		CommenterName:    commenterName,
		Content:          record.Content,
		CommentTime:      record.CreatedAt,
		MentionedUserIDs: mentionedUserIDs,
	}

	var dmTargets []string
	if l.svcCtx.UsersModel != nil {
		dmTargets = larknotify.ResolveCommentMentionDMTargets(l.ctx, push, l.svcCtx.UsersModel)
	}
	logx.WithContext(l.ctx).Infof("[project-comment] triggerNotification: projectID=%s, commenter=%s, targets=%v, dmTargets=%v",
		project.ID, record.CreatedBy, mentionedUserIDs, dmTargets)

	larknotify.SendCommentMentionAsync(l.ctx, l.svcCtx.ConfPtr(), push, l.svcCtx.UsersModel, l.svcCtx.LarkOpenAPIClient, dmTargets)
}

// ─── @提及解析 ─────────────────────────────────────────

// parseMentionUserKeys 从文本中提取所有 @userKey，去重、忽略 @me/@all/@here。
// 规则：
//  1. @ 前面不能是单词字符（字母/数字/下划线），避免匹配 email 中的 @
//  2. userKey 由字母、数字、连字符、下划线组成，至少 2 字符
//  3. 自动处理中文、emoji 等非 ASCII 字符（unicode.IsLetter 支持）
func parseMentionUserKeys(content string) []string {
	if content == "" {
		return nil
	}
	runes := []rune(content)
	seen := make(map[string]struct{})
	var keys []string

	for i := 0; i < len(runes); i++ {
		if runes[i] != '@' {
			continue
		}
		// 检查 @ 前面：单词字符（字母/数字/下划线）则跳过（email 场景）
		if i > 0 && isMentionWordRune(runes[i-1]) {
			logx.Infof("[mention-parse] skip @ at %d, prev rune=%q is word char", i, runes[i-1])
			continue
		}
		// 检查 @ 后面：必须以字母/数字/下划线开头
		if i+1 >= len(runes) || !isMentionStartRune(runes[i+1]) {
			continue
		}
		// 扫描 userKey 部分
		j := i + 1
		for j < len(runes) && isMentionKeyRune(runes[j]) {
			j++
		}
		key := string(runes[i+1 : j])
		if len(key) < 2 {
			continue
		}
		lower := strings.ToLower(key)
		if lower == "all" || lower == "me" || lower == "here" {
			continue
		}
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		keys = append(keys, key)
		i = j - 1 // 跳到 userKey 末尾
	}
	return keys
}

// isMentionWordRune 判断是否为"单词字符"（用于 @ 前置检查）。
// 仅匹配 ASCII 字母、数字、下划线，@ 紧跟其后时不应视为 mention（如 email）。
// 中文等非 ASCII 字符不算，以支持 "需要@userKey" 这类写法。
func isMentionWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

// isMentionStartRune 判断 @ 后第一个字符是否合法（必须是字母/数字/下划线，不能是 . 或 -）。
func isMentionStartRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// isMentionKeyRune 判断 userKey 中的字符是否合法（字母/数字/连字符/下划线）。
func isMentionKeyRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_'
}

// mergeMentionUserIDs 将前端显式传入的 mentionedUserIds 与从 content 解析出的
// @userKey 合并查库，返回去重后的有效 user ID 列表和用户摘要。
// explicitIDs 来自请求体的 mentionedUserIds 字段；content 为评论内容原文。
func (l *CommentLogic) mergeMentionUserIDs(explicitIDs []string, content string) ([]string, []types.LifecycleUserSummary) {
	if l.svcCtx.UsersModel == nil {
		logx.WithContext(l.ctx).Errorf("[mention] UsersModel is nil, skip mention parsing")
		return []string{}, nil
	}

	// 1. 从 content 解析 @userKey
	parsedKeys := parseMentionUserKeys(content)
	logx.WithContext(l.ctx).Infof("[mention] parsedKeys=%v, content=%q", parsedKeys, content)

	// 2. 合并所有候选 key：parsedKeys + explicitIDs（都可能是 user_key/username/user ID）
	allKeys := append([]string{}, parsedKeys...)
	for _, id := range explicitIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			allKeys = append(allKeys, id)
		}
	}

	// 3. 统一查库（支持 user_key、username、user ID）
	keyToID := make(map[string]string, len(allKeys)*3)
	if len(allKeys) > 0 {
		users, err := l.svcCtx.UsersModel.FindByUserKeys(l.ctx, allKeys)
		logx.WithContext(l.ctx).Infof("[mention] FindByUserKeys keys=%v, found=%d, err=%v", allKeys, len(users), err)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[mention] FindByUserKeys failed: keys=%v, err=%v — mentions will be empty", allKeys, err)
		} else {
			for _, u := range users {
				logx.WithContext(l.ctx).Infof("[mention] matched user: key=%q, username=%q, id=%q", u.UserKey, u.Username, u.Id)
				keyToID[strings.ToLower(u.UserKey)] = u.Id
				keyToID[strings.ToLower(u.Id)] = u.Id
				if u.Username != "" {
					keyToID[strings.ToLower(u.Username)] = u.Id
				}
			}
		}
	}

	// 4. 合并解析出的 user ID，去重
	seen := make(map[string]struct{})
	var merged []string
	for _, id := range keyToID {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		merged = append(merged, id)
	}

	// 4. 查库确认有效性，构建摘要
	logx.WithContext(l.ctx).Infof("[mention] merged candidate IDs=%v (from keyToID with %d entries)", merged, len(keyToID))
	validIDs, summaries := l.resolveValidMentionedUsers(merged, "")
	logx.WithContext(l.ctx).Infof("[mention] resolveValidMentionedUsers result: validIDs=%v, summaries=%d", validIDs, len(summaries))
	return validIDs, summaries
}

// ─── 辅助函数 ─────────────────────────────────────────

func userToLifecycleSummary(u *model.Users) types.LifecycleUserSummary {
	avatarURL := ""
	if u.AvatarURL.Valid {
		avatarURL = strings.TrimSpace(u.AvatarURL.String)
	}
	return types.LifecycleUserSummary{
		ID:        u.Id,
		UserKey:   u.UserKey,
		Username:  u.Username,
		AvatarURL: avatarURL,
	}
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// IsCommentClientError 判断评论相关错误是否为客户端错误。
// IsCommentPermissionError 判定是否为对象级可见性校验拒绝——这类必须回 403，
// 不能落到 500。ensureEntityReadable 分发到的三个 Ensure*Readable 在拒绝时返回
// 的正是这三个哨兵错误（T131.2：此前它们不在任何分类名单里，用户点开无权限的
// 评论会看到"内部错误"，实际是权限不足）。
func IsCommentPermissionError(err error) bool {
	return errors.Is(err, ErrAgentRequirementPermissionDenied) ||
		errors.Is(err, ErrAgentBugPermissionDenied) ||
		errors.Is(err, ErrAgentProjectPermissionDenied) ||
		err.Error() == "forbidden"
}

func IsCommentClientError(err error) bool {
	msg := err.Error()
	if IsCommentPermissionError(err) {
		return true
	}
	// T131.2：ensureEntityReadable 引入的实体缺失/入参缺失同样是客户端错误。
	if msg == "bug not found" || msg == "project not found" ||
		msg == "entityType is required" || msg == "entityId is required" ||
		strings.HasPrefix(msg, "comments on entityType ") {
		return true
	}
	return msg == "content must not be blank" ||
		strings.HasPrefix(msg, "content exceeds maximum length") ||
		msg == "invalid parentId format" ||
		msg == "parent comment not found" ||
		msg == "parent comment does not belong to this requirement" ||
		msg == "parent comment entity mismatch" ||
		msg == "cannot reply to a non-top-level comment" ||
		msg == "comment not found" ||
		msg == "requirement not found" ||
		msg == "entityId is required for top-level comment" ||
		strings.HasPrefix(msg, "entityType must be") ||
		msg == "forbidden"
}

// 避免 unused import 告警（time 在此文件通过 recordToComment 间接使用）。
var _ = time.Now
