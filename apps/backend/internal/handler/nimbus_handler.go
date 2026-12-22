package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

// RegisterNimbusRoutes registers the 云枢 query surface. Status updates are
// consumed from Kafka; there is no HTTP callback.
func RegisterNimbusRoutes(server *rest.Server, svcCtx *svc.ServiceContext) {
	queryMw := func(next http.HandlerFunc) http.HandlerFunc {
		return middleware.NewNimbusQueryAuthMiddleware(svcCtx)(middleware.NewPermissionMiddleware(svcCtx)(next))
	}
	server.AddRoutes(rest.WithMiddleware(queryMw,
		rest.Route{Method: http.MethodGet, Path: "/requirements", Handler: NimbusRequirementsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/requirements/release-tasks", Handler: NimbusReleaseTasksHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/bugs", Handler: NimbusBugsHandler(svcCtx)},
	), rest.WithPrefix("/internal/v1/integrations/nimbus/v1"))
}

func NimbusRequirementsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, pageSize, errMsg := parseNimbusListPage(r)
		if errMsg != "" {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, errMsg)
			return
		}
		result, err := logic.NewNimbusIntegrationService(r.Context(), svcCtx).ListRequirements(r.URL.Query().Get("keyword"), page, pageSize)
		if err != nil {
			writeNimbusError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func NimbusBugsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, pageSize, errMsg := parseNimbusListPage(r)
		if errMsg != "" {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, errMsg)
			return
		}
		result, err := logic.NewNimbusIntegrationService(r.Context(), svcCtx).ListBugs(r.URL.Query().Get("keyword"), page, pageSize)
		if err != nil {
			writeNimbusError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func NimbusReleaseTasksHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requirementID := strings.TrimSpace(r.URL.Query().Get("requirement_id"))
		if requirementID == "" {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "requirement_id is required")
			return
		}
		result, err := logic.NewNimbusIntegrationService(r.Context(), svcCtx).ListReleaseTasks(requirementID)
		if err != nil {
			writeNimbusError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func parseNimbusListPage(r *http.Request) (int, int, string) {
	q := r.URL.Query()
	page, pageSize := 1, 50
	if raw := strings.TrimSpace(q.Get("page")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return 0, 0, "page must be >= 1"
		}
		page = n
	}
	if raw := strings.TrimSpace(q.Get("page_size")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			return 0, 0, "page_size must be 1..50"
		}
		pageSize = n
	}
	return page, pageSize, ""
}

func writeNimbusError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, logic.ErrNimbusInvalidRequest):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnprocessableEntity, "NIMBUS_INVALID_REQUEST", err.Error())
	case errors.Is(err, logic.ErrNimbusAssociationConflict):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusConflict, "NIMBUS_ASSOCIATION_CONFLICT", err.Error())
	case errors.Is(err, logic.ErrNimbusStatusConflict):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusConflict, "NIMBUS_STATUS_CONFLICT", err.Error())
	case errors.Is(err, logic.ErrNimbusObjectNotFound):
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "NIMBUS_OBJECT_NOT_FOUND", err.Error())
	default:
		lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, err.Error())
	}
}
