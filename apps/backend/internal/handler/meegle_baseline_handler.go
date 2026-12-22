package handler

import (
	"errors"
	"net/http"

	"github.com/zeromicro/go-zero/core/logx"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

func GetMeegleBaselineHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		excludeDeliveryOutliers := q.Get("excludeDeliveryOutliers") != "false"
		resp, err := logic.NewMeegleBaselineLogic(r.Context(), svcCtx).GetMeegleBaseline(q.Get("period"), q.Get("from"), q.Get("to"), excludeDeliveryOutliers)
		if err != nil {
			if errors.Is(err, logic.ErrMetricsForbidden) {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
			logx.WithContext(r.Context()).Errorf("Meegle baseline request failed: %v", err)
			writeLifecycleError(r, w, http.StatusInternalServerError, "Meegle 基线服务暂时不可用，请稍后重试")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}

func GetMeegleBaselineDetailsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		excludeDeliveryOutliers := q.Get("excludeDeliveryOutliers") != "false"
		resp, err := logic.NewMeegleBaselineLogic(r.Context(), svcCtx).GetMeegleBaselineDetails(q.Get("segment"), q.Get("from"), q.Get("to"), q.Get("limit"), excludeDeliveryOutliers)
		if err != nil {
			if errors.Is(err, logic.ErrMetricsForbidden) {
				writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
				return
			}
			logx.WithContext(r.Context()).Errorf("Meegle baseline request failed: %v", err)
			writeLifecycleError(r, w, http.StatusInternalServerError, "Meegle 基线服务暂时不可用，请稍后重试")
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, resp)
	}
}
