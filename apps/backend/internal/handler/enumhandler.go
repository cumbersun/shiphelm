package handler

import (
	"encoding/json"
	"net/http"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

// ListEnumsHandler 查询枚举配置
func ListEnumsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		entityType := q.Get("entityType")
		keys := q.Get("keys")
		showAll := q.Get("showAll") == "true"

		if entityType == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "entityType is required")
			return
		}

		var keysList []string
		if keys != "" {
			// 简单逗号分割
			for _, k := range splitComma(keys) {
				if k != "" {
					keysList = append(keysList, k)
				}
			}
		}

		logic := logic.NewEnumLogic(r.Context(), svcCtx)
		resp, err := logic.List(entityType, keysList, showAll)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		// EnumsResp 自带 code/message/data 结构，直接返回，不再套 writeLifecycleSuccess
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(mustJSON(resp))
	}
}

func splitComma(s string) []string {
	result := make([]string, 0)
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			if start < i {
				result = append(result, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
