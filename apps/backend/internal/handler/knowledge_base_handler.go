package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type knowledgeBasePath struct {
	ID string `path:"id"`
}

func ListKnowledgeBasesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListKnowledgeBases(strings.TrimSpace(r.URL.Query().Get("spaceId")), strings.TrimSpace(r.URL.Query().Get("businessId")), strings.TrimSpace(r.URL.Query().Get("keyword")))
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateKnowledgeBaseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateKnowledgeBaseRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateKnowledgeBase(&req)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func GetKnowledgeBaseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBasePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetKnowledgeBase(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "knowledge base not found" {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchKnowledgeBaseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBasePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.PatchKnowledgeBaseRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchKnowledgeBase(path.ID, &req)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "knowledge base not found" {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteKnowledgeBaseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBasePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteKnowledgeBase(path.ID); err != nil {
			status := http.StatusBadRequest
			if err.Error() == "knowledge base not found" {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"success": true})
	}
}

func PatchProjectKnowledgeBaseHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		var req types.PatchProjectKnowledgeBaseRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchProjectKnowledgeBase(path.ID, req.KnowledgeBaseID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetKnowledgeBaseOverviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBasePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).GetKnowledgeBaseOverview(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "knowledge base not found" {
				status = http.StatusNotFound
			} else if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

type knowledgeBaseDocPath struct {
	ID    string `path:"id"`
	DocID string `path:"docId"`
}

func ListKnowledgeBaseDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBasePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		q := r.URL.Query()
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).ListKnowledgeBaseDocuments(path.ID, &types.KnowledgeDocumentListRequest{DocType: strings.TrimSpace(q.Get("docType")), Keyword: strings.TrimSpace(q.Get("keyword")), Page: parsePositiveInt(q.Get("page"), 1, 0), PageSize: parsePositiveInt(q.Get("pageSize"), 20, 100)})
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "knowledge base not found" {
				status = http.StatusNotFound
			} else if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetKnowledgeBaseDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBaseDocPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.DocID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and docId are required")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).GetKnowledgeBaseDocument(path.ID, path.DocID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "knowledge base not found" || err.Error() == "knowledge document not found" {
				status = http.StatusNotFound
			} else if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GrantKnowledgeBaseBusinessLinesHandler 处理 POST /api/knowledge-bases/:id/permissions/business-lines。
// 请求体携带完整期望业务线集合，server 做 diff：缺则 grant、多则软删。
// 鉴权依赖 combinedMw + 业务级 requireProjectSpaceAccess（KB→project→space scope）。
func GrantKnowledgeBaseBusinessLinesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeBasePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.GrantKnowledgeBaseBusinessLinesReq
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).
			GrantKnowledgeBaseBusinessLines(path.ID, &req)
		if err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrKBNotFound):
				status = http.StatusNotFound
			case errors.Is(err, logic.ErrKBIDRequired),
				errors.Is(err, logic.ErrKBPermissionBusinessRequired):
				status = http.StatusBadRequest
			case errors.Is(err, logic.ErrKBPermissionAccessDenied):
				status = http.StatusForbidden
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
