package handler

import (
	"errors"
	"mime"
	"net/http"
	"strconv"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func ListActivityTimelineHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var query types.ActivityTimelineQuery
		if err := httpx.ParseForm(r, &query); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}
		resp, err := logic.NewActivityLogic(r.Context(), svcCtx).ListTimeline(&query)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func CreateActivityCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateActivityCommentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		item, err := logic.NewActivityLogic(r.Context(), svcCtx).CreateComment(&req)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, types.CreateActivityCommentResponse{Item: *item})
	}
}

func CreateActivityTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateActivityTopicRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		item, err := logic.NewActivityLogic(r.Context(), svcCtx).CreateTopic(&req)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, types.CreateActivityTopicResponse{Item: *item})
	}
}

func CreateActivityReplyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityItemPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "parentItemType and itemId are required")
			return
		}
		var req types.CreateActivityReplyRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		reply, err := logic.NewActivityLogic(r.Context(), svcCtx).CreateReply(path.ParentItemType, path.ItemID, &req)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, types.CreateActivityReplyResponse{Reply: *reply})
	}
}

func SyncActivityCollabCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityItemPathRequest
		var body types.ActivityCollabSyncRequest
		if httpx.ParsePath(r, &path) != nil || httpx.ParseJsonBody(r, &body) != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "invalid sync request")
			return
		}
		status, err := logic.NewActivityLogic(r.Context(), svcCtx).SyncCollabComment(path.ParentItemType, path.ItemID, body)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, status)
	}
}

func ListActivityRepliesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityItemPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "parentItemType and itemId are required")
			return
		}
		var query types.ActivityRepliesQuery
		if err := httpx.ParseForm(r, &query); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}
		resp, err := logic.NewActivityLogic(r.Context(), svcCtx).ListReplies(path.ParentItemType, path.ItemID, &query)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetActivityAttachmentDownloadURLHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityAttachmentPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "attachmentId is required")
			return
		}
		downloadURL, err := logic.NewActivityLogic(r.Context(), svcCtx).GetAttachmentDownload(path.AttachmentID)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.ActivityAttachmentURLResponse{URL: downloadURL})
	}
}

func GetActivityStorageObjectStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityStorageObjectPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "storageObjectId is required")
			return
		}
		resp, err := logic.NewActivityLogic(r.Context(), svcCtx).GetOwnedStorageObjectStatus(path.StorageObjectID)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

// GetActivityAttachmentContentHandler streams attachment bytes through the API
// origin so the browser can read them without hitting object-storage CORS.
func GetActivityAttachmentContentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityAttachmentPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "attachmentId is required")
			return
		}
		content, err := logic.NewActivityLogic(r.Context(), svcCtx).GetAttachmentContent(path.AttachmentID)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		w.Header().Set("Content-Type", content.ContentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(content.Body)))
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": content.FileName}))
		w.Header().Set("X-Attachment-Id", content.ID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=60")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content.Body)
	}
}

func PatchActivityCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityCommentPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "commentId is required")
			return
		}
		var req types.UpdateActivityCommentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		item, err := logic.NewActivityLogic(r.Context(), svcCtx).PatchComment(path.CommentID, &req)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.CreateActivityCommentResponse{Item: *item})
	}
}

func PatchActivityTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityTopicPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "topicId is required")
			return
		}
		var req types.UpdateActivityTopicRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		item, err := logic.NewActivityLogic(r.Context(), svcCtx).PatchTopic(path.TopicID, &req)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.CreateActivityTopicResponse{Item: *item})
	}
}

func PatchActivityReplyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityReplyPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "replyId is required")
			return
		}
		var req types.UpdateActivityReplyRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		reply, err := logic.NewActivityLogic(r.Context(), svcCtx).PatchReply(path.ReplyID, &req)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.CreateActivityReplyResponse{Reply: *reply})
	}
}

func DeleteActivityCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityCommentPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "commentId is required")
			return
		}
		// 回一个带宿主的响应体（原先是 204 空响应）：event-consumer 的 activity
		// payload builder 从这里取 objectType / objectId，没有它，
		// activity.comment.deleted 事件的宿主为空，webhook 扇出判不出该推给谁。
		// 前端不读这个返回值（删除后用本地已有的引用失效缓存），改动对它无影响。
		ref, err := logic.NewActivityLogic(r.Context(), svcCtx).DeleteComment(path.CommentID)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.DeleteActivityItemResponse{Item: ref})
	}
}

func DeleteActivityTopicHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityTopicPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "topicId is required")
			return
		}
		if err := logic.NewActivityLogic(r.Context(), svcCtx).DeleteTopic(path.TopicID); err != nil {
			writeActivityError(r, w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func DeleteActivityReplyHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ActivityReplyPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, "replyId is required")
			return
		}
		ref, err := logic.NewActivityLogic(r.Context(), svcCtx).DeleteReply(path.ReplyID)
		if err != nil {
			writeActivityError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, types.DeleteActivityItemResponse{Item: ref})
	}
}

func writeActivityError(r *http.Request, w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, logic.ErrFeedbackAuthenticationRequired):
		writeErrorCode(r, w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, logic.ErrActivityInvalidRequest):
		writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidRequest, err.Error())
	case errors.Is(err, logic.ErrActivityForbidden), errors.Is(err, logic.ErrPermAuditLogAdmin):
		writeErrorCode(r, w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, logic.ErrActivityNotFound):
		writeErrorCode(r, w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, logic.ErrActivityCollabTargetsChanged):
		writeErrorCode(r, w, http.StatusConflict, "collab_sync_targets_changed", err.Error())
	case errors.Is(err, logic.ErrActivityCollabUnavailable):
		writeErrorCode(r, w, http.StatusServiceUnavailable, "collab_sync_unavailable", err.Error())
	case errors.Is(err, logic.ErrActivityConflict):
		writeErrorCode(r, w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, logic.ErrActivityValidation):
		writeErrorCode(r, w, http.StatusUnprocessableEntity, "validation_error", err.Error())
	case errors.Is(err, logic.ErrActivityStoreNotConfigured):
		writeErrorCode(r, w, http.StatusServiceUnavailable, errorCodeDatabaseNotConfigured, err.Error())
	default:
		logx.WithContext(r.Context()).Errorf("activity handler internal error: %v", err)
		writeError(r, w, http.StatusInternalServerError, "internal server error")
	}
}
