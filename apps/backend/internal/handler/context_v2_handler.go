package handler

import (
	"net/http"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

const contextV2RequestMaxBytes int64 = 64 << 10

func decodeContextV2JSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, contextV2RequestMaxBytes)
	return decodeAgentMCPJSON(r, target)
}

func SearchContextV2Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ContextV2SearchRequest
		if err := decodeContextV2JSON(w, r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewContextV2Logic(r.Context(), svcCtx).Search(&req)
		writeContextV2Result(w, r, result, err)
	}
}

func ReadContextV2Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ContextV2ReadRequest
		if err := decodeContextV2JSON(w, r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewContextV2Logic(r.Context(), svcCtx).Read(&req)
		writeContextV2Result(w, r, result, err)
	}
}

func writeContextV2Result(w http.ResponseWriter, r *http.Request, result any, err error) {
	if err != nil {
		classification := logic.ClassifyAgentMCPError(err)
		message := err.Error()
		if classification.Code == "PLATFORM_5XX" || classification.Code == "SOURCE_UNAVAILABLE" {
			logx.WithContext(r.Context()).Errorf(
				"[context_v2] request failed code=%s method=%s path=%s error_type=%T",
				classification.Code, r.Method, r.URL.Path, err,
			)
			if classification.Code == "SOURCE_UNAVAILABLE" {
				message = "context source is temporarily unavailable"
			} else {
				message = "context service failed"
			}
		}
		lifecyclehttp.WriteErrorWithStringCode(w, r, classification.Status, classification.Code, message)
		return
	}
	lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
}
