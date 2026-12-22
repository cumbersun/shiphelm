package handler

import (
	"encoding/json"
	"io"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

// LarkCallbackHandler POST /internal/v1/lark/callbacks
// 飞书开放平台回调入口：url_verification + url.preview.get。免登录，鉴权靠 Verification Token / Encrypt Key。
func LarkCallbackHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeLarkCallbackJSON(w, http.StatusBadRequest, map[string]string{"msg": "invalid body"})
			return
		}
		out := logic.NewLarkCallbackLogic(r.Context(), svcCtx).Handle(
			raw,
			r.Header.Get("X-Lark-Request-Timestamp"),
			r.Header.Get("X-Lark-Request-Nonce"),
			r.Header.Get("X-Lark-Signature"),
		)
		writeLarkCallbackJSON(w, out.Status, out.Body)
	}
}

func writeLarkCallbackJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}
