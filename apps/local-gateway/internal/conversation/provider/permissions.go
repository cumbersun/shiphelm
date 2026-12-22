package provider

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"sort"
	"sync"
	"time"
)

func codexPermissionParams(mode string) (map[string]any, error) {
	mode, err := protocol.NormalizePermissionMode(mode)
	if err != nil {
		return nil, err
	}
	p := map[string]any{"approvalPolicy": "on-request", "sandbox": "workspace-write", "approvalsReviewer": "user"}
	if mode == "auto" {
		p["approvalsReviewer"] = "auto_review"
	}
	if mode == "full" {
		p["approvalPolicy"] = "never"
		p["sandbox"] = "danger-full-access"
	}
	return p, nil
}

type ApprovalRequest struct {
	ID        string         `json:"id"`
	RunID     string         `json:"run_id"`
	Kind      string         `json:"kind"`
	Details   map[string]any `json:"details"`
	CreatedAt time.Time      `json:"created_at"`
}
type approvalDecision struct {
	allow       bool
	interaction InteractionResponse
}
type pendingApproval struct {
	ApprovalRequest
	answer  chan approvalDecision
	ctx     context.Context
	expires time.Time
}
type ApprovalBroker struct {
	mu      sync.Mutex
	pending map[string]*pendingApproval
}

func NewApprovalBroker() *ApprovalBroker {
	return &ApprovalBroker{pending: map[string]*pendingApproval{}}
}
func (b *ApprovalBroker) Request(ctx context.Context, runID, kind string, details map[string]any) (bool, error) {
	if providerInteractive(kind) {
		return false, errors.New("interaction requires a structured response")
	}
	decision, err := b.request(ctx, runID, kind, details)
	return decision.allow, err
}
func (b *ApprovalBroker) RequestInteraction(ctx context.Context, runID, kind string, details map[string]any) (InteractionResponse, error) {
	if !providerInteractive(kind) {
		return InteractionResponse{}, errors.New("unsupported interaction")
	}
	_, normalized, err := parseCursorExtension(kind, details)
	if err != nil {
		return InteractionResponse{}, err
	}
	decision, err := b.request(ctx, runID, kind, normalized)
	return decision.interaction, err
}
func (b *ApprovalBroker) request(ctx context.Context, runID, kind string, details map[string]any) (approvalDecision, error) {
	data, err := json.Marshal(details)
	if err != nil || len(data) > 32*1024 {
		return approvalDecision{}, errors.New("approval details exceed display limit")
	}
	copy := map[string]any{}
	_ = json.Unmarshal(data, &copy)
	p := &pendingApproval{ApprovalRequest: ApprovalRequest{ID: uuid.NewString(), RunID: runID, Kind: kind, Details: copy, CreatedAt: time.Now().UTC()}, answer: make(chan approvalDecision, 1), ctx: ctx, expires: time.Now().Add(15 * time.Minute)}
	b.mu.Lock()
	b.pending[p.ID] = p
	b.mu.Unlock()
	defer func() { b.mu.Lock(); delete(b.pending, p.ID); b.mu.Unlock() }()
	timer := time.NewTimer(15 * time.Minute)
	defer timer.Stop()
	select {
	case answer := <-p.answer:
		return answer, nil
	case <-ctx.Done():
		return approvalDecision{}, ctx.Err()
	case <-timer.C:
		return approvalDecision{}, errors.New("approval timed out")
	}
}
func (b *ApprovalBroker) Pending(runID string) []ApprovalRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	rows := []ApprovalRequest{}
	for _, p := range b.pending {
		if p.RunID == runID && p.ctx.Err() == nil && time.Now().Before(p.expires) {
			rows = append(rows, p.ApprovalRequest)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].CreatedAt.Before(rows[j].CreatedAt) })
	return rows
}
func (b *ApprovalBroker) Decide(runID, id string, allow bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.pending[id]
	if p == nil || p.RunID != runID || p.ctx.Err() != nil || !time.Now().Before(p.expires) {
		return errors.New("approval expired or already resolved")
	}
	if providerInteractive(p.Kind) {
		return errors.New("interaction requires a structured response")
	}
	delete(b.pending, id)
	p.answer <- approvalDecision{allow: allow}
	return nil
}

func (b *ApprovalBroker) DecideInteraction(runID, id string, response InteractionResponse) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.pending[id]
	if p == nil || p.RunID != runID || p.ctx.Err() != nil || !time.Now().Before(p.expires) {
		return errors.New("interaction expired or already resolved")
	}
	if err := validateInteractionResponse(p.Kind, p.Details, response); err != nil {
		return err
	}
	delete(b.pending, id)
	p.answer <- approvalDecision{interaction: response}
	return nil
}

// Only the exact requested operation can be approved. No session-wide or policy amendments.
func codexApprovalResult(method string, params map[string]any, allow bool) any {
	if method == "item/permissions/requestApproval" {
		permissions := map[string]any{}
		if allow {
			if requested, ok := params["permissions"].(map[string]any); ok {
				for _, key := range []string{"network", "fileSystem"} {
					if requested[key] != nil {
						permissions[key] = requested[key]
					}
				}
			}
		}
		return map[string]any{"permissions": permissions, "scope": "turn"}
	}
	if method == "mcpServer/elicitation/request" {
		action := "decline"
		var content any
		if allow {
			action = "accept"
			content = map[string]any{}
		}
		return map[string]any{"action": action, "content": content}
	}
	if decisions, ok := params["availableDecisions"].([]any); ok && allow {
		allow = false
		for _, decision := range decisions {
			if decision == "accept" {
				allow = true
			}
		}
	}
	decision := "decline"
	if decisions, ok := params["availableDecisions"].([]any); ok {
		canDecline := false
		for _, d := range decisions {
			if d == "decline" {
				canDecline = true
			}
		}
		if !canDecline {
			decision = "cancel"
		}
	}
	if allow {
		decision = "accept"
	}
	if method == "execCommandApproval" || method == "applyPatchApproval" {
		decision = "denied"
		if allow {
			decision = "approved"
		}
	}
	return map[string]any{"decision": decision}
}

func SupportsAutoReview(version string) bool { return codexVersionAtLeast(version, 0, 154, 0) }

func permissionTurnParams(input RunInput) map[string]any {
	p, _ := codexPermissionParams(input.PermissionMode)
	if input.PermissionMode == "full" {
		p["sandboxPolicy"] = map[string]any{"type": "dangerFullAccess"}
	} else {
		p["sandboxPolicy"] = map[string]any{"type": "workspaceWrite", "writableRoots": []string{input.Workspace}, "networkAccess": false, "excludeTmpdirEnvVar": false, "excludeSlashTmp": false}
	}
	return p
}
