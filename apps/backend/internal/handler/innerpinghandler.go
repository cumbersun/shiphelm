package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func InnerPingHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := logic.NewInnerPingLogic(r.Context(), svcCtx)
		data, err := l.InnerPing()
		if err != nil {
			writeInnerContractError(r, w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OkJsonCtx(r.Context(), w, types.InnerPingResp{
			Code:    http.StatusOK,
			Message: "success",
			Data:    *data,
		})
		logx.Infof("inner ping handled")
	}
}
