package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go.opentelemetry.io/otel/trace"
)

type lifecycleRequirementPath struct {
	ID string `path:"id"`
}

type lifecycleTemplatePath struct {
	ID string `path:"id"`
}

type lifecycleRequirementCardPath struct {
	ID     string `path:"id"`
	CardID string `path:"cardId"`
}

type lifecycleRequirementCardDocumentPath struct {
	ID         string `path:"id"`
	CardID     string `path:"cardId"`
	DocumentID string `path:"documentId"`
}

type lifecycleRequirementDocumentPath struct {
	ID         string `path:"id"`
	DocumentID string `path:"documentId"`
}

type lifecycleRequirementArtifactPath struct {
	ID         string `path:"id"`
	ArtifactID string `path:"artifactId"`
}

type lifecycleArtifactContentResponse struct {
	ArtifactID string `json:"artifactId"`
	TaskID     string `json:"taskId,omitempty"`
	FileName   string `json:"fileName,omitempty"`
	Format     string `json:"format,omitempty"`
	MimeType   string `json:"mimeType,omitempty"`
	SizeBytes  int64  `json:"sizeBytes,omitempty"`
	Encoding   string `json:"encoding"`
	Content    string `json:"content"`
}

type lifecycleTaskPath struct {
	TaskID string `path:"task_id"`
}

type parentBusinessPath struct {
	ID string `path:"id"`
}

type spacePath struct {
	ID string `path:"id"`
}

type businessPath struct {
	ID string `path:"id"`
}

type businessRepositoryPath struct {
	ID           string `path:"id"`
	RepositoryID string `path:"repositoryId"`
}

type projectPath struct {
	ID string `path:"id"`
}

type projectMemberPath struct {
	ID     string `path:"id"`
	UserID string `path:"userId"`
}

type projectSchedulePath struct {
	ProjectID string `path:"projectId"`
}

type projectRiskPath struct {
	ID     string `path:"id"`
	RiskID string `path:"riskId"`
}

func parsePositiveInt(raw string, fallback int, max int) int {
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	if max > 0 && value > max {
		return max
	}
	return value
}

func boolFromQuery(raw string) bool {
	raw = strings.TrimSpace(strings.ToLower(raw))
	return raw == "1" || raw == "true" || raw == "yes"
}

func currentLifecycleUserRef(r *http.Request) string {
	if r == nil {
		return ""
	}
	if value := strings.TrimSpace(r.Header.Get("x-user-id")); value != "" {
		return value
	}
	if value := strings.TrimSpace(r.Header.Get("X-User-Id")); value != "" {
		return value
	}
	return ""
}

// lifecycleAPIContext 注入生命周期推送上下文中的当前操作人信息。
func lifecycleAPIContext(r *http.Request) context.Context {
	return larknotify.ContextWithLifecycleDemoUserID(r.Context(), currentLifecycleUserRef(r))
}

func ListLifecycleProjectsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		spaceID := strings.TrimSpace(query.Get("spaceId"))
		apiCtx := lifecycleAPIContext(r)
		resp, err := logic.NewLifecycleAPILogic(apiCtx, svcCtx).ListProjectsV2(
			strings.TrimSpace(query.Get("status")),
			spaceID,
			strings.TrimSpace(query.Get("businessId")),
			strings.TrimSpace(query.Get("view")),
			strings.TrimSpace(query.Get("sortField")),
			strings.TrimSpace(query.Get("sortOrder")),
			logic.ParsePriorities(query.Get("priority")),
			logic.ParseTimestamp(query.Get("updatedAtFrom")),
			logic.ParseTimestamp(query.Get("updatedAtTo")),
			strings.TrimSpace(query.Get("healthStatus")),
			strings.TrimSpace(query.Get("projectLevel")),
			strings.TrimSpace(query.Get("projectType")),
		)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		if spaceID == "" {
			logic.RestrictProjectListToAuthorizedSpaces(apiCtx, resp)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetProjectSummaryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetProjectSummary(spaceID)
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

func CreateProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateLifecycleProjectRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateProject(&req)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrProjectPermissionDenied):
				status = http.StatusForbidden
			case err.Error() == "project already exists":
				status = http.StatusConflict
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func GetProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetProject(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrPermSpaceRead):
				status = http.StatusForbidden
			case err.Error() == "project not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		var req types.PatchLifecycleProjectRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchProject(path.ID, &req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermSpaceRead) || errors.Is(err, logic.ErrPermProjectMember) {
				status = http.StatusForbidden
			} else if err.Error() == "project not found" {
				status = http.StatusNotFound
			} else if err.Error() == "project already exists" {
				status = http.StatusConflict
			} else if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteProjectHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteProject(path.ID)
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

func ListProjectMembersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListProjectMembers(
			path.ID,
			parsePositiveInt(query.Get("page"), 1, 0),
			parsePositiveInt(query.Get("pageSize"), 20, 100),
			strings.TrimSpace(query.Get("memberType")),
		)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrPermSpaceRead):
				status = http.StatusForbidden
			case err.Error() == "project not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func AddProjectMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		var req types.AddLifecycleProjectMemberRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).AddProjectMember(path.ID, &req)
		if err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case err.Error() == "project member already exists":
				writeLifecycleCause(r, w, http.StatusConflict, err)
			case err.Error() == "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchProjectMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		var req types.PatchLifecycleProjectMembersRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchProjectMembers(path.ID, &req)
		if err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case err.Error() == "project not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case err.Error() == "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteProjectMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectMemberPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.UserID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id and userId are required")
			return
		}
		memberType := strings.TrimSpace(r.URL.Query().Get("member_type"))
		if memberType == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "member_type is required")
			return
		}
		roleKey := strings.TrimSpace(r.URL.Query().Get("roleKey"))
		if roleKey == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "roleKey is required")
			return
		}
		if err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteProjectMember(path.ID, path.UserID, memberType, roleKey); err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case err.Error() == "project member not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case err.Error() == "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, nil)
	}
}

type requirementMemberPath struct {
	ID     string `path:"id"`
	UserID string `path:"userId"`
}

func ListRequirementMembersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "requirement id is required")
			return
		}
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListRequirementMembers(
			path.ID,
			parsePositiveInt(query.Get("page"), 1, 0),
			parsePositiveInt(query.Get("pageSize"), 20, 100),
			strings.TrimSpace(query.Get("memberType")),
		)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrAgentRequirementPermissionDenied):
				status = http.StatusForbidden
			case err.Error() == "requirement not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func AddRequirementMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "requirement id is required")
			return
		}
		var req types.AddLifecycleRequirementMemberRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).AddRequirementMember(path.ID, &req)
		if err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case strings.HasPrefix(err.Error(), "requirement watcher already exists"):
				writeLifecycleCause(r, w, http.StatusConflict, err)
			case err.Error() == "requirement not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case err.Error() == "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchRequirementMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "requirement id is required")
			return
		}
		var req types.PatchLifecycleRequirementMembersRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchRequirementMembers(path.ID, &req)
		if err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case err.Error() == "requirement not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case err.Error() == "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteRequirementMemberHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path requirementMemberPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.UserID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "requirement id and userId are required")
			return
		}
		memberType := strings.TrimSpace(r.URL.Query().Get("member_type"))
		if memberType == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "member_type is required")
			return
		}
		roleKey := strings.TrimSpace(r.URL.Query().Get("roleKey"))
		if roleKey == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "roleKey is required")
			return
		}
		if err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteRequirementMember(path.ID, path.UserID, memberType, roleKey); err != nil {
			switch {
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case err.Error() == "requirement member not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case err.Error() == "requirement not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case err.Error() == "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, nil)
	}
}

func ListProjectScheduleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectSchedulePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ProjectID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "projectId is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetProjectSchedule(path.ProjectID)
		if err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrPermSpaceRead):
				status = http.StatusForbidden
			case err.Error() == "projectId is required":
				status = http.StatusBadRequest
			case err.Error() == "project not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListProjectRisksHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListProjectRisks(
			path.ID,
			strings.TrimSpace(query.Get("sortField")),
			strings.TrimSpace(query.Get("sortOrder")),
		)
		if err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" || err.Error() == "project risk not found" {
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

func CreateProjectRiskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		var req types.CreateLifecycleProjectRiskRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateProjectRisk(path.ID, &req)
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
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func DeleteProjectRiskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectRiskPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.RiskID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id and riskId are required")
			return
		}
		if err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteProjectRisk(path.ID, path.RiskID); err != nil {
			status := http.StatusBadRequest
			if err.Error() == "project not found" || err.Error() == "project risk not found" {
				status = http.StatusNotFound
			} else if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, nil)
	}
}

func ListSpacesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListSpaces(&types.LifecycleSpacesQuery{
			Status:   strings.TrimSpace(query.Get("status")),
			Page:     parsePositiveInt(query.Get("page"), 1, 0),
			PageSize: parsePositiveInt(query.Get("pageSize"), 1000, 1000),
		})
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

func ListBusinessesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		spaceID := strings.TrimSpace(query.Get("spaceId"))
		if spaceID == "" {
			spaceID = strings.TrimSpace(query.Get("spaceID"))
		}
		// parentId 三态：URL 中无该 key → nil（默认只查一级）；传空串或非空都视为显式过滤
		var parentIDPtr *string
		if query.Has("parentId") {
			v := strings.TrimSpace(query.Get("parentId"))
			parentIDPtr = &v
		}
		// pageSize: 不传 → 0（返回全部）；显式传 → 正常分页（默认20，上限100）
		pageSize := 0
		if query.Has("pageSize") {
			pageSize = parsePositiveInt(query.Get("pageSize"), 20, 100)
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListBusinesses(&types.LifecycleBusinessesQuery{
			IncludeInactiveChildren: query.Get("includeInactiveChildren") == "true",
			SpaceID:                 spaceID,
			Status:                  strings.TrimSpace(query.Get("status")),
			Keyword:                 strings.TrimSpace(query.Get("keyword")),
			ParentID:                parentIDPtr,
			Page:                    parsePositiveInt(query.Get("page"), 1, 0),
			PageSize:                pageSize,
		})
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

func ListBusinessesTreeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		spaceID := strings.TrimSpace(query.Get("space_id"))
		if spaceID == "" {
			spaceID = strings.TrimSpace(query.Get("spaceId"))
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListBusinessesTree(&types.LifecycleBusinessesTreeQuery{
			SpaceID: spaceID,
		})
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

func ListConfigurableBusinessesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		spaceID := strings.TrimSpace(query.Get("spaceId"))
		if spaceID == "" {
			spaceID = strings.TrimSpace(query.Get("spaceID"))
		}
		var parentIDPtr *string
		if query.Has("parentId") {
			v := strings.TrimSpace(query.Get("parentId"))
			parentIDPtr = &v
		}
		pageSize := 0
		if query.Has("pageSize") {
			pageSize = parsePositiveInt(query.Get("pageSize"), 20, 100)
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListConfigurableBusinesses(&types.ConfigurableBusinessesQuery{
			SpaceID:  spaceID,
			Status:   strings.TrimSpace(query.Get("status")),
			Keyword:  strings.TrimSpace(query.Get("keyword")),
			ParentID: parentIDPtr,
			Page:     parsePositiveInt(query.Get("page"), 1, 0),
			PageSize: pageSize,
		})
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermBusinessConfigList) {
				status = http.StatusForbidden
			} else if err.Error() == "database not configured" {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateLifecycleBusinessRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateBusiness(&req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermOwnerBusinessConfig) || errors.Is(err, logic.ErrPermBusinessMaintain) {
				status = http.StatusForbidden
			}
			switch err.Error() {
			case "business already exists":
				status = http.StatusConflict
			case "space not found":
				status = http.StatusNotFound
			case "parent business not found":
				status = http.StatusNotFound
			case "nested sub-business not allowed":
				status = http.StatusBadRequest
			case "database not configured":
				status = http.StatusInternalServerError
			}
			if strings.Contains(err.Error(), "create nexus wiki") || strings.Contains(err.Error(), "nexus not configured") {
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func GetBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetBusiness(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "business not found":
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

func PatchBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id is required")
			return
		}
		var req types.PatchLifecycleBusinessRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchBusiness(path.ID, &req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermOwnerBusinessConfig) || errors.Is(err, logic.ErrPermBusinessMaintain) {
				status = http.StatusForbidden
			}
			switch err.Error() {
			case "business not found":
				status = http.StatusNotFound
			case "space not found":
				status = http.StatusNotFound
			case "business already exists":
				status = http.StatusConflict
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteBusiness(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermOwnerBusinessConfig) || errors.Is(err, logic.ErrPermBusinessMaintain) {
				status = http.StatusForbidden
			}
			switch err.Error() {
			case "business not found":
				status = http.StatusNotFound
			case "business has active children":
				status = http.StatusConflict
			case "business has children", "business has modules":
				status = http.StatusConflict
			case "business is in use":
				status = http.StatusConflict
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetBusinessDeleteCheckHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id is required")
			return
		}
		counts, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetBusinessDeleteConflictCounts(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermOwnerBusinessConfig) || errors.Is(err, logic.ErrPermBusinessMaintain) {
				status = http.StatusForbidden
			}
			switch err.Error() {
			case "business not found":
				status = http.StatusNotFound
			case "database not configured", "business delete check is not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleError(r, w, status, err.Error())
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, counts)
	}
}

func AddBusinessRepositoriesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id is required")
			return
		}
		var req types.AddBusinessRepositoriesRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).AddBusinessRepositories(path.ID, &req)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case strings.Contains(err.Error(), "没有权限"):
				status = http.StatusForbidden
			case err.Error() == "business not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteBusinessRepositoryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path businessRepositoryPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.RepositoryID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "business id and repository id are required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteBusinessRepository(path.ID, path.RepositoryID)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case strings.Contains(err.Error(), "没有权限"):
				status = http.StatusForbidden
			case err.Error() == "business not found" || err.Error() == "business repository not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateSpaceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateLifecycleSpaceRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateSpace(&req)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "space already exists", "space admin user group already exists", "space admin role assignment already exists", "space admin member already exists":
				status = http.StatusConflict
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func GetSpaceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path spacePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "space id is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetSpace(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrPermSpaceRead):
				status = http.StatusForbidden
			case err.Error() == "space not found":
				status = http.StatusNotFound
			case err.Error() == "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchSpaceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path spacePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "space id is required")
			return
		}

		var req types.PatchLifecycleSpaceRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchSpace(path.ID, &req)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "space not found":
				status = http.StatusNotFound
			case "space already exists", "space admin user group already exists", "space admin role assignment already exists", "space admin member already exists":
				status = http.StatusConflict
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteSpaceHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path spacePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "space id is required")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteSpace(path.ID)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "space not found":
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

func ListParentBusinessesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		_, hasPage := query["page"]
		_, hasPageSize := query["pageSize"]
		paginate := hasPage || hasPageSize
		page := parsePositiveInt(query.Get("page"), 1, 0)
		pageSize := parsePositiveInt(query.Get("pageSize"), 20, 100)

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListParentBusinesses(&types.ParentBusinessesQuery{
			BusinessID: strings.TrimSpace(query.Get("businessId")),
			SpaceID:    strings.TrimSpace(query.Get("spaceId")),
			Page:       page,
			PageSize:   pageSize,
			Paginate:   paginate,
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateParentBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateParentBusinessRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateParentBusiness(&req)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "business already exists":
				status = http.StatusConflict
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchParentBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path parentBusinessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		id, err := strconv.ParseInt(strings.TrimSpace(path.ID), 10, 64)
		if err != nil || id <= 0 {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid id")
			return
		}

		var req types.PatchParentBusinessRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchParentBusiness(id, &req)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "parent business not found":
				status = http.StatusNotFound
			case "business has active children", "business has children", "business has modules", "business is in use":
				status = http.StatusConflict
			case "business already exists":
				status = http.StatusConflict
			case "database not configured":
				status = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteParentBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path parentBusinessPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		id, err := strconv.ParseInt(strings.TrimSpace(path.ID), 10, 64)
		if err != nil || id <= 0 {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid id")
			return
		}

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteParentBusiness(id)
		if err != nil {
			status := http.StatusBadRequest
			switch err.Error() {
			case "parent business not found":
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

func ListLifecycleRequirementTemplatesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var selectable *bool
		if v := r.URL.Query().Get("selectable"); v != "" {
			b := v == "true" || v == "1"
			selectable = &b
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).ListRequirementTemplatesByStatus(strings.TrimSpace(r.URL.Query().Get("status")), selectable)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListLifecycleRequirementTemplateOptionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var selectable *bool
		if v := r.URL.Query().Get("selectable"); v != "" {
			b := v == "true" || v == "1"
			selectable = &b
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).ListRequirementTemplateOptions(strings.TrimSpace(r.URL.Query().Get("status")), selectable)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetLifecycleRequirementTemplateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleTemplatePath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).GetRequirementTemplate(
			path.ID,
			strings.TrimSpace(r.URL.Query().Get("visibility")),
		)
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "requirement template not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateLifecycleRequirementTemplateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.LifecycleCreateRequirementTemplateRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).CreateRequirementTemplate(&req)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchLifecycleRequirementTemplateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleTemplatePath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.LifecyclePatchRequirementTemplateRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body: "+err.Error())
			return
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).PatchRequirementTemplate(path.ID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "requirement template not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteLifecycleRequirementTemplateHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleTemplatePath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).DeleteRequirementTemplate(path.ID)
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "requirement template not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListLifecycleUsersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// [DEBUG] 打印 trace context 信息，确认 TraceHandler 是否注入 span
		spanCtx := trace.SpanContextFromContext(r.Context())
		logx.Infof("[DEBUG TRACE] path=%s traceID=%s spanID=%s valid=%v sampled=%v",
			r.URL.Path, spanCtx.TraceID(), spanCtx.SpanID(), spanCtx.IsValid(), spanCtx.IsSampled())

		query := r.URL.Query()
		roleID := strings.TrimSpace(query.Get("roleId"))
		if roleID != "" {
			if _, err := uuid.Parse(roleID); err != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid roleId")
				return
			}
		}
		_, hasPage := query["page"]
		_, hasPageSize := query["pageSize"]
		paginate := hasPage || hasPageSize
		page := parsePositiveInt(query.Get("page"), 1, 0)
		pageSize := parsePositiveInt(query.Get("pageSize"), 20, 100)

		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListUsers(&types.LifecycleUsersQuery{
			Status:   strings.TrimSpace(query.Get("status")),
			RoleID:   roleID,
			RoleKey:  strings.TrimSpace(query.Get("roleKey")),
			Keyword:  strings.TrimSpace(query.Get("keyword")),
			Page:     page,
			PageSize: pageSize,
			Paginate: paginate,
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListScheduledUsersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListScheduledUsers(&types.ScheduledUsersQuery{
			StartDate: strings.TrimSpace(query.Get("startDate")),
			EndDate:   strings.TrimSpace(query.Get("endDate")),
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListLifecycleRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		logicSvc := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx)
		resp, err := logicSvc.ListRequirements(&types.LifecycleRequirementsQuery{
			Page:                parsePositiveInt(query.Get("page"), 1, 0),
			PageSize:            parsePositiveInt(query.Get("pageSize"), 10, 100),
			Mine:                boolFromQuery(query.Get("mine")),
			AvailableForProject: strings.TrimSpace(query.Get("available_for_project")),
			Title:               strings.TrimSpace(query.Get("title")),
			ProjectID:           strings.TrimSpace(query.Get("projectId")),
			SpaceID:             strings.TrimSpace(query.Get("spaceId")),
			BusinessID:          strings.TrimSpace(query.Get("businessId")),
			ProjectName:         strings.TrimSpace(query.Get("projectName")),
			ProjectDescription:  strings.TrimSpace(query.Get("projectDescription")),
			RequirementType:     strings.TrimSpace(query.Get("requirementType")),
			Status:              strings.TrimSpace(query.Get("status")),
			UserID:              currentLifecycleUserRef(r),
			// 排序 + 过滤（Spec: .ray/docs/contracts/FEAT-r001-requirement-list-sorting.spec.md）
			SortField:     strings.TrimSpace(query.Get("sortField")),
			SortOrder:     strings.TrimSpace(query.Get("sortOrder")),
			Priorities:    logic.ParsePriorities(query.Get("priority")),
			UpdatedAtFrom: logic.ParseTimestamp(query.Get("updatedAtFrom")),
			UpdatedAtTo:   logic.ParseTimestamp(query.Get("updatedAtTo")),
			Scope:         strings.TrimSpace(query.Get("scope")),
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetLifecycleRequirementsSummaryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementSummary(spaceID)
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
func GetRecentRequirementLeadBusinessHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		spaceID := strings.TrimSpace(r.URL.Query().Get("spaceId"))
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRecentRequirementLeadBusiness(spaceID)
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
func GetLifecycleRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid requirement id")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirement(path.ID)
		if err != nil {
			if err.Error() == "requirement not found" {
				writeLifecycleCause(r, w, http.StatusNotFound, err)
				return
			}
			if errors.Is(err, logic.ErrAgentRequirementPermissionDenied) {
				writeLifecycleCause(r, w, http.StatusForbidden, err)
				return
			}
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetLifecycleRequirementDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementDocuments(path.ID)
		if err != nil {
			switch {
			case err.Error() == "requirement not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetLifecycleRequirementArtifactContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.ArtifactID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and artifactId are required")
			return
		}
		record, body, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementArtifactContent(path.ID, path.ArtifactID)
		if err != nil {
			switch err.Error() {
			case "requirement not found", "artifact not found", "task not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case logic.ErrPermDocumentView.Error():
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case "requirement id is required", "artifact id is required":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case "database not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, buildLifecycleArtifactContentResponse(record.ID, record.TaskID, record.FileName, record.Format, record.MimeType, body))
	}
}

func GetLifecycleRequirementArtifactContentByFileNameHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		record, body, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementArtifactContentByFileName(path.ID, r.URL.Query().Get("taskId"), r.URL.Query().Get("fileName"))
		if err != nil {
			switch err.Error() {
			case "requirement not found", "artifact not found", "task not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case "requirement id is required", "task_id is required", "file_name is required":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case "database not configured", "task repository is not configured":
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, buildLifecycleArtifactContentResponse(record.ID, record.TaskID, record.FileName, record.Format, record.MimeType, body))
	}
}

func buildLifecycleArtifactContentResponse(artifactID, taskID, fileName, format, mimeType string, body []byte) lifecycleArtifactContentResponse {
	encoding := "utf-8"
	content := string(body)
	if !isTextArtifact(format, mimeType) || !utf8.Valid(body) {
		encoding = "base64"
		content = base64.StdEncoding.EncodeToString(body)
	}
	return lifecycleArtifactContentResponse{
		ArtifactID: strings.TrimSpace(artifactID),
		TaskID:     strings.TrimSpace(taskID),
		FileName:   strings.TrimSpace(fileName),
		Format:     strings.TrimSpace(format),
		MimeType:   strings.TrimSpace(mimeType),
		SizeBytes:  int64(len(body)),
		Encoding:   encoding,
		Content:    content,
	}
}

func isTextArtifact(format, mimeType string) bool {
	format = strings.ToLower(strings.TrimSpace(format))
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	switch format {
	case "markdown", "html", "json", "text":
		return true
	case "pdf":
		return false
	}
	return strings.HasPrefix(mimeType, "text/") || strings.Contains(mimeType, "json") || strings.Contains(mimeType, "xml")
}

func DeleteLifecycleRequirementDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementDocumentPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.DocumentID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and documentId are required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteRequirementDocument(path.ID, path.DocumentID)
		if err != nil {
			switch {
			case err.Error() == "requirement not found" || err.Error() == "document not found" || err.Error() == "document node not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case errors.Is(err, logic.ErrPermDocumentDelete) || err.Error() == "permission denied" || err.Error() == "document node assignee is required":
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case err.Error() == "requirement id is required" || err.Error() == "document id is required":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func UploadRequirementArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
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
		req := types.UploadArtifactRequest{
			LocalArtifactID: strings.TrimSpace(r.FormValue("local_artifact_id")),
			NodeID:          strings.TrimSpace(r.FormValue("node_id")),
			WorkItemID:      strings.TrimSpace(r.FormValue("work_item_id")),
			ArtifactType:    strings.TrimSpace(r.FormValue("artifact_type")),
			Format:          r.FormValue("format"),
			Title:           r.FormValue("title"),
			WorkDir:         r.FormValue("workdir"),
			InputMaterials:  r.FormValue("input_materials"),
			ArtifactID:      r.FormValue("artifact_id"),
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).UploadRequirementArtifact(path.ID, req, header)
		if err != nil {
			switch err.Error() {
			case "requirement id is required", "file is required", "work_item_id is required", "node_id does not match work item", "file size exceeds 100MB", "unsupported requirement document format", "requirement document must be FINAL", "requirement document does not support artifact overwrite or workdir":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case "requirement not found", "work item not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case "requirement project nexus mapping is required":
				writeLifecycleCause(r, w, http.StatusUnprocessableEntity, err)
			case "node_id is required":
				writeLifecycleCause(r, w, http.StatusUnprocessableEntity, err)
			case logic.ErrPermDocumentUpload.Error(), logic.ErrRequirementCompleted.Error(), logic.ErrRequirementTerminated.Error():
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				if strings.HasPrefix(err.Error(), "unsupported artifact_type:") {
					writeLifecycleCause(r, w, http.StatusBadRequest, err)
					return
				}
				if errors.Is(err, logic.ErrNexusMappingRepoMissing) || errors.Is(err, logic.ErrNexusClientMissing) {
					writeLifecycleCause(r, w, http.StatusServiceUnavailable, err)
					return
				}
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListRequirementArtifactsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListRequirementArtifacts(path.ID, types.ListRequirementArtifactsQuery{
			WorkItemID:   strings.TrimSpace(query.Get("work_item_id")),
			Scope:        strings.TrimSpace(query.Get("scope")),
			ArtifactType: strings.TrimSpace(query.Get("artifact_type")),
		})
		if err != nil {
			switch err.Error() {
			case "requirement not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case logic.ErrPermDocumentView.Error():
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateRequirementArtifactLinkHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.CreateRequirementArtifactLinkRequest
		if err := httpx.ParseJsonBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateRequirementArtifactLink(path.ID, req)
		if err != nil {
			switch err.Error() {
			case "requirement id is required", "work_item_id is required", "node_id is required", "node_id does not match work item", "url is required", "url exceeds 2048 characters", "invalid url", "url scheme must be http or https", "title exceeds 512 characters":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case "requirement not found", "work item not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case logic.ErrPermDocumentUpload.Error():
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case "artifact link creation unavailable":
				writeLifecycleCause(r, w, http.StatusServiceUnavailable, err)
			default:
				if strings.HasPrefix(err.Error(), "lark document recognition") || strings.HasPrefix(err.Error(), "get tenant_access_token:") || strings.HasPrefix(err.Error(), "lark ") {
					writeLifecycleCause(r, w, http.StatusBadGateway, err)
					return
				}
				if strings.HasPrefix(err.Error(), "unsupported artifact_type:") {
					writeLifecycleCause(r, w, http.StatusBadRequest, err)
					return
				}
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func ResolveLarkDocumentTitleHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			URL string `json:"url"`
		}
		if err := httpx.ParseJsonBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		title, err := logic.NewLifecycleAPILogic(r.Context(), svcCtx).ResolveLarkDocumentTitle(req.URL)
		if err != nil {
			if strings.HasPrefix(err.Error(), "url ") || strings.HasPrefix(err.Error(), "invalid url") {
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
				return
			}
			code, message := classifyLarkDocumentRecognitionError(err)
			writeLifecycleErrorWithCode(r, w, http.StatusBadGateway, code, message)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"title": title})
	}
}

const (
	larkDocumentPermissionDenied = "LARK_DOCUMENT_PERMISSION_DENIED"
	larkDocumentNotFound         = "LARK_DOCUMENT_NOT_FOUND"
	larkDocumentTimeout          = "LARK_DOCUMENT_TIMEOUT"
	larkDocumentInvalidLink      = "LARK_DOCUMENT_INVALID_LINK"
)

func classifyLarkDocumentRecognitionError(err error) (string, string) {
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "131006"), strings.Contains(message, "99991672"),
		strings.Contains(message, "permission"), strings.Contains(message, "access denied"),
		strings.Contains(message, "tenant needs read"):
		return larkDocumentPermissionDenied, "lark document permission denied"
	case strings.Contains(message, "timeout"), strings.Contains(message, "deadline exceeded"),
		strings.Contains(message, "etimedout"), strings.Contains(message, "504"):
		return larkDocumentTimeout, "lark document recognition timed out"
	case strings.Contains(message, "2889914"), strings.Contains(message, "2889906"),
		strings.Contains(message, "404"), strings.Contains(message, "not found"),
		strings.Contains(message, "not_found"),
		strings.Contains(message, "does not exist"), strings.Contains(message, "不存在"),
		strings.Contains(message, "已删除"), strings.Contains(message, "deleted"):
		return larkDocumentNotFound, "lark document not found"
	default:
		return larkDocumentInvalidLink, "lark document invalid link"
	}
}

func PatchRequirementArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.ArtifactID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and artifactId are required")
			return
		}
		var req types.PatchArtifactRequest
		if err := httpx.ParseJsonBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchRequirementArtifact(path.ID, path.ArtifactID, req)
		if err != nil {
			if errors.Is(err, logic.ErrPermRequirementDocumentEdit) {
				writeLifecycleCause(r, w, http.StatusForbidden, err)
				return
			}
			switch err.Error() {
			case "requirement id is required", "artifact id is required", "artifact title is required", "patch only supports text formats (markdown/html/text)", "content size exceeds 100MB", "link artifact content is immutable":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case "requirement not found", "artifact not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case "link artifact title update unavailable":
				writeLifecycleCause(r, w, http.StatusServiceUnavailable, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// UpdateRequirementArtifactFinalizationHandler 将 artifact 设为 work-item 终稿（无需请求体）。
// POST /api/requirements/:id/artifacts/:artifactId/finalization
func UpdateRequirementArtifactFinalizationHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.ArtifactID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and artifactId are required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).FinalizeRequirementArtifact(path.ID, path.ArtifactID)
		if err != nil {
			switch err.Error() {
			case "requirement id is required", "artifact id is required", "artifact is not bound to a work item":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case "requirement not found", "artifact not found", "work item not found":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteLifecycleRequirementArtifactHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementArtifactPath
		if err := httpx.ParsePath(r, &path); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid path")
			return
		}
		resp, err := logic.NewTaskArtifactLogic(lifecycleAPIContext(r), svcCtx).DeleteByRequirement(path.ID, path.ArtifactID)
		if err != nil {
			switch {
			case err.Error() == "requirement id is required" || err.Error() == "artifact_id is required":
				writeLifecycleCause(r, w, http.StatusBadRequest, err)
			case err.Error() == "task not found" || err.Error() == "document node not found" || err.Error() == "artifact outside requirement":
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case errors.Is(err, logic.ErrPermArtifactDelete) || errors.Is(err, logic.ErrPermRequirementDocumentDelete) || strings.Contains(err.Error(), "没有权限"):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			default:
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			}
			return
		}
		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func GetLifecycleRequirementCardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementCard(path.ID, path.CardID)
		if err != nil {
			code := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrAgentRequirementPermissionDenied):
				code = http.StatusForbidden
			case err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized":
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetLifecycleRequirementTaskManagementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementTaskManagement(path.ID)
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "requirement not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetLifecycleRequirementNodeSchedulesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementNodeSchedules(path.ID)
		if err != nil {
			status := http.StatusInternalServerError
			switch err.Error() {
			case "id is required":
				status = http.StatusBadRequest
			case "requirement not found":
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

type userBusyDatePath struct {
	UserID string `path:"userId"`
}

func GetUserScheduleBusyDatesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path userBusyDatePath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.UserID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "userId is required")
			return
		}
		startDate := r.URL.Query().Get("startDate")
		endDate := r.URL.Query().Get("endDate")
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetUserScheduleBusyDates(path.UserID, startDate, endDate)
		if err != nil {
			status := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrUserScheduleSpaceDenied):
				status = http.StatusForbidden
			case err.Error() == "startDate and endDate are required",
				err.Error() == "invalid date format, expected YYYY-MM-DD",
				err.Error() == "startDate must be <= endDate":
				status = http.StatusBadRequest
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateLifecycleRequirementTaskHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		var req types.LifecycleCreateRequirementTaskRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateRequirementTask(path.ID, path.CardID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermCardRun) || strings.Contains(err.Error(), "没有权限") {
				code = http.StatusForbidden
			} else if err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		metrics.IncGatewayLaunch(req.LaunchPlatform)
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func GetLifecycleRequirementCardMemberProgressHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetRequirementCardMemberProgress(path.ID, path.CardID)
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CompleteLifecycleRequirementCardOwnPartHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		var req types.LifecycleCompleteOwnPartRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CompleteRequirementCardOwnPart(path.ID, path.CardID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermCardMemberAction) || strings.Contains(err.Error(), "没有权限") {
				code = http.StatusForbidden
			} else if err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CompleteLifecycleRequirementCardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		var req types.LifecycleCompleteCardRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CompleteRequirementCard(path.ID, path.CardID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermCardComplete) || strings.Contains(err.Error(), "没有权限") {
				code = http.StatusForbidden
			} else if err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchLifecycleRequirementCardDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardDocumentPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" || path.DocumentID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id, cardId and documentId are required")
			return
		}
		var req types.LifecyclePatchCardDocumentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchRequirementCardDocumentTitle(path.ID, path.CardID, path.DocumentID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "document not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func UpdateLifecycleRequirementTaskStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleTaskPath
		if err := httpx.ParsePath(r, &path); err != nil || path.TaskID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "taskId is required")
			return
		}
		var req types.LifecycleUpdateTaskStatusRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).UpdateRequirementTaskStatus(path.TaskID, &req)
		if err != nil {
			code := http.StatusInternalServerError
			switch {
			case err.Error() == "task not found":
				code = http.StatusNotFound
			case err.Error() == "status is required" || strings.HasPrefix(err.Error(), "unsupported status:"):
				code = http.StatusBadRequest
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				code = http.StatusForbidden
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateLifecycleRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body bytes.Buffer
		if r.Body != nil {
			r.Body = struct {
				io.Reader
				io.Closer
			}{io.TeeReader(r.Body, &body), r.Body}
		}
		var req types.LifecycleCreateRequirementRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if prepareFeedbackRequirementCreate(w, r, &req, body.Bytes()) {
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).CreateRequirement(&req)
		if err != nil {
			if req.FeedbackID != "" {
				writeFeedbackMutationError(w, r, err)
				return
			}
			status := http.StatusBadRequest
			if errors.Is(err, logic.ErrPermSpaceCreate) || errors.Is(err, competitormonitor.ErrForbidden) {
				status = http.StatusForbidden
			}
			if errors.Is(err, competitormonitor.ErrUnavailable) {
				status = http.StatusServiceUnavailable
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func PatchLifecycleRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.LifecyclePatchRequirementRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchRequirement(path.ID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "requirement not found" {
				code = http.StatusNotFound
				writeLifecycleCause(r, w, code, err)
				return
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PreviewLifecycleRequirementTypeSwitchHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid requirement id")
			return
		}
		target := strings.TrimSpace(r.URL.Query().Get("targetType"))
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PreviewRequirementTypeSwitch(path.ID, target)
		if err != nil {
			writeLifecycleCause(r, w, requirementTypeSwitchErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func SwitchLifecycleRequirementTypeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid requirement id")
			return
		}
		var req types.LifecycleRequirementTypeSwitchRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).SwitchRequirementType(path.ID, &req)
		if err != nil {
			writeLifecycleCause(r, w, requirementTypeSwitchErrorStatus(err), err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func requirementTypeSwitchErrorStatus(err error) int {
	switch {
	case err.Error() == "requirement not found":
		return http.StatusNotFound
	case errors.Is(err, logic.ErrPermRequirementTypeSwitch):
		return http.StatusForbidden
	case errors.Is(err, logic.ErrObjectVersionConflict), errors.Is(err, logic.ErrRequirementTypeSwitchExpired),
		errors.Is(err, logic.ErrRequirementTypeSwitchBusy), errors.Is(err, logic.ErrRequirementTypeSwitchKeyReused):
		return http.StatusConflict
	case errors.Is(err, logic.ErrRequirementTypeSwitchCooling):
		return http.StatusTooManyRequests
	default:
		return http.StatusBadRequest
	}
}

func PatchLifecycleRequirementsBulkHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.LifecyclePatchRequirementsBulkRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchRequirementsBulk(&req)
		if err != nil {
			code := http.StatusBadRequest
			if strings.Contains(err.Error(), "requirement not found") {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func StartLifecycleRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).StartRequirement(path.ID)
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "requirement not found" {
				code = http.StatusNotFound
				writeLifecycleCause(r, w, code, err)
				return
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func TerminateLifecycleRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).TerminateRequirement(path.ID)
		if err != nil {
			code := http.StatusBadRequest
			switch {
			case err.Error() == "requirement not found":
				code = http.StatusNotFound
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				code = http.StatusForbidden
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func DeleteLifecycleRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).DeleteRequirement(path.ID)
		if err != nil {
			code := http.StatusInternalServerError
			switch {
			case errors.Is(err, logic.ErrRequirementDeleteRunning):
				code = http.StatusConflict
			case err.Error() == "requirement not found":
				code = http.StatusNotFound
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				code = http.StatusForbidden
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func PatchLifecycleRequirementCardHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		var req types.LifecyclePatchRequirementCardRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body: "+err.Error())
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).PatchRequirementCard(path.ID, path.CardID, &req)
		if err != nil {
			code := http.StatusBadRequest
			switch {
			case err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized":
				code = http.StatusNotFound
			case strings.HasPrefix(err.Error(), "permission_denied") || strings.Contains(err.Error(), "没有权限"):
				code = http.StatusForbidden
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetMyNodesWeeklyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).GetMyNodesWeekly()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetMyNodeCalendarHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListMyNodeCalendar()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetMyActivityFeedHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListMyActivityFeed(&types.MyActivityFeedQuery{
			Page:      parsePositiveInt(query.Get("page"), 1, 0),
			PageSize:  parsePositiveInt(query.Get("pageSize"), 30, 100),
			Scope:     strings.TrimSpace(query.Get("scope")),
			EventType: strings.TrimSpace(query.Get("eventType")),
			WithNode:  boolFromQuery(query.Get("withNode")),
			Keyword:   strings.TrimSpace(query.Get("keyword")),
			Sort:      strings.TrimSpace(query.Get("sort")),
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListWorkbenchRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListWorkbenchRequirements(&types.WorkbenchRequirementsQuery{
			Page:             parsePositiveInt(query.Get("page"), 1, 0),
			PageSize:         parsePositiveInt(query.Get("pageSize"), 5, 100),
			Mine:             boolFromQuery(query.Get("mine")),
			Title:            strings.TrimSpace(query.Get("title")),
			ProjectID:        strings.TrimSpace(query.Get("projectId")),
			SpaceID:          strings.TrimSpace(query.Get("spaceId")),
			BusinessID:       strings.TrimSpace(query.Get("businessId")),
			Status:           strings.TrimSpace(query.Get("status")),
			CurrentPhaseCode: strings.TrimSpace(query.Get("currentPhaseCode")),
			Priority:         strings.TrimSpace(query.Get("priority")),
			PriorityOrder:    strings.TrimSpace(query.Get("priorityOrder")),
			UserID:           currentLifecycleUserRef(r),
		})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListWorkbenchMyRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListWorkbenchMyRequirements()
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func ListRelatedProjectsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path projectPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "project id is required")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).ListRelatedProjects(path.ID)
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

func RunLifecycleRequirementSkillHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementCardPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" || path.CardID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and cardId are required")
			return
		}
		var req types.LifecycleRunRequirementSkillRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), svcCtx).RunRequirementCardSkill(path.ID, path.CardID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if err.Error() == "requirement not found" || err.Error() == "card not found" || err.Error() == "card not initialized" {
				code = http.StatusNotFound
				writeLifecycleCause(r, w, code, err)
				return
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
