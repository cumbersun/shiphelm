package browserws

import (
	"encoding/json"
	"gateai_aicp/apps/local-gateway/internal/conversation/provider"
	"io"
	"net/http"
)

type ApprovalController interface {
	PendingApprovals(string) []provider.ApprovalRequest
	DecideApproval(string, string, bool) error
}

func (h *Files) approvals(w http.ResponseWriter, r *http.Request) {
	if h.Approvals == nil {
		localError(w, 503, "approval_unavailable")
		return
	}
	if r.Method == http.MethodGet {
		run := r.URL.Query().Get("run_id")
		if run == "" {
			localError(w, 400, "run_required")
			return
		}
		localReply(w, 200, map[string]any{"items": h.Approvals.PendingApprovals(run)})
		return
	}
	if r.Method != http.MethodPost {
		localError(w, 405, "method_not_allowed")
		return
	}
	var p struct {
		RunID    string                        `json:"run_id"`
		ID       string                        `json:"id"`
		Allow    *bool                         `json:"allow"`
		Response *provider.InteractionResponse `json:"response"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || p.RunID == "" || p.ID == "" || (p.Allow == nil) == (p.Response == nil) {
		localError(w, 400, "invalid_approval")
		return
	}
	if d.Decode(new(any)) != io.EOF {
		localError(w, 400, "invalid_approval")
		return
	}
	if p.Response != nil {
		controller, ok := h.Approvals.(interface {
			DecideInteraction(string, string, provider.InteractionResponse) error
		})
		if !ok {
			localError(w, 503, "interaction_unavailable")
			return
		}
		if controller.DecideInteraction(p.RunID, p.ID, *p.Response) != nil {
			localError(w, 409, "interaction_invalid_or_expired")
			return
		}
		localReply(w, 200, map[string]bool{"resolved": true})
		return
	}
	if h.Approvals.DecideApproval(p.RunID, p.ID, *p.Allow) != nil {
		localError(w, 409, "approval_expired")
		return
	}
	localReply(w, 200, map[string]bool{"resolved": true})
}
