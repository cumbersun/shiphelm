package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/feedback"
	"gateai_aicp/apps/backend/internal/mcpstats"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
)

type agentFeedbackObserverKey struct{}
type agentFeedbackObserver struct {
	deleting bool
	before   func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) error
	after    func(*LifecycleAPILogic, *repo.FeedbackTicketRecord, repo.FeedbackMutationReceipt, bool, []ActivityFieldChange) error
}

func agentFeedbackBefore(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
	if o, ok := tx.ctx.Value(agentFeedbackObserverKey{}).(agentFeedbackObserver); ok && o.before != nil {
		return o.before(tx, row)
	}
	return nil
}
func agentFeedbackAfter(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord, r repo.FeedbackMutationReceipt, replay bool, changes ...ActivityFieldChange) error {
	if o, ok := tx.ctx.Value(agentFeedbackObserverKey{}).(agentFeedbackObserver); ok && o.after != nil {
		if row == nil {
			var e error
			if o.deleting {
				// Native deletion hides the ticket from ordinary reads. Recheck native delete
				// authority on the retained row before recording a caller-bound replay.
				row = &repo.FeedbackTicketRecord{}
				e = tx.svcCtx.DefaultDB.WithContext(tx.ctx).Where("id = ?", r.FeedbackID).Take(row).Error
				if e == nil {
					e = authorizeFeedbackLifecycleAction(tx.ctx, tx.svcCtx, row)
				}
			} else {
				row, e = readAuthorizedFeedback(tx.ctx, tx.svcCtx, r.FeedbackID)
			}
			if e != nil {
				return e
			}
		}
		return o.after(tx, row, r, replay, changes)
	}
	return nil
}
func agentFeedbackReplayAudit(l *LifecycleAPILogic, r repo.FeedbackMutationReceipt) error {
	if _, ok := l.ctx.Value(agentFeedbackObserverKey{}).(agentFeedbackObserver); !ok {
		return nil
	}
	return l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error { return agentFeedbackAfter(tx, nil, r, true) })
}

type agentFeedbackWriteArguments struct {
	FeedbackID      string          `json:"feedback_id,omitempty"`
	ExpectedVersion *int64          `json:"expected_version,omitempty"`
	Action          string          `json:"action,omitempty"`
	LinkID          string          `json:"link_id,omitempty"`
	Fields          json.RawMessage `json:"fields"`
}

func (l *AgentMCPLogic) WriteAgentFeedback(ref, operation string, request *types.AgentWriteRequest, expectedLink ...string) (*types.AgentActionResponse, error) {
	tool := "codrive.feedback.act"
	if operation == "create" || operation == "save" {
		tool = "codrive.feedback.save"
	}
	if e := validateAgentWriteRequest(request, tool); e != nil {
		return nil, e
	}
	var a agentFeedbackWriteArguments
	if e := decodeAgentArguments(request.Arguments, &a); e != nil {
		return nil, e
	}
	id := ""
	if ref != "" {
		var e error
		id, e = l.resolveAgentFeedbackRef(ref)
		if e != nil {
			return nil, e
		}
		other, e := l.resolveAgentFeedbackRef(a.FeedbackID)
		if e != nil {
			return nil, e
		}
		if other != id || a.ExpectedVersion == nil || *a.ExpectedVersion < 1 {
			return nil, ErrAgentValidation
		}
	} else if a.FeedbackID != "" || a.ExpectedVersion != nil {
		return nil, ErrAgentValidation
	}
	if operation != "create" && operation != "save" && operation != "act" && operation != "link" && operation != "unlink" && operation != "create_bug" && operation != "create_requirement" && operation != "delete" {
		return nil, ErrAgentValidation
	}
	if id == "" && operation != "create" || id != "" && operation == "create" {
		return nil, ErrAgentValidation
	}
	if operation != "create" && operation != "save" && operation != "act" && a.Action != operation {
		return nil, ErrAgentValidation
	}
	if operation == "unlink" && len(expectedLink) > 0 && expectedLink[0] != a.LinkID {
		return nil, ErrAgentValidation
	}
	if len(a.Fields) == 0 {
		a.Fields = json.RawMessage(`{}`)
	}
	key := strings.TrimSpace(request.MCPContext.IdempotencyKey)
	if key == "" {
		return nil, fmt.Errorf("%w: stable idempotency key required", ErrAgentValidation)
	}
	fingerprint, e := feedback.RequestFingerprint("POST", "/agent/feedback/"+operation+"/"+id, request.Arguments)
	if e != nil {
		return nil, fmt.Errorf("%w: %v", ErrAgentValidation, e)
	}
	actionType := "AGENT_FEEDBACK_" + strings.ToUpper(operation)
	meta := AgentAuditMeta{ActionID: request.MCPContext.ActionID, Tool: tool, Intent: "feedback." + operation, ResourceType: "FEEDBACK", ResourceID: id, ActionType: actionType, SourceApp: request.MCPContext.SourceApp, MCPClientID: request.MCPContext.MCPClientID, ConfirmationMode: request.MCPContext.ConfirmationMode, AuthorizationNote: request.MCPContext.AuthorizationNote, IdempotencyKey: key, TurnID: request.MCPContext.TurnID}
	var response *types.AgentActionResponse
	observer := agentFeedbackObserver{
		deleting: operation == "delete",
		before: func(_ *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			if row != nil && (a.ExpectedVersion == nil || *a.ExpectedVersion != row.Version) {
				return &FeedbackVersionConflictError{CurrentVersion: row.Version}
			}
			return nil
		},
		after: func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord, r repo.FeedbackMutationReceipt, replay bool, changes []ActivityFieldChange) error {
			result := map[string]any{"id": row.ID, "feedback_id": row.ID, "feedbackNo": row.FeedbackNo, "version": row.Version, "stage": row.Stage, "currentStep": row.CurrentStep, "operation_id": r.OperationID, "bug_id": r.BugID, "requirement_id": r.RequirementID, "link_id": r.LinkID, "idempotent_replay": replay, "notification_delivery": "queued_or_not_required"}
			if operation == "delete" {
				result["deleted"] = true
			}
			response = &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: []types.AgentChangeRecord{}}
			current := meta
			current.ResourceID = row.ID
			current.IdempotentReplay = replay
			if !replay && mcpstats.CallID(tx.ctx) != "" {
				current.statsEffects = feedbackStatisticsEffects(row, r, operation, changes)
			}
			return NewAgentMCPLogic(tx.ctx, tx.svcCtx).insertAgentActionAudit(current, response)
		},
	}
	ctx := context.WithValue(withActivitySource(l.ctx, "mcp"), agentFeedbackObserverKey{}, observer)
	switch operation {
	case "create":
		var payload FeedbackCreateRequest
		if e = decodeAgentArguments(a.Fields, &payload); e == nil {
			if payload.SpaceID == "" {
				payload.SpaceID = pipedSpaceIDForRead(l.ctx)
			}
			_, e = CreateFeedback(ctx, l.svcCtx, key, fingerprint, payload)
		}
	case "save":
		var payload FeedbackDraftRequest
		if e = decodeAgentArguments(a.Fields, &payload); e == nil {
			payload.ExpectedVersion = a.ExpectedVersion
			_, e = SaveFeedbackDraft(ctx, l.svcCtx, id, key, fingerprint, payload)
		}
	case "delete":
		if a.LinkID != "" || string(a.Fields) != "{}" {
			return nil, ErrAgentValidation
		}
		_, e = DeleteFeedback(ctx, l.svcCtx, id, key, fingerprint, FeedbackDeleteRequest{ExpectedVersion: a.ExpectedVersion})
	case "act":
		var fields FeedbackActionFields
		if e = decodeAgentArguments(a.Fields, &fields); e == nil {
			_, e = ExecuteFeedbackAction(ctx, l.svcCtx, id, key, fingerprint, FeedbackActionRequest{Action: a.Action, ExpectedVersion: a.ExpectedVersion, Fields: fields})
		}
	case "link", "unlink":
		var payload FeedbackLinkRequest
		if e = decodeAgentArguments(a.Fields, &payload); e == nil {
			payload.ExpectedVersion = a.ExpectedVersion
			link := ""
			if operation == "unlink" {
				link = a.LinkID
				if !agentMissionUUID(link) {
					return nil, ErrAgentValidation
				}
			}
			_, e = ChangeFeedbackLink(ctx, l.svcCtx, id, link, key, fingerprint, payload)
		}
	case "create_bug":
		var payload types.CreateBugReq
		if e = decodeAgentArguments(a.Fields, &payload); e == nil {
			_, e = CreateFeedbackBug(ctx, l.svcCtx, id, key, fingerprint, FeedbackBugCreateRequest{ExpectedVersion: a.ExpectedVersion, Bug: payload})
		}
	case "create_requirement":
		var payload types.LifecycleCreateRequirementRequest
		if e = decodeAgentArguments(a.Fields, &payload); e == nil {
			payload.FeedbackID = id
			native := NewLifecycleAPILogic(WithFeedbackRequirementOperation(ctx, key, fingerprint), l.svcCtx)
			_, e = native.createRequirementWithFeedback(&payload)
		}
	}
	if e != nil {
		// A native post-commit detail read may fail: the persisted Agent audit is authoritative.
		if stored, readErr := l.GetActionResult(meta.ActionID); readErr == nil && stored.Status == "succeeded" {
			return stored, nil
		}
		failed := failedAgentActionResponse(meta.ActionID, e)
		if auditErr := l.insertAgentActionAudit(sanitizeFailedAgentAuditMeta(meta, e), failed); auditErr != nil {
			return nil, fmt.Errorf("%w: %v; audit: %v", ErrAgentAuditWrite, e, auditErr)
		}
		return nil, e
	}
	if response == nil {
		return nil, ErrAgentActionContract
	}
	return response, nil
}

func feedbackStatisticsEffects(row *repo.FeedbackTicketRecord, receipt repo.FeedbackMutationReceipt, operation string, changes []ActivityFieldChange) []mcpstats.Effect {
	response := types.AgentActionResponse{Result: map[string]any{"title": row.Title}, ChangeRecords: []types.AgentChangeRecord{}}
	for _, c := range changes {
		response.ChangeRecords = append(response.ChangeRecords, types.AgentChangeRecord{Field: c.Field, Before: c.OldValue, After: c.NewValue})
	}
	effects, _ := mcpstats.Effects("FEEDBACK", row.ID, "feedback."+operation, "", &response)
	for i := range effects {
		effects[i].Number = row.FeedbackNo
	}
	kind, id := "", ""
	switch operation {
	case "create_bug":
		kind, id = "BUG", receipt.BugID
	case "create_requirement":
		kind, id = "REQUIREMENT", receipt.RequirementID
	}
	if id != "" {
		effects = append(effects, mcpstats.Effect{Scope: "platform", Type: kind, ID: id, Operation: "create", Fields: []types.AgentChangeRecord{}})
	}
	return effects
}
