package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

func UploadTaskArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.TaskID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		// Keep enough multipart memory for a large artifact and optional
		// ref-replace metadata; file bodies may still spill to disk.
		if err := r.ParseMultipartForm(128 << 20); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "file is required")
			return
		}
		_ = file.Close()

		// Optional fields that trigger the ref-replace pipeline. All
		// four are optional; an empty workdir + empty input_materials
		// preserves the legacy upload-and-forget path.
		workDir := strings.TrimSpace(r.Header.Get("X-Task-Workdir"))
		if workDir == "" {
			workDir = strings.TrimSpace(r.FormValue("workdir"))
		}
		inputMaterials := r.FormValue("input_materials")

		resp, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).UploadWithRefs(
			types.UploadArtifactRequest{
				TaskID:         pathReq.TaskID,
				ArtifactType:   types.ArtifactTypeFinal,
				Format:         r.FormValue("format"),
				Title:          r.FormValue("title"),
				WorkDir:        workDir,
				InputMaterials: inputMaterials,
				ArtifactID:     r.FormValue("artifact_id"),
				BugFinalMode:   true,
			},
			header,
		)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{Code: http.StatusOK, Message: "success", Data: resp})
	}
}

func ListTaskArtifactsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.TaskID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		resp, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).ListByTask(pathReq.TaskID)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{Code: http.StatusOK, Message: "success", Data: resp})
	}
}

func ListNodeArtifactsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.NodePathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.NodeID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "node_id is required")
			return
		}
		resp, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).ListByNode(pathReq.NodeID)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{Code: http.StatusOK, Message: "success", Data: resp})
	}
}

func GetTaskArtifactURLHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pathReq, ok := parseArtifactPath(r, w)
		if !ok {
			return
		}
		ttl, _ := strconv.Atoi(r.URL.Query().Get("ttl"))
		resp, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).SignURL(pathReq.TaskID, pathReq.ArtifactID, ttl)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{Code: http.StatusOK, Message: "success", Data: resp})
	}
}

func GetTaskArtifactContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pathReq, ok := parseArtifactPath(r, w)
		if !ok {
			return
		}
		record, body, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).Content(pathReq.TaskID, pathReq.ArtifactID)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		writeArtifactContent(w, record.ID, record.FileName, record.Format, record.MimeType, body)
	}
}

func GetArtifactContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.ArtifactIDPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.ArtifactID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "artifact_id is required")
			return
		}
		record, body, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).ContentByArtifactID(pathReq.ArtifactID)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		writeArtifactContent(w, record.ID, record.FileName, record.Format, record.MimeType, body)
	}
}

func GetTaskArtifactContentByFileNameHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.TaskID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		record, body, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).ContentByFileName(pathReq.TaskID, r.URL.Query().Get("file_name"))
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		writeArtifactContent(w, record.ID, record.FileName, record.Format, record.MimeType, body)
	}
}

func ResolveTaskArtifactRefsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.TaskPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.TaskID) == "" {
			writeInnerContractError(r, w, http.StatusBadRequest, "task_id is required")
			return
		}
		var req types.ResolveArtifactRefsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).Resolve(pathReq.TaskID, req.FileNames)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{Code: http.StatusOK, Message: "success", Data: resp})
	}
}

func writeArtifactContent(w http.ResponseWriter, artifactID, fileName, format, mimeType string, body []byte) {
	contentType := strings.TrimSpace(mimeType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, strings.ReplaceAll(fileName, `"`, "")))
	w.Header().Set("X-Artifact-Id", artifactID)
	w.Header().Set("X-Artifact-Format", format)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func parseArtifactPath(r *http.Request, w http.ResponseWriter) (types.ArtifactPathRequest, bool) {
	var pathReq types.ArtifactPathRequest
	if err := httpx.ParsePath(r, &pathReq); err != nil || strings.TrimSpace(pathReq.TaskID) == "" || strings.TrimSpace(pathReq.ArtifactID) == "" {
		writeInnerContractError(r, w, http.StatusBadRequest, "task_id and artifact_id are required")
		return pathReq, false
	}
	return pathReq, true
}

func PatchTaskArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pathReq, ok := parseArtifactPath(r, w)
		if !ok {
			return
		}
		var req types.PatchArtifactRequest
		if err := httpx.ParseJsonBody(r, &req); err != nil {
			writeInnerContractError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewTaskArtifactLogic(r.Context(), svcCtx).PatchContent(pathReq.TaskID, pathReq.ArtifactID, req)
		if err != nil {
			writeArtifactAPIError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, innerContractErrorBody{Code: 200, Message: "success", Data: resp})
	}
}

func writeArtifactAPIError(r *http.Request, w http.ResponseWriter, err error) {
	if errors.Is(err, logic.ErrMissionPermissionDenied) || logic.IsArtifactVisibilityRejection(err) {
		writeInnerContractError(r, w, http.StatusForbidden, err.Error())
		return
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "required"), strings.Contains(msg, "unsupported"), strings.Contains(msg, "exceeds"), strings.Contains(msg, "outside task"):
		writeInnerContractError(r, w, http.StatusBadRequest, msg)
	default:
		writeTaskAPIError(r, w, err)
	}
}
