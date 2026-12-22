package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type skillManagementCardPath struct {
	SpaceID string `path:"spaceId"`
}

type skillManagementSkillPath struct {
	SpaceID string `path:"spaceId"`
	SkillID string `path:"skillId"`
}

type skillManagementSkillKeyPath struct {
	SpaceID  string `path:"spaceId"`
	SkillKey string `path:"skillKey"`
}

const skillUploadMaxMemory = 32 << 20

func ListSpaceSkillCardsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required")
			return
		}

		query := r.URL.Query()
		withSkills := boolFromQuery(query.Get("withSkills"))
		templateNodeID := strings.TrimSpace(query.Get("templateNodeId"))
		nodeCode := strings.TrimSpace(query.Get("nodeCode"))
		page := parsePositiveInt(query.Get("page"), 1, 0)
		pageSize := parsePositiveInt(query.Get("pageSize"), 20, 100)

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListSpaceSkillCards(
			path.SpaceID, withSkills, templateNodeID, nodeCode, page, pageSize,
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

func ListSpaceSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListSpaceSkills(path.SpaceID)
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

func PatchSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required")
			return
		}

		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			handlePatchSpaceSkillMultipart(w, r, svcCtx, path.SpaceID)
			return
		}

		var req types.BatchPatchSkillsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if strings.TrimSpace(req.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId in body is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchSpaceSkills(path.SpaceID, &req)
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

func handlePatchSpaceSkillMultipart(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, spaceID string) {
	if err := r.ParseMultipartForm(skillUploadMaxMemory); err != nil {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	formSpaceID := strings.TrimSpace(r.FormValue("spaceId"))
	if formSpaceID != "" && formSpaceID != strings.TrimSpace(spaceID) {
		writeLifecycleError(r, w, http.StatusBadRequest, "spaceId mismatch")
		return
	}
	manifestRaw := strings.TrimSpace(r.FormValue("manifest"))
	if manifestRaw == "" {
		writeLifecycleError(r, w, http.StatusBadRequest, "manifest is required")
		return
	}
	var req types.BatchPatchSkillsRequest
	if err := json.Unmarshal([]byte(manifestRaw), &req); err != nil {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid manifest")
		return
	}
	if strings.TrimSpace(req.SpaceID) == "" {
		req.SpaceID = strings.TrimSpace(spaceID)
	}
	if strings.TrimSpace(req.SpaceID) != strings.TrimSpace(spaceID) {
		writeLifecycleError(r, w, http.StatusBadRequest, "spaceId mismatch")
		return
	}
	if len(req.Skills) != 1 {
		writeLifecycleError(r, w, http.StatusBadRequest, "one skill is required")
		return
	}

	headers := r.MultipartForm.File["file"]
	if len(headers) == 0 {
		headers = r.MultipartForm.File["files"]
	}
	if len(headers) != 1 {
		writeLifecycleError(r, w, http.StatusBadRequest, "one file is required")
		return
	}
	file, err := readSkillUploadFile(headers[0])
	if err != nil {
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
		return
	}

	logicInstance := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
	resp, err := logicInstance.ReplaceSpaceSkillFile(spaceID, &req, file)
	if err != nil {
		status := http.StatusBadRequest
		if err.Error() == "database not configured" || err.Error() == "object storage not configured" {
			status = http.StatusInternalServerError
		}
		writeLifecycleCause(r, w, status, err)
		return
	}
	writeLifecycleSuccess(r, w, http.StatusOK, resp)
}

func UploadSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required")
			return
		}

		if err := r.ParseMultipartForm(skillUploadMaxMemory); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		formSpaceID := strings.TrimSpace(r.FormValue("spaceId"))
		if formSpaceID != "" && formSpaceID != strings.TrimSpace(path.SpaceID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId mismatch")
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

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).UploadSpaceSkillFiles(path.SpaceID, files, r.FormValue("skillId"))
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

func ImportSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required")
			return
		}

		if err := r.ParseMultipartForm(skillUploadMaxMemory); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
			return
		}
		formSpaceID := strings.TrimSpace(r.FormValue("spaceId"))
		if formSpaceID != "" && formSpaceID != strings.TrimSpace(path.SpaceID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId mismatch")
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
		file, err := headers[0].Open()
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

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ImportSpaceSkillZip(path.SpaceID, logic.SkillUploadFileInput{
			FileName:    headers[0].Filename,
			ContentType: headers[0].Header.Get("Content-Type"),
			Body:        body,
		}, &manifest)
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

func PatchSpaceSkillVisibilityHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementSkillPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId and skillId are required")
			return
		}

		var req types.PatchSkillVisibilityRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchSpaceSkillVisibility(path.SpaceID, path.SkillID, &req)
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

func CreateSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId is required")
			return
		}

		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			handleCreateSpaceSkillMultipart(w, r, svcCtx, path.SpaceID)
			return
		}

		var req types.BatchCreateSkillsRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if strings.TrimSpace(req.SpaceID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId in body is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateSpaceSkills(path.SpaceID, &req)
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

func handleCreateSpaceSkillMultipart(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, spaceID string) {
	if err := r.ParseMultipartForm(skillUploadMaxMemory); err != nil {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	formSpaceID := strings.TrimSpace(r.FormValue("spaceId"))
	if formSpaceID != "" && formSpaceID != strings.TrimSpace(spaceID) {
		writeLifecycleError(r, w, http.StatusBadRequest, "spaceId mismatch")
		return
	}
	manifestRaw := strings.TrimSpace(r.FormValue("manifest"))
	if manifestRaw == "" {
		writeLifecycleError(r, w, http.StatusBadRequest, "manifest is required")
		return
	}
	var req types.BatchCreateSkillsRequest
	if err := json.Unmarshal([]byte(manifestRaw), &req); err != nil {
		writeLifecycleError(r, w, http.StatusBadRequest, "invalid manifest")
		return
	}
	if strings.TrimSpace(req.SpaceID) == "" {
		req.SpaceID = strings.TrimSpace(spaceID)
	}
	if strings.TrimSpace(req.SpaceID) != strings.TrimSpace(spaceID) {
		writeLifecycleError(r, w, http.StatusBadRequest, "spaceId mismatch")
		return
	}

	headers := r.MultipartForm.File["file"]
	if len(headers) == 0 {
		headers = r.MultipartForm.File["files"]
	}
	if len(headers) != 1 {
		writeLifecycleError(r, w, http.StatusBadRequest, "one file is required")
		return
	}
	file, err := readSkillUploadFile(headers[0])
	if err != nil {
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
		return
	}

	logicInstance := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
	var resp *types.BatchCreateSkillsResponse
	if strings.EqualFold(filepath.Ext(file.FileName), ".zip") {
		manifest := types.ImportSkillsManifest{SpaceID: req.SpaceID, Skills: req.Skills}
		resp, err = logicInstance.ImportSpaceSkillZip(spaceID, file, &manifest)
	} else {
		if len(req.Skills) != 1 {
			err = fmt.Errorf("one skill is required")
		} else {
			uploadResp, uploadErr := logicInstance.UploadSpaceSkillFiles(spaceID, []logic.SkillUploadFileInput{file}, "")
			if uploadErr != nil {
				err = uploadErr
			} else if len(uploadResp) == 0 || strings.TrimSpace(uploadResp[0].StorageResourceURL) == "" {
				err = fmt.Errorf("upload skill file failed")
			} else {
				req.Skills[0].SkillResourceURL = uploadResp[0].StorageResourceURL
				resp, err = logicInstance.CreateSpaceSkills(spaceID, &req)
			}
		}
	}
	if err != nil {
		status := http.StatusBadRequest
		if err.Error() == "database not configured" || err.Error() == "object storage not configured" {
			status = http.StatusInternalServerError
		}
		writeLifecycleCause(r, w, status, err)
		return
	}
	writeLifecycleSuccess(r, w, http.StatusCreated, resp)
}

func readSkillUploadFile(header *multipart.FileHeader) (logic.SkillUploadFileInput, error) {
	file, err := header.Open()
	if err != nil {
		return logic.SkillUploadFileInput{}, fmt.Errorf("invalid upload file")
	}
	body, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil {
		return logic.SkillUploadFileInput{}, fmt.Errorf("read upload file failed")
	}
	if closeErr != nil {
		return logic.SkillUploadFileInput{}, fmt.Errorf("close upload file failed")
	}
	return logic.SkillUploadFileInput{
		FileName:    header.Filename,
		ContentType: header.Header.Get("Content-Type"),
		Body:        body,
	}, nil
}

func GetSpaceSkillDetailHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementSkillPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId and skillId are required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetSpaceSkillDetail(path.SpaceID, path.SkillID)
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
func SetSpaceSkillFavoriteHandler(svcCtx *svc.ServiceContext, favorite bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementSkillPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId and skillId are required")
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

func DownloadSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementSkillKeyPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" || strings.TrimSpace(path.SkillKey) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId and skillKey are required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetSpaceSkillDownloadByKey(path.SpaceID, path.SkillKey)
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

func DisableSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementSkillPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId and skillId are required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DisableSpaceSkill(path.SpaceID, path.SkillID)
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

func DeleteSpaceSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path skillManagementSkillPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.SpaceID) == "" || strings.TrimSpace(path.SkillID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "spaceId and skillId are required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteSpaceSkill(path.SpaceID, path.SkillID)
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
