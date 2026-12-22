package handler

import (
	"encoding/json"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

// DataCleanHandler 数据清洗接口（仅内部使用，上线后人工执行）
func DataCleanHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Action         string   `json:"action"`
			DryRun         bool     `json:"dryRun"`
			RequirementIds []string `json:"requirementIds"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if len(req.RequirementIds) == 0 {
			http.Error(w, "requirementIds is required", http.StatusBadRequest)
			return
		}

		ctx := r.Context()
		apiLogic := logic.NewLifecycleAPILogic(ctx, svcCtx)

		var result *logic.DataCleanResult
		var err error

		switch req.Action {
		case "sync_all":
			result, err = apiLogic.SyncAllDataClean(req.RequirementIds, req.DryRun)
		case "refresh_visible_node":
			success := logic.BatchRefreshCurrentVisibleNode(ctx, svcCtx, req.RequirementIds)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "action": "refresh_visible_node", "success": success})
			return
		default:
			http.Error(w, "unknown action, use 'sync_all' or 'refresh_visible_node'", http.StatusBadRequest)
			return
		}

		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}
}
