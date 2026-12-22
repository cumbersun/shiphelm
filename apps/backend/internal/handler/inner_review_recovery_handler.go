package handler

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
	"go.opentelemetry.io/otel/trace"
)

// Inner network boundary only; intentionally no user session/admin middleware.
func RecoverInnerInformationReviewHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return innerInformationRecoveryHandler(func(ctx context.Context, id string) (*review.InformationRecoveryResult, error) {
		return logic.RecoverInformationReview(ctx, svcCtx, id)
	})
}

func innerInformationRecoveryHandler(recover func(context.Context, string) (*review.InformationRecoveryResult, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path types.ReviewWorkItemPathRequest
		if err := httpx.ParsePath(r, &path); err != nil {
			writeReviewValidationError(r, w, "缺少审查任务 ID")
			return
		}
		id := strings.TrimSpace(path.WorkItemID)
		if _, err := uuid.Parse(id); err != nil {
			writeReviewValidationError(r, w, "审查任务 ID 必须为 UUID")
			return
		}
		// Match lifecyclehttp's response rid, including the no-span fallback.
		rid := strings.TrimSpace(r.Header.Get("X-Trace-ID"))
		if span := trace.SpanContextFromContext(r.Context()); span.IsValid() {
			rid = span.TraceID().String()
		}
		ctx := logx.ContextWithFields(r.Context(), logx.Field("rid", rid))
		data, err := recover(ctx, id)
		writeReviewResult(r, w, http.StatusOK, data, err)
	}
}
