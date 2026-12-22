package handler

import (
	"context"
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type executionArtifactService interface {
	Sync(context.Context, string, string, []localconversation.ArtifactEvidence) error
	List(context.Context, string, string, string, string, string, int, int) ([]localconversation.ArtifactAssociation, error)
	Runs(context.Context, string, string, int, int) ([]localconversation.Run, error)
}

func ExecutionArtifactsHandler(service executionArtifactService, action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if userID == "" {
			writeExecutionError(r, w, 401, "unauthorized", "authentication required")
			return
		}
		workItemID := param(r, "work_item_id")
		if uuid.Validate(workItemID) != nil {
			writeExecutionError(r, w, 400, "invalid_payload", "invalid work item")
			return
		}
		page, size := pageArgs(r, 100)
		var data any
		var err error
		switch action {
		case "remove":
			id := param(r, "artifact_id")
			if uuid.Validate(id) != nil {
				writeExecutionError(r, w, 400, "invalid_payload", "invalid artifact")
				return
			}
			remover, ok := service.(interface {
				Remove(context.Context, string, string, string) error
			})
			if !ok {
				writeExecutionError(r, w, 503, "unavailable", "artifact removal unavailable")
				return
			}
			err = remover.Remove(r.Context(), userID, workItemID, id)
			data = map[string]bool{"removed": err == nil}

		case "sync":
			var input struct {
				Items []localconversation.ArtifactEvidence `json:"items"`
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			if decodeBody(r, &input) != nil || len(input.Items) > 100 {
				writeExecutionError(r, w, 400, "invalid_payload", "invalid artifacts")
				return
			}
			err = service.Sync(r.Context(), userID, workItemID, input.Items)
			data = map[string]any{"synced": len(input.Items)}
		case "runs":
			var rows []localconversation.Run
			rows, err = service.Runs(r.Context(), userID, workItemID, (page-1)*size, size)
			data = map[string]any{"items": rows, "page": page, "page_size": size}
		default:
			var rows []localconversation.ArtifactAssociation
			q := r.URL.Query()
			rows, err = service.List(r.Context(), userID, workItemID, q.Get("conversation_id"), q.Get("status"), q.Get("directory"), (page-1)*size, size)
			data = map[string]any{"items": rows, "page": page, "page_size": size}
		}
		if err != nil {
			code, status := "internal_error", 500
			if errors.Is(err, localconversation.ErrArtifactEvidence) {
				code, status = "invalid_artifact_evidence", 400
			}
			if errors.Is(err, localconversation.ErrArtifactNotFound) {
				code, status = "artifact_not_found", 404
			}
			writeExecutionError(r, w, status, code, "产物关联读取或保存失败，请重试")
			return
		}
		httpx.OkJsonCtx(r.Context(), w, executionResponse{Code: 200, Message: "success", Data: data})
	}
}
