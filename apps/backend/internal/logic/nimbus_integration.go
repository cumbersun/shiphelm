package logic

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrNimbusInvalidRequest      = errors.New("invalid Nimbus request")
	ErrNimbusAssociationConflict = errors.New("Nimbus release association conflict")
	ErrNimbusStatusConflict      = errors.New("Nimbus release status conflict")
	ErrNimbusObjectNotFound      = errors.New("Nimbus related object not found")
)

var nimbusReleaseNodeTitles = map[string]struct{}{
	"需求发布": {},
	"生产发布": {},
}

type NimbusIntegrationService struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

type nimbusReleaseOrderRow struct {
	ID                    string         `gorm:"column:id;type:uuid;primaryKey"`
	TicketNo              string         `gorm:"column:ticket_no"`
	ObjectType            string         `gorm:"column:object_type"`
	ObjectID              string         `gorm:"column:object_id"`
	WorkItemID            sql.NullString `gorm:"column:work_item_id"`
	Status                string         `gorm:"column:status"`
	CreatorUserKey        string         `gorm:"column:creator_userkey"`
	EventTime             time.Time      `gorm:"column:event_time"`
	RequestID             string         `gorm:"column:request_id"`
	InspectionTriggeredAt sql.NullTime   `gorm:"column:inspection_triggered_at"`
	CreatedAt             time.Time      `gorm:"column:created_at"`
	UpdatedAt             time.Time      `gorm:"column:updated_at"`
}

func (nimbusReleaseOrderRow) TableName() string { return "nimbus_release_orders" }

func NewNimbusIntegrationService(ctx context.Context, svcCtx *svc.ServiceContext) *NimbusIntegrationService {
	return &NimbusIntegrationService{ctx: ctx, svcCtx: svcCtx}
}

func (s *NimbusIntegrationService) ListRequirements(keyword string, page, pageSize int) (*types.NimbusRequirementListResponse, error) {
	if s == nil || s.svcCtx == nil || s.svcCtx.RequirementsModel == nil {
		return nil, errors.New("database not configured")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 50
	}
	userID, _ := s.ctx.Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("%w: authenticated user is required", ErrNimbusInvalidRequest)
	}
	scope, ok := ctxkey.GetListScope(s.ctx)
	if !ok {
		scope.BusinessIDs = []string{}
	}
	filter := model.RequirementsFilter{
		BusinessIDs:     scope.BusinessIDs,
		CurrentUserID:   userID,
		ResolveQuery:    strings.TrimSpace(keyword),
		SortByUpdatedAt: true,
	}
	total, err := s.svcCtx.RequirementsModel.Count(s.ctx, filter)
	if err != nil {
		return nil, err
	}
	offset := (page - 1) * pageSize
	rows, err := s.svcCtx.RequirementsModel.FindList(s.ctx, filter, offset, pageSize)
	if err != nil {
		return nil, err
	}
	items := make([]types.NimbusRequirementItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.NimbusRequirementItem{ID: row.Id, RequirementNo: row.RequirementNo, Title: row.Title, UpdatedAt: row.UpdatedAt.UTC()})
	}
	return &types.NimbusRequirementListResponse{Items: items, Page: page, PageSize: pageSize, HasMore: int64(offset+len(items)) < total}, nil
}

func (s *NimbusIntegrationService) ListBugs(keyword string, page, pageSize int) (*types.NimbusBugListResponse, error) {
	if s == nil || s.svcCtx == nil || s.svcCtx.BugsModel == nil {
		return nil, errors.New("database not configured")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 50
	}
	userID, _ := s.ctx.Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("%w: authenticated user is required", ErrNimbusInvalidRequest)
	}
	scope, ok := ctxkey.GetListScope(s.ctx)
	if !ok {
		scope.BusinessIDs = []string{}
	}
	offset := (page - 1) * pageSize
	rows, total, err := s.svcCtx.BugsModel.FindList(s.ctx, model.BugsFilter{
		BusinessIDs:   scope.BusinessIDs,
		CurrentUserID: userID,
		Keyword:       strings.TrimSpace(keyword),
		SortBy:        "updated_at",
		SortOrder:     "desc",
	}, offset, pageSize)
	if err != nil {
		return nil, err
	}
	items := make([]types.NimbusBugItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.NimbusBugItem{ID: row.Id, BugNo: row.BugNo, Title: row.Title, UpdatedAt: row.UpdatedAt.UTC()})
	}
	return &types.NimbusBugListResponse{Items: items, Page: page, PageSize: pageSize, HasMore: int64(offset+len(items)) < total}, nil
}

func (s *NimbusIntegrationService) ListReleaseTasks(requirementID string) (*types.NimbusReleaseTaskListResponse, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("%w: requirement_id is required", ErrNimbusInvalidRequest)
	}
	visible, err := s.requirementVisible(requirementID)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, ErrNimbusObjectNotFound
	}
	nodes, err := s.svcCtx.RequirementNodesModel.FindByRequirement(s.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	nodeIDs := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if _, ok := nimbusReleaseNodeTitles[strings.TrimSpace(node.Title)]; ok && !node.DeletedAt.Valid {
			nodeIDs[node.Id] = struct{}{}
		}
	}
	if len(nodeIDs) == 0 {
		return &types.NimbusReleaseTaskListResponse{Items: []types.NimbusReleaseTaskItem{}}, nil
	}
	rows, err := s.svcCtx.WorkItemsModel.FindList(s.ctx, model.WorkItemsFilter{
		RequirementID: requirementID,
		SortBy:        "updated_at",
		SortOrder:     "desc",
	}, 0, 1000)
	if err != nil {
		return nil, err
	}
	releaseTasks := make([]*model.WorkItems, 0, len(rows))
	for _, row := range rows {
		if _, ok := nodeIDs[row.RequirementNodeId]; !ok || row.WorkItemType == review.WorkItemTypeReview || row.DeletedAt.Valid {
			continue
		}
		releaseTasks = append(releaseTasks, row)
	}
	assigneeNames, err := workItemAssigneeNames(s.ctx, s.svcCtx.UsersModel, releaseTasks)
	if err != nil {
		return nil, err
	}
	items := make([]types.NimbusReleaseTaskItem, 0, len(releaseTasks))
	for _, row := range releaseTasks {
		title := row.Title
		if name := assigneeNames[strings.TrimSpace(nullableString(row.AssigneeUserId))]; name != "" {
			title += "-" + name
		}
		items = append(items, types.NimbusReleaseTaskItem{ID: row.Id, Title: title, Status: row.Status, UpdatedAt: row.UpdatedAt.UTC()})
	}
	return &types.NimbusReleaseTaskListResponse{Items: items}, nil
}

func (s *NimbusIntegrationService) requirementVisible(requirementID string) (bool, error) {
	userID, _ := s.ctx.Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false, fmt.Errorf("%w: authenticated user is required", ErrNimbusInvalidRequest)
	}
	scope, ok := ctxkey.GetListScope(s.ctx)
	if !ok {
		scope.BusinessIDs = []string{}
	}
	rows, err := s.svcCtx.RequirementsModel.FindList(s.ctx, model.RequirementsFilter{
		RequirementID: requirementID,
		BusinessIDs:   scope.BusinessIDs,
		CurrentUserID: userID,
	}, 0, 1)
	if err != nil {
		return false, err
	}
	return len(rows) == 1, nil
}

func (s *NimbusIntegrationService) ApplyReleaseStatus(command types.NimbusReleaseStatusCommand) (*types.NimbusCallbackResult, error) {
	if s == nil || s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return nil, errors.New("database not configured")
	}
	command = normalizeNimbusReleaseStatusCommand(command)
	if err := validateNimbusReleaseStatusCommand(command); err != nil {
		return nil, err
	}

	result := &types.NimbusCallbackResult{TicketNo: command.TicketNo, Status: command.Status, Result: "processed"}
	lifecycle := NewLifecycleAPILogic(s.ctx, s.svcCtx)
	err := lifecycle.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if tx == nil || tx.svcCtx == nil || tx.svcCtx.DefaultDB == nil {
			return errors.New("Nimbus transaction is not configured")
		}
		db := tx.svcCtx.DefaultDB.WithContext(tx.ctx)
		var current nimbusReleaseOrderRow
		where, whereArgs := nimbusReleaseOrderWhere(command)
		findErr := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where(where, whereArgs...).Take(&current).Error
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return findErr
		}
		if findErr == nil {
			next, changed, duplicate, transitionErr := NimbusReleaseStatusTransition(current.Status, command.Status)
			if transitionErr != nil {
				return fmt.Errorf("%w: %v", ErrNimbusStatusConflict, transitionErr)
			}
			if duplicate {
				result.Result = "duplicate"
				return nil
			}
			if changed {
				command.Status = next
				result.Status = next
			}
		}

		workItemTitle, taskChanged, nextTaskStatus, workItemID, validationErr := validateAndPlanNimbusMutation(tx.ctx, tx.svcCtx, command)
		if validationErr != nil {
			return validationErr
		}
		taskStatusError := ""
		now := time.Now().UTC()
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			current = nimbusReleaseOrderRow{
				ID: uuid.NewString(), TicketNo: command.TicketNo, ObjectType: command.ObjectType, ObjectID: command.ObjectID,
				WorkItemID: sql.NullString{String: command.TaskID, Valid: command.TaskID != ""},
				Status:     command.Status, CreatorUserKey: command.CreatorUserKey,
				EventTime: command.EventTime, RequestID: command.RequestID, CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(&current).Error; err != nil {
				return err
			}
		} else {
			if err := db.Model(&nimbusReleaseOrderRow{}).Where(where, whereArgs...).Updates(map[string]any{
				"status": command.Status, "creator_userkey": command.CreatorUserKey,
				"event_time": command.EventTime, "request_id": command.RequestID, "updated_at": now,
			}).Error; err != nil {
				return err
			}
		}
		if taskChanged {
			if err := db.Exec("SAVEPOINT nimbus_task_status").Error; err != nil {
				return err
			}
			afterCommitLen := 0
			if tx.afterCommit != nil {
				afterCommitLen = len(*tx.afterCommit)
			}
			transactionService := NewWorkItemService(tx.ctx, tx.svcCtx)
			transactionService.afterCommit = tx.afterCommit
			transactionService.webhookInTransaction = true
			transactionService.enforceMutationGuards = true
			_, patchErr := transactionService.patchRow(workItemID, &types.PatchWorkItemRequest{Status: &nextTaskStatus})
			if patchErr != nil {
				if err := db.Exec("ROLLBACK TO SAVEPOINT nimbus_task_status").Error; err != nil {
					return err
				}
				if tx.afterCommit != nil {
					*tx.afterCommit = (*tx.afterCommit)[:afterCommitLen]
				}
				taskStatusError = nimbusTaskStatusFailureDescription(patchErr)
			}
			if err := db.Exec("RELEASE SAVEPOINT nimbus_task_status").Error; err != nil {
				return err
			}
		}
		return enqueueNimbusReleaseActivity(tx.ctx, tx.svcCtx, command, workItemTitle, taskStatusError)
	})
	if err != nil {
		logx.Errorf("[nimbus-status] transaction_rollback=true rollback_scope=shared_webhook_transaction reason=%s ticket=%s object_type=%s object_id=%s task_id=%s status=%s err=%v",
			nimbusRollbackReason(err), command.TicketNo, command.ObjectType, command.ObjectID, command.TaskID, command.Status, err)
		return nil, err
	}
	s.maybeTriggerInspectionAfterPublish(command, result)
	return result, nil
}

// nimbusRollbackReason classifies failures that abort the shared Nimbus
// transaction. The classification is observational only; it must not affect
// retry/drop behavior or the transaction itself.
func nimbusRollbackReason(err error) string {
	if err == nil {
		return "unknown"
	}
	if errors.Is(err, ErrNimbusInvalidRequest) ||
		errors.Is(err, ErrNimbusAssociationConflict) ||
		errors.Is(err, ErrNimbusStatusConflict) ||
		errors.Is(err, ErrNimbusObjectNotFound) {
		return "data"
	}
	return "infrastructure"
}

func normalizeNimbusReleaseStatusCommand(command types.NimbusReleaseStatusCommand) types.NimbusReleaseStatusCommand {
	command.TicketNo = strings.TrimSpace(command.TicketNo)
	command.ObjectType = strings.ToLower(strings.TrimSpace(command.ObjectType))
	command.ObjectID = strings.TrimSpace(command.ObjectID)
	command.TaskID = strings.TrimSpace(command.TaskID)
	command.Status = strings.ToUpper(strings.TrimSpace(command.Status))
	command.CreatorUserKey = strings.TrimSpace(command.CreatorUserKey)
	command.RequestID = strings.TrimSpace(command.RequestID)
	command.AppName = strings.TrimSpace(command.AppName)
	if command.EventTime.IsZero() {
		command.EventTime = time.Now().UTC()
	} else {
		command.EventTime = command.EventTime.UTC()
	}
	if command.ObjectType == types.NimbusObjectTypeBug {
		command.TaskID = ""
	}
	return command
}

func validateNimbusReleaseStatusCommand(command types.NimbusReleaseStatusCommand) error {
	if command.TicketNo == "" || command.ObjectID == "" || command.ObjectType == "" {
		return fmt.Errorf("%w: required field is missing", ErrNimbusInvalidRequest)
	}
	if command.ObjectType != types.NimbusObjectTypeFeat && command.ObjectType != types.NimbusObjectTypeBug {
		return fmt.Errorf("%w: unsupported object type %q", ErrNimbusInvalidRequest, command.ObjectType)
	}
	if command.ObjectType == types.NimbusObjectTypeFeat && command.TaskID == "" {
		return fmt.Errorf("%w: task id is required for feat", ErrNimbusInvalidRequest)
	}
	if _, err := nimbusRequireUUID("object_id", command.ObjectID); err != nil {
		return err
	}
	if command.TaskID != "" {
		if _, err := nimbusRequireUUID("task_id", command.TaskID); err != nil {
			return err
		}
	}
	if _, _, _, err := NimbusReleaseStatusTransition("", command.Status); err != nil {
		return fmt.Errorf("%w: %v", ErrNimbusInvalidRequest, err)
	}
	return nil
}

func validateAndPlanNimbusMutation(ctx context.Context, svcCtx *svc.ServiceContext, command types.NimbusReleaseStatusCommand) (workItemTitle string, taskChanged bool, nextTaskStatus, workItemID string, err error) {
	if command.ObjectType == types.NimbusObjectTypeBug {
		if err := validateNimbusBug(ctx, svcCtx, command.ObjectID); err != nil {
			return "", false, "", "", err
		}
		return "", false, "", "", nil
	}
	wi, _, validationErr := validateNimbusFeatObjects(ctx, svcCtx, command)
	if validationErr != nil {
		return "", false, "", "", validationErr
	}
	nextTaskStatus, taskChanged, transitionErr := NimbusTaskTransition(wi.Status, command.Status)
	if transitionErr != nil {
		return "", false, "", "", fmt.Errorf("%w: %v", ErrNimbusInvalidRequest, transitionErr)
	}
	return wi.Title, taskChanged, nextTaskStatus, wi.Id, nil
}

func validateNimbusBug(ctx context.Context, svcCtx *svc.ServiceContext, bugID string) error {
	if svcCtx == nil || svcCtx.BugsModel == nil {
		return errors.New("database not configured")
	}
	bug, err := svcCtx.BugsModel.FindOne(ctx, bugID)
	if err != nil || bug == nil || bug.DeletedAt.Valid {
		return ErrNimbusObjectNotFound
	}
	return nil
}

func validateNimbusFeatObjects(ctx context.Context, svcCtx *svc.ServiceContext, command types.NimbusReleaseStatusCommand) (*model.WorkItems, *model.RequirementNodes, error) {
	requirement, err := svcCtx.RequirementsModel.FindOne(ctx, command.ObjectID)
	if err != nil || requirement.DeletedAt.Valid || strings.EqualFold(requirement.Status, "DONE") || strings.EqualFold(requirement.Status, "TERMINATED") {
		return nil, nil, ErrNimbusObjectNotFound
	}
	wi, err := svcCtx.WorkItemsModel.FindOne(ctx, command.TaskID)
	if err != nil || wi.DeletedAt.Valid {
		return nil, nil, ErrNimbusObjectNotFound
	}
	if wi.RequirementId != command.ObjectID || wi.WorkItemType == review.WorkItemTypeReview {
		return nil, nil, ErrNimbusAssociationConflict
	}
	node, err := svcCtx.RequirementNodesModel.FindOne(ctx, wi.RequirementNodeId)
	if err != nil || node.DeletedAt.Valid {
		return nil, nil, ErrNimbusObjectNotFound
	}
	if node.RequirementId != command.ObjectID {
		return nil, nil, ErrNimbusAssociationConflict
	}
	if _, ok := nimbusReleaseNodeTitles[strings.TrimSpace(node.Title)]; !ok {
		return nil, nil, ErrNimbusAssociationConflict
	}
	return wi, node, nil
}

func nimbusReleaseOrderWhere(command types.NimbusReleaseStatusCommand) (string, []any) {
	args := []any{command.TicketNo, command.ObjectType, command.ObjectID}
	if command.TaskID == "" {
		return "ticket_no = ? AND object_type = ? AND object_id = ? AND work_item_id IS NULL", args
	}
	return "ticket_no = ? AND object_type = ? AND object_id = ? AND work_item_id = ?", append(args, command.TaskID)
}

func nimbusAssociationTaskKey(command types.NimbusReleaseStatusCommand) string {
	if command.TaskID == "" {
		return "-"
	}
	return command.TaskID
}

func nimbusReleaseActivityIdentity(command types.NimbusReleaseStatusCommand) string {
	return strings.Join([]string{
		"nimbus",
		command.TicketNo,
		strings.ToLower(command.Status),
		command.ObjectType,
		command.ObjectID,
		nimbusAssociationTaskKey(command),
	}, ":")
}

func nimbusReleaseActivityOperationID(command types.NimbusReleaseStatusCommand) string {
	raw := nimbusReleaseActivityIdentity(command)
	if len(raw) <= activityOperationIDMaxLen {
		return raw
	}
	sum := sha256.Sum256([]byte(raw))
	suffix := hex.EncodeToString(sum[:8])
	keep := activityOperationIDMaxLen - len(suffix) - 1
	return raw[:keep] + ":" + suffix
}

func nimbusReleaseActivityDedupeKey(command types.NimbusReleaseStatusCommand) string {
	return nimbusReleaseActivityIdentity(command)
}

func nimbusTaskStatusFailureNote(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	const marker = "当前验收节点缺失验收报告"
	if strings.Contains(err.Error(), marker) {
		return marker, true
	}
	return "", false
}

func nimbusTaskStatusFailureDescription(err error) string {
	if note, ok := nimbusTaskStatusFailureNote(err); ok {
		return note
	}
	if err == nil {
		return "任务状态未更新"
	}
	return "任务状态更新失败：" + nimbusActivityErrorMessage(err)
}

// nimbusActivityErrorMessage intentionally keeps diagnostic details out of the
// user-visible activity. Full errors (including wrapped database context) stay
// in service logs; activities contain only one concise, bounded line.
func nimbusActivityErrorMessage(err error) string {
	if err == nil {
		return "未知错误"
	}
	message := strings.TrimSpace(err.Error())
	if index := strings.IndexAny(message, "\r\n"); index >= 0 {
		message = strings.TrimSpace(message[:index])
	}
	const maxLength = 100
	if len(message) > maxLength {
		message = message[:maxLength] + "..."
	}
	if message == "" {
		return "未知错误"
	}
	return message
}

func enqueueNimbusReleaseActivity(ctx context.Context, svcCtx *svc.ServiceContext, command types.NimbusReleaseStatusCommand, workItemTitle, taskStatusError string) error {
	eventType := "nimbus_release_" + strings.ToLower(command.Status)
	objectType := nimbusActivityObjectType(command.ObjectType)
	detail := &ActivityEventDetailInput{
		DetailTarget: nimbusReleaseActivityTarget(command, workItemTitle),
	}
	if note := strings.TrimSpace(taskStatusError); note != "" {
		detail.DetailTarget["taskStatusError"] = note
	}
	operationID := nimbusReleaseActivityOperationID(command)
	var users nimbusUserLookup
	baseURL := ""
	if svcCtx != nil {
		users = svcCtx.UsersModel
		baseURL = svcCtx.Config.NimbusIntegration.BaseURL
	}
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: objectType, ObjectID: command.ObjectID,
		EventType: eventType, ActionType: "status_flow",
		Actor:      nimbusActivityActor(ctx, users, command.CreatorUserKey),
		OccurredAt: command.EventTime, Source: "sync",
		Detail: &ActivityEventDetailInput{
			Sentence:     &ActivityEventSentence{Template: ActivitySentenceAction, Verb: nimbusReleaseActivityVerb(eventType, detail, baseURL)},
			DetailTarget: detail.DetailTarget,
		},
		OperationID: operationID,
		DedupeKey:   nimbusReleaseActivityDedupeKey(command),
	})
}

func enqueueNimbusConsumptionFailureActivity(ctx context.Context, svcCtx *svc.ServiceContext, command types.NimbusReleaseStatusCommand, cause error) error {
	message := "云枢状态消费失败，任务状态未更新"
	if cause != nil {
		message += ": " + nimbusActivityErrorMessage(cause)
	}
	detail := &ActivityEventDetailInput{DetailTarget: nimbusReleaseActivityTarget(command, "")}
	detail.DetailTarget["consumptionError"] = message
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: nimbusActivityObjectType(command.ObjectType), ObjectID: command.ObjectID,
		EventType: "nimbus_release_failed", ActionType: "status_flow",
		Actor: nimbusActivityActor(ctx, svcCtx.UsersModel, command.CreatorUserKey), OccurredAt: command.EventTime, Source: "sync",
		Detail:      &ActivityEventDetailInput{Sentence: &ActivityEventSentence{Template: ActivitySentenceAction, Verb: message}, DetailTarget: detail.DetailTarget},
		OperationID: nimbusReleaseActivityOperationID(command) + ":failure",
		DedupeKey:   nimbusReleaseActivityDedupeKey(command) + ":failure",
	})
}

func nimbusActivityObjectType(objectType string) string {
	if objectType == types.NimbusObjectTypeBug {
		return "bug"
	}
	return "requirement"
}

func nimbusReleaseActivityTarget(command types.NimbusReleaseStatusCommand, workItemTitle string) map[string]any {
	target := map[string]any{
		"ticketNo":   command.TicketNo,
		"objectType": command.ObjectType,
	}
	if title := strings.TrimSpace(workItemTitle); title != "" {
		target["workItemTitle"] = title
	}
	if command.CreatorUserKey != "" {
		target["creatorUserkey"] = command.CreatorUserKey
	}
	if command.AppName != "" {
		target["appName"] = command.AppName
	}
	if command.AppID != 0 {
		target["appId"] = command.AppID
	}
	return target
}

func nimbusReleaseActivityVerb(eventType string, detail *ActivityEventDetailInput, baseURL ...string) string {
	order := nimbusReleaseOrderLabel(detail)
	title := nimbusReleaseWorkItemTitle(detail)
	configuredBase := ""
	if len(baseURL) > 0 {
		configuredBase = baseURL[0]
	}
	orderLabel := nimbusOrderActivityLabel(configuredBase, order, eventType)
	appLabel := nimbusApplicationActivityLabel(configuredBase, detail, eventType)
	// Approval-stage copy says 提交审批/审批通过; execution-stage copy says 发布成功/发布失败.
	releaseOrder := "云枢发布单「" + order + "」"
	if appLabel != "" {
		releaseOrder += "在应用「" + appLabel + "」"
	}
	taskOutcome := nimbusReleaseTaskOutcome(detail)
	switch eventType {
	case "nimbus_release_submitted", "nimbus_release_created":
		if taskOutcome == "" {
			taskOutcome = "开始执行"
		}
		return "创建了云枢发布单「" + orderLabel + "」并提交审批" + nimbusReleaseTaskClause(title, taskOutcome)
	case "nimbus_release_approved":
		if appLabel == "" {
			return "云枢发布单「" + order + "」审批通过，等待发布执行"
		}
		return "云枢发布单「" + order + "」审批通过，请前往应用「" + appLabel + "」部署"
	case "nimbus_release_published", "nimbus_release_succeeded":
		if taskOutcome == "" {
			taskOutcome = "已完成"
		}
		return releaseOrder + "发布成功" + nimbusReleaseTaskClause(title, taskOutcome)
	case "nimbus_release_failed":
		return releaseOrder + "发布失败" + nimbusReleaseTaskClause(title, "未完成")
	case "nimbus_release_cancelled":
		return releaseOrder + "已取消"
	default:
		return ""
	}
}

// nimbusReleaseTaskClause is empty for bug orders, which have no linked task.
func nimbusReleaseTaskOutcome(detail *ActivityEventDetailInput) string {
	note := strings.TrimSpace(activityDetailTargetString(nimbusActivityTarget(detail), "taskStatusError"))
	if note == "" {
		return ""
	}
	return "未更新：" + note
}

func nimbusReleaseTaskClause(title, outcome string) string {
	if title == "" || outcome == "" {
		return ""
	}
	return "，关联发布任务「" + title + "」" + outcome
}

func nimbusOrderActivityLabel(baseURL, order, eventType string) string {
	switch eventType {
	case "nimbus_release_submitted", "nimbus_release_created":
	default:
		return order
	}
	href := nimbusActivityHref(baseURL, "/approvals/deploy/"+url.PathEscape(order))
	if href == "" || order == "" || order == "发布单" || strings.ContainsAny(order, "[]\n") {
		return order
	}
	return "[" + order + "](" + href + ")"
}

func nimbusApplicationActivityLabel(baseURL string, detail *ActivityEventDetailInput, eventType string) string {
	switch eventType {
	case "nimbus_release_approved", "nimbus_release_published", "nimbus_release_succeeded", "nimbus_release_failed", "nimbus_release_cancelled":
	default:
		return ""
	}
	target := nimbusActivityTarget(detail)
	appID := activityDetailTargetString(target, "appId")
	if appID == "" || appID == "0" {
		return ""
	}
	label := activityDetailTargetString(target, "appName")
	if label == "" {
		label = appID
	}
	href := nimbusActivityHref(baseURL, "/applications/"+url.PathEscape(appID))
	if href == "" || strings.ContainsAny(label, "[]\n") {
		return label
	}
	return "[" + label + "](" + href + ")"
}

func nimbusActivityHref(baseURL, path string) string {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		return ""
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/") + "/" + strings.TrimLeft(path, "/")
}

func nimbusReleaseOrderLabel(detail *ActivityEventDetailInput) string {
	target := nimbusActivityTarget(detail)
	if ticket := activityDetailTargetString(target, "ticketNo"); ticket != "" {
		return ticket
	}
	if no := activityDetailTargetString(target, "releaseOrderNo"); no != "" {
		return no
	}
	if id := activityDetailTargetString(target, "releaseOrderId"); id != "" {
		return id
	}
	return "发布单"
}

func nimbusReleaseWorkItemTitle(detail *ActivityEventDetailInput) string {
	return activityDetailTargetString(nimbusActivityTarget(detail), "workItemTitle")
}

func nimbusCreatorUserKey(target map[string]any) string {
	if key := activityDetailTargetString(target, "creatorUserkey"); key != "" {
		return key
	}
	return activityDetailTargetString(target, "operatorUserkey")
}

func nimbusActivityTarget(detail *ActivityEventDetailInput) map[string]any {
	if detail == nil {
		return nil
	}
	return detail.DetailTarget
}

type nimbusUserLookup interface {
	FindOneByUserKey(ctx context.Context, userKey string) (*model.Users, error)
}

func lookupNimbusOperator(ctx context.Context, users nimbusUserLookup, userKey string) *model.Users {
	if users == nil {
		return nil
	}
	key := repo.UserKeyFromSSOUsername(userKey)
	if key == "" {
		return nil
	}
	user, err := users.FindOneByUserKey(ctx, key)
	if err != nil || user == nil {
		return nil
	}
	return user
}

func nimbusActivityActor(ctx context.Context, users nimbusUserLookup, userKey string) ActivityEventActorInput {
	if user := lookupNimbusOperator(ctx, users, userKey); user != nil {
		return ActivityEventActorInput{Type: activityActorUser, UserID: user.Id}
	}
	return ActivityEventActorInput{Type: activityActorSystem, SystemKey: "nimbus"}
}

// hydrateNimbusReleaseSentence restores 云枢 links on read: the viewer filter drops stored
// sentences and the generic rebuild has no access to the Nacos base URL.
func hydrateNimbusReleaseSentence(baseURL string, event *activityEventDocument) {
	if event == nil || event.Detail == nil || !strings.HasPrefix(event.EventType, "nimbus_release_") {
		return
	}
	event.Detail.Sentence = &ActivityEventSentence{
		Template: ActivitySentenceAction,
		Verb:     nimbusReleaseActivityVerb(event.EventType, event.Detail, baseURL),
	}
}

func hydrateNimbusReleaseActor(ctx context.Context, users nimbusUserLookup, event *activityEventDocument) {
	if event == nil {
		return
	}
	if strings.TrimSpace(event.Actor.Type) != activityActorSystem || strings.TrimSpace(event.Actor.SystemKey) != "nimbus" {
		return
	}
	key := nimbusCreatorUserKey(event.DetailTarget)
	if key == "" && event.Detail != nil {
		key = nimbusCreatorUserKey(event.Detail.DetailTarget)
	}
	user := lookupNimbusOperator(ctx, users, key)
	if user == nil {
		return
	}
	event.Actor = userToActivityActor(user)
}
