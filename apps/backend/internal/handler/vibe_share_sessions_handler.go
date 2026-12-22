package handler

import (
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/rest/httpx"
	"net/http"
	"strings"
)

type vibeSessionPath struct {
	ID string `path:"id"`
}

func GetVibeShareSessionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeSessionPath
		if httpx.ParsePath(r, &p) != nil || strings.TrimSpace(p.ID) == "" {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		v, e := logic.NewVibeShareLogic(r.Context(), svcCtx).GetSession(p.ID)
		if e != nil {
			vibeShareError(r, w, e)
			return
		}
		writeLifecycleSuccess(r, w, 200, v)
	}
}
func PatchVibeShareSessionOrderHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeSessionPath
		if httpx.ParsePath(r, &p) != nil {
			writeLifecycleError(r, w, 400, "id is required")
			return
		}
		var req types.VibeShareSessionOrderRequest
		if decodeJSONBody(r, &req) != nil {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		e := logic.NewVibeShareLogic(r.Context(), svcCtx).ReplaceSessionOrder(p.ID, req.TopicIDs)
		if e != nil {
			vibeShareError(r, w, e)
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]bool{"ok": true})
	}
}
func PatchVibeShareMeetingVideoHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeSessionPath
		if httpx.ParsePath(r, &p) != nil {
			return
		}
		var req types.VibeShareMeetingVideoRequest
		if decodeJSONBody(r, &req) != nil {
			writeLifecycleError(r, w, 400, "invalid request body")
			return
		}
		e := logic.NewVibeShareLogic(r.Context(), svcCtx).UpsertMeetingVideo(p.ID, req.Name, req.URL)
		if e != nil {
			vibeShareError(r, w, e)
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]bool{"ok": true})
	}
}
func ArchiveVibeShareSessionHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p vibeSessionPath
		if httpx.ParsePath(r, &p) != nil {
			return
		}
		e := logic.NewVibeShareLogic(r.Context(), svcCtx).ArchiveEmptySession(p.ID)
		if e != nil {
			vibeShareError(r, w, e)
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]bool{"ok": true})
	}
}
