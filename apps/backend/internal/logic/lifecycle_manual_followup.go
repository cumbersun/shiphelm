package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gateai_aicp/apps/backend/internal/types"
)

func manualFollowupTaskID(nodeID string) string {
	return generateDeterministicUUID(nodeID, "执行跟进")
}

func isManualFollowupTask(item *model.WorkItems) bool {
	return item.Id == manualFollowupTaskID(item.RequirementNodeId)
}

// A reopened node can be completed with the existing task result.
func (l *LifecycleAPILogic) canRecompleteManualFollowup(row *model.Requirements, extra lifecycleRequirementExtra, node *model.RequirementNodes) (bool, error) {
	flow := extra.developmentFlowFor(row)
	if flow == nil || !flow.isSkipped() || flow.ManualCard != node.NodeCode ||
		node.Status != string(types.LifecycleCardStatusActive) || row.CurrentVisibleNodeId.String != node.Id ||
		l.svcCtx.WorkItemsModel == nil {
		return false, nil
	}
	task, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, manualFollowupTaskID(node.Id))
	if model.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if task.DeletedAt.Valid || task.RequirementId != row.Id || task.RequirementNodeId != node.Id ||
		task.Status != "completed" || !task.AssigneeUserId.Valid ||
		(task.AssigneeUserId.String != l.currentUserID() && !IsSystemAdminFromCtx(l.ctx)) {
		return false, nil
	}
	reason, err := l.nodeWorkItemsBlockComplete(node.Id)
	return reason == "", err
}

func firstFollowupPD(members []types.CreateLifecycleProjectMemberRoleGroup) string {
	for _, group := range members {
		if normalizeRoleKey(group.RoleKey) == "PD" && !strings.EqualFold(group.MemberType, "WATCHER") {
			for _, user := range group.Users {
				if id := strings.TrimSpace(user); id != "" {
					return id
				}
			}
		}
	}
	return ""
}

// The requirement row is locked by the caller. Keep the node and task identities
// across toggles, including work already completed by the PD.
func (l *LifecycleAPILogic) setManualFollowup(id string, extra *lifecycleRequirementExtra, show bool) error {
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	flow := extra.DevelopmentFlow
	code := flow.ManualCard
	nodeID := generateDeterministicUUID(id, code)
	taskID := manualFollowupTaskID(nodeID)
	if !show {
		delete(extra.Cards, code)
		if err := db.Exec("UPDATE work_items SET deleted_at=now(), updated_at=now() WHERE id=? AND deleted_at IS NULL", taskID).Error; err != nil {
			return err
		}
		return db.Exec("UPDATE requirement_nodes SET deleted_at=now(), updated_at=now() WHERE id=? AND deleted_at IS NULL", nodeID).Error
	}

	var anchor struct {
		PhaseID, PhaseCode, PhaseName string
		SortOrder                     int
	}
	result := db.Raw(`SELECT p.id AS phase_id,p.phase_code,p.phase_name,n.sort_order
		FROM requirement_nodes n JOIN requirement_phases p ON p.id=n.requirement_phase_id
		WHERE n.requirement_id=? AND n.node_code=? AND n.deleted_at IS NULL`, id, flow.CardIDs[0]).Scan(&anchor)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("找不到研发流程的首个节点")
	}
	owner := nullableStringFromRaw(firstFollowupPD(extra.Members))
	var status string
	result = db.Raw("SELECT status FROM requirement_nodes WHERE id=? FOR UPDATE", nodeID).Scan(&status)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		role, err := l.svcCtx.RolesModel.FindOneByRoleKey(l.ctx, "PD")
		if err != nil {
			return err
		}
		// Shift from the end so unique per-phase positions remain valid.
		var following []string
		if err := db.Raw("SELECT id FROM requirement_nodes WHERE requirement_phase_id=? AND sort_order>? AND deleted_at IS NULL ORDER BY sort_order DESC", anchor.PhaseID, anchor.SortOrder).Scan(&following).Error; err != nil {
			return err
		}
		for _, later := range following {
			if err := db.Exec("UPDATE requirement_nodes SET sort_order=sort_order+1 WHERE id=?", later).Error; err != nil {
				return err
			}
		}
		status = "pending"
		if err := db.Exec(`INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,assignee_user_id,node_code,title,node_type,status,sort_order,can_skip,skip_task_generation,default_task_rules,input_context,output_summary,extra,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,'WORKFLOW_CARD','pending',?,false,true,'[]','{}','{}','{"lifecycle":{"series":"M"}}',now(),now())`, nodeID, id, anchor.PhaseID, role.Id, owner, code, requirementstatus.ManualFollowupStatus, anchor.SortOrder+1).Error; err != nil {
			return err
		}
		if err := db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,work_item_type,title,assignee_user_id,status,extra,task_kind,task_sub_type,created_at,updated_at)
		 VALUES(?,?,?,'requirement','执行跟进',?,'pending','{}','operation','default',now(),now())`, taskID, id, nodeID, owner).Error; err != nil {
			return err
		}
	} else {
		if err := db.Exec("UPDATE requirement_nodes SET deleted_at=NULL,updated_at=now() WHERE id=?", nodeID).Error; err != nil {
			return err
		}
		if err := db.Exec("UPDATE work_items SET deleted_at=NULL,updated_at=now() WHERE id=?", taskID).Error; err != nil {
			return err
		}
		if err := l.assignManualFollowup(id, flow, extra.Members); err != nil {
			return err
		}
	}
	extra.Cards[code] = types.LifecycleCardState{Title: requirementstatus.ManualFollowupStatus, Status: types.LifecycleCardStatus(status), PhaseCode: anchor.PhaseCode, PhaseName: anchor.PhaseName, SortOrder: anchor.SortOrder + 1, Series: "M"}
	return nil
}

func (l *LifecycleAPILogic) assignManualFollowup(id string, flow *lifecycleDevelopmentFlow, members []types.CreateLifecycleProjectMemberRoleGroup) error {
	if flow == nil || flow.ManualCard == "" {
		return nil
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	nodeID := generateDeterministicUUID(id, flow.ManualCard)
	owner := nullableStringFromRaw(firstFollowupPD(members))
	if err := db.Exec("UPDATE requirement_nodes SET assignee_user_id=?,updated_at=now() WHERE id=? AND deleted_at IS NULL AND status IN ('pending','active') AND assignee_user_id IS DISTINCT FROM ?", owner, nodeID, owner).Error; err != nil {
		return err
	}
	return db.Exec("UPDATE work_items SET assignee_user_id=?,updated_at=now() WHERE id=? AND deleted_at IS NULL AND status NOT IN ('completed','done','success') AND assignee_user_id IS DISTINCT FROM ?", owner, manualFollowupTaskID(nodeID), owner).Error
}
