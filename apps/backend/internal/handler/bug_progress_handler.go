package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func bugProgressRoutes(s *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodGet, Path: "/task-progress/bugs/:bugId/context", Handler: GetBugProgressContextHandler(s)},
		{Method: http.MethodPut, Path: "/task-progress/bugs/:bugId/result", Handler: PutBugProgressResultHandler(s)},
		{Method: http.MethodPost, Path: "/task-progress/bugs/scan", Handler: PostBugProgressScanHandler(s)},
	}
}

func bugProgressPath(w http.ResponseWriter, r *http.Request) (string, bool) {
	var path struct {
		BugID string `path:"bugId"`
	}
	if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.BugID) == "" {
		writeInnerContractError(r, w, http.StatusBadRequest, "bugId is required")
		return "", false
	}
	return strings.TrimSpace(path.BugID), true
}

func GetBugProgressContextHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := bugProgressPath(w, r)
		if !ok {
			return
		}
		if s == nil || s.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := s.TaskProgress.GetBugContext(r.Context(), id)
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}

func PutBugProgressResultHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := bugProgressPath(w, r)
		if !ok {
			return
		}
		var request bugv1.ResultRequest
		if err := decodeJSONBody(r, &request); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if s == nil || s.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := s.TaskProgress.PutBugResult(r.Context(), id, request)
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}

func PostBugProgressScanHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request bugv1.ScanRequest
		if err := decodeJSONBody(r, &request); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if s == nil || s.TaskProgress == nil {
			writeTaskProgressError(r, w, taskprogress.ErrNotConfigured)
			return
		}
		result, err := s.TaskProgress.ScanBugs(r.Context(), request)
		if err != nil {
			writeTaskProgressError(r, w, err)
			return
		}
		httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, result)
	}
}
