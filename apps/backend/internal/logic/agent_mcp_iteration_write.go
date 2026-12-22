package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/iteration"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"time"
)

type AgentIterationPreview struct {
	Items        []types.IterationCalendarItem         `json:"items"`
	PreviewToken string                                `json:"preview_token"`
	Request      types.IterationCalendarPreviewRequest `json:"request"`
	AsOf         string                                `json:"as_of"`
}

const agentIterationVersionSQL = `SELECT i.id,md5(to_jsonb(i)::text || COALESCE((SELECT jsonb_agg(to_jsonb(c) ORDER BY c.id)::text FROM iteration_calendars c WHERE c.iteration_id::text=i.id::text AND c.deleted_at IS NULL),'[]')) AS version FROM iterations i WHERE i.deleted_at IS NULL`

func (l *AgentMCPLogic) iterationVersions(ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct{ ID, Version string }
	if e := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(agentIterationVersionSQL+" AND i.id IN ?", ids).Scan(&rows).Error; e != nil {
		return nil, e
	}
	for _, r := range rows {
		out[r.ID] = r.Version
	}
	return out, nil
}
func (l *AgentMCPLogic) PreviewAgentIterations(req *types.IterationCalendarPreviewRequest) (*AgentIterationPreview, error) {
	if req == nil {
		return nil, ErrAgentValidation
	}
	kind, e := iteration.NormalizeType(req.Type)
	if e != nil {
		return nil, fmt.Errorf("%w: %v", ErrAgentValidation, e)
	}
	if _, e := iteration.ParseDate(req.StartDate); e != nil {
		return nil, fmt.Errorf("%w: %v", ErrAgentValidation, e)
	}
	max := 52
	if kind == iteration.TypeBiweek {
		max = 26
	}
	if req.Count < 0 || req.Count > max {
		return nil, ErrAgentValidation
	}
	actor, e := GetUserIDFromCtx(l.ctx)
	if e != nil {
		return nil, e
	}
	native, e := NewIterationCalendarLogic(l.ctx, l.svcCtx).Preview(req)
	if e != nil {
		return nil, e
	}
	var snapshot string
	if e := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw("SELECT md5(COALESCE(jsonb_agg(to_jsonb(v) ORDER BY v.id)::text,'[]')) FROM (" + agentIterationVersionSQL + ") v").Scan(&snapshot).Error; e != nil {
		return nil, e
	}
	b, _ := json.Marshal([]any{actor, *req, native.Items, snapshot})
	sum := sha256.Sum256(b)
	return &AgentIterationPreview{Items: native.Items, PreviewToken: hex.EncodeToString(sum[:]), Request: *req, AsOf: time.Now().UTC().Format(time.RFC3339Nano)}, nil
}

type agentIterationSaveArguments struct {
	ID              string                                 `json:"id,omitempty"`
	ExpectedVersion string                                 `json:"expected_version,omitempty"`
	Fields          json.RawMessage                        `json:"fields,omitempty"`
	Phases          []types.IterationCalendarPatchPhase    `json:"phases,omitempty"`
	PreviewRequest  *types.IterationCalendarPreviewRequest `json:"preview_request,omitempty"`
	PreviewToken    string                                 `json:"preview_token,omitempty"`
	Items           []types.IterationCalendarItem          `json:"items,omitempty"`
}

func (l *AgentMCPLogic) SaveAgentIteration(ref string, request *types.AgentWriteRequest, calendarRoutes ...bool) (*types.AgentActionResponse, error) {
	if e := validateAgentWriteRequest(request, "codrive.iteration.save"); e != nil {
		return nil, e
	}
	var a agentIterationSaveArguments
	if e := decodeAgentArguments(request.Arguments, &a); e != nil {
		return nil, e
	}
	if ref != a.ID || a.ID != "" && !agentMissionUUID(a.ID) || a.ID != "" && a.ExpectedVersion == "" {
		return nil, ErrAgentValidation
	}
	calendarOnly := len(calendarRoutes) > 0 && calendarRoutes[0]
	if calendarOnly && (a.ID == "" || len(a.Phases) == 0 || len(a.Fields) > 0) || !calendarOnly && len(a.Phases) > 0 {
		return nil, ErrAgentValidation
	}
	op := "create"
	if a.ID != "" {
		op = "update"
	}
	if calendarOnly {
		op = "calendar_update"
	}
	if a.PreviewRequest != nil {
		op = "batch"
		if a.ID != "" || len(a.Fields) > 0 || len(a.Phases) > 0 || a.PreviewToken == "" {
			return nil, ErrAgentValidation
		}
	} else if a.PreviewToken != "" || len(a.Items) > 0 {
		return nil, ErrAgentValidation
	}
	meta := AgentAuditMeta{ActionID: request.MCPContext.ActionID, Tool: "codrive.iteration.save", Intent: "iteration." + op, ResourceType: "ITERATION", ResourceID: a.ID, ActionType: "AGENT_ITERATION_" + strings.ToUpper(op), SourceApp: request.MCPContext.SourceApp, MCPClientID: request.MCPContext.MCPClientID, ConfirmationMode: request.MCPContext.ConfirmationMode, AuthorizationNote: request.MCPContext.AuthorizationNote, IdempotencyKey: request.MCPContext.IdempotencyKey, TurnID: request.MCPContext.TurnID}
	if e := requireIterationAdmin(l.ctx); e != nil {
		return nil, e
	}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if e := requireIterationAdmin(tx.ctx); e != nil {
			return nil, e
		}
		if tx.svcCtx.DefaultDB == nil {
			return nil, fmt.Errorf("iteration database unavailable")
		}
		// Rare administrative writes: serialize against native UI writes too; no new schema/index.
		if e := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Exec("LOCK TABLE iterations,iteration_calendars IN SHARE ROW EXCLUSIVE MODE").Error; e != nil {
			return nil, e
		}
		result := map[string]any{"operation": op}
		if op == "batch" {
			preview, e := tx.PreviewAgentIterations(a.PreviewRequest)
			if e != nil {
				if errors.Is(e, ErrIterationConflict) {
					return nil, ErrObjectVersionConflict
				}
				return nil, e
			}
			left, _ := json.Marshal(preview.Items)
			right, _ := json.Marshal(a.Items)
			if preview.PreviewToken != a.PreviewToken || string(left) != string(right) {
				return nil, ErrObjectVersionConflict
			}
			payload := &types.IterationCalendarBatchRequest{}
			for _, v := range preview.Items {
				payload.Items = append(payload.Items, types.IterationCalendarBatchItem{Iteration: types.IterationCalendarBatchIteration{IterationType: v.Iteration.IterationType, StartDate: v.Iteration.StartDate, EndDate: v.Iteration.EndDate}, Phases: v.Phases})
			}
			created, e := NewIterationCalendarLogic(tx.ctx, tx.svcCtx).BatchCreate(payload)
			if e != nil {
				return nil, e
			}
			result["items"] = created.Items
			result["created_count"] = len(created.Items)
			result["preview_token"] = a.PreviewToken
		} else {
			if a.ID != "" {
				versions, e := tx.iterationVersions([]string{a.ID})
				if e != nil {
					return nil, e
				}
				if versions[a.ID] == "" {
					return nil, ErrIterationNotFound
				}
				if versions[a.ID] != a.ExpectedVersion {
					return nil, ErrObjectVersionConflict
				}
			}
			var record *types.IterationDTO
			if op == "create" {
				if len(a.Phases) > 0 {
					return nil, ErrAgentValidation
				}
				var payload types.CreateIterationRequest
				if e := decodeAgentArguments(a.Fields, &payload); e != nil {
					return nil, e
				}
				var e error
				record, e = NewIterationLogic(tx.ctx, tx.svcCtx).Create(&payload)
				if e != nil {
					return nil, e
				}
				a.ID = record.ID
			} else {
				if len(a.Fields) > 0 {
					var payload types.PatchIterationRequest
					if e := decodeAgentArguments(a.Fields, &payload); e != nil {
						return nil, e
					}
					var e error
					record, e = NewIterationLogic(tx.ctx, tx.svcCtx).Patch(a.ID, &payload)
					if e != nil {
						return nil, e
					}
				} else if len(a.Phases) == 0 {
					return nil, ErrAgentValidation
				}
			}
			if len(a.Phases) > 0 {
				phases, e := tx.completeAgentIterationPhases(a.ID, a.Phases)
				if e != nil {
					return nil, e
				}
				calendar, e := NewIterationCalendarLogic(tx.ctx, tx.svcCtx).Patch(a.ID, &types.IterationCalendarPatchRequest{Phases: phases})
				if e != nil {
					return nil, e
				}
				record = &calendar.Iteration
				result["phases"] = calendar.Phases
			}
			versions, e := tx.iterationVersions([]string{a.ID})
			if e != nil {
				return nil, e
			}
			result["id"] = a.ID
			result["iteration"] = record
			result["version"] = versions[a.ID]
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: meta.ActionID, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID), ChangeRecords: []types.AgentChangeRecord{}}, nil
	})
}

// The MCP contract permits field-level phase patches. Merge under the same
// version check/table lock, then let the native service perform the write.
func (l *AgentMCPLogic) completeAgentIterationPhases(id string, patches []types.IterationCalendarPatchPhase) ([]types.IterationCalendarPatchPhase, error) {
	var rows []model.IterationCalendar
	if e := l.svcCtx.DefaultDB.WithContext(l.ctx).Where("iteration_id = ? AND deleted_at IS NULL", id).Find(&rows).Error; e != nil {
		return nil, e
	}
	current := map[string]model.IterationCalendar{}
	for _, row := range rows {
		current[row.PhaseKey] = row
	}
	seen := map[string]bool{}
	out := make([]types.IterationCalendarPatchPhase, 0, len(patches))
	for _, p := range patches {
		p.Key = strings.TrimSpace(p.Key)
		row, ok := current[p.Key]
		if !ok || seen[p.Key] || p.StartDate == "" && p.EndDate == "" && p.IsManual == nil {
			return nil, fmt.Errorf("%w: phase key must exist, be distinct and include a changed field", ErrAgentValidation)
		}
		seen[p.Key] = true
		if p.StartDate == "" {
			p.StartDate = row.ActualStart.Format("2006-01-02")
		}
		if p.EndDate == "" {
			p.EndDate = row.ActualEnd.Format("2006-01-02")
		}
		if p.IsManual == nil {
			manual := row.IsManual
			p.IsManual = &manual
		}
		start, e := iteration.ParseDate(p.StartDate)
		end, e2 := iteration.ParseDate(p.EndDate)
		if e != nil || e2 != nil || end.Before(start) {
			return nil, fmt.Errorf("%w: invalid phase date range", ErrAgentValidation)
		}
		out = append(out, p)
	}
	return out, nil
}
