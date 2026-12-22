package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

// prepareQuickAcceptanceWorkflowCompletion is called only inside Patch's shared
// transaction. The database's existing manual-completion guard remains active:
// this records the real direct-completion action, not confirmed Workflow steps.
func (s *WorkItemService) prepareQuickAcceptanceWorkflowCompletion(id string, req *types.PatchWorkItemRequest) (bool, error) {
	if req == nil || req.Status == nil || strings.TrimSpace(*req.Status) != "completed" || s.svcCtx.DefaultDB == nil {
		return false, nil
	}
	if err := s.lockWorkItemRequirement(id); err != nil {
		return false, err
	}
	var row struct {
		ID, RequirementID, Title, NodeTitle, TemplateName, PublicationID, AssigneeUserID, Status string
		UpdatedAt                                                                                time.Time
	}
	result := s.svcCtx.DefaultDB.WithContext(s.ctx).Raw(`SELECT wi.id, wi.title, wi.requirement_id,
        COALESCE(rn.title,'') AS node_title, COALESCE(r.template_name_snapshot,'') AS template_name,
        COALESCE(wi.workflow_publication_id::text,'') AS publication_id,
        COALESCE(wi.assignee_user_id::text,'') AS assignee_user_id, wi.status, wi.updated_at
        FROM work_items wi
        JOIN requirements r ON r.id::text=wi.requirement_id::text AND r.deleted_at IS NULL
        LEFT JOIN requirement_nodes rn ON rn.id::text=wi.requirement_node_id::text AND rn.deleted_at IS NULL
        WHERE wi.id=? AND wi.deleted_at IS NULL AND wi.work_item_type='requirement'
        FOR UPDATE OF wi`, id).Scan(&row)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 || row.PublicationID == "" || row.Status == "completed" ||
		!isQuickOptimizationDirectCompletion(&acceptanceWorkItemRow{Title: row.Title, NodeTitle: row.NodeTitle, TemplateName: row.TemplateName}) {
		return false, nil
	}
	// Workflow entry and manual completion are restricted to the task assignee.
	actor := strings.TrimSpace(s.getCurrentUserID())
	if actor == "" || actor != row.AssigneeUserID {
		return false, ErrWorkItemMutationForbidden
	}
	mode, reason := "quick_test_direct", "快速优化测试验证直接完成，无需验收报告及Workflow表单"
	if strings.TrimSpace(row.NodeTitle) == "生产发布" {
		mode, reason = "quick_online_acceptance_direct", "快速优化线上验收直接完成，无需验收报告及Workflow表单"
	}
	if strings.TrimSpace(row.NodeTitle) != "测试验证" && strings.TrimSpace(row.NodeTitle) != "生产发布" {
		mode, reason = "quick_acceptance_direct", "快速优化无需PD验收，存量验收任务直接完成"
	}

	snapshot, err := json.Marshal(map[string]string{
		"completionMode": mode, "reason": reason,
		"requirementId": row.RequirementID, "templateName": row.TemplateName, "nodeTitle": row.NodeTitle, "taskTitle": row.Title,
	})
	if err != nil {
		return false, err
	}
	operation := uuid.NewSHA1(uuid.NameSpaceOID, []byte(id+":"+row.PublicationID+":"+row.UpdatedAt.UTC().Format(time.RFC3339Nano))).String()
	hash := sha256.Sum256(snapshot)
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`INSERT INTO workflow_manual_completions
        (id,work_item_id,publication_id,actor_id,idempotency_key,request_hash,snapshot)
        VALUES (?,?,?,?,?,?,?::jsonb) ON CONFLICT (work_item_id,idempotency_key) DO NOTHING`,
		uuid.NewString(), id, row.PublicationID, actor, operation, hex.EncodeToString(hash[:]), string(snapshot)).Error; err != nil {
		return false, err
	}
	if err := s.svcCtx.DefaultDB.WithContext(s.ctx).Exec("SELECT set_config('app.workflow_manual_completion', ?, true)", id).Error; err != nil {
		return false, err
	}
	s.ctx = context.WithValue(s.ctx, workflowManualCompletionKey{}, id)
	return true, nil
}

func (s *WorkItemService) closeQuickAcceptanceWorkflowInstances(id string) error {
	return s.svcCtx.DefaultDB.WithContext(s.ctx).Exec(`UPDATE workflow_execution_instances
        SET status='CANCELLED',current_step_id=NULL,state_version=state_version+1,updated_at=now()
        WHERE work_item_id=? AND status IN ('ACTIVE','NOT_STARTED')`, id).Error
}
