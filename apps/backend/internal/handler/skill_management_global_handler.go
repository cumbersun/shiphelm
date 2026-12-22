package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// 全局 skill 管理（不关联空间）。复用现有 space 版 logic 并传 spaceID=""（落库 space_id = NULL）。
// 路由前缀：/api/skill-management

type globalSkillIDPath struct {
	SkillID string `path:"skillId"`
}

type globalSkillKeyPath struct {
	SkillKey string `path:"skillKey"`
}

func ListGlobalSkillCardsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		withSkills := boolFromQuery(query.Get("withSkills"))
		templateNodeID := strings.TrimSpace(query.Get("templateNodeId"))
		nodeCode := strings.TrimSpace(query.Get("nodeCode"))
		page := parsePositiveInt(query.Get("page"), 1, 0)
		pageSize := parsePositiveInt(query.Get("pageSize"), 20, 100)

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListSpaceSkillCards(
			"", withSkills, templateNodeID, nodeCode, page, pageSize,
		)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListGlobalSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListGlobalSkills()
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateGlobalSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			handleCreateSpaceSkillMultipart(w, r, svcCtx, "")
			return
		}

		var req types.BatchCreateSkillsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateSpaceSkills("", &req)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchGlobalSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			handlePatchSpaceSkillMultipart(w, r, svcCtx, "")
			return
		}

		var req types.BatchPatchSkillsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchSpaceSkills("", &req)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchGlobalSkillVisibilityHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path globalSkillIDPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skillId is required")
			return
		}

		var req types.PatchSkillVisibilityRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchSpaceSkillVisibility("", path.SkillID, &req)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			case errors.Is(err, logic.ErrPermSkillVisibility):
				status = http.StatusForbidden
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetGlobalSkillDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path globalSkillIDPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skillId is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetGlobalSkillDetail(path.SkillID)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "skill not found":
				status = http.StatusNotFound
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
func SetGlobalSkillFavoriteHandler(svcCtx *svc.ServiceContext, favorite bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path globalSkillIDPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skillId is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).SetSkillFavorite(path.SkillID, favorite, "")
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "skill not found":
				status = http.StatusNotFound
			case "user not authenticated":
				status = http.StatusUnauthorized
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DownloadGlobalSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path globalSkillKeyPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillKey) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skillKey is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetSpaceSkillDownloadByKey("", path.SkillKey)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case err.Error() == "skill not found":
				status = http.StatusNotFound
			case errors.Is(err, logic.ErrPermSkillAccess) || strings.Contains(err.Error(), "没有权限"):
				status = http.StatusForbidden
			case err.Error() == "database not configured" || err.Error() == "object storage not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteGlobalSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path globalSkillIDPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "skillId is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteSpaceSkill("", path.SkillID)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case err.Error() == "skill not found":
				status = http.StatusNotFound
			case errors.Is(err, logic.ErrPermSkillModify) || strings.Contains(err.Error(), "没有权限"):
				status = http.StatusForbidden
			case err.Error() == "skill is referenced by active requirements":
				status = http.StatusConflict
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func UploadGlobalSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(skillUploadMaxMemory); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}

		headers := r.MultipartForm.File["files"]
		if len(headers) == 0 {
			headers = r.MultipartForm.File["file"]
		}
		if len(headers) == 0 {
			writeLifecycleError(r, w, http.StatusBadRequest, "files is required")
			return
		}

		files := make([]logic.SkillUploadFileInput, 0, len(headers))
		for _, header := range headers {
			file, err := header.Open()
			if err != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid upload file")
				return
			}
			body, readErr := io.ReadAll(file)
			closeErr := file.Close()
			if readErr != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "read upload file failed")
				return
			}
			if closeErr != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "close upload file failed")
				return
			}
			files = append(files, logic.SkillUploadFileInput{
				FileName:    header.Filename,
				ContentType: header.Header.Get("Content-Type"),
				Body:        body,
			})
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).UploadSpaceSkillFiles("", files, r.FormValue("skillId"))
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "object storage not configured", "skill upload object storage is disabled":
				status = http.StatusServiceUnavailable
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		if len(resp) == 1 {
			writeLifecycleSuccess(r, w, http.StatusOK, resp[0])
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ImportGlobalSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(skillUploadMaxMemory); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}

		manifestRaw := strings.TrimSpace(r.FormValue("manifest"))
		if manifestRaw == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "manifest is required")
			return
		}
		var manifest types.ImportSkillsManifest
		if err := json.Unmarshal([]byte(manifestRaw), &manifest); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid manifest")
			return
		}

		headers := r.MultipartForm.File["file"]
		if len(headers) == 0 {
			headers = r.MultipartForm.File["files"]
		}
		if len(headers) != 1 {
			writeLifecycleError(r, w, http.StatusBadRequest, "one zip file is required")
			return
		}
		file, err := readSkillUploadFile(headers[0])
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ImportSpaceSkillZip("", file, &manifest)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "object storage not configured", "skill upload object storage is disabled":
				status = http.StatusServiceUnavailable
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
