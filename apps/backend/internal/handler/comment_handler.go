package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// ListCommentsHandler GET /api/requirements/:id/comments
func ListCommentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.RequirementCommentPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingRequirementID, "requirement_id is required")
			return
		}

		var query types.ListCommentsQuery
		if err := httpx.ParseForm(r, &query); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}

		l := logic.NewCommentLogic(r.Context(), svcCtx)
		resp, err := l.ListComments(pathReq.RequirementID, &query)
		if err != nil {
			if logic.IsCommentClientError(err) {
				writeErrorCode(r, w, http.StatusBadRequest, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

// CreateCommentHandler POST /api/requirements/:id/comments
func CreateCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.RequirementCommentPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingRequirementID, "requirement_id is required")
			return
		}

		var req types.CreateCommentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewCommentLogic(r.Context(), svcCtx)
		resp, err := l.CreateComment(pathReq.RequirementID, &req)
		if err != nil {
			if logic.IsCommentClientError(err) {
				status := http.StatusBadRequest
				// T131.2：新的对象级可见性拒绝返回哨兵错误（不是字面量 "forbidden"），
				// 用统一判定，避免权限不足被当成 400/500。
				if logic.IsCommentPermissionError(err) {
					status = http.StatusForbidden
				}
				writeErrorCode(r, w, status, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.WriteJsonCtx(r.Context(), w, http.StatusCreated, resp)
	}
}

// PatchCommentHandler PATCH /api/requirements/:id/comments/:commentId
func PatchCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.CommentPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingResourceID, "requirement_id or comment_id is required")
			return
		}

		var req types.PatchCommentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}

		l := logic.NewCommentLogic(r.Context(), svcCtx)
		resp, err := l.PatchComment(pathReq.RequirementID, pathReq.CommentID, &req)
		if err != nil {
			if logic.IsCommentClientError(err) {
				status := http.StatusBadRequest
				// T131.2：新的对象级可见性拒绝返回哨兵错误（不是字面量 "forbidden"），
				// 用统一判定，避免权限不足被当成 400/500。
				if logic.IsCommentPermissionError(err) {
					status = http.StatusForbidden
				}
				writeErrorCode(r, w, status, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		httpx.OkJsonCtx(r.Context(), w, resp)
	}
}

// DeleteCommentHandler DELETE /api/requirements/:id/comments/:commentId
func DeleteCommentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.CommentPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingResourceID, "requirement_id or comment_id is required")
			return
		}

		l := logic.NewCommentLogic(r.Context(), svcCtx)
		err := l.DeleteComment(pathReq.CommentID)
		if err != nil {
			if logic.IsCommentClientError(err) {
				status := http.StatusBadRequest
				// T131.2：新的对象级可见性拒绝返回哨兵错误（不是字面量 "forbidden"），
				// 用统一判定，避免权限不足被当成 400/500。
				if logic.IsCommentPermissionError(err) {
					status = http.StatusForbidden
				}
				writeErrorCode(r, w, status, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}

		writeLifecycleSuccess(r, w, http.StatusOK, nil)
	}
}

// ListCommentsV2Handler GET /api/comments
func ListCommentsV2Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var query types.ListCommentsQuery
		if err := httpx.ParseForm(r, &query); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidQueryParameters, "invalid query parameters")
			return
		}
		l := logic.NewCommentLogic(r.Context(), svcCtx)
		resp, err := l.ListCommentsByEntity(&query)
		if err != nil {
			// T131.2：对象级可见性拒绝要回 403，不能和参数错一起落 400、更不能落 500。
			if logic.IsCommentPermissionError(err) {
				writeErrorCode(r, w, http.StatusForbidden, "forbidden", err.Error())
				return
			}
			if logic.IsCommentClientError(err) {
				writeErrorCode(r, w, http.StatusBadRequest, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, toGeneralCommentsResponse(resp))
	}
}

// CreateCommentV2Handler POST /api/comments
func CreateCommentV2Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.CreateCommentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		l := logic.NewCommentLogic(r.Context(), svcCtx)
		resp, err := l.CreateCommentByEntity(&req)
		if err != nil {
			if logic.IsCommentClientError(err) {
				status := http.StatusBadRequest
				// T131.2：新的对象级可见性拒绝返回哨兵错误（不是字面量 "forbidden"），
				// 用统一判定，避免权限不足被当成 400/500。
				if logic.IsCommentPermissionError(err) {
					status = http.StatusForbidden
				}
				writeErrorCode(r, w, status, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, toGeneralComment(resp))
	}
}

// PatchCommentV2Handler PATCH /api/comments/:commentId
func PatchCommentV2Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.GenericCommentPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingResourceID, "comment_id is required")
			return
		}
		var req types.PatchCommentRequest
		if err := decodeJSONBody(r, &req); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeInvalidJSONBody, "invalid json body")
			return
		}
		l := logic.NewCommentLogic(r.Context(), svcCtx)
		resp, err := l.PatchCommentByID(pathReq.CommentID, &req)
		if err != nil {
			if logic.IsCommentClientError(err) {
				status := http.StatusBadRequest
				// T131.2：新的对象级可见性拒绝返回哨兵错误（不是字面量 "forbidden"），
				// 用统一判定，避免权限不足被当成 400/500。
				if logic.IsCommentPermissionError(err) {
					status = http.StatusForbidden
				}
				writeErrorCode(r, w, status, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, toGeneralComment(resp))
	}
}

// DeleteCommentV2Handler DELETE /api/comments/:commentId
func DeleteCommentV2Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var pathReq types.GenericCommentPathRequest
		if err := httpx.ParsePath(r, &pathReq); err != nil {
			writeErrorCode(r, w, http.StatusBadRequest, errorCodeMissingResourceID, "comment_id is required")
			return
		}
		l := logic.NewCommentLogic(r.Context(), svcCtx)
		err := l.DeleteComment(pathReq.CommentID)
		if err != nil {
			if logic.IsCommentClientError(err) {
				status := http.StatusBadRequest
				// T131.2：新的对象级可见性拒绝返回哨兵错误（不是字面量 "forbidden"），
				// 用统一判定，避免权限不足被当成 400/500。
				if logic.IsCommentPermissionError(err) {
					status = http.StatusForbidden
				}
				writeErrorCode(r, w, status, classifyCommentErrorCode(err), err.Error())
				return
			}
			writeError(r, w, http.StatusInternalServerError, "internal server error")
			return
		}
		httpx.OkJsonCtx(r.Context(), w, map[string]bool{"deleted": true})
	}
}

func classifyCommentErrorCode(err error) string {
	msg := err.Error()
	switch {
	case msg == "content must not be blank" ||
		msg == "invalid parentId format" ||
		msg == "parent comment not found" ||
		msg == "parent comment does not belong to this requirement" ||
		msg == "parent comment entity mismatch" ||
		strings.HasPrefix(msg, "entityType must be") ||
		msg == "entityId is required for top-level comment" ||
		msg == "cannot reply to a non-top-level comment":
		return errorCodeInvalidRequest
	case msg == "comment not found":
		return errorCodeMissingResourceID
	case msg == "requirement not found":
		return errorCodeRequirementNotFound
	case msg == "forbidden" ||
		msg == "current user cannot access this requirement" ||
		msg == "current user cannot access this bug" ||
		msg == "current user cannot access this project":
		return "forbidden"
	case msg == "bug not found" || msg == "project not found":
		return errorCodeMissingResourceID
	case msg == "entityType is required" || msg == "entityId is required" ||
		strings.HasPrefix(msg, "comments on entityType "):
		return errorCodeInvalidRequest
	default:
		return errorCodeInternalServerError
	}
}

func toGeneralCommentsResponse(resp *types.CommentsResponse) *types.GeneralCommentsResponse {
	if resp == nil {
		return &types.GeneralCommentsResponse{
			List:     []types.GeneralComment{},
			Total:    0,
			Page:     1,
			PageSize: types.CommentDefaultPageSize,
		}
	}
	items := make([]types.GeneralComment, 0, len(resp.List))
	for _, item := range resp.List {
		comment := item
		items = append(items, toGeneralComment(&comment))
	}
	return &types.GeneralCommentsResponse{
		List:     items,
		Total:    resp.Total,
		Page:     resp.Page,
		PageSize: resp.PageSize,
	}
}

func toGeneralComment(comment *types.Comment) types.GeneralComment {
	if comment == nil {
		return types.GeneralComment{}
	}
	return types.GeneralComment{
		ID:             comment.ID,
		EntityId:       comment.RequirementID,
		EntityType:     comment.EntityType,
		ParentID:       comment.ParentID,
		Content:        comment.Content,
		Author:         comment.Author,
		MentionedUsers: comment.MentionedUsers,
		ReplyCount:     comment.ReplyCount,
		CreatedAt:      comment.CreatedAt,
		UpdatedAt:      comment.UpdatedAt,
	}
}
