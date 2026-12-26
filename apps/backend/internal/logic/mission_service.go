package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/google/uuid"
)

var (
	ErrMissionPermissionDenied = errors.New("您没有权限访问该临时任务")
	ErrMissionInvalidInput     = errors.New("临时任务请求参数不合法")
)

var (
	missionPrioritySet = map[string]bool{
		"P0": true,
		"P1": true,
		"P2": true,
		"P3": true,
	}
	// 临时任务状态只允许 pending / in_progress / completed；待完成是看板根据 FINAL 交付物算出的列。
	missionStatusSet = map[string]bool{
		"pending":     true,
		"in_progress": true,
		"completed":   true,
	}
	missionBusinessTypeSet = map[string]bool{
		"LEAD":          true,
		"COLLABORATION": true,
	}
	missionMemberTypeSet = map[string]bool{
		"OWNER":       true,
		"PARTICIPANT": true,
		"WATCHER":     true,
	}
)

type MissionService struct {
	ctx                     context.Context
	svcCtx                  *svc.ServiceContext
	sendMissionNotification func(*MissionService, larknotify.MissionNotificationPush)
}

func NewMissionService(ctx context.Context, svcCtx *svc.ServiceContext) *MissionService {
	return &MissionService{ctx: ctx, svcCtx: svcCtx}
}

func (s *MissionService) List(req *types.MissionListQuery) (*types.MissionListData, error) {
	if req == nil {
		req = &types.MissionListQuery{}
	}
	spaceID, err := requireMissionSpaceID(req.SpaceID)
	if err != nil {
		return nil, err
	}
	status := strings.TrimSpace(req.Status)
	if status != "" && !missionStatusSet[status] && status != "canceled" {
		return nil, fmt.Errorf("%w: invalid status", ErrMissionInvalidInput)
	}
	if s.svcCtx == nil || s.svcCtx.MissionsModel == nil {
		return nil, fmt.Errorf("missions model not configured")
	}
	taskType, result := strings.TrimSpace(req.TaskType), strings.TrimSpace(req.AcceptanceResult)
	if taskType != "" && taskType != "normal" && taskType != "acceptance" {
		return nil, ErrMissionInvalidInput
	}
	if result != "" && result != "unselected" && result != "passed" && result != "conditional_passed" && result != "failed" && result != "not_required" {
		return nil, ErrMissionInvalidInput
	}
	for _, value := range []string{req.BusinessID, req.AssigneeUserID, req.IterationID} {
		if strings.TrimSpace(value) == "" {
			continue
		}
		if parsed, parseErr := uuid.Parse(strings.TrimSpace(value)); parseErr != nil || parsed == uuid.Nil {
			return nil, fmt.Errorf("%w: invalid list filter identity", ErrMissionInvalidInput)
		}
	}
	filter := model.MissionListFilter{
		SpaceID: spaceID, TaskType: taskType, AcceptanceResult: result,
		Page:           req.Page,
		PageSize:       req.PageSize,
		Keyword:        strings.TrimSpace(req.Keyword),
		Priority:       strings.TrimSpace(req.Priority),
		Status:         status,
		IterationID:    strings.TrimSpace(req.IterationID),
		AssigneeUserID: strings.TrimSpace(req.AssigneeUserID),
	}
	if strings.TrimSpace(req.BusinessID) != "" {
		filter.BusinessIDs = []string{strings.TrimSpace(req.BusinessID)}
	}

	if !IsAdminFromCtx(s.ctx) && !IsManagedSpaceFromCtx(s.ctx, spaceID) {
		scope, ok := ctxkey.GetListScope(s.ctx)
		if !ok {
			return nil, ErrMissionPermissionDenied
		}
		filter.RestrictVisibility = true
		filter.ScopeBusinessIDs = scope.BusinessIDs
		if userID, userErr := GetUserIDFromCtx(s.ctx); userErr == nil {
			if parsed, parseErr := uuid.Parse(strings.TrimSpace(userID)); parseErr == nil && parsed != uuid.Nil {
				filter.AcceptanceReviewerID = parsed.String()
			}
		}
		if len(scope.BusinessIDs) == 0 && filter.AcceptanceReviewerID == "" {
			return &types.MissionListData{
				List:     []types.MissionData{},
				Page:     normalizePage(req.Page),
				PageSize: normalizePageSize(req.PageSize),
				Total:    0,
				HasMore:  false,
			}, nil
		}
	}

	rows, total, err := s.svcCtx.MissionsModel.FindList(s.ctx, filter)
	if err != nil {
		return nil, err
	}
	list := make([]types.MissionData, 0, len(rows))
	if len(rows) > 0 {
		missionIDs := make([]string, 0, len(rows))
		for _, row := range rows {
			missionIDs = append(missionIDs, row.ID)
		}
		bizMap, mapErr := s.svcCtx.MissionsModel.FindBusinessesByMissionIDs(s.ctx, missionIDs)
		if mapErr != nil {
			return nil, mapErr
		}
		memberMap, memberErr := s.svcCtx.MissionsModel.FindMembersByMissionIDs(s.ctx, missionIDs)
		if memberErr != nil {
			return nil, memberErr
		}
		userMap, userErr := s.batchLoadMissionUsers(collectMissionResponseUserIDs(rows, memberMap))
		if userErr != nil {
			return nil, userErr
		}
		results, err := loadPublishedMissionAcceptanceResults(s.ctx, s.svcCtx.DefaultDB, rows)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			data := toMissionData(row, bizMap[row.ID], memberMap[row.ID], userMap)
			data.AcceptanceResult = results[row.ID]
			list = append(list, data)
		}
	}
	page := normalizePage(req.Page)
	pageSize := normalizePageSize(req.PageSize)
	return &types.MissionListData{
		List:     list,
		Page:     page,
		PageSize: pageSize,
		Total:    total,
		HasMore:  int64(page*pageSize) < total,
	}, nil
}

func (s *MissionService) Get(id string) (*types.MissionData, error) {
	if err := s.ensureMissionReadable(id); err != nil {
		return nil, err
	}
	row, err := s.svcCtx.MissionsModel.FindOne(s.ctx, id)
	if err != nil {
		return nil, missionError(err)
	}
	bizMap, err := s.svcCtx.MissionsModel.FindBusinessesByMissionIDs(s.ctx, []string{id})
	if err != nil {
		return nil, err
	}
	memberMap, err := s.svcCtx.MissionsModel.FindMembersByMissionIDs(s.ctx, []string{id})
	if err != nil {
		return nil, err
	}
	userMap, err := s.batchLoadMissionUsers(collectMissionResponseUserIDs([]*model.Mission{row}, memberMap))
	if err != nil {
		return nil, err
	}
	data := toMissionData(row, bizMap[id], memberMap[id], userMap)
	if row.TaskType == "acceptance" {
		data.Acceptance, err = s.Acceptance(id)
		if err != nil {
			return nil, err
		}
		data.AcceptanceResult = data.Acceptance.Result
	}
	return &data, nil
}

func (s *MissionService) Create(req *types.CreateMissionRequest) (*types.MissionData, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrMissionInvalidInput)
	}
	spaceID, err := requireMissionSpaceID(req.SpaceID)
	if err != nil {
		return nil, err
	}
	if s.svcCtx == nil || s.svcCtx.MissionsModel == nil {
		return nil, fmt.Errorf("missions model not configured")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", ErrMissionInvalidInput)
	}
	priority := normalizeMissionPriority(req.Priority)
	if !missionPrioritySet[priority] {
		return nil, fmt.Errorf("%w: invalid priority", ErrMissionInvalidInput)
	}
	// 创建时状态固定走初始态，前端无需提交 status。
	status := "pending"
	plannedStart, plannedEnd, err := parseMissionPlanTime(req.PlannedStartAt, req.PlannedEndAt)
	if err != nil {
		return nil, err
	}
	if err := s.validateIteration(req.IterationID); err != nil {
		return nil, err
	}
	businesses, err := s.validateMissionBusinesses(req.Businesses)
	if err != nil {
		return nil, err
	}
	members, _, userMap, err := s.validateMissionMembers(req.Members)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	currentUserID, _ := GetUserIDFromCtx(s.ctx)
	mission := &model.Mission{
		ID:             uuid.NewString(),
		SpaceID:        spaceID,
		Title:          title,
		Description:    strings.TrimSpace(req.Description),
		Priority:       priority,
		Status:         status,
		IterationID:    nullableUUIDString(req.IterationID),
		EstimateDays:   nullableEstimate(req.EstimateDays),
		PlannedStartAt: plannedStart,
		PlannedEndAt:   plannedEnd,
		Extra:          "{}",
		CreatedAt:      now,
		UpdatedAt:      now,
		CreatedBy:      nullableUUIDString(currentUserID),
		UpdatedBy:      nullableUUIDString(currentUserID),
	}

	if err := s.svcCtx.MissionsModel.Create(s.ctx, mission, businesses, members); err != nil {
		return nil, err
	}
	if creatorID := strings.TrimSpace(currentUserID); creatorID != "" {
		if _, exists := userMap[creatorID]; !exists {
			creatorMap, loadErr := s.batchLoadMissionUsers([]string{creatorID})
			if loadErr != nil {
				return nil, loadErr
			}
			for userID, profile := range creatorMap {
				userMap[userID] = profile
			}
		}
	}
	data := toMissionData(mission, businesses, members, userMap)
	if len(members) > 0 {
		s.notifyMissionMembers(mission, members, userMap, "")
	}
	return &data, nil
}

func (s *MissionService) Patch(id string, req *types.PatchMissionRequest) (*types.MissionData, error) {
	if req == nil {
		return nil, ErrMissionInvalidInput
	}
	if err := s.ensureMissionReadable(id); err != nil {
		return nil, err
	}
	row, err := s.svcCtx.MissionsModel.FindOne(s.ctx, id)
	if err != nil {
		return nil, missionError(err)
	}
	if row.TaskType == "acceptance" {
		if req.AcceptanceAction != "" {
			return s.patchAcceptance(id, req)
		}
		return s.patchOrdinaryAcceptance(id, req)
	}
	return s.patchOrdinaryTask(row, req, nil)
}

// Acceptance tasks use the same field validation and lifecycle as ordinary tasks.
// Locking and the completion outbox keep the result module consistent with them.
func (s *MissionService) patchOrdinaryAcceptance(id string, req *types.PatchMissionRequest) (*types.MissionData, error) {
	if s.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("acceptance database not configured")
	}
	var afterCommit []func()
	var data *types.MissionData
	err := s.svcCtx.DefaultDB.WithContext(s.ctx).Transaction(func(tx *gorm.DB) error {
		var row model.Mission
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
			return missionError(err)
		}
		var record productacceptance.Record
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("mission_id=?", id).Take(&record).Error; err != nil {
			return err
		}
		if req.ExpectedResultVersion != nil && *req.ExpectedResultVersion != record.ResultVersion {
			return productacceptance.ErrConflict
		}
		if req.Status != nil {
			if err := productacceptance.ValidateStatusChange(row.Status, strings.TrimSpace(*req.Status), record.Result); err != nil {
				return err
			}
		}
		origDefaultDB := s.svcCtx.DefaultDB
		origMissionsModel := s.svcCtx.MissionsModel
		s.svcCtx.DefaultDB = tx
		s.svcCtx.MissionsModel = model.NewMissionModel(tx)
		defer func() {
			s.svcCtx.DefaultDB = origDefaultDB
			s.svcCtx.MissionsModel = origMissionsModel
		}()
		local := s
		local.svcCtx = s.svcCtx
		var err error
		data, err = local.patchOrdinaryTask(&row, req, &afterCommit)
		if err != nil {
			return err
		}
		updated, err := s.svcCtx.MissionsModel.FindOne(s.ctx, id)
		if err != nil {
			return err
		}
		if err = tx.Where("mission_id=?", id).Take(&record).Error; err != nil {
			return err
		}
		data.Acceptance = local.acceptanceData(updated, record)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, notify := range afterCommit {
		notify()
	}
	return data, nil
}

func (s *MissionService) patchOrdinaryTask(row *model.Mission, req *types.PatchMissionRequest, afterCommit *[]func()) (*types.MissionData, error) {
	id := row.ID
	beforeBizMap, err := s.svcCtx.MissionsModel.FindBusinessesByMissionIDs(s.ctx, []string{id})
	if err != nil {
		return nil, err
	}
	beforeMemberMap, err := s.svcCtx.MissionsModel.FindMembersByMissionIDs(s.ctx, []string{id})
	if err != nil {
		return nil, err
	}
	beforeLeadBusinessID := missionLeadBusinessID(beforeBizMap[id])
	beforeAssigneeUserID := missionOwnerUserID(beforeMemberMap[id])

	updates := map[string]any{
		"updated_at": time.Now().UTC(),
	}
	currentUserID, _ := GetUserIDFromCtx(s.ctx)
	if strings.TrimSpace(currentUserID) != "" {
		updates["updated_by"] = currentUserID
	}
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" {
			return nil, fmt.Errorf("%w: title cannot be empty", ErrMissionInvalidInput)
		}
		updates["title"] = title
	}
	if req.Description != nil {
		updates["description"] = strings.TrimSpace(*req.Description)
	}
	if req.Priority != nil {
		priority := strings.TrimSpace(*req.Priority)
		if !missionPrioritySet[priority] {
			return nil, fmt.Errorf("%w: invalid priority", ErrMissionInvalidInput)
		}
		updates["priority"] = priority
	}
	var nextStatus string
	if req.Status != nil {
		nextStatus = strings.TrimSpace(*req.Status)
		if !missionStatusSet[nextStatus] {
			return nil, fmt.Errorf("%w: invalid status", ErrMissionInvalidInput)
		}
		updates["status"] = nextStatus
		now := time.Now().UTC()
		switch nextStatus {
		case "in_progress":
			if !row.StartedAt.Valid {
				updates["started_at"] = now
			}
			updates["completed_at"] = nil
		case "completed":
			if !row.StartedAt.Valid {
				updates["started_at"] = now
			}
			updates["completed_at"] = now
		default:
			updates["completed_at"] = nil
		}
	}
	if req.IterationID != nil {
		if err := s.validateIteration(*req.IterationID); err != nil {
			return nil, err
		}
		updates["iteration_id"] = nullableUUIDAny(*req.IterationID)
	}
	if req.ClearEstimate {
		updates["estimate_days"] = nil
	}
	if req.EstimateDays != nil {
		if *req.EstimateDays < 0 {
			return nil, fmt.Errorf("%w: estimateDays must be >= 0", ErrMissionInvalidInput)
		}
		updates["estimate_days"] = fmt.Sprintf("%.2f", *req.EstimateDays)
	}

	currentStart := row.PlannedStartAt
	currentEnd := row.PlannedEndAt
	if req.PlannedStartAt.Set {
		if req.PlannedStartAt.Null || strings.TrimSpace(req.PlannedStartAt.Value) == "" {
			currentStart = sql.NullTime{}
			updates["planned_start_at"] = nil
		} else {
			start, parseErr := types.ParseTimeISO(req.PlannedStartAt.Value)
			if parseErr != nil {
				return nil, fmt.Errorf("%w: invalid plannedStartAt", ErrMissionInvalidInput)
			}
			currentStart = sql.NullTime{Time: start.UTC(), Valid: true}
			updates["planned_start_at"] = start.UTC()
		}
	}
	if req.PlannedEndAt.Set {
		if req.PlannedEndAt.Null || strings.TrimSpace(req.PlannedEndAt.Value) == "" {
			currentEnd = sql.NullTime{}
			updates["planned_end_at"] = nil
		} else {
			end, parseErr := types.ParseTimeISO(req.PlannedEndAt.Value)
			if parseErr != nil {
				return nil, fmt.Errorf("%w: invalid plannedEndAt", ErrMissionInvalidInput)
			}
			currentEnd = sql.NullTime{Time: end.UTC(), Valid: true}
			updates["planned_end_at"] = end.UTC()
		}
	}
	if currentStart.Valid && currentEnd.Valid && currentEnd.Time.Before(currentStart.Time) {
		return nil, fmt.Errorf("%w: plannedEndAt must be >= plannedStartAt", ErrMissionInvalidInput)
	}

	updated, err := s.svcCtx.MissionsModel.Patch(s.ctx, id, updates)
	if err != nil {
		return nil, missionError(err)
	}
	if req.Businesses != nil {
		businesses, parseErr := s.validateMissionBusinesses(*req.Businesses)
		if parseErr != nil {
			return nil, parseErr
		}
		if err := s.svcCtx.MissionsModel.ReplaceBusinesses(s.ctx, id, businesses); err != nil {
			return nil, err
		}
	}
	if req.Members != nil {
		members, _, _, parseErr := s.validateMissionMembers(*req.Members)
		if parseErr != nil {
			return nil, parseErr
		}
		if err := s.svcCtx.MissionsModel.ReplaceMembers(s.ctx, id, members); err != nil {
			return nil, err
		}
	}
	bizMap, err := s.svcCtx.MissionsModel.FindBusinessesByMissionIDs(s.ctx, []string{id})
	if err != nil {
		return nil, err
	}
	memberMap, err := s.svcCtx.MissionsModel.FindMembersByMissionIDs(s.ctx, []string{id})
	if err != nil {
		return nil, err
	}
	userMap, err := s.batchLoadMissionUsers(collectMissionResponseUserIDs([]*model.Mission{updated}, memberMap))
	if err != nil {
		return nil, err
	}
	afterLeadBusinessID := missionLeadBusinessID(bizMap[id])
	afterAssigneeUserID := missionOwnerUserID(memberMap[id])
	if req.Members != nil {
		notify := func() { s.notifyMissionMembersIfChanged(updated, beforeMemberMap[id], memberMap[id], userMap) }
		if afterCommit != nil {
			*afterCommit = append(*afterCommit, notify)
		} else {
			notify()
		}
	}
	if err := enqueueMissionPatchActivityEvents(
		s.ctx,
		s.svcCtx,
		row,
		updated,
		beforeLeadBusinessID,
		afterLeadBusinessID,
		beforeAssigneeUserID,
		afterAssigneeUserID,
	); err != nil {
		return nil, err
	}
	if row.TaskType == "acceptance" {
		changes := map[string]any{}
		if req.Members != nil {
			if afterAssigneeUserID == "" {
				changes["assignment_state"] = "pending_pmo"
			} else {
				changes["reviewer_id"] = afterAssigneeUserID
				changes["assignment_state"] = "assigned"
			}
			if err := s.svcCtx.DefaultDB.Table("mission_acceptance_records").Where("mission_id=?", id).Updates(changes).Error; err != nil {
				return nil, err
			}
		}
		if row.Status != "completed" && updated.Status == "completed" {
			var record productacceptance.Record
			if err := s.svcCtx.DefaultDB.Where("mission_id=?", id).Take(&record).Error; err != nil {
				return nil, err
			}
			command, err := buildProductAcceptanceEvent(productacceptance.Event{ID: uuid.NewString(), Type: "product_acceptance.task_completed", RequirementID: record.RequirementID, MissionID: id, ReviewerID: record.ReviewerID, ActorID: currentUserID, OccurredAt: updated.UpdatedAt}, updated.MissionNo, updated.Title)
			if err != nil {
				return nil, err
			}
			if err := writeActivityOutboxInTransaction(s.ctx, s.svcCtx, command); err != nil {
				return nil, err
			}
		}
	}
	data := toMissionData(updated, bizMap[id], memberMap[id], userMap)
	return &data, nil
}

func (s *MissionService) Delete(id string) error {
	if s.svcCtx == nil || s.svcCtx.MissionsModel == nil {
		return fmt.Errorf("missions model not configured")
	}
	row, err := s.svcCtx.MissionsModel.FindOne(s.ctx, id)
	if err != nil {
		return missionError(err)
	}
	if !callerMayDeleteMission(s.ctx, row) {
		return ErrMissionPermissionDenied
	}
	currentUserID, _ := GetUserIDFromCtx(s.ctx)
	return missionError(s.svcCtx.MissionsModel.SoftDelete(s.ctx, id, currentUserID))
}

func callerMayDeleteMission(ctx context.Context, mission *model.Mission) bool {
	if mission == nil {
		return false
	}
	if IsAdminFromCtx(ctx) || IsManagedSpaceFromCtx(ctx, mission.SpaceID) {
		return true
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil {
		return false
	}
	return mission.CreatedBy.Valid && strings.TrimSpace(mission.CreatedBy.String) == strings.TrimSpace(userID)
}

func (s *MissionService) ensureMissionReadable(missionID string) error {
	return ensureMissionReadable(s.ctx, s.svcCtx, missionID)
}

// ensureMissionReadable 详情/写操作可见性：系统管理员、该任务所属空间管理员、
// 创建人、指派人（OWNER），否则仍按授权业务线交集。不把「任意空间管理员」
// 或飞书分享链接当成授权。
func ensureMissionReadable(ctx context.Context, svcCtx *svc.ServiceContext, missionID string) error {
	if IsAdminFromCtx(ctx) {
		return nil
	}
	if svcCtx == nil || svcCtx.MissionsModel == nil {
		return fmt.Errorf("missions model not configured")
	}
	row, err := svcCtx.MissionsModel.FindOne(ctx, missionID)
	if err != nil {
		return missionError(err)
	}
	if row.TaskType == "acceptance" && NewMissionService(ctx, svcCtx).canManageAcceptanceMission(row.ID) {
		return nil
	}
	userID, _ := GetUserIDFromCtx(ctx)
	userID = strings.TrimSpace(userID)
	members := []model.MissionMember{}
	if userID != "" {
		memberMap, memberErr := svcCtx.MissionsModel.FindMembersByMissionIDs(ctx, []string{missionID})
		if memberErr != nil {
			return memberErr
		}
		members = memberMap[missionID]
	}
	if missionAccessAllowed(ctx, row, userID, members, false) {
		return nil
	}
	scope, hasScope := ctxkey.GetListScope(ctx)
	if !hasScope {
		return ErrMissionPermissionDenied
	}
	allowed, err := svcCtx.MissionsModel.ExistsInBusinessScope(ctx, missionID, scope.BusinessIDs)
	if err != nil {
		return err
	}
	if allowed {
		return nil
	}
	return ErrMissionPermissionDenied
}

func missionAccessAllowed(ctx context.Context, mission *model.Mission, userID string, members []model.MissionMember, inBusinessScope bool) bool {
	if IsAdminFromCtx(ctx) {
		return true
	}
	if mission != nil && IsManagedSpaceFromCtx(ctx, mission.SpaceID) {
		return true
	}
	userID = strings.TrimSpace(userID)
	if userID != "" && mission != nil && mission.CreatedBy.Valid && strings.TrimSpace(mission.CreatedBy.String) == userID {
		return true
	}
	if userID != "" && missionOwnerUserID(members) == userID {
		return true
	}
	for _, member := range members {
		if member.UserID == userID && member.MemberType == "PARTICIPANT" {
			return true
		}
	}
	return inBusinessScope
}

func (s *MissionService) validateMissionBusinesses(input []types.MissionBusinessInput) ([]model.MissionBusiness, error) {
	if s.svcCtx == nil || s.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("business repository not configured")
	}
	if len(input) == 0 {
		return nil, fmt.Errorf("%w: at least one business is required", ErrMissionInvalidInput)
	}
	leadCount := 0
	now := time.Now().UTC()
	rows := make([]model.MissionBusiness, 0, len(input))
	seen := make(map[string]struct{}, len(input))
	for _, item := range input {
		businessID := strings.TrimSpace(item.BusinessID)
		if _, err := uuid.Parse(businessID); err != nil {
			return nil, fmt.Errorf("%w: invalid businessId", ErrMissionInvalidInput)
		}
		if _, exists := seen[businessID]; exists {
			continue
		}
		seen[businessID] = struct{}{}
		businessType := strings.ToUpper(strings.TrimSpace(item.BusinessType))
		if !missionBusinessTypeSet[businessType] {
			return nil, fmt.Errorf("%w: invalid businessType", ErrMissionInvalidInput)
		}
		if businessType == "LEAD" {
			leadCount++
		}
		if _, err := s.svcCtx.BusinessRepo.Get(s.ctx, businessID); err != nil {
			if errors.Is(err, repo.ErrBusinessNotFound) {
				return nil, fmt.Errorf("%w: business not found", ErrMissionInvalidInput)
			}
			return nil, err
		}
		rows = append(rows, model.MissionBusiness{
			BusinessID:   businessID,
			BusinessType: businessType,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}
	if leadCount != 1 {
		return nil, fmt.Errorf("%w: exactly one LEAD business is required", ErrMissionInvalidInput)
	}
	return rows, nil
}

func (s *MissionService) validateMissionMembers(input []types.MissionMemberInput) ([]model.MissionMember, string, map[string]types.LifecycleProjectRoleUser, error) {
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return nil, "", nil, fmt.Errorf("users model not configured")
	}
	if len(input) == 0 {
		return []model.MissionMember{}, "", map[string]types.LifecycleProjectRoleUser{}, nil
	}
	now := time.Now().UTC()
	rows := make([]model.MissionMember, 0, len(input))
	ownerUserID := ""
	ownerCount := 0
	seen := make(map[string]struct{}, len(input))
	userIDSet := make(map[string]struct{}, len(input))
	for _, item := range input {
		userID := strings.TrimSpace(item.UserID)
		if _, err := uuid.Parse(userID); err != nil {
			return nil, "", nil, fmt.Errorf("%w: invalid members.userId", ErrMissionInvalidInput)
		}
		memberType := strings.ToUpper(strings.TrimSpace(item.MemberType))
		if !missionMemberTypeSet[memberType] {
			return nil, "", nil, fmt.Errorf("%w: invalid members.memberType", ErrMissionInvalidInput)
		}
		key := userID + "|" + memberType
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		userIDSet[userID] = struct{}{}
		if memberType == "OWNER" {
			ownerCount++
			ownerUserID = userID
		}
		rows = append(rows, model.MissionMember{
			ID:         uuid.NewString(),
			UserID:     userID,
			MemberType: memberType,
			JoinedAt:   now,
			SortOrder:  0,
			CreatedAt:  now,
			UpdatedAt:  now,
		})
	}
	if ownerCount > 1 {
		return nil, "", nil, fmt.Errorf("%w: members 中最多允许一个 OWNER", ErrMissionInvalidInput)
	}
	userIDs := make([]string, 0, len(userIDSet))
	for userID := range userIDSet {
		userIDs = append(userIDs, userID)
	}
	userMap, err := s.batchLoadMissionUsers(userIDs)
	if err != nil {
		return nil, "", nil, err
	}
	for _, userID := range userIDs {
		if _, ok := userMap[userID]; !ok {
			return nil, "", nil, fmt.Errorf("%w: member user not found", ErrMissionInvalidInput)
		}
	}
	return rows, ownerUserID, userMap, nil
}

func (s *MissionService) validateIteration(iterationID string) error {
	iterationID = strings.TrimSpace(iterationID)
	if iterationID == "" {
		return nil
	}
	if _, err := uuid.Parse(iterationID); err != nil {
		return fmt.Errorf("%w: invalid iterationId", ErrMissionInvalidInput)
	}
	if s.svcCtx == nil || s.svcCtx.IterationModel == nil {
		return fmt.Errorf("iteration model not configured")
	}
	if _, err := s.svcCtx.IterationModel.FindByID(s.ctx, iterationID); err != nil {
		if errors.Is(err, model.ErrIterationNotFound) {
			return fmt.Errorf("%w: iteration not found", ErrMissionInvalidInput)
		}
		return err
	}
	return nil
}

func parseMissionPlanTime(startRaw, endRaw string) (sql.NullTime, sql.NullTime, error) {
	startRaw = strings.TrimSpace(startRaw)
	endRaw = strings.TrimSpace(endRaw)
	start := sql.NullTime{}
	end := sql.NullTime{}
	if startRaw != "" {
		parsed, err := types.ParseTimeISO(startRaw)
		if err != nil {
			return start, end, fmt.Errorf("%w: invalid plannedStartAt", ErrMissionInvalidInput)
		}
		start = sql.NullTime{Time: parsed.UTC(), Valid: true}
	}
	if endRaw != "" {
		parsed, err := types.ParseTimeISO(endRaw)
		if err != nil {
			return start, end, fmt.Errorf("%w: invalid plannedEndAt", ErrMissionInvalidInput)
		}
		end = sql.NullTime{Time: parsed.UTC(), Valid: true}
	}
	if start.Valid && end.Valid && end.Time.Before(start.Time) {
		return start, end, fmt.Errorf("%w: plannedEndAt must be >= plannedStartAt", ErrMissionInvalidInput)
	}
	return start, end, nil
}

// 列只存 sequence 数字；接口返回与 project_no 一样加前缀，mission 前缀是 MIS。
func formatMissionNo(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToUpper(raw), "MIS-") {
		return raw
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return raw
	}
	return fmt.Sprintf("MIS-%04d", n)
}

func toMissionData(row *model.Mission, businesses []model.MissionBusiness, members []model.MissionMember, userMap map[string]types.LifecycleProjectRoleUser) types.MissionData {
	data := types.MissionData{
		TaskType:       row.TaskType,
		ID:             row.ID,
		SpaceID:        strings.TrimSpace(row.SpaceID),
		MissionNo:      formatMissionNo(row.MissionNo),
		Title:          row.Title,
		Description:    row.Description,
		Priority:       row.Priority,
		Status:         row.Status,
		IterationID:    nullableString(row.IterationID),
		CreatedBy:      nullableString(row.CreatedBy),
		UpdatedBy:      nullableString(row.UpdatedBy),
		CreatedAt:      types.FormatTime(row.CreatedAt),
		UpdatedAt:      row.UpdatedAt.UTC().Format(time.RFC3339Nano),
		PlannedStartAt: types.FormatTimePtr(row.PlannedStartAt.Time),
		PlannedEndAt:   types.FormatTimePtr(row.PlannedEndAt.Time),
		StartedAt:      types.FormatTimePtr(row.StartedAt.Time),
		CompletedAt:    types.FormatTimePtr(row.CompletedAt.Time),
		Businesses:     make([]types.MissionBusinessData, 0, len(businesses)),
		Members:        make([]types.LifecycleProjectRoleUser, 0, len(members)),
	}
	if data.TaskType == "" {
		data.TaskType = "normal"
	}
	if row.EstimateDays.Valid {
		var value float64
		if _, err := fmt.Sscanf(row.EstimateDays.String, "%f", &value); err == nil {
			data.EstimateDays = &value
		}
	}
	for _, biz := range businesses {
		data.Businesses = append(data.Businesses, types.MissionBusinessData{
			BusinessID:   biz.BusinessID,
			BusinessType: biz.BusinessType,
		})
	}
	for _, member := range members {
		item := types.LifecycleProjectRoleUser{
			ID:         member.ID,
			UserID:     member.UserID,
			IsPrimary:  member.MemberType == "OWNER",
			JoinedAt:   toUnixTimestamp(member.JoinedAt),
			MemberType: member.MemberType,
		}
		if profile, ok := userMap[member.UserID]; ok {
			item.UserKey = profile.UserKey
			item.Username = profile.Username
			item.AvatarURL = profile.AvatarURL
			item.Department = profile.Department
		}
		data.Members = append(data.Members, item)
		if member.MemberType == "OWNER" {
			data.AssigneeUserID = member.UserID
		}
	}
	if createdBy := strings.TrimSpace(data.CreatedBy); createdBy != "" {
		data.Creator = types.LifecycleProjectRoleUser{
			ID:         createdBy,
			UserID:     createdBy,
			IsPrimary:  false,
			JoinedAt:   toUnixTimestamp(row.CreatedAt),
			MemberType: "",
		}
		if profile, ok := userMap[createdBy]; ok {
			if strings.TrimSpace(profile.ID) != "" {
				data.Creator.ID = profile.ID
			}
			data.Creator.UserKey = profile.UserKey
			data.Creator.Username = profile.Username
			data.Creator.AvatarURL = profile.AvatarURL
			data.Creator.Department = profile.Department
		}
	}
	return data
}

type missionUserRow struct {
	ID         string         `gorm:"column:id"`
	UserKey    string         `gorm:"column:user_key"`
	Username   string         `gorm:"column:username"`
	AvatarURL  sql.NullString `gorm:"column:avatar_url"`
	Department sql.NullString `gorm:"column:department"`
}

func (s *MissionService) batchLoadMissionUsers(userIDs []string) (map[string]types.LifecycleProjectRoleUser, error) {
	result := make(map[string]types.LifecycleProjectRoleUser)
	if len(userIDs) == 0 {
		return result, nil
	}
	if s.svcCtx == nil || s.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("users model not configured")
	}
	uniqueIDs := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		userID = strings.TrimSpace(userID)
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		uniqueIDs = append(uniqueIDs, userID)
	}
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	rows := make([]missionUserRow, 0, len(uniqueIDs))
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).
		Table("users").
		Select("id, user_key, username, avatar_url, department").
		Where("id IN ? AND deleted_at IS NULL", uniqueIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = types.LifecycleProjectRoleUser{
			ID:         row.ID,
			UserID:     row.ID,
			UserKey:    row.UserKey,
			Username:   row.Username,
			AvatarURL:  nullableString(row.AvatarURL),
			Department: nullableString(row.Department),
		}
	}
	return result, nil
}

func collectMissionMemberUserIDs(memberMap map[string][]model.MissionMember) []string {
	userIDSet := make(map[string]struct{})
	for _, members := range memberMap {
		for _, member := range members {
			userID := strings.TrimSpace(member.UserID)
			if userID == "" {
				continue
			}
			userIDSet[userID] = struct{}{}
		}
	}
	result := make([]string, 0, len(userIDSet))
	for userID := range userIDSet {
		result = append(result, userID)
	}
	return result
}

func collectMissionResponseUserIDs(rows []*model.Mission, memberMap map[string][]model.MissionMember) []string {
	userIDSet := make(map[string]struct{})
	for _, row := range rows {
		if row == nil {
			continue
		}
		createdBy := strings.TrimSpace(nullableString(row.CreatedBy))
		if createdBy != "" {
			userIDSet[createdBy] = struct{}{}
		}
	}
	for _, members := range memberMap {
		for _, member := range members {
			userID := strings.TrimSpace(member.UserID)
			if userID == "" {
				continue
			}
			userIDSet[userID] = struct{}{}
		}
	}
	result := make([]string, 0, len(userIDSet))
	for userID := range userIDSet {
		result = append(result, userID)
	}
	return result
}

func missionLeadBusinessID(rows []model.MissionBusiness) string {
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.BusinessType), "LEAD") {
			return strings.TrimSpace(row.BusinessID)
		}
	}
	return ""
}

func missionOwnerUserID(rows []model.MissionMember) string {
	for _, row := range rows {
		if strings.EqualFold(strings.TrimSpace(row.MemberType), "OWNER") {
			return strings.TrimSpace(row.UserID)
		}
	}
	return ""
}

func missionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, model.ErrMissionNotFound) {
		return model.ErrMissionNotFound
	}
	return err
}

func normalizeMissionPriority(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "P2"
	}
	return value
}

func normalizeMissionStatus(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "pending"
	}
	return value
}

func normalizePage(value int) int {
	if value <= 0 {
		return 1
	}
	return value
}

func normalizePageSize(value int) int {
	if value <= 0 || value > 100 {
		return 20
	}
	return value
}

func intersectIDs(left, right []string) []string {
	if len(left) == 0 || len(right) == 0 {
		return []string{}
	}
	set := make(map[string]struct{}, len(right))
	for _, value := range right {
		set[strings.TrimSpace(value)] = struct{}{}
	}
	result := make([]string, 0, len(left))
	for _, value := range left {
		value = strings.TrimSpace(value)
		if _, ok := set[value]; ok {
			result = append(result, value)
		}
	}
	return result
}

func requireMissionSpaceID(value string) (string, error) {
	spaceID := strings.TrimSpace(value)
	if spaceID == "" {
		return "", fmt.Errorf("%w: spaceId is required", ErrMissionInvalidInput)
	}
	if _, err := uuid.Parse(spaceID); err != nil {
		return "", fmt.Errorf("%w: invalid spaceId", ErrMissionInvalidInput)
	}
	return spaceID, nil
}

func nullableUUIDString(value string) sql.NullString {
	value = strings.TrimSpace(value)
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func nullableUUIDAny(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func nullableEstimate(value *float64) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: fmt.Sprintf("%.2f", *value), Valid: true}
}

func missionMembershipChanged(before, after []model.MissionMember) bool {
	return !missionMemberKeySetEqual(before, after)
}

func missionMemberChangeLines(before, after []model.MissionMember) []string {
	beforeKeys := missionMemberKeysByType(before)
	afterKeys := missionMemberKeysByType(after)
	var lines []string
	if !stringSetEqual(beforeKeys["OWNER"], afterKeys["OWNER"]) {
		lines = append(lines, "经办人已更新")
	}
	if !stringSetEqual(beforeKeys["PARTICIPANT"], afterKeys["PARTICIPANT"]) {
		lines = append(lines, "成员已更新")
	}
	if !stringSetEqual(beforeKeys["WATCHER"], afterKeys["WATCHER"]) {
		lines = append(lines, "关注者已更新")
	}
	return lines
}

func missionMemberKeySetEqual(before, after []model.MissionMember) bool {
	left := make(map[string]struct{}, len(before))
	for _, row := range before {
		left[missionMemberKey(row)] = struct{}{}
	}
	if len(left) != len(after) {
		return false
	}
	for _, row := range after {
		if _, ok := left[missionMemberKey(row)]; !ok {
			return false
		}
	}
	return true
}

func missionMemberKey(row model.MissionMember) string {
	return strings.TrimSpace(row.UserID) + "|" + strings.ToUpper(strings.TrimSpace(row.MemberType))
}

func missionMemberKeysByType(rows []model.MissionMember) map[string]map[string]struct{} {
	out := map[string]map[string]struct{}{
		"OWNER":       {},
		"PARTICIPANT": {},
		"WATCHER":     {},
	}
	for _, row := range rows {
		memberType := strings.ToUpper(strings.TrimSpace(row.MemberType))
		userID := strings.TrimSpace(row.UserID)
		if userID == "" || out[memberType] == nil {
			continue
		}
		out[memberType][userID] = struct{}{}
	}
	return out
}

func stringSetEqual(left, right map[string]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for key := range left {
		if _, ok := right[key]; !ok {
			return false
		}
	}
	return true
}

func collectMissionNotifyUserIDs(row *model.Mission, members []model.MissionMember) []string {
	seen := make(map[string]struct{})
	var ids []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if row != nil {
		add(nullableString(row.CreatedBy))
	}
	for _, member := range members {
		add(member.UserID)
	}
	return ids
}

func formatMissionStatusLabel(status string) string {
	switch strings.TrimSpace(status) {
	case "pending":
		return "待处理"
	case "in_progress":
		return "处理中"
	case "completed":
		return "已完成"
	default:
		return strings.TrimSpace(status)
	}
}

func missionUserDisplayName(userMap map[string]types.LifecycleProjectRoleUser, userID string) string {
	if profile, ok := userMap[strings.TrimSpace(userID)]; ok {
		return strings.TrimSpace(profile.Username)
	}
	return ""
}

func missionOwnerDisplayNames(members []model.MissionMember, userMap map[string]types.LifecycleProjectRoleUser) string {
	var names []string
	for _, member := range members {
		if !strings.EqualFold(strings.TrimSpace(member.MemberType), "OWNER") {
			continue
		}
		name := missionUserDisplayName(userMap, member.UserID)
		if name == "" {
			name = strings.TrimSpace(member.UserID)
		}
		names = append(names, name)
	}
	return strings.Join(names, "、")
}

func (s *MissionService) notifyMissionMembersIfChanged(
	row *model.Mission,
	before, after []model.MissionMember,
	userMap map[string]types.LifecycleProjectRoleUser,
) {
	if !missionMembershipChanged(before, after) {
		return
	}
	s.notifyMissionMembers(row, after, userMap, strings.Join(missionMemberChangeLines(before, after), "\n"))
}

func (s *MissionService) notifyMissionMembers(
	row *model.Mission,
	members []model.MissionMember,
	userMap map[string]types.LifecycleProjectRoleUser,
	actionLine string,
) {
	if s == nil || row == nil {
		return
	}
	var usersModel model.UsersModel
	if s.svcCtx != nil {
		usersModel = s.svcCtx.UsersModel
	}
	push := larknotify.MissionNotificationPush{
		MissionID:     row.ID,
		MissionNo:     formatMissionNo(row.MissionNo),
		MissionTitle:  row.Title,
		CreatorName:   missionUserDisplayName(userMap, nullableString(row.CreatedBy)),
		AssigneeNames: missionOwnerDisplayNames(members, userMap),
		StatusLabel:   formatMissionStatusLabel(row.Status),
		ActionLine:    actionLine,
		SpaceID:       strings.TrimSpace(row.SpaceID),
		DMTargets:     larknotify.ExtractUserLarkOpenIDs(s.ctx, collectMissionNotifyUserIDs(row, members), usersModel),
	}
	if s.svcCtx != nil {
		push.DMClient = s.svcCtx.LarkOpenAPIClient
	}
	if s.sendMissionNotification != nil {
		s.sendMissionNotification(s, push)
		return
	}
	if s.svcCtx == nil {
		return
	}
	larknotify.SendMissionNotificationAsync(s.ctx, s.svcCtx.ConfPtr(), push)
}
