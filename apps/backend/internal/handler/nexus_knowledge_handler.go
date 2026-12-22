package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type nexusProjectPath struct {
	ID string `path:"id"`
}

type nexusWikiPath struct {
	WikiID string `path:"wikiId"`
}

func ListNexusWikisHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).ListNexusWikis(r.URL.Query().Get("type"))
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetNexusDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).ReadNexusDocument(path.WikiID, r.URL.Query().Get("path"))
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetNexusContextDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).ReadNexusContextDocument(path.WikiID)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListNexusDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).ListNexusDocuments(path.WikiID, r.URL.Query().Get("prefix"), limit)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateNexusWikiHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateNexusWikiReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).CreateNexusWiki(&req)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteNexusWikiHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		if err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).DeleteNexusWiki(path.WikiID); err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func UploadNexusMaterialsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		contentType := r.Header.Get("Content-Type")
		if strings.HasPrefix(strings.ToLower(contentType), "multipart/form-data") {
			if err := r.ParseMultipartForm(64 << 20); err != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid multipart form")
				return
			}
			var parts []nexus.FilePart
			for _, header := range r.MultipartForm.File["files"] {
				file, err := header.Open()
				if err != nil {
					writeLifecycleError(r, w, http.StatusBadRequest, "invalid uploaded file")
					return
				}
				defer file.Close()
				raw, err := io.ReadAll(file)
				if err != nil {
					writeLifecycleError(r, w, http.StatusBadRequest, "invalid uploaded file")
					return
				}
				parts = append(parts, nexus.FilePart{FileName: header.Filename, Reader: bytes.NewReader(raw)})
			}
			resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).UploadNexusMaterialFiles(path.WikiID, parts, r.FormValue("items"))
			if err != nil {
				writeNexusKnowledgeError(r, w, err)
				return
			}
			writeLifecycleSuccess(r, w, http.StatusOK, resp)
			return
		}

		var req types.UploadNexusMaterialsReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).UploadNexusMaterials(path.WikiID, &req)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GrantNexusWikiUsersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		var req types.GrantNexusWikiUsersReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		if err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).GrantNexusWikiUsers(path.WikiID, &req); err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func GrantNexusWikiBusinessLinesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		var req types.GrantNexusWikiBusinessLinesReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).GrantNexusWikiBusinessLines(path.WikiID, &req)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListNexusWikiUsersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusWikiPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).ListNexusWikiUsers(path.WikiID)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func SearchNexusUsersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).SearchNexusUsers(r.URL.Query().Get("q"), limit)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetProjectNexusMappingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusProjectPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).GetProjectNexusMapping(path.ID)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchProjectNexusMappingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusProjectPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		var req types.PatchProjectNexusMappingReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid request body")
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).PatchProjectNexusMapping(path.ID, &req)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// EnsureProjectNexusWikiHandler 把"项目"上下文里缺失的 Nexus wiki 绑定幂等补建。
// 鉴权依赖 combinedMw 与 ResourceAccessValidator 的 `case "project"` 自动按空间校验。
func EnsureProjectNexusWikiHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path nexusProjectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).EnsureProjectNexusWiki(path.ID)
		if err != nil {
			// Nexus 远端错误（4xx/5xx 透传）走 writeNexusKnowledgeError，与其他 wiki 接口一致
			var nexusErr *nexus.Error
			if errors.As(err, &nexusErr) {
				writeNexusKnowledgeError(r, w, err)
				return
			}
			status := http.StatusInternalServerError
			msg := err.Error()
			switch {
			case strings.Contains(msg, "project not found"),
				strings.Contains(msg, "project id is required"):
				status = http.StatusBadRequest
			case strings.Contains(msg, "nexus not configured"),
				strings.Contains(msg, "server not configured"):
				status = http.StatusInternalServerError
			}
			writeLifecycleError(r, w, status, msg)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// EnsureBusinessNexusWikiHandler 把业务线（一级或二级）缺失的 Nexus Wiki 幂等补建并绑定。
func EnsureBusinessNexusWikiHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).EnsureBusinessNexusWiki(path.ID)
		if err != nil {
			var nexusErr *nexus.Error
			if errors.As(err, &nexusErr) {
				writeNexusKnowledgeError(r, w, err)
				return
			}
			status := http.StatusInternalServerError
			msg := err.Error()
			switch {
			case strings.Contains(msg, "business id is required"),
				strings.Contains(msg, "business not found"):
				status = http.StatusBadRequest
			case strings.Contains(msg, "nexus not configured"),
				strings.Contains(msg, "server not configured"):
				status = http.StatusInternalServerError
			}
			writeLifecycleError(r, w, status, msg)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateNexusCLILoginTokenHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := currentLifecycleUserRef(r)
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "user not authenticated")
			return
		}
		resp, err := logic.NewNexusKnowledgeAPILogic(lifecycleAPIContext(r), svcCtx).GenerateCLILoginToken(userID)
		if err != nil {
			writeNexusKnowledgeError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func writeNexusKnowledgeError(r *http.Request, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, logic.ErrNexusKnowledgeProjectIDRequired),
		errors.Is(err, logic.ErrNexusMappingWikiIDRequired),
		errors.Is(err, logic.ErrNexusDocumentPathRequired),
		errors.Is(err, logic.ErrNexusDisplayNameRequired),
		errors.Is(err, logic.ErrNexusClassificationUnsupported),
		errors.Is(err, logic.ErrNexusMaterialsRequired),
		errors.Is(err, logic.ErrNexusPermissionUsersRequired),
		errors.Is(err, logic.ErrNexusPermissionBusinessRequired),
		errors.Is(err, logic.ErrNexusBusinessLinesRequired):
		writeLifecycleCause(r, w, http.StatusBadRequest, err)
	case errors.Is(err, repo.ErrKnowledgeMappingNotFound),
		errors.Is(err, logic.ErrCLILoginUserNotFound):
		writeLifecycleCause(r, w, http.StatusNotFound, err)
	case errors.Is(err, logic.ErrNexusWikiReadAccessDenied):
		writeLifecycleCause(r, w, http.StatusForbidden, err)
	case errors.Is(err, logic.ErrNexusWikiDeleteScopeMissing):
		writeLifecycleError(r, w, http.StatusForbidden, "Nexus API Token 缺少 wiki:delete 权限，请在 Nexus 开放平台为 NEXUS_API_TOKEN 增加 wiki:delete scope 后重启后端再重试")
	case errors.Is(err, logic.ErrNexusMappingRepoMissing),
		errors.Is(err, logic.ErrNexusClientMissing),
		errors.Is(err, logic.ErrNexusUsersModelMissing),
		errors.Is(err, logic.ErrNexusWikiVisibilityMissingDB),
		errors.Is(err, logic.ErrCLILoginConfigMissing):
		writeLifecycleCause(r, w, http.StatusServiceUnavailable, err)
	case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
		writeLifecycleCause(r, w, http.StatusForbidden, err)
	default:
		var nexusErr *nexus.Error
		if errors.As(err, &nexusErr) {
			status := nexusErr.StatusCode
			if status == 0 {
				status = http.StatusBadGateway
			}
			writeLifecycleError(r, w, status, nexusErr.Error())
			return
		}
		writeLifecycleCause(r, w, http.StatusInternalServerError, err)
	}
}
