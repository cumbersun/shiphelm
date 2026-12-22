package server

import (
	"net/http"

	"gateai_aicp/apps/local-gateway/internal/handler"
)

// Kept separate from process startup so the real legacy routes can be exercised
// behind the HTTP security boundary without starting tools, watchers or upgrades.
func registerLegacyRoutes(mux *http.ServeMux, launch *handler.LaunchHandler, gateway *handler.GatewayHandler) {
	mux.Handle("/api/chat", &handler.ChatHandler{})
	mux.Handle("/api/usage", &handler.UsageHandler{})
	mux.HandleFunc("/api/usage/claude/login", handler.HandleClaudeLogin)
	mux.HandleFunc("/api/launch", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			launch.HandleLaunch(w, r)
		case http.MethodGet:
			launch.HandleProgress(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	fs := &handler.FSHandler{}
	mux.HandleFunc("/api/fs/ls", fs.HandleList)
	workspace := &handler.WorkspaceHandler{}
	mux.HandleFunc("/api/workspace", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			workspace.HandleGet(w, r)
		case http.MethodPost:
			workspace.HandleSet(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/gateway/enable", gateway.HandleEnable)
}
