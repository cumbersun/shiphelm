package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// workViewPath 路径参数 :id（自定义分类的 uuid，或系统分类的 builtinKey）。
type workViewPath struct {
	ID string `path:"id"`
}

// ListWorkbenchViewsHandler 列出当前用户在某作用面的全部分类（系统 + 自定义）。
// GET /api/workbench/views?surface=workbench
func ListWorkbenchViewsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := lifecycleAPIContext(r)
		uid, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		surface := r.URL.Query().Get("surface")
		list, err := workbench.NewViewStore(svcCtx.MongoDB).List(ctx, uid, surface)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"list": list})
	}
}

// CreateWorkbenchViewHandler 新建自定义分类。
// POST /api/workbench/views
func CreateWorkbenchViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := lifecycleAPIContext(r)
		uid, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		var req struct {
			Surface        string                      `json:"surface"`
			Name           string                      `json:"name"`
			Conditions     []workbench.FilterCondition `json:"conditions"`
			ConditionLogic string                      `json:"conditionLogic"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		dto, err := workbench.NewViewStore(svcCtx.MongoDB).Create(ctx, uid, workbench.CreateViewInput{
			Surface:        req.Surface,
			Name:           req.Name,
			Conditions:     req.Conditions,
			ConditionLogic: req.ConditionLogic,
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, dto)
	}
}

// PatchWorkbenchViewHandler 更新分类（改名/改条件/显隐/排序）。
// PATCH /api/workbench/views/:id
func PatchWorkbenchViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := lifecycleAPIContext(r)
		uid, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		var path workViewPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req struct {
			Name           *string                      `json:"name"`
			Conditions     *[]workbench.FilterCondition `json:"conditions"`
			ConditionLogic *string                      `json:"conditionLogic"`
			Visible        *bool                        `json:"visible"`
			SortOrder      *int                         `json:"sortOrder"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		dto, err := workbench.NewViewStore(svcCtx.MongoDB).Update(ctx, uid, path.ID, workbench.UpdateViewInput{
			Name:           req.Name,
			Conditions:     req.Conditions,
			ConditionLogic: req.ConditionLogic,
			Visible:        req.Visible,
			SortOrder:      req.SortOrder,
		})
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "view not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, dto)
	}
}

// DeleteWorkbenchViewHandler 删除自定义分类（系统分类不可删）。
// DELETE /api/workbench/views/:id
func DeleteWorkbenchViewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := lifecycleAPIContext(r)
		uid, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ResolveLifecycleUserID("")
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		var path workViewPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if err := workbench.NewViewStore(svcCtx.MongoDB).Delete(ctx, uid, path.ID); err != nil {
			code := http.StatusBadRequest
			if err.Error() == "view not found or not deletable" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"id": path.ID})
	}
}
