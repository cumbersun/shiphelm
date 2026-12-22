package handler

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

// ListAttachmentsHandler 查询附件列表
func ListAttachmentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		pageSize, _ := strconv.Atoi(q.Get("pageSize"))
		if q.Get("entityType") == "feedback" {
			for _, key := range []string{"page", "pageSize"} {
				if raw := q.Get(key); raw != "" {
					if _, err := strconv.Atoi(raw); err != nil {
						writeFeedbackAttachmentError(r, w, logic.ErrFeedbackAttachmentQuery)
						return
					}
				}
			}
			resp, err := logic.ListFeedbackAttachments(r.Context(), svcCtx, q.Get("entityId"), q.Get("moduleKey"), page, pageSize)
			if err != nil {
				writeFeedbackAttachmentError(r, w, err)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			writeLifecycleSuccess(r, w, http.StatusOK, resp)
			return
		}

		req := &types.AttachmentsQuery{
			EntityType: q.Get("entityType"),
			EntityId:   q.Get("entityId"),
			Page:       page,
			PageSize:   pageSize,
		}

		logic := logic.NewAttachmentLogic(r.Context(), svcCtx)
		resp, err := logic.List(req)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// CreateAttachmentHandler 创建附件
func CreateAttachmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateAttachmentReq
		var originalBody bytes.Buffer
		r.Body = io.NopCloser(io.TeeReader(r.Body, &originalBody))
		if err := decodeJSONBody(r, &req); err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid json body")
			return
		}
		if req.EntityType == "feedback" {
			r.Body = io.NopCloser(bytes.NewReader(originalBody.Bytes()))
			writeFeedbackAttachmentMutation(svcCtx, w, r, "")
			return
		}

		attachmentLogic := logic.NewAttachmentLogic(r.Context(), svcCtx)
		resp, err := attachmentLogic.Create(&req)
		if err != nil {
			if errors.Is(err, logic.ErrFeedbackAttachmentWriteUnavailable) {
				writeFeedbackAttachmentError(r, w, err)
				return
			}
			code := http.StatusBadRequest
			switch {
			case err.Error() == "entity not found":
				code = http.StatusNotFound
			default:
				code = http.StatusInternalServerError
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, resp)
	}
}

// DeleteAttachmentHandler 删除附件
func DeleteAttachmentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			ID string `path:"id"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || path.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}
		if svcCtx != nil && svcCtx.AttachmentsModel != nil {
			if item, err := svcCtx.AttachmentsModel.FindOne(r.Context(), path.ID); err == nil && item.EntityType == "feedback" {
				writeFeedbackAttachmentMutation(svcCtx, w, r, path.ID)
				return
			}
		}

		attachmentLogic := logic.NewAttachmentLogic(r.Context(), svcCtx)
		if err := attachmentLogic.Delete(path.ID); err != nil {
			if errors.Is(err, logic.ErrFeedbackAttachmentWriteUnavailable) {
				writeFeedbackAttachmentError(r, w, err)
				return
			}
			code := http.StatusInternalServerError
			if err.Error() == "attachment not found" {
				code = http.StatusNotFound
			}
			writeLifecycleCause(r, w, code, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"status": "deleted"})
	}
}

func writeFeedbackAttachmentMutation(service *svc.ServiceContext, w http.ResponseWriter, r *http.Request, id string) {
	var request logic.FeedbackAttachmentWriteRequest
	key, fingerprint, ok := readFeedbackWriteRequest(w, r, &request)
	if !ok {
		return
	}
	result, err := logic.WriteFeedbackAttachment(r.Context(), service, id, key, fingerprint, request)
	if err != nil {
		writeFeedbackMutationError(w, r, err)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	writeLifecycleSuccess(r, w, status, result)
}

// GetAttachmentContentHandler 返回 MD/HTML/CSV/TXT 附件的原始文本，供前端复用任务
// 执行页的文档预览组件。图片、视频和其他文档仍走原有资源地址。
func GetAttachmentContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq struct {
			ID string `path:"id"`
		}
		if err := httpx.ParsePath(r, &pathReq); err != nil || pathReq.ID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "id is required")
			return
		}

		content, err := logic.NewAttachmentLogic(r.Context(), svcCtx).GetContentWithSubmission(pathReq.ID, r.URL.Query().Get("submissionId"))
		if err != nil {
			switch {
			case errors.Is(err, logic.ErrFeedbackAuthenticationRequired), errors.Is(err, logic.ErrFeedbackReadDenied), errors.Is(err, logic.ErrFeedbackAttachmentQuery):
				writeFeedbackAttachmentError(r, w, err)
			case errors.Is(err, logic.ErrAttachmentNotFound):
				writeLifecycleCause(r, w, http.StatusNotFound, err)
			case errors.Is(err, logic.ErrAttachmentPreviewUnsupported):
				writeLifecycleCause(r, w, http.StatusUnsupportedMediaType, err)
			case errors.Is(err, logic.ErrAttachmentSourceNotAllowed):
				writeLifecycleCause(r, w, http.StatusForbidden, err)
			case errors.Is(err, logic.ErrAttachmentStorageUnavailable):
				writeLifecycleCause(r, w, http.StatusServiceUnavailable, err)
			case errors.Is(err, logic.ErrAttachmentPreviewTooLarge):
				writeLifecycleCause(r, w, http.StatusRequestEntityTooLarge, err)
			default:
				logx.WithContext(r.Context()).Errorf("[attachment/content] id=%s err=%v", pathReq.ID, err)
				writeLifecycleError(r, w, http.StatusBadGateway, "failed to load attachment content")
			}
			return
		}

		w.Header().Set("Content-Type", content.MimeType)
		w.Header().Set("Content-Length", strconv.Itoa(len(content.Body)))
		disposition := "inline"
		switch strings.Split(content.MimeType, ";")[0] {
		case "text/csv", "text/plain", "text/markdown":
			disposition = "attachment"
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": content.FileName}))
		w.Header().Set("X-Attachment-Id", content.ID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=300")
		if content.Restricted {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content.Body)
	}
}

func GetAttachmentDownloadURLHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq struct {
			ID string `path:"id"`
		}
		if err := httpx.ParsePath(r, &pathReq); err != nil || pathReq.ID == "" {
			writeFeedbackAttachmentError(r, w, logic.ErrFeedbackAttachmentQuery)
			return
		}
		result, err := logic.GetFeedbackAttachmentDownloadURL(r.Context(), svcCtx, pathReq.ID, r.URL.Query().Get("submissionId"))
		if err != nil {
			writeFeedbackAttachmentError(r, w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		writeLifecycleSuccess(r, w, http.StatusOK, result)
	}
}

func writeFeedbackAttachmentError(r *http.Request, w http.ResponseWriter, err error) {
	status, message := http.StatusInternalServerError, "failed to read feedback attachment"
	switch {
	case errors.Is(err, logic.ErrFeedbackAuthenticationRequired):
		status, message = http.StatusUnauthorized, "authentication required"
	case errors.Is(err, logic.ErrFeedbackReadDenied):
		status, message = http.StatusForbidden, "permission denied"
	case errors.Is(err, logic.ErrFeedbackAttachmentQuery), errors.Is(err, logic.ErrFeedbackResourceRequired):
		status, message = http.StatusBadRequest, "invalid feedback attachment request"
	case errors.Is(err, logic.ErrAttachmentNotFound):
		status, message = http.StatusNotFound, "attachment not found"
	case errors.Is(err, logic.ErrAttachmentStorageUnavailable):
		status, message = http.StatusServiceUnavailable, "attachment storage unavailable"
	case errors.Is(err, logic.ErrFeedbackAttachmentWriteUnavailable):
		status, message = http.StatusNotImplemented, "feedback attachment writes are not available"
	}
	writeLifecycleError(r, w, status, message)
}
