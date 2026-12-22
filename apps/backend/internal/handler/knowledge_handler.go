package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type knowledgeDocPath struct {
	ID    string `path:"id"`
	DocID string `path:"docId"`
}

type knowledgeTracePath struct {
	ID      string `path:"id"`
	TraceID string `path:"traceId"`
}

// SetKnowledgeSourceHandler PATCH /api/projects/:id/knowledge-source
func SetKnowledgeSourceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		var req types.SetKnowledgeSourceRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).SetKnowledgeSource(path.ID, &req)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			case err.Error() == "GitLab not configured":
				status = http.StatusServiceUnavailable
			case err.Error() == "project not found":
				status = http.StatusNotFound
			case strings.HasPrefix(err.Error(), "gitlab connection failed"):
				status = http.StatusBadGateway
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetKnowledgeSourceHandler GET /api/projects/:id/knowledge-source
func GetKnowledgeSourceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).GetKnowledgeSource(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
				status = http.StatusNotFound
			} else if err.Error() == "knowledge source not found" {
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

// GetKnowledgeOverviewHandler GET /api/projects/:id/knowledge/overview
func GetKnowledgeOverviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).GetKnowledgeOverview(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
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

// ListKnowledgeDocumentsHandler GET /api/projects/:id/knowledge/documents
func ListKnowledgeDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		q := r.URL.Query()
		req := &types.KnowledgeDocumentListRequest{
			DocType:  strings.TrimSpace(q.Get("docType")),
			TraceID:  strings.TrimSpace(q.Get("traceId")),
			Keyword:  strings.TrimSpace(q.Get("keyword")),
			Page:     parsePositiveInt(q.Get("page"), 1, 0),
			PageSize: parsePositiveInt(q.Get("pageSize"), 20, 100),
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).ListKnowledgeDocuments(path.ID, req)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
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

// GetKnowledgeDocumentHandler GET /api/projects/:id/knowledge/documents/:docId
func GetKnowledgeDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeDocPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.DocID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id and docId are required")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).GetKnowledgeDocument(path.ID, path.DocID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
				status = http.StatusNotFound
			} else if err.Error() == "knowledge document not found" {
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

// ListKnowledgeTracesHandler GET /api/projects/:id/knowledge/traces
func ListKnowledgeTracesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		q := r.URL.Query()
		req := &types.KnowledgeTraceListRequest{
			Status:   strings.TrimSpace(q.Get("status")),
			Keyword:  strings.TrimSpace(q.Get("keyword")),
			Page:     parsePositiveInt(q.Get("page"), 1, 0),
			PageSize: parsePositiveInt(q.Get("pageSize"), 20, 100),
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).ListKnowledgeTraces(path.ID, req)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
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

// GetKnowledgeTraceHandler GET /api/projects/:id/knowledge/traces/:traceId
func GetKnowledgeTraceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path knowledgeTracePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.TraceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id and traceId are required")
			return
		}
		resp, err := logic.NewKnowledgeLogic(r.Context(), svcCtx).GetKnowledgeTrace(path.ID, path.TraceID)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" {
				status = http.StatusNotFound
			} else if err.Error() == "knowledge trace not found" {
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
