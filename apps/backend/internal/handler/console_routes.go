package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/announcements"
	"gateai_aicp/apps/backend/internal/console"
	"gateai_aicp/apps/backend/internal/mcpstats"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
	"net/http"
	"time"
)

func registerConsoleRoutes(server *rest.Server, sc *svc.ServiceContext) {
	store := &console.Store{DB: sc.DefaultDB}
	auth := middleware.NewConsoleAuthMiddleware(sc)
	server.AddRoutes([]rest.Route{{Method: http.MethodGet, Path: "/api/console/mcp-statistics", Handler: auth(store.ModuleHandler("mcp-statistics", mcpstats.Query(sc.McpStatsDB)).ServeHTTP)}})
	wrap := func(op string) http.HandlerFunc {
		return auth(func(w http.ResponseWriter, r *http.Request) {
			console.SameOrigin(console.AllowedOrigins(sc.Conf().Mode, sc.Conf().Console.AllowedOrigins))(store.Handler(op))(w, r)
		})
	}
	files := auth(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		defer cancel()
		r = r.WithContext(ctx)
		conf := sc.Conf()
		console.SameOriginFiles(console.AllowedOrigins(conf.Mode, conf.Console.AllowedOrigins))(store.StorageHandler(func() (console.GatewayFiles, string, error) {
			return console.NewGatewayFiles(r.Context(), conf.Console.Storage)
		}))(w, r)
	})
	server.AddRoutes([]rest.Route{
		{Method: http.MethodGet, Path: "/api/console/storage/files", Handler: files},
		{Method: http.MethodPut, Path: "/api/console/storage/files", Handler: files},
		{Method: http.MethodDelete, Path: "/api/console/storage/files", Handler: files},
		{Method: http.MethodGet, Path: "/api/console/storage/download", Handler: files},
	}, rest.WithTimeout(0), rest.WithMaxBytes(console.GatewayFileMaxBytes))
	server.AddRoutes([]rest.Route{
		{Method: http.MethodGet, Path: "/api/console/harness/identity", Handler: auth(store.HarnessIdentityHandler())},
		{Method: http.MethodGet, Path: "/api/console/me", Handler: wrap("me")},
		{Method: http.MethodGet, Path: "/api/console/users/search", Handler: wrap("users")},
		{Method: http.MethodGet, Path: "/api/console/members", Handler: wrap("members")},
		{Method: http.MethodPost, Path: "/api/console/members", Handler: wrap("create")},
		{Method: http.MethodPut, Path: "/api/console/members/:userId", Handler: wrap("update")},
		{Method: http.MethodGet, Path: "/api/console/audit-logs", Handler: wrap("audits")},
		{Method: http.MethodGet, Path: "/api/console/audit-logs/:id", Handler: wrap("audit")},
	})
	announcementStore := &announcements.Store{DB: sc.DefaultDB}
	announcementWrap := func(action string) http.HandlerFunc {
		return auth(console.SameOrigin(console.AllowedOrigins(sc.Conf().Mode, sc.Conf().Console.AllowedOrigins))(announcementStore.Handler(action)))
	}
	routes := []struct{ method, path, action string }{
		{"GET", "", "list"}, {"POST", "", "create"},
		{"GET", "/recipients/search", "users"}, {"GET", "/audit-logs", "audits"}, {"GET", "/audit-logs/:id", "audit"},
		{"GET", "/:id", "get"}, {"PUT", "/:id", "update"}, {"DELETE", "/:id", "delete"},
		{"POST", "/:id/publish-preview", "preview"}, {"GET", "/:id/publish-preview/:token/recipients", "preview-recipients"},
		{"POST", "/:id/publish", "publish"}, {"POST", "/:id/stop-banner", "stop-banner"}, {"POST", "/:id/withdraw", "withdraw"}, {"POST", "/:id/copy", "copy"}, {"GET", "/:id/recipients", "recipients"},
	}
	for _, route := range routes {
		server.AddRoutes([]rest.Route{{Method: route.method, Path: "/api/console/announcements" + route.path, Handler: announcementWrap(route.action)}})
	}

}
