package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type bugPath struct {
	ID string `path:"id"`
}

// CreateBugHandler 创建 Bug
func CreateBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateBugReq
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		bugLogic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := bugLogic.Create(&req, true, false)
		if err != nil {
			code := http.StatusBadRequest
			switch {
			case errors.Is(err, logic.ErrPermSpaceCreate):
				code = http.StatusForbidden
			case strings.Contains(err.Error(), "not found"):
				code = http.StatusNotFound
			case strings.Contains(err.Error(), "required"):
				code = http.StatusBadRequest
			default:
				code = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// GetBugHandler 获取 Bug 详情
func GetBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := logic.Get(path.ID)
		if err != nil {
			code := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// ListBugsHandler Bug 列表
func ListBugsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		pageSize, _ := strconv.Atoi(q.Get("pageSize"))
		mine, _ := strconv.ParseBool(q.Get("mine"))
		updatedAtFrom, _ := strconv.ParseInt(q.Get("updatedAtFrom"), 10, 64)
		updatedAtTo, _ := strconv.ParseInt(q.Get("updatedAtTo"), 10, 64)

		req := &types.BugsQuery{
			Page:              page,
			PageSize:          pageSize,
			SpaceId:           q.Get("spaceId"),
			ProjectId:         q.Get("projectId"),
			RequirementId:     q.Get("requirementId"),
			Status:            q.Get("status"),
			NotInStatus:       q.Get("noInStatus"),
			Severity:          q.Get("severity"),
			BugType:           q.Get("bugType"),
			ClientType:        q.Get("clientType"),
			DiscoveryMethod:   q.Get("discoveryMethod"),
			DiscoveryPhase:    q.Get("discoveryPhase"),
			PrimaryBusinessId: q.Get("primaryBusinessId"),
			AssigneeId:        q.Get("assigneeId"),
			DiscovererId:      q.Get("discovererId"),
			Keyword:           q.Get("keyword"),
			Note:              q.Get("note"),
			SortBy:            q.Get("sortBy"),
			SortOrder:         q.Get("sortOrder"),
			Mine:              mine,
			UpdatedAtFrom:     updatedAtFrom,
			UpdatedAtTo:       updatedAtTo,
		}

		bugLogic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := bugLogic.List(req)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, logic.ErrPermSpaceRead) {
				status = http.StatusForbidden
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetBugSummaryHandler Bug 统计
func GetBugSummaryHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mine, _ := strconv.ParseBool(q.Get("mine"))

		req := &types.BugSummaryReq{
			ProjectId:         q.Get("projectId"),
			RequirementId:     q.Get("requirementId"),
			Status:            q.Get("status"),
			Severity:          q.Get("severity"),
			BugType:           q.Get("bugType"),
			ClientType:        q.Get("clientType"),
			DiscoveryMethod:   q.Get("discoveryMethod"),
			DiscoveryPhase:    q.Get("discoveryPhase"),
			PrimaryBusinessId: q.Get("primaryBusinessId"),
			AssigneeId:        q.Get("assigneeId"),
			DiscovererId:      q.Get("discovererId"),
			Keyword:           q.Get("keyword"),
			Mine:              mine,
			SpaceId:           q.Get("spaceId"),
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := logic.Summary(req)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// UpdateBugHandler 更新 Bug
func UpdateBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		var req types.UpdateBugReq
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := logic.Update(path.ID, &req)
		if err != nil {
			code := http.StatusBadRequest
			if strings.Contains(err.Error(), "not found") {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// UpdateBugStatusHandler 更新 Bug 状态
func UpdateBugStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		var req types.UpdateBugStatusReq
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := logic.UpdateStatus(path.ID, &req)
		if err != nil {
			code := http.StatusBadRequest
			switch {
			case strings.Contains(err.Error(), "not found"):
				code = http.StatusNotFound
			case strings.Contains(err.Error(), "invalid status transition"):
				code = http.StatusBadRequest
			default:
				code = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// DeleteBugHandler 删除 Bug
func DeleteBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		if err := logic.Delete(path.ID); err != nil {
			code := http.StatusInternalServerError
			if strings.Contains(err.Error(), "not found") {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

// ListRequirementBugsHandler 查询需求关联的 Bug
func ListRequirementBugsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path lifecycleRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := logic.ListRequirementBugs(path.ID)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// RemindBugHandler 叮人/催人
func RemindBugHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		var req types.RemindBugReq
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}

		logic := logic.NewBugLogic(r.Context(), svcCtx)
		resp, err := logic.RemindBug(path.ID, &req)
		if err != nil {
			code := http.StatusBadRequest
			switch {
			case strings.Contains(err.Error(), "not found"):
				code = http.StatusNotFound
			case strings.Contains(err.Error(), "no assignee"):
				code = http.StatusBadRequest
			case strings.Contains(err.Error(), "remind yourself"):
				code = http.StatusBadRequest
			default:
				code = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

type bugDocumentPath struct {
	ID         string `path:"id"`
	DocumentID string `path:"documentId"`
}

func ListBugDocumentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		resp, err := logic.NewBugLogic(r.Context(), svcCtx).ListBugDocuments(path.ID)
		if err != nil {
			writeBugDocumentError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func UploadBugDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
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
		resp, err := logic.NewBugLogic(r.Context(), svcCtx).UploadBugDocument(path.ID, r.FormValue("title"), r.FormValue("format"), header)
		if err != nil {
			writeBugDocumentError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateBugDocumentLinkHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		var req types.CreateBugDocumentLinkRequest
		if err := httpx.ParseJsonBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		resp, err := logic.NewBugLogic(r.Context(), svcCtx).CreateBugDocumentLink(path.ID, req)
		if err != nil {
			writeBugDocumentError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

func GetBugDocumentContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugDocumentPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.DocumentID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and documentId are required")
			return
		}
		doc, body, err := logic.NewBugLogic(r.Context(), svcCtx).GetBugDocumentContent(path.ID, path.DocumentID)
		if err != nil {
			writeBugDocumentError(r, w, err)
			return
		}
		contentType := strings.TrimSpace(doc.MimeType)
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}
}

func DeleteBugDocumentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path bugDocumentPath
		if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.ID) == "" || strings.TrimSpace(path.DocumentID) == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id and documentId are required")
			return
		}
		resp, err := logic.NewBugLogic(r.Context(), svcCtx).DeleteBugDocument(path.ID, path.DocumentID)
		if err != nil {
			writeBugDocumentError(r, w, err)
			return
		}
		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

func writeBugDocumentError(r *http.Request, w http.ResponseWriter, err error) {
	message := err.Error()
	switch {
	case message == "bug id is required",
		message == "document id is required",
		message == "file is required",
		message == "url is required",
		message == "invalid url",
		message == "url scheme must be http or https",
		message == "url exceeds 2048 characters",
		message == "title exceeds 512 characters",
		message == "document is not a file",
		strings.HasPrefix(message, "file size exceeds"):
		writeLifecycleError(r, w, http.StatusBadRequest, message)
	case message == "bug not found", message == "document outside bug", message == "document not found", strings.Contains(message, "not found"):
		writeLifecycleError(r, w, http.StatusNotFound, message)
	default:
		writeLifecycleError(r, w, http.StatusInternalServerError, message)
	}
}
