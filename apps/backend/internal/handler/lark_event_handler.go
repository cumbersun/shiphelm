package handler

import (
	"io"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

// LarkEventHandler POST /internal/v1/lark/events
// 飞书事件入口：url_verification + drive.file.edit_v1。免登录，鉴权靠 Verification Token / Encrypt Key。
func LarkEventHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeLarkCallbackJSON(w, http.StatusBadRequest, map[string]string{"msg": "invalid body"})
			return
		}
		out := logic.NewLarkEventLogic(r.Context(), svcCtx).Handle(
			raw,
			r.Header.Get("X-Lark-Request-Timestamp"),
			r.Header.Get("X-Lark-Request-Nonce"),
			r.Header.Get("X-Lark-Signature"),
		)
		writeLarkCallbackJSON(w, out.Status, out.Body)
	}
}
