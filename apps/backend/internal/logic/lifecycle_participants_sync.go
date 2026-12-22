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

type lifecycleParticipantSpec struct {
	roleKey    string
	memberType string
	username   string
	isPrimary  bool
	sortOrder  int64
	userID     string
	roleID     string
}

func (l *LifecycleAPILogic) syncRequirementParticipants(requirementID string, members []types.CreateLifecycleProjectMemberRoleGroup, auditUserID string) (string, error) {
	if l.svcCtx.RequirementParticipantsModel == nil || l.svcCtx.UsersModel == nil || l.svcCtx.RolesModel == nil {
		return "", nil
	}
	specs, pmUserID, err := l.buildRequirementParticipantSpecs(members)
	if err != nil {
		return "", err
	}
	existingRows, err := l.svcCtx.RequirementParticipantsModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return "", err
	}
	desiredKeys := make(map[string]lifecycleParticipantSpec, len(specs))
	for _, spec := range specs {
		desiredKeys[participantCompositeKey(requirementID, spec.userID, spec.roleID, spec.memberType)] = spec
	}
	now := time.Now()
	audit := nullableStringFromRaw(auditUserID)

	for _, row := range existingRows {
		if row == nil {
			continue
		}
		memberType := normalizeRequirementMemberType(row.MemberType)
		key := participantCompositeKey(row.RequirementId, row.UserId, row.RoleId, memberType)
		spec, ok := desiredKeys[key]
		if !ok {
			// 创建/更新需求同步参与人时保留关注者，避免误删。
			if memberType == "WATCHER" {
				continue
			}
			row.DeletedAt = sql.NullTime{Time: now, Valid: true}
			row.UpdatedBy = audit
			if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, row); err != nil {
				return "", err
			}
			continue
		}
		row.MemberType = spec.memberType
		row.IsPrimary = spec.isPrimary
		row.SortOrder = spec.sortOrder
		if !row.JoinedAt.Valid {
			row.JoinedAt = sql.NullTime{Time: now, Valid: true}
		}
		row.DeletedAt = sql.NullTime{}
		row.UpdatedBy = audit
		if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, row); err != nil {
			return "", err
		}
		delete(desiredKeys, key)
	}

	for _, spec := range desiredKeys {
		row, err := l.svcCtx.RequirementParticipantsModel.FindOneByRequirementIdUserIdRoleIdMemberType(
			l.ctx, requirementID, spec.userID, spec.roleID, spec.memberType,
		)
		if err != nil && err != model.ErrNotFound {
			return "", err
		}
		if err == nil && row != nil {
			row.MemberType = spec.memberType
			row.IsPrimary = spec.isPrimary
			row.SortOrder = spec.sortOrder
			row.JoinedAt = sql.NullTime{Time: now, Valid: true}
			row.DeletedAt = sql.NullTime{}
			row.UpdatedBy = audit
			if err := l.svcCtx.RequirementParticipantsModel.Update(l.ctx, row); err != nil {
				return "", err
			}
			continue
		}
		data := &model.RequirementParticipants{
			Id:            uuid.New().String(),
			RequirementId: requirementID,
			UserId:        spec.userID,
			RoleId:        spec.roleID,
			MemberType:    spec.memberType,
			IsPrimary:     spec.isPrimary,
			SortOrder:     spec.sortOrder,
			JoinedAt:      sql.NullTime{Time: now, Valid: true},
			CreatedBy:     audit,
			UpdatedBy:     audit,
			DeletedAt:     sql.NullTime{},
			Extra:         "{}",
		}
		if _, err := l.svcCtx.RequirementParticipantsModel.Insert(l.ctx, data); err != nil {
			return "", err
		}
	}

	// 成员落库了就把新人补进协作群。埋在这个汇聚点而不是各 handler：
	// PATCH /api/requirements/:id、终止并重建等路径都走这里。
	//
	// 必须走 afterCommitOrRun：这个函数常在事务里被调用，而同步是另起协程、
	// 用独立连接查 requirement_participants 的，事务没提交前只能读到旧成员，
	// 算出的指纹和库里一致就会被判成「没变化」而跳过。
	// 不在事务里时它会直接执行，行为不变。正确性仍由对账 worker 兜底。
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		TriggerLarkChatMemberSync(run.svcCtx, larkChatObjectRequirement, requirementID)
	})

	return pmUserID, nil
}

func (l *LifecycleAPILogic) buildRequirementParticipantSpecs(members []types.CreateLifecycleProjectMemberRoleGroup) ([]lifecycleParticipantSpec, string, error) {
	specs := make([]lifecycleParticipantSpec, 0)
	seen := make(map[string]struct{})
	var pmUserID string
	var sortOrder int64 = 1

	for _, roleGroup := range members {
		roleKey := strings.TrimSpace(roleGroup.RoleKey)
		// Match AddRequirementMember: watchers without a role use the legacy PM role.
		if roleKey == "" && normalizeRequirementMemberType(roleGroup.MemberType) == "WATCHER" {
			roleKey = "PM"
		}
		if roleKey == "" {
			continue
		}
		if len(roleGroup.Users) == 0 {
			continue
		}
		memberType := normalizeRequirementMemberType(roleGroup.MemberType)
		roleID, err := l.ensureRole(roleKey)
		if err != nil {
			return nil, "", err
		}
		for index, rawUserID := range roleGroup.Users {
			userID := strings.TrimSpace(rawUserID)
			if userID == "" {
				continue
			}
			user, err := l.resolveParticipantUserByID(userID)
			if err != nil {
				return nil, "", err
			}
			if user == nil {
				return nil, "", fmt.Errorf("participant user not found: %s", userID)
			}
			key := participantCompositeKey("", user.Id, roleID, memberType)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			specs = append(specs, lifecycleParticipantSpec{
				roleKey:    roleKey,
				memberType: memberType,
				username:   user.Username,
				isPrimary:  index == 0 && memberType != "WATCHER",
				sortOrder:  sortOrder,
				userID:     user.Id,
				roleID:     roleID,
			})
			if (roleKey == "PM" || roleKey == "PMO") && memberType != "WATCHER" && pmUserID == "" {
				pmUserID = user.Id
			}
			sortOrder++
		}
	}
	return specs, pmUserID, nil
}

func (l *LifecycleAPILogic) loadRequirementDefaultAssigneesByRoleCategory(requirementID string) (map[string][]string, error) {
	result := make(map[string][]string)
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return result, nil
	}
	type row struct {
		Category string
		UserID   string
	}
	var rows []row
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
select upper(trim(r.category)) as category, rp.user_id as user_id
from public.requirement_participants rp
join public.roles r on r.id = rp.role_id
where rp.requirement_id = ?
  and rp.deleted_at is null
  and r.deleted_at is null
  and upper(coalesce(rp.member_type, 'PARTICIPANT')) in ('OWNER', 'PARTICIPANT')
  and coalesce(trim(r.category), '') <> ''
order by rp.is_primary desc, rp.sort_order asc, rp.created_at asc
`, strings.TrimSpace(requirementID)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, item := range rows {
		category := strings.TrimSpace(item.Category)
		userID := strings.TrimSpace(item.UserID)
		if category == "" || userID == "" {
			continue
		}
		if !stringSliceContains(result[category], userID) {
			result[category] = append(result[category], userID)
		}
	}
	return result, nil
}

func stringSliceContains(items []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, item := range items {
		if strings.TrimSpace(item) == target {
			return true
		}
	}
	return false
}

func (l *LifecycleAPILogic) resolveParticipantUser(username string) (*model.Users, error) {
	if l.svcCtx.UsersModel == nil || strings.TrimSpace(username) == "" {
		return nil, nil
	}
	user, err := l.svcCtx.UsersModel.FindOneByUsername(l.ctx, username)
	if err == nil {
		return user, nil
	}
	if err != model.ErrNotFound {
		return nil, err
	}
	user, err = l.svcCtx.UsersModel.FindOneByUserKey(l.ctx, username)
	if err == model.ErrNotFound {
		return nil, nil
	}
	return user, err
}

func (l *LifecycleAPILogic) resolveParticipantUserByID(userID string) (*model.Users, error) {
	if l.svcCtx.UsersModel == nil || strings.TrimSpace(userID) == "" {
		return nil, nil
	}
	user, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err == model.ErrNotFound {
		return nil, nil
	}
	return user, err
}

func participantCompositeKey(requirementID, userID, roleID, memberType string) string {
	return requirementID + ":" + userID + ":" + roleID + ":" + normalizeRequirementMemberType(memberType)
}

func nullableStringFromRaw(value string) sql.NullString {
	value = strings.TrimSpace(value)
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}
