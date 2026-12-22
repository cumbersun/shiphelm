package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
)

// 权限错误常量 — 中文友好提示
var (
	// 终态需求不可再改内容。DONE / TERMINATED 分别返回，便于接口提示对应原因。
	ErrRequirementCompleted  = errors.New("需求已完成，不允许修改")
	ErrRequirementTerminated = errors.New("需求已终止，不允许修改")

	ErrPermProjectMember             = errors.New("您没有权限管理项目成员，仅管理员或项目成员可操作")
	ErrPermRequirementModify         = errors.New("您没有权限修改此需求，仅创建人、相关方或业务线成员可操作")
	ErrPermRequirementTerminate      = errors.New("您没有权限终止或重启此需求，仅管理员或创建人可操作")
	ErrRequirementDeleteRunning      = errors.New("该需求有正在执行的任务，请先停止执行后再删除")
	ErrPermRequirementDelete         = errors.New("您没有权限删除此需求，仅所属空间管理员或系统管理员可操作")
	ErrPermCardModify                = errors.New("您没有权限修改此卡片，仅相关方或业务线成员可操作")
	ErrPermRollback                  = errors.New("您没有权限回滚此卡片，仅节点负责人可操作")
	ErrPermRollbackPreview           = errors.New("您没有权限预览回滚，仅节点负责人可操作")
	ErrPermTerminateCreate           = errors.New("您没有权限终止并创建关联需求，仅系统管理员、创建人或所属空间管理员可操作")
	ErrPermAuditLogAdmin             = errors.New("您没有权限查看非需求类型的审计日志，仅管理员可操作")
	ErrPermAuditLogView              = errors.New("您没有权限查看此需求的审计日志，仅相关方或业务线成员可操作")
	ErrPermDocumentView              = errors.New("您没有权限查看此需求的文档，仅相关方或业务线成员可操作")
	ErrPermDocumentUpload            = errors.New("您没有权限上传此需求的文档，仅需求相关方（含关注者）或超级管理员可操作")
	ErrPermRequirementDocumentDelete = errors.New("您没有权限删除此需求文档，仅上传人或系统管理员可操作")
	ErrPermRequirementDocumentEdit   = errors.New("您没有权限编辑此需求文档，仅上传人或系统管理员可操作")
	ErrPermDocumentDelete            = errors.New("您没有权限删除此文档，仅节点负责人或文档创建人可操作")
	ErrPermTaskStatus                = errors.New("您没有权限更新此任务状态，仅任务相关人可操作")
	ErrPermNexusMapping              = errors.New("您没有权限修改知识库配置，仅管理员可操作")
	ErrPermUserGroupList             = errors.New("您没有权限查看用户组列表，仅管理员可操作")
	ErrPermUserGroupDetail           = errors.New("您没有权限查看用户组详情，仅管理员可操作")
	ErrPermUserGroupSpace            = errors.New("您没有权限查看此空间的用户组，请确认空间访问权限")
	ErrPermAgentCreatePublic         = errors.New("您没有权限创建公开 Agent，仅管理员可操作")
	ErrPermCardRun                   = errors.New("您没有权限运行此卡片，仅节点排期人员可操作")
	ErrPermCardMemberAction          = errors.New("您没有权限更新卡片成员进度，仅节点排期人员可操作")
	ErrPermCardComplete              = errors.New("您没有权限完成此卡片，仅节点排期人员或管理员可操作")
	ErrPermArtifactDelete            = errors.New("您没有权限删除此产物，仅节点负责人或产物创建人可操作")
	ErrPermSkillModify               = errors.New("您没有权限修改此技能，仅管理员或创建人可操作")
	ErrPermSkillAccess               = errors.New("您没有权限访问此技能，仅授权用户可操作")
	ErrPermSkillVisibility           = errors.New("您没有权限修改技能可见性，仅管理员可操作")
	ErrPermBusinessRepository        = errors.New("您没有权限维护关联仓库，仅业务线 Owner、空间管理员或系统管理员可操作")
	ErrPermSpaceCreate               = errors.New("您没有权限在此空间创建需求或缺陷，仅空间成员、空间管理员或系统管理员可操作")
	ErrPermSpaceRead                 = errors.New("您没有权限查看此空间")
	ErrUserScheduleSpaceDenied       = errors.New("您没有权限查看该用户的排期")
	ErrPermBusinessConfigList        = errors.New("您没有权限查看可配置业务线，仅系统管理员或业务线 Owner 可操作")
	ErrPermOwnerBusinessConfig       = errors.New("Owner 仅可维护已授权业务线的 GIT 仓库，不能新增、编辑或删除业务线")
	ErrPermBusinessMaintain          = errors.New("您没有权限维护业务线，仅系统管理员可操作")
	ErrIdentitySpoof                 = errors.New("身份验证失败，请求头中的用户身份与登录身份不一致，请重新登录")
)

var ErrRequirementSuspended = errors.New("需求已挂起，请先恢复需求")

// errIfRequirementNotMutable 需求已完成、已终止或已挂起时拒绝写入。
// 管理员也不放行；从已终止重启走 StartRequirement，不走这条校验。
func errIfRequirementNotMutable(status string) error {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "DONE":
		return ErrRequirementCompleted
	case "TERMINATED":
		return ErrRequirementTerminated
	case "SUSPENDED":
		return ErrRequirementSuspended
	default:
		return nil
	}
}

// IsAdminFromCtx 判断当前用户是否是系统管理员
func IsAdminFromCtx(ctx context.Context) bool {
	permissionData, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
	return isSystemAdmin
}

// IsSpaceAdminFromCtx 判断当前用户是否是空间管理员
func IsSpaceAdminFromCtx(ctx context.Context) bool {
	permissionData, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isSpaceAdmin, _ := permissionData["is_space_admin"].(bool)
	return isSpaceAdmin
}

// IsManagedSpaceFromCtx 判断当前用户是否是指定空间的空间管理员。
// managed_space_ids 与普通成员/默认空间可访问范围分离，不能使用
// authorized_space_ids 替代，否则会把“可访问”误判成“可管理”。
func IsManagedSpaceFromCtx(ctx context.Context, spaceID string) bool {
	permissionData, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	managedSpaceIDs, ok := permissionData["managed_space_ids"].([]string)
	if !ok {
		return false
	}
	spaceID = strings.TrimSpace(spaceID)
	for _, managedSpaceID := range managedSpaceIDs {
		if strings.TrimSpace(managedSpaceID) == spaceID {
			return true
		}
	}
	return false
}

// callerMayReadSpace 判断调用者能否读取指定空间的数据。
// 系统管理员和未注入权限范围的调用保持放行。已注入范围时，空间必须在 authorized_space_ids 中。
func callerMayReadSpace(ctx context.Context, spaceID string) bool {
	if IsAdminFromCtx(ctx) {
		return true
	}
	scope, ok := ctxkey.GetListScope(ctx)
	if !ok {
		return true
	}
	spaceID = strings.TrimSpace(spaceID)
	for _, id := range scope.SpaceIDs {
		if strings.TrimSpace(id) == spaceID {
			return true
		}
	}
	return false
}

// IsOwnerFromCtx 判断当前用户是否拥有全局 OWNER 角色。
func IsOwnerFromCtx(ctx context.Context) bool {
	permissionData, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isOwner, _ := permissionData["is_owner"].(bool)
	return isOwner
}

// requireBusinessStructureMaintainer 业务线、子业务线和模块的结构维护只允许系统管理员。
// 纯 Owner 仍返回仓库维护文案；空间管理员和其他成员返回系统管理员文案。
func requireBusinessStructureMaintainer(ctx context.Context) error {
	if IsSystemAdminFromCtx(ctx) {
		return nil
	}
	if IsOwnerFromCtx(ctx) && !IsSpaceAdminFromCtx(ctx) {
		return ErrPermOwnerBusinessConfig
	}
	return ErrPermBusinessMaintain
}

// IsSystemAdminFromCtx 判断当前用户是否是系统管理员（不包含空间管理员）。
func IsSystemAdminFromCtx(ctx context.Context) bool {
	permissionData, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
	return isSystemAdmin
}

// callerMayCreateInSpace 判断当前用户能否在指定空间创建需求或缺陷。
// 系统管理员、该空间的空间管理员，以及该空间用户组中的成员可以通过。
// 仅能查看空间（默认空间、跨空间）不算成员。未注入权限范围的内部调用保持原行为。
func callerMayCreateInSpace(ctx context.Context, svcCtx *svc.ServiceContext, spaceID string) (bool, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return false, nil
	}
	// A server-issued feedback grant is bound to the authenticated actor and the
	// locked feedback's own space; it never changes membership or read scope.
	if grant, ok := ctx.Value(feedbackAssociationCreateKey{}).(feedbackAssociationCreateGrant); ok {
		actor, err := GetUserIDFromCtx(ctx)
		if err == nil && actor != "" && grant.actorID == actor && grant.spaceID == spaceID {
			return true, nil
		}
	}
	if IsSystemAdminFromCtx(ctx) || IsManagedSpaceFromCtx(ctx, spaceID) {
		return true, nil
	}
	if _, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{}); !ok {
		return true, nil
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil || strings.TrimSpace(userID) == "" {
		return false, nil
	}
	if svcCtx == nil || svcCtx.UserGroupMembersModel == nil {
		return false, nil
	}
	groupIDs, err := svcCtx.UserGroupMembersModel.FindUserGroupIDsBySpace(ctx, userID, spaceID)
	if err != nil {
		return false, err
	}
	return len(groupIDs) > 0, nil
}

// ProjectCreateDeniedMessage 是无权创建项目时给人和给 Agent 的同一句话。
const ProjectCreateDeniedMessage = "仅系统管理员和 PMO 可创建项目"

// userMayCreateProject 是「谁能创建项目」的唯一判定（REQ-9603）：
// 系统管理员，或资源池里角色为 PMO 的在职成员。空间管理员、普通空间成员都不行。
//
// 平台 POST /api/projects、Agent POST /api/agent/projects（含 Lark @Abee）、
// 以及 /api/user/me 的 can_create_project 都调这一个函数——三处各写一份的话，
// 按钮亮着点下去却 403 是迟早的事。
//
// **不依赖中间件注入的权限数据，也不在数据缺席时默认放行**：按用户 ID 直接查库。
// callerMayCreateInSpace 那条"上下文没有权限数据就放行"的内部调用豁免不适用于这里——
// 创建项目没有无人值守的内部调用方，放行只会成为绕过入口。
// knownSystemAdmin 供已经算过系统管理员身份的调用方传入，省一次查询。
func userMayCreateProject(ctx context.Context, svcCtx *svc.ServiceContext, userID string, knownSystemAdmin bool) (bool, error) {
	if knownSystemAdmin {
		return true, nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" || svcCtx == nil {
		return false, nil
	}
	if svcCtx.RoleAssignmentsModel != nil {
		isSystemAdmin, err := svcCtx.RoleAssignmentsModel.IsSystemAdmin(ctx, userID)
		if err != nil {
			return false, err
		}
		if isSystemAdmin {
			return true, nil
		}
	}
	if svcCtx.ResourcePoolProfilesRepo == nil {
		return false, nil
	}
	profileUserID, err := uuid.Parse(userID)
	if err != nil {
		return false, nil
	}
	return svcCtx.ResourcePoolProfilesRepo.IsPmo(ctx, profileUserID)
}

// callerMayCreateProject 用请求上下文里的当前用户做 userMayCreateProject 判定。
func callerMayCreateProject(ctx context.Context, svcCtx *svc.ServiceContext) (bool, error) {
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil || strings.TrimSpace(userID) == "" {
		return false, nil
	}
	return userMayCreateProject(ctx, svcCtx, userID, IsSystemAdminFromCtx(ctx))
}

func ensureCallerMayCreateInSpace(ctx context.Context, svcCtx *svc.ServiceContext, spaceID string) error {
	if strings.TrimSpace(spaceID) == "" {
		return nil
	}
	allowed, err := callerMayCreateInSpace(ctx, svcCtx, spaceID)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrPermSpaceCreate
	}
	return nil
}

// GetUserIDFromCtx 从 Context 获取当前用户 ID
func GetUserIDFromCtx(ctx context.Context) (string, error) {
	userID, ok := ctx.Value(ctxkey.UserIDKey).(string)
	if !ok || userID == "" {
		return "", errors.New("user not authenticated")
	}
	return userID, nil
}

// IsRequirementRelatedParty 判断是否是需求相关方
// 包括：创建人、PM、PD、extra->lifecycle->members 中所有角色成员、requirement_participants 表
func IsRequirementRelatedParty(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, userID string) (bool, error) {
	if svcCtx == nil || svcCtx.RequirementsModel == nil {
		return false, errors.New("requirements model not available")
	}

	// 1. 查 requirements 表
	req, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		return false, err
	}

	// 检查 created_by
	if req.CreatedBy.Valid && req.CreatedBy.String == userID {
		return true, nil
	}
	// 检查 pm_user_id
	if req.PmUserId.Valid && req.PmUserId.String == userID {
		return true, nil
	}
	// 检查 proposer_user_id
	if req.ProposerUserId.Valid && req.ProposerUserId.String == userID {
		return true, nil
	}

	// 2. 查 extra->lifecycle->members
	if req.Extra != "" {
		var extraData map[string]interface{}
		if err := json.Unmarshal([]byte(req.Extra), &extraData); err == nil {
			if lifecycle, ok := extraData["lifecycle"].(map[string]interface{}); ok {
				if members, ok := lifecycle["members"].([]interface{}); ok {
					for _, m := range members {
						if member, ok := m.(map[string]interface{}); ok {
							if users, ok := member["users"].([]interface{}); ok {
								for _, u := range users {
									if uid, ok := u.(string); ok && uid == userID {
										return true, nil
									}
								}
							}
						}
					}
				}
			}
		}
	}

	// 3. 查 requirement_participants 表（备用数据源，含关注者；读相关方）
	if svcCtx.DefaultDB != nil {
		var count int64
		err = svcCtx.DefaultDB.WithContext(ctx).
			Table("requirement_participants").
			Where("requirement_id = ? AND user_id = ? AND deleted_at IS NULL", requirementID, userID).
			Count(&count).Error
		if err == nil && count > 0 {
			return true, nil
		}
	}

	// 4. 查 work_items 表（该需求下任意节点的工作项负责人）
	if svcCtx.DefaultDB != nil {
		var count int64
		err = svcCtx.DefaultDB.WithContext(ctx).
			Table("work_items").
			Where("requirement_id = ? AND assignee_user_id = ? AND deleted_at IS NULL", requirementID, userID).
			Count(&count).Error
		if err == nil && count > 0 {
			return true, nil
		}
	}

	return false, nil
}

// IsRequirementActiveParticipant 判断是否为需求活跃参与方（OWNER/PARTICIPANT），不含 WATCHER。
func IsRequirementActiveParticipant(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, userID string) (bool, error) {
	if svcCtx == nil || svcCtx.RequirementsModel == nil {
		return false, errors.New("requirements model not available")
	}
	requirementID = strings.TrimSpace(requirementID)
	userID = strings.TrimSpace(userID)
	if requirementID == "" || userID == "" {
		return false, nil
	}

	req, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		return false, err
	}
	if req.CreatedBy.Valid && req.CreatedBy.String == userID {
		return true, nil
	}
	if req.PmUserId.Valid && req.PmUserId.String == userID {
		return true, nil
	}
	if req.ProposerUserId.Valid && req.ProposerUserId.String == userID {
		return true, nil
	}

	if req.Extra != "" {
		var extraData map[string]interface{}
		if err := json.Unmarshal([]byte(req.Extra), &extraData); err == nil {
			if lifecycle, ok := extraData["lifecycle"].(map[string]interface{}); ok {
				if members, ok := lifecycle["members"].([]interface{}); ok {
					for _, m := range members {
						member, ok := m.(map[string]interface{})
						if !ok {
							continue
						}
						memberType := strings.ToUpper(strings.TrimSpace(asString(member["memberType"])))
						if memberType == "" {
							memberType = "PARTICIPANT"
						}
						if memberType == "WATCHER" {
							continue
						}
						users, ok := member["users"].([]interface{})
						if !ok {
							continue
						}
						for _, u := range users {
							if uid, ok := u.(string); ok && uid == userID {
								return true, nil
							}
						}
					}
				}
			}
		}
	}

	if svcCtx.DefaultDB != nil {
		var count int64
		err = svcCtx.DefaultDB.WithContext(ctx).
			Table("requirement_participants").
			Where(
				"requirement_id = ? AND user_id = ? AND deleted_at IS NULL AND upper(coalesce(member_type, 'PARTICIPANT')) IN ?",
				requirementID, userID, []string{"OWNER", "PARTICIPANT"},
			).
			Count(&count).Error
		if err == nil && count > 0 {
			return true, nil
		}
	}

	if svcCtx.DefaultDB != nil {
		var count int64
		err = svcCtx.DefaultDB.WithContext(ctx).
			Table("work_items").
			Where("requirement_id = ? AND assignee_user_id = ? AND deleted_at IS NULL", requirementID, userID).
			Count(&count).Error
		if err == nil && count > 0 {
			return true, nil
		}
	}
	return false, nil
}

func asString(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// HasRequirementBusinessAccess 判断当前用户是否对需求所属业务线或空间有访问权限（用于读权限放宽）
// 检查维度：需求的 business_id/business_ids（关联表） ∈ authorized_business_ids，或需求所属项目的 space_id ∈ authorized_space_ids
func HasRequirementBusinessAccess(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) (bool, error) {
	if svcCtx == nil || svcCtx.RequirementsModel == nil {
		return false, errors.New("requirements model not available")
	}

	scope, ok := ctxkey.GetListScope(ctx)
	if !ok || (len(scope.BusinessIDs) == 0 && len(scope.SpaceIDs) == 0) {
		// scope 未注入时，放宽：检查用户是否是需求下任意节点的成员
		return hasRequirementNodeParticipation(ctx, svcCtx, requirementID)
	}

	req, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		return false, err
	}

	// 检查需求的 business_id
	if req.BusinessId.Valid {
		for _, bid := range scope.BusinessIDs {
			if bid == req.BusinessId.String {
				return true, nil
			}
		}
	}

	// 检查需求的主导业务线 lead_business_id
	if req.LeadBusinessId.Valid {
		for _, bid := range scope.BusinessIDs {
			if bid == req.LeadBusinessId.String {
				return true, nil
			}
		}
	}

	// 检查需求的多业务线关联表
	if len(scope.BusinessIDs) > 0 && svcCtx.BusinessLinkRepo != nil {
		businessIDs, _ := svcCtx.BusinessLinkRepo.GetRequirementBusinessIDs(ctx, requirementID)
		for _, bid := range businessIDs {
			for _, scopeBid := range scope.BusinessIDs {
				if bid == scopeBid {
					return true, nil
				}
			}
		}
	}

	// 检查需求所属项目的 space_id
	if len(scope.SpaceIDs) > 0 && svcCtx.DefaultDB != nil && req.ProjectId.Valid && req.ProjectId.String != "" {
		var spaceID string
		err := svcCtx.DefaultDB.WithContext(ctx).
			Table("projects").Select("space_id").
			Where("id = ? AND deleted_at IS NULL", req.ProjectId.String).
			Scan(&spaceID).Error
		if err == nil && spaceID != "" {
			for _, sid := range scope.SpaceIDs {
				if sid == spaceID {
					return true, nil
				}
			}
		}
	}

	// 以上都不满足时，放宽：检查用户是否是需求下任意节点的成员
	return hasRequirementNodeParticipation(ctx, svcCtx, requirementID)
}

// HasBugBusinessAccess checks the same current visibility used by BUG detail
// and list surfaces. A linked requirement can grant access; standalone BUGs
// are authorized by business/space scope, with direct participation as the
// fallback when list scope is unavailable.
func HasBugBusinessAccess(ctx context.Context, svcCtx *svc.ServiceContext, bugID string) (bool, error) {
	if svcCtx == nil || svcCtx.BugsModel == nil {
		return false, errors.New("bugs model not available")
	}
	bug, err := svcCtx.BugsModel.FindOne(ctx, strings.TrimSpace(bugID))
	if err != nil {
		return false, err
	}
	if bug == nil {
		return false, model.ErrNotFound
	}
	if IsAdminFromCtx(ctx) {
		return true, nil
	}
	if bug.RequirementId.Valid && strings.TrimSpace(bug.RequirementId.String) != "" && svcCtx.RequirementsModel != nil {
		allowed, accessErr := HasRequirementBusinessAccess(ctx, svcCtx, bug.RequirementId.String)
		if accessErr != nil && !errors.Is(accessErr, model.ErrNotFound) {
			return false, accessErr
		}
		if allowed {
			return true, nil
		}
	}

	scope, hasScope := ctxkey.GetListScope(ctx)
	if hasScope && (len(scope.BusinessIDs) > 0 || len(scope.SpaceIDs) > 0) {
		for _, allowedID := range scope.BusinessIDs {
			if allowedID == strings.TrimSpace(bug.PrimaryBusinessId) {
				return true, nil
			}
		}
		if svcCtx.BugBusinessModel != nil && len(scope.BusinessIDs) > 0 {
			businessIDs, findErr := svcCtx.BugBusinessModel.FindBusinessIDs(ctx, bug.Id)
			if findErr != nil {
				return false, findErr
			}
			for _, businessID := range businessIDs {
				for _, allowedID := range scope.BusinessIDs {
					if businessID == allowedID {
						return true, nil
					}
				}
			}
		}
		// 未分配业务线的 Bug：同空间成员可见（PD 口径 2026-08-30）。
		//
		// 与两条列表路径口径严格一致（bugs_model.buildWhere 第 6 段、
		// query_search_logic 的 bug 分支第 3 段）。三处缺一，就会出现
		// 「列表里看得到、点进去 403」这类最难排查的不一致。
		//
		// 为什么不算越过业务线边界：没有业务线的 Bug 不属于任何业务线的管辖范围，
		// 不存在可被越过的团队边界；既有规矩保护的是**已归属**的数据。
		// 补上业务线之后，可见性自然回到既有业务线规则——归属明确即收窄，符合预期。
		//
		// 严格限定：主业务线为空 且 无协作业务线 且 space_id 命中授权空间。
		// 绝不放宽成「只要 space_id 命中就放行」——那会让用户看到自己无权访问的
		// 业务线下的 Bug（见 TestContextV1NormalUserSameSpaceCrossBusinessDoesNotGrantAccess）。
		if strings.TrimSpace(bug.PrimaryBusinessId) == "" && len(scope.SpaceIDs) > 0 &&
			bug.SpaceId.Valid && strings.TrimSpace(bug.SpaceId.String) != "" {
			hasCollaboration := false
			if svcCtx.BugBusinessModel != nil {
				collaborationIDs, findErr := svcCtx.BugBusinessModel.FindBusinessIDs(ctx, bug.Id)
				if findErr != nil {
					return false, findErr
				}
				hasCollaboration = len(collaborationIDs) > 0
			}
			if !hasCollaboration {
				bugSpaceID := strings.TrimSpace(bug.SpaceId.String)
				for _, allowedID := range scope.SpaceIDs {
					if bugSpaceID == allowedID {
						return true, nil
					}
				}
			}
		}
		if bug.ProjectId.Valid && strings.TrimSpace(bug.ProjectId.String) != "" && svcCtx.DefaultDB != nil {
			var spaceID string
			queryErr := svcCtx.DefaultDB.WithContext(ctx).
				Table("projects").Select("space_id").
				Where("id = ? AND deleted_at IS NULL", bug.ProjectId.String).
				Scan(&spaceID).Error
			if queryErr != nil {
				return false, queryErr
			}
			for _, allowedID := range scope.SpaceIDs {
				if strings.TrimSpace(spaceID) == allowedID {
					return true, nil
				}
			}
		}
	}
	return hasBugParticipation(ctx, svcCtx, bug.Id)
}

// HasTaskBusinessAccess authorizes a task by its real work-item identity. A
// direct task participant can view it; otherwise visibility is inherited from
// the owning requirement, matching the task execution surface.
func HasTaskBusinessAccess(ctx context.Context, svcCtx *svc.ServiceContext, taskID string) (bool, error) {
	if svcCtx == nil || svcCtx.WorkItemsModel == nil {
		return false, errors.New("work items model not available")
	}
	task, err := svcCtx.WorkItemsModel.FindOne(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return false, err
	}
	if task == nil {
		return false, model.ErrNotFound
	}
	if IsAdminFromCtx(ctx) {
		return true, nil
	}
	userID, _ := GetUserIDFromCtx(ctx)
	if userID != "" {
		if task.AssigneeUserId.Valid && strings.TrimSpace(task.AssigneeUserId.String) == userID {
			return true, nil
		}
		if task.CreatedBy.Valid && strings.TrimSpace(task.CreatedBy.String) == userID {
			return true, nil
		}
	}
	requirementID := strings.TrimSpace(task.RequirementId)
	if requirementID == "" {
		return false, nil
	}
	return HasRequirementBusinessAccess(ctx, svcCtx, requirementID)
}

// HasProjectBusinessAccess checks the current project detail visibility: admin,
// authorized space, owner, or project member. The project is loaded first so a
// deleted object never leaks through an old mention snapshot.
func HasProjectBusinessAccess(ctx context.Context, svcCtx *svc.ServiceContext, projectID string) (bool, error) {
	if svcCtx == nil || svcCtx.ProjectsModel == nil {
		return false, errors.New("projects model not available")
	}
	projectID = strings.TrimSpace(projectID)
	project, err := svcCtx.ProjectsModel.FindOne(ctx, projectID)
	if err != nil {
		return false, err
	}
	if project == nil {
		return false, model.ErrNotFound
	}
	if IsAdminFromCtx(ctx) {
		return true, nil
	}
	userID, _ := GetUserIDFromCtx(ctx)
	if userID != "" && project.OwnerUserId.Valid && strings.TrimSpace(project.OwnerUserId.String) == userID {
		return true, nil
	}
	if scope, scoped := ctxkey.GetListScope(ctx); scoped && len(scope.SpaceIDs) > 0 {
		if svcCtx.ProjectRepo == nil {
			return false, errors.New("project repository not available")
		}
		record, getErr := svcCtx.ProjectRepo.Get(ctx, projectID)
		if getErr != nil {
			return false, getErr
		}
		for _, spaceID := range scope.SpaceIDs {
			if strings.TrimSpace(spaceID) == strings.TrimSpace(record.SpaceID) {
				return true, nil
			}
		}
		return false, nil
	}
	if userID == "" || svcCtx.DefaultDB == nil {
		return false, nil
	}
	return IsProjectMember(ctx, svcCtx, projectID, userID)
}

func hasBugParticipation(ctx context.Context, svcCtx *svc.ServiceContext, bugID string) (bool, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return false, nil
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil || strings.TrimSpace(userID) == "" {
		return false, nil
	}
	var count int64
	err = svcCtx.DefaultDB.WithContext(ctx).
		Table("bugs AS b").
		Joins("LEFT JOIN bug_work_items bwi ON bwi.bug_id = b.id").
		Joins("LEFT JOIN work_items wi ON wi.id = bwi.work_item_id AND wi.deleted_at IS NULL").
		Where("b.id = ? AND b.deleted_at IS NULL", strings.TrimSpace(bugID)).
		Where("b.assignee_user_id::text = ? OR b.discoverer_id::text = ? OR b.created_by::text = ? OR wi.assignee_user_id = ?", userID, userID, userID, userID).
		Count(&count).Error
	return count > 0, err
}

// hasRequirementNodeParticipation 检查用户是否是需求下任意节点的成员
func hasRequirementNodeParticipation(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) (bool, error) {
	if svcCtx.DefaultDB == nil {
		return false, nil
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil || userID == "" {
		return false, nil
	}
	// 通过 work_items 表检查（该需求下任意节点的工作项负责人）
	var count int64
	err = svcCtx.DefaultDB.WithContext(ctx).
		Table("work_items").
		Where("requirement_id = ? AND assignee_user_id = ? AND deleted_at IS NULL", requirementID, userID).
		Count(&count).Error
	if err == nil && count > 0 {
		return true, nil
	}
	// 通过 requirement_node_members 表检查
	err = svcCtx.DefaultDB.WithContext(ctx).
		Table("requirement_node_members").
		Where("requirement_node_id IN (SELECT id FROM requirement_nodes WHERE requirement_id = ? AND deleted_at IS NULL) AND user_id = ? AND deleted_at IS NULL", requirementID, userID).
		Count(&count).Error
	if err == nil && count > 0 {
		return true, nil
	}
	return false, nil
}

// IsNodeMember 判断是否是节点成员
// 包括：assignee_user_id、extra->lifecycle->schedules、requirement_node_members 表、work_items 表
func IsNodeMember(ctx context.Context, svcCtx *svc.ServiceContext, nodeID string, userID string) (bool, error) {
	if svcCtx == nil || svcCtx.RequirementNodesModel == nil {
		return false, errors.New("requirement nodes model not available")
	}

	// 1. 查 requirement_nodes 表
	node, err := svcCtx.RequirementNodesModel.FindOne(ctx, nodeID)
	if err != nil {
		return false, err
	}

	// 检查 assignee_user_id
	if node.AssigneeUserId.Valid && node.AssigneeUserId.String == userID {
		return true, nil
	}

	// 2. 查 extra->lifecycle->schedules
	if node.Extra != "" {
		var extraData map[string]interface{}
		if err := json.Unmarshal([]byte(node.Extra), &extraData); err == nil {
			if lifecycle, ok := extraData["lifecycle"].(map[string]interface{}); ok {
				if schedules, ok := lifecycle["schedules"].([]interface{}); ok {
					for _, s := range schedules {
						if schedule, ok := s.(map[string]interface{}); ok {
							if assigneeUID, ok := schedule["assigneeUserId"].(string); ok && assigneeUID == userID {
								return true, nil
							}
						}
					}
				}
			}
		}
	}

	// 3. 查 requirement_node_members 表
	if svcCtx.DefaultDB != nil {
		var count int64
		err = svcCtx.DefaultDB.WithContext(ctx).
			Table("requirement_node_members").
			Where("requirement_node_id = ? AND user_id = ? AND deleted_at IS NULL", nodeID, userID).
			Count(&count).Error
		if err == nil && count > 0 {
			return true, nil
		}
	}

	// 4. 查 work_items 表（该节点下工作项的负责人）
	if svcCtx.DefaultDB != nil {
		var count int64
		err = svcCtx.DefaultDB.WithContext(ctx).
			Table("work_items").
			Where("requirement_node_id = ? AND assignee_user_id = ? AND deleted_at IS NULL", nodeID, userID).
			Count(&count).Error
		if err == nil && count > 0 {
			return true, nil
		}
	}

	return false, nil
}

// IsTaskRelated 判断是否是任务相关人（负责人或触发人）
func IsTaskRelated(ctx context.Context, svcCtx *svc.ServiceContext, taskID string, userID string) (bool, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return false, errors.New("database not available")
	}

	// 查询任务信息，包括 assignee_user_id 和 triggered_by_user_id
	type taskInfo struct {
		AssigneeUserID    sql.NullString `gorm:"column:assignee_user_id"`
		TriggeredByUserID sql.NullString `gorm:"column:triggered_by_user_id"`
	}
	var info taskInfo
	err := svcCtx.DefaultDB.WithContext(ctx).
		Table("requirement_tasks").
		Select("assignee_user_id, triggered_by_user_id").
		Where("id = ? AND deleted_at IS NULL", taskID).
		Scan(&info).Error
	if err != nil {
		return false, err
	}

	// 任务负责人
	if info.AssigneeUserID.Valid && info.AssigneeUserID.String == userID {
		return true, nil
	}
	// 任务触发人
	if info.TriggeredByUserID.Valid && info.TriggeredByUserID.String == userID {
		return true, nil
	}

	return false, nil
}

// IsProjectMember 判断是否是项目成员
func IsProjectMember(ctx context.Context, svcCtx *svc.ServiceContext, projectID string, userID string) (bool, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return false, errors.New("database not available")
	}
	var count int64
	err := svcCtx.DefaultDB.WithContext(ctx).
		Table("project_members").
		Where("project_id = ? AND user_id = ? AND deleted_at IS NULL", projectID, userID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// IsBugRelatedParty 判断用户是不是这个 Bug 的相关人员。
//
// 口径与需求侧的 IsRequirementRelatedParty 对齐（REQ-3732 D26）：
// 创建人、发现人、当前负责人、关注人（watchers）。
// 关联了需求的 Bug **不**自动把需求的相关人算进来——
// 需求参与方收需求的事件，Bug 参与方收 Bug 的事件，两者分开更符合直觉；
// 真想都收的人，把两类事件都勾上即可。
func IsBugRelatedParty(ctx context.Context, svcCtx *svc.ServiceContext, bugID string, userID string) (bool, error) {
	if svcCtx == nil || svcCtx.BugsModel == nil {
		return false, errors.New("bugs model not available")
	}
	bugID = strings.TrimSpace(bugID)
	userID = strings.TrimSpace(userID)
	if bugID == "" || userID == "" {
		return false, nil
	}
	bug, err := svcCtx.BugsModel.FindOne(ctx, bugID)
	if err != nil {
		if err == model.ErrNotFound {
			return false, nil
		}
		return false, err
	}
	if bug == nil {
		return false, nil
	}
	for _, candidate := range []sql.NullString{bug.CreatedBy, bug.DiscovererId, bug.AssigneeUserId} {
		if candidate.Valid && strings.TrimSpace(candidate.String) == userID {
			return true, nil
		}
	}
	// watchers 是 jsonb 数组，交给 Postgres 用 @> 判包含，不在 Go 里解析——
	// 与 bug 列表页那条可见性 SQL 用的是同一个写法。
	if svcCtx.DefaultDB != nil {
		var count int64
		if err := svcCtx.DefaultDB.WithContext(ctx).
			Table("bugs").
			Where("id = ? AND watchers @> to_jsonb(?::text)", bugID, userID).
			Count(&count).Error; err == nil && count > 0 {
			return true, nil
		}
	}
	return false, nil
}
