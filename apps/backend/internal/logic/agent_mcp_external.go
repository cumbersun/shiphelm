package logic

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

type agentExternalRecord struct {
	OperationID string
	ActorID     string
	Tool        string
	TargetKey   string
	DedupeKey   string
	Fingerprint string
	State       string
	Attempt     int
	Result      string
}
type agentExternalOutcome struct {
	State  string
	Result map[string]any
}

func (l *AgentMCPLogic) agentExternalTx(fn func(*AgentMCPLogic, *gorm.DB) error) error {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return ErrAgentAuditWrite
	}
	return l.lifecycle.withSharedWebhookTransaction(func(native *LifecycleAPILogic) error {
		tx := NewAgentMCPLogic(native.ctx, native.svcCtx)
		return fn(tx, native.svcCtx.DefaultDB)
	})
}
func externalAgentResponse(meta AgentAuditMeta, r agentExternalRecord, out agentExternalOutcome, replay bool) *types.AgentActionResponse {
	result := map[string]any{}
	for k, v := range out.Result {
		result[k] = v
	}
	result["operation_id"] = r.OperationID
	result["operation_state"] = out.State
	result["attempt"] = r.Attempt
	result["idempotent_replay"] = replay
	response := &types.AgentActionResponse{OK: out.State == "succeeded" || out.State == "processing", Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: []types.AgentChangeRecord{}}
	if !response.OK {
		response.Status = "failed"
		code, message := "DELIVERY_STATUS_UNKNOWN", "外部结果待对账；禁止自动重试或改参数再次写入。"
		if out.State == "failed" {
			code, message = "BUSINESS_RULE_BLOCKED", "外部服务已明确拒绝此项；仅此失败项可按回执attempt显式重试。"
			// Known local rejections retain their public meaning in immediate
			// responses and action.result. Never turn a stale version into advice
			// to retry the same confirmed write.
			switch reason, _ := out.Result["code"].(string); reason {
			case "OBJECT_VERSION_CONFLICT":
				code, message = reason, "对象版本已变化，请读取最新版本后重新确认。"
			case "VALIDATION_FAILED":
				code, message = reason, "参数不符合当前对象规则，请修正后重新确认。"
			case "OBJECT_NOT_FOUND":
				code, message = reason, "对象不存在或当前用户无权访问。"
			case "PERMISSION_DENIED":
				code, message = reason, "当前用户无权执行此操作。"
			case "BACKEND_UNAVAILABLE":
				code, message = reason, "外部服务拒绝当前请求，请核对服务配置或授权后再显式重试失败项。"
			}
		}
		response.Error = &types.AgentActionError{Code: code, Message: message, Details: map[string]any{"retryable": false, "operation_id": r.OperationID, "attempt": r.Attempt}}
	}
	return response
}

// A committed intent and audit precede the remote call. SQL cannot roll Mongo/Nexus back.
// An interrupted call is never retried; only a proven failure with the matching attempt may retry.
func (l *AgentMCPLogic) agentExternalOperation(meta AgentAuditMeta, owner, target, dedupe, fingerprint string, retryAttempt int, execute, reconcile func(string) (agentExternalOutcome, error)) (*types.AgentActionResponse, error) {
	if strings.TrimSpace(dedupe) == "" || strings.TrimSpace(owner) == "" || execute == nil {
		return nil, ErrAgentValidation
	}
	r := agentExternalRecord{}
	run := false
	e := l.agentExternalTx(func(tx *AgentMCPLogic, db *gorm.DB) error {
		op := uuid.NewString()
		insert := db.Exec(`INSERT INTO agent_external_operations(operation_id,actor_id,tool,target_key,dedupe_key,fingerprint,state) VALUES(?::uuid,?,?,?,?,?,'prepared') ON CONFLICT(actor_id,tool,target_key,dedupe_key) DO NOTHING`, op, owner, meta.Tool, target, dedupe, fingerprint)
		if insert.Error != nil {
			return insert.Error
		}
		if e := db.Raw(`SELECT operation_id::text,actor_id,tool,target_key,dedupe_key,fingerprint,state,attempt,result::text FROM agent_external_operations WHERE actor_id=? AND tool=? AND target_key=? AND dedupe_key=? FOR UPDATE`, owner, meta.Tool, target, dedupe).Scan(&r).Error; e != nil {
			return e
		}
		if r.OperationID == "" {
			return ErrAgentAuditWrite
		}
		if r.Fingerprint != fingerprint {
			return fmt.Errorf("%w: idempotency fingerprint mismatch", ErrAgentValidation)
		}
		run = insert.RowsAffected == 1
		if !run && r.State == "failed" && retryAttempt > 0 && retryAttempt == r.Attempt {
			r.Attempt++
			r.State = "prepared"
			run = true
			if e := db.Exec(`UPDATE agent_external_operations SET state='prepared',attempt=?,updated_at=now() WHERE operation_id=?::uuid`, r.Attempt, r.OperationID).Error; e != nil {
				return e
			}
		}
		if run {
			intentMeta := meta
			intentMeta.ActionType = "AGENT_EXTERNAL_WRITE_INTENT"
			intentMeta.Intent += ".pending"
			return tx.insertAgentActionAudit(intentMeta, externalAgentResponse(meta, r, agentExternalOutcome{State: "prepared"}, false))
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	out := agentExternalOutcome{State: r.State, Result: map[string]any{}}
	_ = json.Unmarshal([]byte(r.Result), &out.Result)
	if run {
		out, e = execute(r.OperationID)
		if e != nil {
			out = agentExternalOutcome{State: "unknown", Result: map[string]any{}}
		}
	} else if (r.State == "prepared" || r.State == "unknown") && reconcile != nil {
		if reconciled, err := reconcile(r.OperationID); err == nil {
			out = reconciled
		} else {
			out = agentExternalOutcome{State: "unknown", Result: map[string]any{}}
		}
	}
	if out.State == "prepared" {
		out.State = "unknown"
	}
	if out.State != "succeeded" && out.State != "failed" && out.State != "processing" && out.State != "unknown" {
		out = agentExternalOutcome{State: "unknown", Result: map[string]any{}}
	}
	response := externalAgentResponse(meta, r, out, !run)
	e = l.agentExternalTx(func(tx *AgentMCPLogic, db *gorm.DB) error {
		var current agentExternalRecord
		if err := db.Raw(`SELECT operation_id::text,state,attempt,result::text FROM agent_external_operations WHERE operation_id=?::uuid FOR UPDATE`, r.OperationID).Scan(&current).Error; err != nil {
			return err
		}
		// A concurrent read/reconciliation must never downgrade a committed receipt.
		if current.Attempt != r.Attempt || ((current.State == "succeeded" || current.State == "processing" || current.State == "failed") && (out.State == "unknown" || out.State == "prepared")) {
			out.State = current.State
			out.Result = map[string]any{}
			_ = json.Unmarshal([]byte(current.Result), &out.Result)
			r.Attempt = current.Attempt
			response = externalAgentResponse(meta, r, out, true)
		}
		encoded, err := json.Marshal(out.Result)
		if err != nil {
			return err
		}
		if err = db.Exec(`UPDATE agent_external_operations SET state=?,result=?::jsonb,updated_at=now() WHERE operation_id=?::uuid`, out.State, string(encoded), r.OperationID).Error; err != nil {
			return err
		}
		return tx.insertAgentActionAudit(meta, response)
	})
	if e != nil {
		return nil, fmt.Errorf("%w: external operation %s requires reconciliation", ErrAgentAuditWrite, r.OperationID)
	}
	return response, nil
}
