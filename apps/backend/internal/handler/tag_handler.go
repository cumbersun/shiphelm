package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type tagPath struct {
	ID string `path:"id"`
}

func ListTagsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).List(types.ListTagsQuery{
			SpaceID:  strings.TrimSpace(query.Get("spaceId")),
			Keyword:  strings.TrimSpace(query.Get("keyword")),
			Kind:     strings.TrimSpace(query.Get("kind")),
			Page:     parseTagQueryInt(query.Get("page")),
			PageSize: parseTagQueryInt(query.Get("pageSize")),
		})
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetTagHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).Get(path.ID)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateTagHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateTagRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).Create(&req)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchTagHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.PatchTagRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).Patch(path.ID, &req)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteTagHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).Delete(path.ID)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PutRequirementTagsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.PutRequirementTagsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		if req.Names == nil {
			req.Names = []string{}
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).PutRequirementTags(path.ID, req.Names)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetRequirementInteractionPolicyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).GetRequirementInteractionPolicy(path.ID)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PutBugTagsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.PutBugTagsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		if req.Names == nil {
			req.Names = []string{}
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).PutBugTags(path.ID, req)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PutProjectTagsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path tagPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.PutProjectTagsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		if req.Names == nil {
			req.Names = []string{}
		}
		resp, err := logic.NewTagLogic(r.Context(), svcCtx).PutProjectTags(path.ID, req.Names)
		if err != nil {
			writeLifecycleCause(r, w, tagHTTPStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func parseTagQueryInt(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0
	}
	return n
}

func tagHTTPStatus(err error) int {
	switch {
	case errors.Is(err, repo.ErrTagNotFound), errors.Is(err, logic.ErrRequirementNotFound), errors.Is(err, logic.ErrBugNotFound):
		return http.StatusNotFound
	case errors.Is(err, repo.ErrTagDuplicate):
		return http.StatusConflict
	case errors.Is(err, logic.ErrRequirementTagDisabled), errors.Is(err, logic.ErrPermRequirementModify):
		return http.StatusForbidden
	case errors.Is(err, logic.ErrRequirementCompleted), errors.Is(err, logic.ErrRequirementTerminated):
		return http.StatusConflict
	case err != nil && err.Error() == "user not authenticated":
		return http.StatusUnauthorized
	case err != nil && err.Error() == "database not configured":
		return http.StatusInternalServerError
	default:
		return http.StatusBadRequest
	}
}
