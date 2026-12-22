package handler

import (
	"errors"
	"net/http"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

const contextV1RequestMaxBytes int64 = 64 << 10

func decodeContextV1JSON(w http.ResponseWriter, r *http.Request, target any) error {
	// Context V1 accepts only a compact selector/cursor document. Keep its
	// authenticated read endpoints independent from the platform-wide 100 MiB
	// upload allowance so an oversized JSON body cannot consume shared backend
	// resources before validation runs.
	r.Body = http.MaxBytesReader(w, r.Body, contextV1RequestMaxBytes)
	return decodeAgentMCPJSON(r, target)
}

// BrowseContextV1Handler exposes the HTTP-first Context directory capability.
// MCP registration intentionally lives in a later delivery and will call this
// same private HTTP contract.
func BrowseContextV1Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ContextV1BrowseRequest
		if err := decodeContextV1JSON(w, r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewContextV1Logic(r.Context(), svcCtx).Browse(&req)
		writeContextV1Result(w, r, result, err)
	}
}

// ReadContextV1Handler currently serves deterministic PostgreSQL text only.
// S3 and binary/PDF/Office parsing deliberately return CONTENT_UNSUPPORTED.
func ReadContextV1Handler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.ContextV1ReadRequest
		if err := decodeContextV1JSON(w, r, &req); err != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
			return
		}
		result, err := logic.NewContextV1Logic(r.Context(), svcCtx).Read(&req)
		writeContextV1Result(w, r, result, err)
	}
}

func writeContextV1Result(w http.ResponseWriter, r *http.Request, result any, err error) {
	// Context V1 deliberately hides both object existence and object-level
	// authorization misses behind the same successful empty collection. Keep
	// every other failure (validation, cursor, source, size, and so on) visible.
	if errors.Is(err, logic.ErrContextObjectNotFoundOrForbidden) {
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, []any{})
		return
	}
	if err != nil {
		writeContextV1Error(w, r, err)
		return
	}
	lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
}

func writeContextV1Error(w http.ResponseWriter, r *http.Request, err error) {
	classification := logic.ClassifyAgentMCPError(err)
	message := err.Error()
	if classification.Code == "PLATFORM_5XX" {
		logAgentMCPInternalError(r, classification.Code, err)
		message = "context service failed"
	}
	lifecyclehttp.WriteErrorWithStringCode(w, r, classification.Status, classification.Code, message)
}
