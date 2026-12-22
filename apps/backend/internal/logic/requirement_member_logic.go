package logic

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

func normalizeRequirementMemberType(value string) string {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "OWNER":
		return "OWNER"
	case "WATCHER":
		return "WATCHER"
	default:
		return "PARTICIPANT"
	}
}

func normalizeRequirementMemberTypeFilter(raw string) (string, error) {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	switch value {
	case "OWNER", "PARTICIPANT", "WATCHER":
		return value, nil
	default:
		return "", fmt.Errorf("memberType must be OWNER, PARTICIPANT or WATCHER")
	}
}

func normalizeRequirementMemberUsers(users []string) ([]string, error) {
	if len(users) == 0 {
		return nil, fmt.Errorf("users is required")
	}
	out := make([]string, 0, len(users))
	seen := make(map[string]struct{}, len(users))
	for _, raw := range users {
		userID := strings.TrimSpace(raw)
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		out = append(out, userID)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("users is required")
	}
	return out, nil
}

func (l *LifecycleAPILogic) requireRequirementMemberWriteAccess(requirementID string) error {
	if l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return fmt.Errorf("database not configured")
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, strings.TrimSpace(requirementID))
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("requirement not found")
		}
		return err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return err
	}
	// 终态校验在管理员短路之前：已完成/已终止的成员也不能改。
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if row.CreatedBy.Valid && row.CreatedBy.String == userID {
		return nil
	}
	isRelated, err := IsRequirementActiveParticipant(l.ctx, l.svcCtx, requirementID, userID)
	if err != nil {
		return err
	}
	if isRelated {
		return nil
	}
	hasBizAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, requirementID)
	if err != nil || !hasBizAccess {
		return ErrPermRequirementModify
	}
	return nil
}

func (l *LifecycleAPILogic) ensureRequirementAllowsMemberAddition(requirementID string) error {
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, strings.TrimSpace(requirementID))
	if err != nil {
		return err
	}
	status := strings.ToUpper(strings.TrimSpace(row.Status))
	if status == "DONE" || status == "TERMINATED" {
		return fmt.Errorf("需求已完成或已终止，不能新增成员")
	}
	return nil
}

func (l *LifecycleAPILogic) resolveRequirementMemberRoleKey(reqRoleKey string, userIDs []string) (string, error) {
	if roleKey := strings.TrimSpace(reqRoleKey); roleKey != "" {
		return roleKey, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.UserRolesModel == nil || l.svcCtx.RolesModel == nil || len(userIDs) == 0 {
		return "", fmt.Errorf("roleKey is required")
	}
	fallbackUserID := strings.TrimSpace(userIDs[0])
	roleIDs, err := l.svcCtx.UserRolesModel.FindActiveRoleIDsByUserID(l.ctx, fallbackUserID)
	if err != nil {
		return "", err
	}
	for _, roleID := range roleIDs {
		role, findErr := l.svcCtx.RolesModel.FindOne(l.ctx, strings.TrimSpace(roleID))
		if findErr != nil {
			if findErr == model.ErrNotFound {
				continue
			}
			return "", findErr
		}
		if roleKey := strings.TrimSpace(role.RoleKey); roleKey != "" {
			return roleKey, nil
		}
	}
	return "", fmt.Errorf("roleKey is required")
}

func (l *LifecycleAPILogic) ListRequirementMembers(requirementID string, page, pageSize int, memberType string) (*types.LifecycleRequirementMembersResponse, error) {
	if l.svcCtx == nil || l.svcCtx.RequirementParticipantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	if _, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID); err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("requirement not found")
		}
		return nil, err
	}
	if err := l.ensureScopedRequirementReadable(requirementID); err != nil {
		return nil, err
	}
	normalizedMemberType, err := normalizeRequirementMemberTypeFilter(memberType)
	if err != nil {
		return nil, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	rows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirementAndMemberType(l.ctx, requirementID, normalizedMemberType)
	if err != nil {
		return nil, err
	}
	total := int64(len(rows))
	start := (page - 1) * pageSize
	if start > len(rows) {
		start = len(rows)
	}
	end := start + pageSize
	if end > len(rows) {
		end = len(rows)
	}
	pageRows := rows[start:end]
	members, err := l.groupRequirementParticipantRows(pageRows)
	if err != nil {
		return nil, err
	}
	return &types.LifecycleRequirementMembersResponse{
		Members:  members,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func (l *LifecycleAPILogic) addRequirementMemberInTx(requirementID string, req *types.AddLifecycleRequirementMemberRequest) (*types.LifecycleRequirementMemberCreateResponse, error) {
	if err := l.requireRequirementMemberWriteAccess(requirementID); err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.RequirementParticipantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	requirementID = strings.TrimSpace(requirementID)
	if err := l.ensureRequirementAllowsMemberAddition(requirementID); err != nil {
		return nil, err
	}
	memberType := strings.ToUpper(strings.TrimSpace(req.MemberType))
	if memberType == "" {
		return nil, fmt.Errorf("memberType is required")
	}
	if memberType != "OWNER" && memberType != "PARTICIPANT" && memberType != "WATCHER" {
		return nil, fmt.Errorf("memberType must be OWNER, PARTICIPANT or WATCHER")
	}
	userIDs, err := normalizeRequirementMemberUsers(req.Users)
	if err != nil {
		return nil, err
	}
	beforeMembers, err := l.requirementMembersSnapshot(requirementID)
	if err != nil {
		return nil, err
	}
	if memberType == "WATCHER" {
		existingWatchers, listErr := l.svcCtx.RequirementParticipantsModel.FindByRequirementAndMemberType(l.ctx, requirementID, "WATCHER")
		if listErr != nil {
			return nil, listErr
		}
		existingByUserID := make(map[string]struct{}, len(existingWatchers))
		for _, watcher := range existingWatchers {
			if watcher == nil {
				continue
			}
			existingByUserID[strings.TrimSpace(watcher.UserId)] = struct{}{}
		}
		duplicated := make([]string, 0)
		for _, userID := range userIDs {
			if _, exists := existingByUserID[userID]; exists {
				duplicated = append(duplicated, userID)
			}
		}
		if len(duplicated) > 0 {
			return nil, fmt.Errorf("requirement watcher already exists: %s", strings.Join(duplicated, ","))
		}
	}
	roleKey, err := l.resolveRequirementMemberRoleKey(strings.TrimSpace(req.RoleKey), userIDs)
	if err != nil {
		if memberType == "WATCHER" && err.Error() == "roleKey is required" {
			l.Errorf("AddRequirementMember WATCHER fallback roleKey=PM users=%v", userIDs)
			roleKey = "PM"
		} else {
			return nil, err
		}
	}
	roleID, err := l.ensureRole(roleKey)
	if err != nil {
		return nil, err
	}
	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))
	audit := nullableStringFromRaw(actorUserID)
	now := time.Now().UTC()
	var first *model.RequirementParticipants
	for idx, userID := range userIDs {
		if _, resolveErr := l.resolveParticipantUserByID(userID); resolveErr != nil {
			return nil, resolveErr
		}
		existing, findErr := l.svcCtx.RequirementParticipantsModel.FindOneByRequirementIdUserIdRoleIdMemberType(
			l.ctx, requirementID, userID, roleID, memberType,
		)
		if findErr != nil && findErr != model.ErrNotFound {
			return nil, findErr
		}
		if findErr == nil && existing != nil {
			if existing.DeletedAt.Valid {
				existing.DeletedAt = sql.NullTime{}
				existing.JoinedAt = sql.NullTime{Time: now, Valid: true}
				existing.UpdatedBy = audit
				existing.MemberType = memberType
				if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, existing); err != nil {
					return nil, err
				}
			}
			if idx == 0 {
				first = existing
			}
			continue
		}
		row := &model.RequirementParticipants{
			Id:            uuid.New().String(),
			RequirementId: requirementID,
			UserId:        userID,
			RoleId:        roleID,
			MemberType:    memberType,
			IsPrimary:     false,
			SortOrder:     0,
			JoinedAt:      sql.NullTime{Time: now, Valid: true},
			CreatedBy:     audit,
			UpdatedBy:     audit,
			DeletedAt:     sql.NullTime{},
			Extra:         "{}",
		}
		if _, err := l.svcCtx.RequirementParticipantsModel.Insert(l.ctx, row); err != nil {
			return nil, err
		}
		if idx == 0 {
			first = row
		}
	}
	if err := l.syncRequirementExtraMembersFromDB(requirementID); err != nil {
		return nil, err
	}
	afterMembers, err := l.requirementMembersSnapshot(requirementID)
	if err != nil {
		return nil, err
	}
	if err := enqueueRequirementMembersActivityEvents(l.ctx, l.svcCtx, requirementID, beforeMembers, afterMembers, now); err != nil {
		return nil, err
	}
	if first == nil {
		return nil, fmt.Errorf("failed to add requirement member")
	}
	// 新成员立刻补进协作群；afterCommitOrRun 保证在事务里时等提交后再跑
	// （同步走独立连接，读不到未提交的成员）。正确性仍由对账 worker 兜底。
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectRequirement, requirementID)
	})
	joinedAt := now.Unix()
	if first.JoinedAt.Valid {
		joinedAt = first.JoinedAt.Time.UTC().Unix()
	}
	return &types.LifecycleRequirementMemberCreateResponse{
		ID:            first.Id,
		RequirementID: first.RequirementId,
		UserID:        first.UserId,
		RoleID:        first.RoleId,
		MemberType:    normalizeRequirementMemberType(first.MemberType),
		IsPrimary:     first.IsPrimary,
		JoinedAt:      joinedAt,
	}, nil
}

func (l *LifecycleAPILogic) patchRequirementMembersInTx(requirementID string, req *types.PatchLifecycleRequirementMembersRequest) (*types.LifecycleProjectRoleGroup, error) {
	if err := l.requireRequirementMemberWriteAccess(requirementID); err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.RequirementParticipantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	requirementID = strings.TrimSpace(requirementID)
	if err := l.ensureRequirementAllowsMemberAddition(requirementID); err != nil {
		return nil, err
	}
	memberType := strings.ToUpper(strings.TrimSpace(req.MemberType))
	if memberType == "" {
		return nil, fmt.Errorf("memberType is required")
	}
	if memberType != "OWNER" && memberType != "PARTICIPANT" && memberType != "WATCHER" {
		return nil, fmt.Errorf("memberType must be OWNER, PARTICIPANT or WATCHER")
	}
	userIDs, err := normalizeRequirementMemberUsers(req.Users)
	if err != nil {
		return nil, err
	}
	beforeMembers, err := l.requirementMembersSnapshot(requirementID)
	if err != nil {
		return nil, err
	}
	roleKey, err := l.resolveRequirementMemberRoleKey(strings.TrimSpace(req.RoleKey), userIDs)
	if err != nil {
		return nil, err
	}
	roleID, err := l.ensureRole(roleKey)
	if err != nil {
		return nil, err
	}
	rows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	actorUserID := strings.TrimSpace(l.resolveActorUserID(""))
	audit := nullableStringFromRaw(actorUserID)
	now := time.Now().UTC()
	normalizedRoleKey := strings.ToUpper(strings.TrimSpace(roleKey))

	if memberType == "OWNER" {
		if len(userIDs) > 1 {
			return nil, fmt.Errorf("OWNER role can only have one user")
		}
		requestedOwnerSet := make(map[string]struct{}, len(userIDs))
		for _, userID := range userIDs {
			requestedOwnerSet[userID] = struct{}{}
		}
		for _, item := range rows {
			if item == nil {
				continue
			}
			if normalizeRequirementMemberType(item.MemberType) != "OWNER" {
				continue
			}
			role, roleErr := l.svcCtx.RolesModel.FindOne(l.ctx, item.RoleId)
			if roleErr != nil {
				if roleErr == model.ErrNotFound {
					continue
				}
				return nil, roleErr
			}
			if !strings.EqualFold(strings.TrimSpace(role.RoleKey), roleKey) {
				continue
			}
			if _, keep := requestedOwnerSet[strings.TrimSpace(item.UserId)]; keep {
				continue
			}
			item.DeletedAt = sql.NullTime{Time: now, Valid: true}
			item.UpdatedBy = audit
			if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, item); err != nil {
				return nil, err
			}
		}
	}

	existsByCompositeKey := make(map[string]struct{}, len(rows))
	for _, item := range rows {
		if item == nil || item.DeletedAt.Valid {
			continue
		}
		role, roleErr := l.svcCtx.RolesModel.FindOne(l.ctx, item.RoleId)
		if roleErr != nil {
			continue
		}
		key := strings.TrimSpace(item.UserId) + "|" +
			normalizeRequirementMemberType(item.MemberType) + "|" +
			strings.ToUpper(strings.TrimSpace(role.RoleKey))
		existsByCompositeKey[key] = struct{}{}
	}
	for _, userID := range userIDs {
		compositeKey := userID + "|" + memberType + "|" + normalizedRoleKey
		if _, exists := existsByCompositeKey[compositeKey]; exists {
			continue
		}
		existing, findErr := l.svcCtx.RequirementParticipantsModel.FindOneByRequirementIdUserIdRoleIdMemberType(
			l.ctx, requirementID, userID, roleID, memberType,
		)
		if findErr != nil && findErr != model.ErrNotFound {
			return nil, findErr
		}
		if findErr == nil && existing != nil {
			existing.DeletedAt = sql.NullTime{}
			existing.JoinedAt = sql.NullTime{Time: now, Valid: true}
			existing.MemberType = memberType
			existing.UpdatedBy = audit
			if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, existing); err != nil {
				return nil, err
			}
			existsByCompositeKey[compositeKey] = struct{}{}
			continue
		}
		row := &model.RequirementParticipants{
			Id:            uuid.New().String(),
			RequirementId: requirementID,
			UserId:        userID,
			RoleId:        roleID,
			MemberType:    memberType,
			IsPrimary:     false,
			SortOrder:     0,
			JoinedAt:      sql.NullTime{Time: now, Valid: true},
			CreatedBy:     audit,
			UpdatedBy:     audit,
			DeletedAt:     sql.NullTime{},
			Extra:         "{}",
		}
		if _, err := l.svcCtx.RequirementParticipantsModel.Insert(l.ctx, row); err != nil {
			return nil, err
		}
		existsByCompositeKey[compositeKey] = struct{}{}
	}
	if err := l.syncRequirementExtraMembersFromDB(requirementID); err != nil {
		return nil, err
	}
	afterMembers, err := l.requirementMembersSnapshot(requirementID)
	if err != nil {
		return nil, err
	}
	if err := enqueueRequirementMembersActivityEvents(l.ctx, l.svcCtx, requirementID, beforeMembers, afterMembers, now); err != nil {
		return nil, err
	}
	// 成员改完立刻补进协作群；afterCommitOrRun 保证在事务里时等提交后再跑
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectRequirement, requirementID)
	})
	updatedRows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	groups, err := l.groupRequirementParticipantRows(updatedRows)
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if group.RoleKey == roleKey && strings.EqualFold(group.MemberType, memberType) {
			return &group, nil
		}
	}
	return &types.LifecycleProjectRoleGroup{RoleKey: roleKey, MemberType: memberType, Users: []types.LifecycleProjectRoleUser{}}, nil
}

func (l *LifecycleAPILogic) deleteRequirementMemberInTx(requirementID, userID, memberType, roleKey string) error {
	if err := l.requireRequirementMemberWriteAccess(requirementID); err != nil {
		return err
	}
	if l.svcCtx == nil || l.svcCtx.RequirementParticipantsModel == nil || l.svcCtx.RolesModel == nil {
		return fmt.Errorf("database not configured")
	}
	requirementID = strings.TrimSpace(requirementID)
	userID = strings.TrimSpace(userID)
	roleKey = strings.TrimSpace(roleKey)
	memberType, err := normalizeRequirementMemberTypeFilter(memberType)
	if err != nil {
		return err
	}
	if memberType == "" {
		return fmt.Errorf("member_type is required")
	}
	if roleKey == "" {
		return fmt.Errorf("roleKey is required")
	}
	beforeMembers, err := l.requirementMembersSnapshot(requirementID)
	if err != nil {
		return err
	}
	roleID, err := l.ensureRole(roleKey)
	if err != nil {
		return err
	}
	row, err := l.svcCtx.RequirementParticipantsModel.FindOneByRequirementIdUserIdRoleIdMemberType(
		l.ctx, requirementID, userID, roleID, memberType,
	)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("requirement member not found")
		}
		return err
	}
	if row.DeletedAt.Valid {
		return fmt.Errorf("requirement member not found")
	}
	// 已完成任务 / FINAL 或其他受保护产物时先阻断，避免成员被删、任务仍挂原负责人。
	if err := l.errIfRequirementMemberRemovalBlocked(requirementID, userID, roleKey, memberType); err != nil {
		return err
	}
	if err := l.deleteTasksAfterRequirementMemberRemoved(requirementID, userID, roleKey, memberType); err != nil {
		return err
	}
	now := time.Now().UTC()
	row.DeletedAt = sql.NullTime{Time: now, Valid: true}
	row.UpdatedBy = nullableStringFromRaw(l.resolveActorUserID(""))
	if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, row); err != nil {
		return err
	}
	if err := l.syncRequirementExtraMembersFromDB(requirementID); err != nil {
		return err
	}
	afterMembers, err := l.requirementMembersSnapshot(requirementID)
	if err != nil {
		return err
	}
	return enqueueRequirementMembersActivityEvents(l.ctx, l.svcCtx, requirementID, beforeMembers, afterMembers, now)
}

func (l *LifecycleAPILogic) groupRequirementParticipantRows(rows []*model.RequirementParticipants) ([]types.LifecycleProjectRoleGroup, error) {
	type roleGroupData struct {
		role       *model.Roles
		memberType string
		users      []struct {
			participant *model.RequirementParticipants
			user        *model.Users
		}
	}
	roleGroups := make(map[string]*roleGroupData)
	usersCache := make(map[string]*model.Users)
	rolesCache := make(map[string]*model.Roles)

	for _, row := range rows {
		if row == nil {
			continue
		}
		role, ok := rolesCache[row.RoleId]
		if !ok {
			var err error
			role, err = l.svcCtx.RolesModel.FindOne(l.ctx, row.RoleId)
			if err == model.ErrNotFound {
				continue
			}
			if err != nil {
				return nil, err
			}
			rolesCache[row.RoleId] = role
		}
		user, ok := usersCache[row.UserId]
		if !ok {
			var err error
			user, err = l.svcCtx.UsersModel.FindOne(l.ctx, row.UserId)
			if err == model.ErrNotFound {
				continue
			}
			if err != nil {
				return nil, err
			}
			usersCache[row.UserId] = user
		}
		memberType := normalizeRequirementMemberType(row.MemberType)
		groupKey := role.RoleKey + "|" + memberType
		if _, exists := roleGroups[groupKey]; !exists {
			roleGroups[groupKey] = &roleGroupData{
				role:       role,
				memberType: memberType,
				users: []struct {
					participant *model.RequirementParticipants
					user        *model.Users
				}{},
			}
		}
		roleGroups[groupKey].users = append(roleGroups[groupKey].users, struct {
			participant *model.RequirementParticipants
			user        *model.Users
		}{
			participant: row,
			user:        user,
		})
	}

	result := make([]types.LifecycleProjectRoleGroup, 0, len(roleGroups))
	roleSortOrders := make(map[string]int64, len(roleGroups))
	for _, group := range roleGroups {
		userList := make([]types.LifecycleProjectRoleUser, 0, len(group.users))
		for _, ud := range group.users {
			dept := ""
			if ud.user.Department.Valid {
				dept = ud.user.Department.String
			}
			joinedAt := toUnixTimestamp(ud.participant.CreatedAt)
			if ud.participant.JoinedAt.Valid {
				joinedAt = ud.participant.JoinedAt.Time.UTC().Unix()
			}
			userList = append(userList, types.LifecycleProjectRoleUser{
				ID:         ud.participant.Id,
				UserID:     ud.user.Id,
				UserKey:    ud.user.UserKey,
				Username:   ud.user.Username,
				AvatarURL:  nullableStringOrEmpty(ud.user.AvatarURL),
				Department: dept,
				IsPrimary:  ud.participant.IsPrimary,
				JoinedAt:   joinedAt,
			})
		}
		roleSortOrders[group.role.RoleKey] = group.role.SortOrder
		result = append(result, types.LifecycleProjectRoleGroup{
			RoleID:     group.role.Id,
			RoleKey:    group.role.RoleKey,
			RoleName:   group.role.Name,
			MemberType: group.memberType,
			Users:      userList,
		})
	}
	sortLifecycleProjectRoleGroups(result, roleSortOrders)
	return result, nil
}

func (l *LifecycleAPILogic) syncRequirementExtraMembersFromDB(requirementID string) error {
	if l.svcCtx == nil || l.svcCtx.RequirementsModel == nil || l.svcCtx.RequirementParticipantsModel == nil {
		return nil
	}
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return err
	}
	if flow := extra.developmentFlowFor(row); flow != nil && flow.ManualCard != "" {
		row, extra, err = l.loadRequirementRowWithLock(requirementID, true)
		if err != nil {
			return err
		}
	}
	rows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return err
	}
	groups, err := l.groupRequirementParticipantRows(rows)
	if err != nil {
		return err
	}
	members := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(groups))
	for _, group := range groups {
		users := make([]string, 0, len(group.Users))
		for _, user := range group.Users {
			if uid := strings.TrimSpace(user.UserID); uid != "" {
				users = append(users, uid)
			}
		}
		members = append(members, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey:    group.RoleKey,
			MemberType: normalizeRequirementMemberType(group.MemberType),
			Users:      users,
		})
	}
	extra.Members = mergeRequirementMembersWithExistingEmptyRoles(extra.Members, members)
	if err := l.assignManualFollowup(requirementID, extra.developmentFlowFor(row), extra.Members); err != nil {
		return err
	}
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return err
	}
	return l.svcCtx.RequirementsModel.Update(l.ctx, row)
}

func mergeRequirementMembersWithExistingEmptyRoles(existing, synced []types.CreateLifecycleProjectMemberRoleGroup) []types.CreateLifecycleProjectMemberRoleGroup {
	syncedByKey := make(map[string]types.CreateLifecycleProjectMemberRoleGroup, len(synced))
	for _, group := range synced {
		key := requirementMemberGroupKey(group)
		if key == "" {
			continue
		}
		group.RoleKey = strings.TrimSpace(group.RoleKey)
		group.MemberType = normalizeRequirementMemberType(group.MemberType)
		syncedByKey[key] = group
	}

	result := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(existing)+len(synced))
	seen := make(map[string]struct{}, len(syncedByKey))
	for _, group := range existing {
		key := requirementMemberGroupKey(group)
		if key == "" {
			continue
		}
		if syncedGroup, ok := syncedByKey[key]; ok {
			result = append(result, syncedGroup)
			seen[key] = struct{}{}
			continue
		}
		if normalizeRequirementMemberType(group.MemberType) == "WATCHER" || requirementMemberGroupHasUsers(group) {
			continue
		}
		group.RoleKey = strings.TrimSpace(group.RoleKey)
		group.MemberType = normalizeRequirementMemberType(group.MemberType)
		group.Users = []string{}
		result = append(result, group)
		seen[key] = struct{}{}
	}
	for _, group := range synced {
		key := requirementMemberGroupKey(group)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		group.RoleKey = strings.TrimSpace(group.RoleKey)
		group.MemberType = normalizeRequirementMemberType(group.MemberType)
		result = append(result, group)
		seen[key] = struct{}{}
	}
	return result
}

func requirementMemberGroupKey(group types.CreateLifecycleProjectMemberRoleGroup) string {
	roleKey := strings.ToUpper(strings.TrimSpace(group.RoleKey))
	if roleKey == "" {
		return ""
	}
	return roleKey + "|" + normalizeRequirementMemberType(group.MemberType)
}

func requirementMemberGroupHasUsers(group types.CreateLifecycleProjectMemberRoleGroup) bool {
	for _, userID := range group.Users {
		if strings.TrimSpace(userID) != "" {
			return true
		}
	}
	return false
}

func (l *LifecycleAPILogic) requirementMembersSnapshot(requirementID string) ([]types.CreateLifecycleProjectMemberRoleGroup, error) {
	_, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	return cloneRequirementMembers(extra.Members), nil
}

func cloneRequirementMembers(members []types.CreateLifecycleProjectMemberRoleGroup) []types.CreateLifecycleProjectMemberRoleGroup {
	if len(members) == 0 {
		return nil
	}
	out := make([]types.CreateLifecycleProjectMemberRoleGroup, len(members))
	for i, member := range members {
		out[i] = member
		out[i].Users = append([]string(nil), member.Users...)
	}
	return out
}
