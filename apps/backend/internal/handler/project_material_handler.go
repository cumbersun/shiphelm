package handler

import (
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// UploadProjectMaterialHandler 处理 POST /api/projects/:id/materials。
// 接收 multipart/form-data：file 必填，category 选填。
// 落 S3 后返回 URL/ObjectKey/FileName 等元数据；鉴权走 combinedMw + 业务级 requireProjectSpaceAccess。
func UploadProjectMaterialHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		if err := r.ParseMultipartForm(21 << 20); err != nil {
			// 21MB 只是内存缓冲阈值，超出部分落临时文件，不是体积上限；
			// 体积上限由 logic 层 maxProjectMaterialBytes（50MB）与 go-zero MaxBytes（100MB）把关，解析失败统一回 400。
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		_, header, err := r.FormFile("file")
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, logic.ErrProjectMaterialFileRequired.Error())
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).
			UploadProjectMaterial(path.ID, r.FormValue("category"), header)
		if err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrProjectMaterialProjectRequired),
				errors.Is(err, logic.ErrProjectMaterialFileRequired),
				errors.Is(err, logic.ErrProjectMaterialFileTooLarge),
				errors.Is(err, logic.ErrProjectMaterialMimeNotAllowed):
				status = http.StatusBadRequest
			case errors.Is(err, logic.ErrProjectMaterialNotFound):
				status = http.StatusNotFound
			case errors.Is(err, logic.ErrProjectMaterialAccessDenied):
				status = http.StatusForbidden
			case errors.Is(err, logic.ErrProjectMaterialStorageNotConfigured),
				errors.Is(err, logic.ErrProjectMaterialPublicURLNotConfigured):
				status = http.StatusServiceUnavailable
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// UploadProjectMaterialStandaloneHandler handles the legacy general-material
// route. It keeps uploaded metadata ACTIVE for rich-text and bug consumers.
// entityType/entityId can associate material with a later business object.
//
// UploadProjectMaterialStandaloneDraftHandler serves the unified activity upload
// endpoint. It defaults to draft ObjectStorage pre-uploads for real attachments,
// but routes inline-media categories through the active rich-text pipeline so the
// same API path can return ImageBed-backed URLs.
const activityInlineMediaCategory = "activity-inline-media"

func isActivityInlineMediaCategory(category string) bool {
	return strings.TrimSpace(category) == activityInlineMediaCategory
}

func UploadProjectMaterialStandaloneDraftHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return uploadProjectMaterialStandaloneHandler(svcCtx, true)
}

func UploadProjectMaterialStandaloneHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return uploadProjectMaterialStandaloneHandler(svcCtx, false)
}

func uploadProjectMaterialStandaloneHandler(svcCtx *svc.ServiceContext, draft bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Only the activity pre-upload route performs this early request-size guard.
		// Keep legacy standalone/project material routes on their existing logic-level validation.
		if draft && r.ContentLength > logic.ProjectMaterialMaxUploadBytes()+(1<<20) {
			writeLifecycleError(r, w, http.StatusBadRequest, logic.ErrProjectMaterialFileTooLarge.Error())
			return
		}
		if err := r.ParseMultipartForm(21 << 20); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		_, header, err := r.FormFile("file")
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, logic.ErrProjectMaterialFileRequired.Error())
			return
		}
		logicAPI := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
		category := r.FormValue("category")
		var resp any
		if draft && !isActivityInlineMediaCategory(category) {
			resp, err = logicAPI.UploadProjectMaterialStandaloneDraft(category, header, r.FormValue("projectId"), r.FormValue("entityType"), r.FormValue("entityId"))
		} else {
			resp, err = logicAPI.UploadProjectMaterialStandalone(category, header, r.FormValue("projectId"), r.FormValue("entityType"), r.FormValue("entityId"))
		}
		if err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrProjectMaterialFileRequired),
				errors.Is(err, logic.ErrProjectMaterialFileTooLarge),
				errors.Is(err, logic.ErrProjectMaterialImageBedTooLarge),
				errors.Is(err, logic.ErrProjectMaterialMimeNotAllowed):
				status = http.StatusBadRequest
			case errors.Is(err, logic.ErrProjectMaterialNotFound):
				status = http.StatusNotFound
			case errors.Is(err, logic.ErrProjectMaterialAccessDenied):
				status = http.StatusForbidden
			case errors.Is(err, logic.ErrProjectMaterialStorageNotConfigured),
				errors.Is(err, logic.ErrProjectMaterialPublicURLNotConfigured):
				status = http.StatusServiceUnavailable
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
