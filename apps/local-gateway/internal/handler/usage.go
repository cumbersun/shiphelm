package handler

import (
	"encoding/json"
	"net/http"
	"time"

	"gateai_aicp/apps/local-gateway/internal/adapter"
	"gateai_aicp/apps/local-gateway/internal/usage"
	"gateai_aicp/apps/local-gateway/pkg/types"
)

// UsageHandler GET /api/usage
type UsageHandler struct{}

func (h *UsageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	snap := usage.Collect()
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    toUsageData(snap),
	})
}

func toUsageData(s usage.Snapshot) types.UsageData {
	return types.UsageData{
		Claude: toProviderUsage(s.Claude),
		Codex:  toProviderUsage(s.Codex),
		Cursor: toProviderUsage(s.Cursor),
	}
}

func toProviderUsage(s usage.ProviderSnapshot) types.ProviderUsage {
	out := types.ProviderUsage{
		Available: s.Available,
		PlanType:  s.PlanType,
		Source:    s.Source,
		Message:   s.Message,
	}
	if !s.FetchedAt.IsZero() {
		out.FetchedAt = s.FetchedAt.UTC().Format(time.RFC3339)
	}
	if s.Primary != nil {
		out.Primary = toUsageWindow(*s.Primary)
	}
	if s.Secondary != nil {
		out.Secondary = toUsageWindow(*s.Secondary)
	}
	return out
}

func toUsageWindow(w usage.Window) *types.UsageWindow {
	out := &types.UsageWindow{
		UsedPercent:      w.UsedPercent,
		RemainingPercent: w.RemainingPercent,
		WindowMinutes:    w.WindowMinutes,
		Label:            w.Label,
	}
	if w.ResetsAt != nil {
		out.ResetsAt = w.ResetsAt.UTC().Format(time.RFC3339)
	}
	return out
}

// HandleClaudeLogin POST /api/usage/claude/login —— 打开终端执行 claude 完成登录。
func HandleClaudeLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := adapter.OpenClaudeLoginTerminal(); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(types.APIError{
			Code:    http.StatusInternalServerError,
			Message: err.Error(),
		})
		return
	}
	json.NewEncoder(w).Encode(types.APIResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    map[string]bool{"ok": true},
	})
}
