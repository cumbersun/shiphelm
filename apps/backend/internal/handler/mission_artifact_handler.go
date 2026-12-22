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

type missionArtifactPath struct {
	ID         string `path:"id"`
	ArtifactID string `path:"artifactId"`
}

// ListMissionArtifactsHandler GET /api/missions/:id/artifacts
// 合并人工物料（artifacts_owner_bindings）与 Agent 产物（task_owner_bindings）。
func ListMissionArtifactsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		if strings.TrimSpace(r.URL.Query().Get("task_id")) != "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "task_id is not supported")
			return
		}
		query := types.ListMissionArtifactsQuery{
			ArtifactType: strings.TrimSpace(r.URL.Query().Get("artifact_type")),
		}
		resp, err := logic.NewMissionArtifactService(r.Context(), svcCtx).List(path.ID, query)
		if err != nil {
			writeMissionArtifactError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// UploadMissionArtifactHandler POST /api/missions/:id/artifacts
// 人工上传不接收 task_id，写 task_artifacts 后再写 artifacts_owner_bindings。
func UploadMissionArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		if err := r.ParseMultipartForm(128 << 20); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		_, header, err := r.FormFile("file")
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "file is required")
			return
		}
		if strings.TrimSpace(r.FormValue("task_id")) != "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "task_id is not supported")
			return
		}
		req := types.UploadArtifactRequest{
			ArtifactType: strings.TrimSpace(r.FormValue("artifact_type")),
			Format:       strings.TrimSpace(r.FormValue("format")),
			Title:        strings.TrimSpace(r.FormValue("title")),
			ArtifactID:   strings.TrimSpace(r.FormValue("artifact_id")),
		}
		resp, err := logic.NewMissionArtifactService(r.Context(), svcCtx).Upload(path.ID, req, header)
		if err != nil {
			writeMissionArtifactError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// CreateMissionArtifactLinkHandler POST /api/missions/:id/artifacts/links
// 链接物料同样只写 artifacts_owner_bindings，不接收 task_id。
func CreateMissionArtifactLinkHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id")
			return
		}
		var req types.CreateMissionArtifactLinkRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewMissionArtifactService(r.Context(), svcCtx).CreateLink(path.ID, req)
		if err != nil {
			writeMissionArtifactError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// PatchMissionArtifactHandler PATCH /api/missions/:id/artifacts/:artifactId
// 人工物料校验 artifacts_owner_bindings；Agent 产物改走 task_owner_bindings。
func PatchMissionArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.ArtifactID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and artifactId are required")
			return
		}
		if !isNonNilUUID(path.ID) || !isNonNilUUID(path.ArtifactID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id or artifact id")
			return
		}
		var req types.PatchArtifactRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewMissionArtifactService(r.Context(), svcCtx).Patch(path.ID, path.ArtifactID, req)
		if err != nil {
			writeMissionArtifactError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// DeleteMissionArtifactHandler DELETE /api/missions/:id/artifacts/:artifactId
func DeleteMissionArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.ArtifactID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and artifactId are required")
			return
		}
		if !isNonNilUUID(path.ID) || !isNonNilUUID(path.ArtifactID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id or artifact id")
			return
		}
		if err := logic.NewMissionArtifactService(r.Context(), svcCtx).Delete(path.ID, path.ArtifactID); err != nil {
			writeMissionArtifactError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

func writeMissionArtifactError(r *http.Request, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, logic.ErrMissionPermissionDenied):
		writeLifecycleCause(r, w, http.StatusForbidden, err)
	case errors.Is(err, logic.ErrMissionInvalidInput):
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
	default:
		msg := err.Error()
		switch {
		case msg == "artifact not found" || msg == "task not found":
			writeLifecycleError(r, w, http.StatusNotFound, msg)
		case strings.Contains(msg, "required") || strings.Contains(msg, "unsupported") || strings.Contains(msg, "invalid") || strings.Contains(msg, "immutable") || strings.Contains(msg, "exceeds"):
			writeLifecycleError(r, w, http.StatusBadRequest, msg)
		default:
			writeLifecycleInternalError(r, w, err)
		}
	}
}

// GetMissionArtifactContentHandler reads bytes only through the named Mission.
func GetMissionArtifactContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path missionArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.ID) || !isNonNilUUID(path.ArtifactID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid mission id or artifact id")
			return
		}
		record, body, err := logic.NewMissionArtifactService(r.Context(), svcCtx).Content(path.ID, path.ArtifactID)
		if err != nil {
			writeMissionArtifactError(r, w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		writeArtifactContent(w, record.ID, record.FileName, record.Format, record.MimeType, body)
	}
}
