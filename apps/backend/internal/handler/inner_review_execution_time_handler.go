package handler

import (
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

type reviewExecutionTimesGetter interface {
	Get(string) (*types.ReviewExecutionTimes, error)
}

func GetInnerReviewExecutionTimesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handleInnerReviewExecutionTimes(w, r, logic.NewInnerReviewExecutionTimeLogic(r.Context(), svcCtx))
	}
}

func getInnerReviewExecutionTimesHandler(getter reviewExecutionTimesGetter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handleInnerReviewExecutionTimes(w, r, getter)
	}
}

func handleInnerReviewExecutionTimes(w http.ResponseWriter, r *http.Request, getter reviewExecutionTimesGetter) {
	var path types.ReviewWorkItemPathRequest
	if err := httpx.ParsePath(r, &path); err != nil || strings.TrimSpace(path.WorkItemID) == "" {
		writeInnerContractError(r, w, http.StatusBadRequest, "work_item_id is required")
		return
	}

	data, err := getter.Get(path.WorkItemID)
	if err != nil {
		status, _, message, _ := logic.ReviewErrorDetails(err)
		writeInnerContractError(r, w, status, message)
		return
	}
	httpx.OkJsonCtx(r.Context(), w, types.GetReviewExecutionTimesResp{
		Code:    http.StatusOK,
		Message: "success",
		Data:    *data,
	})
}
