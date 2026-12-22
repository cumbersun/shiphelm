package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

// DataCleanResult 数据清洗结果
type DataCleanResult struct {
	Total             int           `json:"total"`
	Affected          int           `json:"affected"`
	Skipped           int           `json:"skipped"`
	Errors            []string      `json:"errors"`
	DryRun            bool          `json:"dryRun"`
	Action            string        `json:"action"`
	Details           []CleanDetail `json:"details"`
	MembersSynced     int           `json:"membersSynced"`
	BEToDevFixed      int           `json:"beToDevFixed"`
	EnabledKeysFilled int           `json:"enabledKeysFilled"`
}

type CleanDetail struct {
	RequirementID string   `json:"requirementId"`
	RequirementNo string   `json:"requirementNo"`
	Action        string   `json:"action"`
	OldRoleKeys   []string `json:"oldRoleKeys,omitempty"`
	NewRoleKeys   []string `json:"newRoleKeys,omitempty"`
	ChangedNodes  []string `json:"changedNodes,omitempty"`
	AddedUsers    []string `json:"addedUsers,omitempty"`
}

// SyncAllDataClean 统一数据清洗：成员同步 + BE→DEV 修复 + enabledRoleKeys 补充
func (l *LifecycleAPILogic) SyncAllDataClean(requirementIds []string, dryRun bool) (*DataCleanResult, error) {
	result := &DataCleanResult{Action: "sync_all", DryRun: dryRun, Total: len(requirementIds)}

	if l.svcCtx.DefaultDB == nil {
		return result, nil
	}

	var requirements []model.Requirements
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirements").
		Where("id IN ? AND deleted_at IS NULL", requirementIds).
		Order("created_at ASC").
		Find(&requirements).Error
	if err != nil {
		return nil, err
	}

	for _, req := range requirements {
		local := &DataCleanResult{DryRun: dryRun}
		apply := func(tx *LifecycleAPILogic) error {
			// Reload inside the business transaction; the initial list only fixes
			// which requirements are requested, not their mutable member facts.
			row, err := tx.svcCtx.RequirementsModel.FindOne(tx.ctx, req.Id)
			if err != nil {
				return err
			}
			if row.DeletedAt.Valid {
				return model.ErrNotFound
			}
			extra := lifecycleRequirementExtra{}
			if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
				return fmt.Errorf("parse extra failed: %w", err)
			}
			membersChanged := tx.syncMembersFromWorkItems(req.Id, &extra, dryRun, local)
			if len(local.Errors) > 0 {
				return fmt.Errorf("%s", strings.TrimPrefix(strings.Join(local.Errors, "; "), req.Id+": "))
			}
			if len(extra.EnabledRoleKeys) == 0 {
				keys := extractRoleKeysFromMembers(extra.Members)
				if len(keys) > 0 {
					extra.EnabledRoleKeys = keys
					local.EnabledKeysFilled++
					if dryRun {
						local.Details = append(local.Details, CleanDetail{RequirementID: req.Id, RequirementNo: row.RequirementNo, Action: "fill_enabled_role_keys", NewRoleKeys: keys})
					}
				}
			}
			fixed := tx.fixRoleToDevForRequirement(req.Id, &extra, "BE,RD", "DEV", dryRun, local)
			if len(local.Errors) > 0 {
				return fmt.Errorf("%s", strings.TrimPrefix(strings.Join(local.Errors, "; "), req.Id+": "))
			}
			local.BEToDevFixed = fixed
			if membersChanged || len(extra.EnabledRoleKeys) > 0 || fixed > 0 {
				if !dryRun {
					full, err := writeExtraBucket(nil, extra)
					if err != nil {
						return err
					}
					if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("requirements").Where("id = ?", req.Id).Update("extra", full).Error; err != nil {
						return err
					}
				}
				local.Affected = 1
			}
			return nil
		}
		var err error
		if dryRun {
			err = apply(l)
		} else {
			err = l.withRequirementMemberMutation(req.Id, apply)
		}
		if err != nil {
			// An enclosing Agent transaction cannot continue after a SQL error.
			if l.afterCommit != nil {
				return nil, err
			}
			result.Errors = append(result.Errors, req.Id+": "+err.Error())
			continue
		}
		result.Affected += local.Affected
		result.MembersSynced += local.MembersSynced
		result.BEToDevFixed += local.BEToDevFixed
		result.EnabledKeysFilled += local.EnabledKeysFilled
		result.Details = append(result.Details, local.Details...)
	}

	return result, nil
}

// syncMembersFromWorkItems 从 work_items 同步成员到 extra.members 和 requirement_participants
func (l *LifecycleAPILogic) syncMembersFromWorkItems(requirementID string, extra *lifecycleRequirementExtra, dryRun bool, result *DataCleanResult) bool {
	if l.svcCtx.DefaultDB == nil {
		return false
	}

	// 从 work_items 收集所有负责人，按角色分组
	type taskUser struct {
		UserID  string `db:"user_id"`
		RoleKey string `db:"role_key"`
	}
	var taskUsers []taskUser
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT DISTINCT wi.assignee_user_id as user_id, r.role_key
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id::text AND rn.deleted_at IS NULL
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE wi.requirement_id = ?
		  AND wi.assignee_user_id IS NOT NULL
		  AND wi.assignee_user_id::text <> ''
		  AND wi.deleted_at IS NULL
	`, requirementID).Scan(&taskUsers).Error
	if err != nil {
		result.Errors = append(result.Errors, requirementID+": query work_items failed: "+err.Error())
		return false
	}

	// 补充：从 requirement_nodes 收集所有角色（包括没有 work_items 的）
	var nodeRoles []string
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT DISTINCT r.role_key
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL
	`, requirementID).Scan(&nodeRoles).Error
	if err != nil {
		result.Errors = append(result.Errors, requirementID+": query node roles failed: "+err.Error())
		return false
	}

	// 按角色分组
	taskUserMap := make(map[string]map[string]bool)
	// 先确保所有节点角色都有空桶（即使没有 work_items）
	for _, rk := range nodeRoles {
		rk = strings.ToUpper(strings.TrimSpace(rk))
		if rk != "" && rk != "PM" && taskUserMap[rk] == nil {
			taskUserMap[rk] = make(map[string]bool)
		}
	}
	for _, tu := range taskUsers {
		rk := strings.ToUpper(strings.TrimSpace(tu.RoleKey))
		uid := strings.TrimSpace(tu.UserID)
		if rk == "" || uid == "" || rk == "PM" || rk == "PMO" { // 跳过 PM/PMO
			continue
		}
		if taskUserMap[rk] == nil {
			taskUserMap[rk] = make(map[string]bool)
		}
		taskUserMap[rk][uid] = true
	}

	// 用 taskUserMap 构建 newMembers，保留 PM/PMO
	var pmMember *types.CreateLifecycleProjectMemberRoleGroup
	var pmoMember *types.CreateLifecycleProjectMemberRoleGroup
	for i, m := range extra.Members {
		rk := strings.ToUpper(strings.TrimSpace(m.RoleKey))
		if rk == "PM" {
			pmMember = &extra.Members[i]
		}
		if rk == "PMO" {
			pmoMember = &extra.Members[i]
		}
	}

	newMembers := make([]types.CreateLifecycleProjectMemberRoleGroup, 0)
	if pmMember != nil {
		newMembers = append(newMembers, *pmMember)
	}
	if pmoMember != nil {
		newMembers = append(newMembers, *pmoMember)
	}
	for rk, userSet := range taskUserMap {
		users := make([]string, 0, len(userSet))
		for uid := range userSet {
			users = append(users, uid)
		}
		newMembers = append(newMembers, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey: rk,
			Users:   users,
		})
	}

	newMembers, err = retainTaskMemberTypes(l.svcCtx, l.ctx, requirementID, extra.Members, newMembers)
	if err != nil {
		result.Errors = append(result.Errors, requirementID+": member types failed: "+err.Error())
		return false
	}

	if dryRun {
		logx.Infof("[DRY RUN] syncMembers: req=%s members=%d", requirementID, len(newMembers))
		result.Details = append(result.Details, CleanDetail{
			RequirementID: requirementID,
			Action:        "sync_members",
			NewRoleKeys: func() []string {
				ks := make([]string, 0, len(newMembers))
				for _, m := range newMembers {
					ks = append(ks, m.RoleKey)
				}
				return ks
			}(),
		})
		result.MembersSynced++
		return true
	}

	extra.Members = newMembers
	// 同步写 requirement_participants 表
	if err := syncParticipantsTable(l.svcCtx, l.ctx, requirementID, newMembers); err != nil {
		result.Errors = append(result.Errors, requirementID+": participants failed: "+err.Error())
		return false
	}
	result.MembersSynced++
	return true
}

// fixRoleToDevForRequirement 通用方法：将指定源角色迁移到目标角色
// sourceRoleKeys: 源角色列表，如 ["BE", "RD"]
// targetRoleKey: 目标角色，如 "DEV"
func (l *LifecycleAPILogic) fixRoleToDevForRequirement(requirementID string, extra *lifecycleRequirementExtra, sourceRoleKeys, targetRoleKey string, dryRun bool, result *DataCleanResult) int {
	if l.svcCtx.DefaultDB == nil || l.svcCtx.RolesModel == nil {
		return 0
	}

	sourceRoleKeysUpper := strings.ToUpper(strings.TrimSpace(sourceRoleKeys))
	targetRoleKeyUpper := strings.ToUpper(strings.TrimSpace(targetRoleKey))

	// 解析源角色列表
	srcKeys := make([]string, 0)
	for _, k := range strings.Split(sourceRoleKeysUpper, ",") {
		k = strings.TrimSpace(k)
		if k != "" {
			srcKeys = append(srcKeys, k)
		}
	}
	if len(srcKeys) == 0 {
		return 0
	}

	// 查源角色和目标角色的 ID
	type roleRow struct {
		RoleID  string `db:"role_id"`
		RoleKey string `db:"role_key"`
	}
	var roles []roleRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT id as role_id, role_key FROM roles WHERE deleted_at IS NULL
	`).Scan(&roles).Error
	if err != nil {
		result.Errors = append(result.Errors, requirementID+": query migration roles failed: "+err.Error())
		return 0
	}

	roleKeyToID := make(map[string]string)
	for _, r := range roles {
		roleKeyToID[strings.ToUpper(strings.TrimSpace(r.RoleKey))] = r.RoleID
	}

	targetRoleID := roleKeyToID[targetRoleKeyUpper]
	if targetRoleID == "" {
		return 0
	}

	srcRoleIDs := make([]string, 0)
	for _, k := range srcKeys {
		if id := roleKeyToID[k]; id != "" {
			srcRoleIDs = append(srcRoleIDs, id)
		}
	}
	if len(srcRoleIDs) == 0 {
		return 0
	}

	// 查该需求下使用源角色的节点
	type nodeInfo struct {
		NodeID   string `db:"node_id"`
		NodeCode string `db:"node_code"`
		RoleKey  string `db:"role_key"`
	}
	var nodes []nodeInfo
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT rn.id as node_id, rn.node_code, r.role_key
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.role_id IN (?) AND rn.deleted_at IS NULL
	`, requirementID, srcRoleIDs).Scan(&nodes).Error

	if err != nil {
		result.Errors = append(result.Errors, requirementID+": query migration nodes failed: "+err.Error())
		return 0
	}

	hasNodes := len(nodes) > 0

	// 合并源角色的 members 到目标角色
	devUsers := make(map[string]bool)
	var removedSrcRoles []string
	newMembers := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(extra.Members))
	hasDevRole := false

	for _, m := range extra.Members {
		rk := strings.ToUpper(strings.TrimSpace(m.RoleKey))
		isSrcRole := false
		for _, sk := range srcKeys {
			if rk == sk {
				isSrcRole = true
				removedSrcRoles = append(removedSrcRoles, m.RoleKey)
				// 收集源角色的用户
				for _, u := range m.Users {
					u = strings.TrimSpace(u)
					if u != "" {
						devUsers[u] = true
					}
				}
				break
			}
		}
		if rk == targetRoleKeyUpper {
			hasDevRole = true
			// 合并用户到 DEV
			for _, u := range m.Users {
				u = strings.TrimSpace(u)
				if u != "" {
					devUsers[u] = true
				}
			}
		}
		if !isSrcRole {
			newMembers = append(newMembers, m)
		}
	}

	// 如果目标角色不存在，添加一个（可能为空成员）
	if !hasDevRole {
		devUserList := make([]string, 0, len(devUsers))
		for u := range devUsers {
			devUserList = append(devUserList, u)
		}
		newMembers = append(newMembers, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey: targetRoleKey,
			Users:   devUserList,
		})
	} else if len(devUsers) > 0 {
		// 更新 DEV 角色的用户列表（合并后的）
		for i := range newMembers {
			if strings.ToUpper(strings.TrimSpace(newMembers[i].RoleKey)) == targetRoleKeyUpper {
				devUserList := make([]string, 0, len(devUsers))
				for u := range devUsers {
					devUserList = append(devUserList, u)
				}
				newMembers[i].Users = devUserList
				break
			}
		}
	}

	extra.Members = newMembers
	extra.EnabledRoleKeys = extractRoleKeysFromMembers(newMembers)

	if dryRun {
		for _, n := range nodes {
			logx.Infof("[DRY RUN] FixRoleToDev: req=%s node=%s %s→%s", requirementID, n.NodeCode, n.RoleKey, targetRoleKey)
		}
		if !hasNodes {
			logx.Infof("[DRY RUN] FixRoleToDev: req=%s no nodes, ensure %s role exists", requirementID, targetRoleKey)
		}
		result.Details = append(result.Details, CleanDetail{
			RequirementID: requirementID,
			Action:        "fix_role_to_dev",
			OldRoleKeys:   srcKeys,
			NewRoleKeys:   []string{targetRoleKey},
		})
		return len(nodes)
	}

	fixed := 0
	for _, n := range nodes {
		// 更新节点 role_id
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("requirement_nodes").
			Where("id = ?", n.NodeID).
			Updates(map[string]any{"role_id": targetRoleID, "updated_at": time.Now().UTC()}).Error; err != nil {
			result.Errors = append(result.Errors, requirementID+": migrate node failed: "+err.Error())
			return 0
		}
		fixed++
	}

	// 即使没有节点，也要合并 requirement_participants 表中的源角色到目标角色
	for _, sk := range srcKeys {
		srcRID := roleKeyToID[sk]
		if srcRID != "" {
			if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
				Table("requirement_participants").
				Where("requirement_id = ? AND role_id = ? AND deleted_at IS NULL", requirementID, srcRID).
				Update("role_id", targetRoleID).Error; err != nil {
				result.Errors = append(result.Errors, requirementID+": migrate participant failed: "+err.Error())
				return 0
			}
		}
	}

	return fixed
}
