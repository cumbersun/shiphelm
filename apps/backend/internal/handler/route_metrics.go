package handler

import (
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func withRouteMetrics(scope string, routes []rest.Route) []rest.Route {
	instrumented := make([]rest.Route, 0, len(routes))
	for _, route := range routes {
		metricsMw := middleware.NewHTTPMetricsMiddleware(scope, route.Method, route.Path)
		route.Handler = metricsMw(route.Handler)
		instrumented = append(instrumented, route)
	}
	return instrumented
}

func wrapInnerRequestEvent(routes []rest.Route, svcCtx *svc.ServiceContext) []rest.Route {
	mw := middleware.NewRequestEventMiddleware(svcCtx)
	wrapped := make([]rest.Route, len(routes))
	for i, r := range routes {
		wrapped[i] = rest.Route{
			Method: r.Method,
			Path:   r.Path,
			Handler: mw(r.Handler),
		}
	}
	return wrapped
}
