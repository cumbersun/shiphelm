package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/svc"
)

// QueryWorkbenchWorkItemsHandler 工作台列表：按条件(AND/OR) + 排序 + 分页查询当前可见空间的工作项。
// POST /api/workbench/work-items/query
func QueryWorkbenchWorkItemsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := lifecycleAPIContext(r)
		uid, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		var req workbench.QueryRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := workbench.NewService(svcCtx.ModelStores.WorkbenchRepo).Query(ctx, uid, &req)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// CountWorkbenchWorkItemsHandler 工作台分组计数：按各分组基线条件批量计数。
// POST /api/workbench/work-items/counts
func CountWorkbenchWorkItemsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := lifecycleAPIContext(r)
		uid, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		var req workbench.CountRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := workbench.NewService(svcCtx.ModelStores.WorkbenchRepo).Counts(ctx, uid, &req)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
