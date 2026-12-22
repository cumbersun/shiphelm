package handler

import (
	"errors"
	cm "gateai_aicp/apps/backend/internal/competitormonitor"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
)

func GetCompetitorMonitorRequirementPrefillHandler(sc *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			DeliveryID string `path:"delivery_id"`
			ItemID     string `path:"item_id"`
		}
		if e := httpx.ParsePath(r, &path); e != nil {
			writeLifecycleError(r, w, 400, "invalid source")
			return
		}
		if _, e := logic.GetUserIDFromCtx(r.Context()); e != nil {
			writeLifecycleError(r, w, 401, "authentication required")
			return
		}
		p, e := logic.NewLifecycleAPILogic(lifecycleAPIContext(r), sc).CompetitorMonitorRequirementPrefill(cm.RequirementReference{DeliveryID: path.DeliveryID, ItemID: path.ItemID})
		if e != nil {
			status := 503
			if errors.Is(e, cm.ErrForbidden) || errors.Is(e, logic.ErrPermSpaceCreate) {
				status = 403
			}
			writeLifecycleError(r, w, status, "监控来源不可用或无权访问")
			return
		}
		writeLifecycleSuccess(r, w, 200, p)
	}
}
