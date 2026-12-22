package logic

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
	"strings"
)

func (l *AgentMCPLogic) agentNodeSnapshotVersion(requirement string, nodeCode string) (string, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", fmt.Errorf("node snapshot database unavailable")
	}
	var raw string
	e := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT md5(r.id::text||r.updated_at::text||r.extra::text||
 COALESCE((SELECT jsonb_agg(jsonb_build_array(n.id,n.status,n.updated_at) ORDER BY n.id)::text FROM requirement_nodes n JOIN requirement_phases p ON p.id=n.requirement_phase_id WHERE p.requirement_id=r.id AND p.deleted_at IS NULL AND n.deleted_at IS NULL),'[]')||
 COALESCE((SELECT jsonb_agg(jsonb_build_array(w.id,w.status,w.updated_at) ORDER BY w.id)::text FROM work_items w WHERE w.requirement_id::text=r.id::text AND w.deleted_at IS NULL),'[]')||
 COALESCE((SELECT jsonb_agg(jsonb_build_array(t.id,t.status,t.updated_at) ORDER BY t.id)::text FROM requirement_tasks t WHERE t.requirement_id=r.id AND t.deleted_at IS NULL),'[]')||
 COALESCE((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.id)::text FROM requirement_node_members m JOIN requirement_nodes n ON n.id=m.requirement_node_id JOIN requirement_phases p ON p.id=n.requirement_phase_id WHERE p.requirement_id=r.id AND m.deleted_at IS NULL AND n.deleted_at IS NULL AND p.deleted_at IS NULL),'[]')||
 COALESCE((SELECT jsonb_agg(jsonb_build_array(a.id,a.artifact_type,a.status,a.updated_at,a.deleted_at) ORDER BY a.id)::text FROM task_artifacts a WHERE a.requirement_id=r.id OR a.requirement_node_id IN(SELECT n.id FROM requirement_nodes n JOIN requirement_phases p ON p.id=n.requirement_phase_id WHERE p.requirement_id=r.id)),'[]'))
 FROM requirements r WHERE r.id=? AND r.deleted_at IS NULL`, requirement).Scan(&raw).Error
	if e != nil {
		return "", e
	}
	if raw == "" {
		return "", ErrAgentRequirementPermissionDenied
	}
	actor, _ := GetUserIDFromCtx(l.ctx)
	b, _ := json.Marshal([]string{requirement, actor, raw, nodeCode})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
func (l *AgentMCPLogic) buildAgentNodeRollbackPreview(requirement, nodeCode string) (map[string]any, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("preview database unavailable")
	}
	db, e := l.svcCtx.DefaultDB.DB()
	if e != nil {
		return nil, e
	}
	tx, e := db.BeginTx(l.ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	gdb := l.svcCtx.DefaultDB.Session(&gorm.Session{NewDB: true, Context: l.ctx})
	gdb.Statement.ConnPool = tx
	service := &svc.ServiceContext{Config: *l.svcCtx.Conf(), DefaultDB: gdb,
		ModelStores: svc.NewModelStores(sqladapter.ModelConnFromTransaction(tx), gdb)}
	snapshot := NewAgentMCPLogic(l.ctx, service)
	out, e := snapshot.buildAgentNodeRollbackPreviewSnapshot(requirement, nodeCode)
	if e != nil {
		return nil, e
	}
	if e := tx.Commit(); e != nil {
		return nil, e
	}
	return out, nil
}
func (l *AgentMCPLogic) buildAgentNodeRollbackPreviewSnapshot(requirement, nodeCode string) (map[string]any, error) {
	native, e := NewRollbackCardPreviewLogic(l.ctx, l.svcCtx).RollbackCardPreview(requirement, nodeCode)
	if e != nil {
		return nil, e
	}
	if native.AffectedCards == nil {
		native.AffectedCards = []types.AffectedCardPreview{}
	}
	version, e := l.agentNodeSnapshotVersion(requirement, nodeCode)
	if e != nil {
		return nil, e
	}
	return map[string]any{"preview_token": version, "target_node_code": nodeCode, "affected_cards": native.AffectedCards, "has_downstream_done": native.HasDownstreamDone, "effects": map[string]string{"target": "reset active, clear runCompleted/completedAt", "downstream_done": "same or later phases reset active and mark DEPENDENCY_CHANGED", "review": "review WI reset pending; prior review rounds superseded after commit", "other_work_items": "preserved", "artifacts": "preserved; no implicit deletion", "execution_tasks": "not canceled; Agent rollback blocks running executions", "notification_delivery": "async, not guaranteed delivered"}, "own_part_semantics": "only this actor is marked complete; native workflow may finish node once all parts are complete"}, nil
}
func (l *AgentMCPLogic) WriteAgentNodeAction(requirement, node, operation string, request *types.AgentWriteRequest) (*types.AgentActionResponse, error) {
	if e := validateAgentWriteRequest(request, "codrive.node.transition"); e != nil {
		return nil, e
	}
	a, e := decodeAgentNodeTransitionArguments(request.Arguments)
	if e != nil {
		return nil, e
	}
	if a.Transition != operation || (operation != "rollback" && operation != "complete_own_part") {
		return nil, ErrAgentValidation
	}
	ref, e := l.resolveAgentRequirementRef(a.RequirementID)
	if e != nil {
		return nil, e
	}
	route, e := l.resolveAgentRequirementRef(requirement)
	if e != nil {
		return nil, e
	}
	if ref != route || node != a.NodeID || !agentMissionUUID(node) {
		return nil, ErrAgentValidation
	}
	a.RequirementID = ref
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("node action database unavailable")
	}
	if e := l.lifecycle.EnsureRequirementReadable(ref); e != nil {
		return nil, e
	}
	meta := AgentAuditMeta{ActionID: request.MCPContext.ActionID, Tool: "codrive.node.transition", Intent: "node." + operation, ResourceType: "NODE", ResourceID: node, RequirementID: ref, ActionType: "AGENT_NODE_" + strings.ToUpper(operation), SourceApp: request.MCPContext.SourceApp, MCPClientID: request.MCPContext.MCPClientID, ConfirmationMode: request.MCPContext.ConfirmationMode, AuthorizationNote: request.MCPContext.AuthorizationNote, IdempotencyKey: request.MCPContext.IdempotencyKey, TurnID: request.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if e := tx.lifecycle.EnsureRequirementReadable(ref); e != nil {
			return nil, e
		}
		var locks []struct{ ID string }
		if e := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Raw("SELECT id FROM requirements WHERE id=? AND deleted_at IS NULL FOR UPDATE", ref).Scan(&locks).Error; e != nil {
			return nil, e
		}
		for _, q := range []string{"SELECT n.id FROM requirement_nodes n JOIN requirement_phases p ON p.id=n.requirement_phase_id WHERE p.requirement_id=? AND n.deleted_at IS NULL AND p.deleted_at IS NULL ORDER BY n.id FOR UPDATE OF n", "SELECT id FROM work_items WHERE requirement_id=? AND deleted_at IS NULL ORDER BY id FOR UPDATE", "SELECT id FROM requirement_tasks WHERE requirement_id=? AND deleted_at IS NULL ORDER BY id FOR UPDATE"} {
			if e := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Raw(q, ref).Scan(&locks).Error; e != nil {
				return nil, e
			}
		}
		row, e := tx.svcCtx.RequirementNodesModel.FindOne(tx.ctx, node)
		if e != nil {
			return nil, e
		}
		owned, _, e := tx.lifecycle.findRequirementCardNode(ref, row.NodeCode)
		if e != nil {
			return nil, e
		}
		if owned.Id != node {
			return nil, ErrAgentValidation
		}
		version, e := tx.agentNodeSnapshotVersion(ref, row.NodeCode)
		if e != nil {
			return nil, e
		}
		if version != a.PreviewToken {
			return nil, ErrObjectVersionConflict
		}
		result := map[string]any{"requirement_id": ref, "node_id": node, "transition": operation, "preview_token": version}
		if operation == "rollback" {
			if !agentWorkbenchContains([]string{"REQUIREMENT_CHANGE", "MISTAKE", "OTHER"}, a.RollbackReason) || len(a.ReasonDetail) > 500 {
				return nil, ErrAgentValidation
			}
			var running int64
			if e := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("requirement_tasks").Where("requirement_id=? AND deleted_at IS NULL AND status IN ('running','in_progress')", ref).Count(&running).Error; e != nil {
				return nil, e
			}
			if running > 0 {
				return nil, fmt.Errorf("%w: running executions must be resolved before rollback", ErrAgentBusinessRule)
			}
			outcome, e := NewRollbackCardLogic(tx.ctx, tx.svcCtx).rollbackCardInTx(tx.lifecycle, ref, row.NodeCode, a.RollbackReason, a.ReasonDetail)
			if e != nil {
				return nil, e
			}
			result["affected_card_ids"] = outcome.AffectedCardIds
			result["status"] = "active"
		} else {
			progress, e := tx.lifecycle.completeRequirementCardOwnPartInTx(ref, row.NodeCode, &types.LifecycleCompleteOwnPartRequest{Remark: a.CompletionNote})
			if e != nil {
				return nil, e
			}
			result["member_progress"] = progress
			result["status"] = "own_part_completed"
			updated, e := tx.svcCtx.RequirementNodesModel.FindOne(tx.ctx, node)
			if e != nil {
				return nil, e
			}
			result["node_status"] = updated.Status
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: []types.AgentChangeRecord{}}, nil
	})
}
