package maintenance

import (
	"crypto/subtle"
	"encoding/json"
	"gateai_aicp/apps/local-gateway/pkg/version"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"net"
	"net/http"
	"strings"
)

// This endpoint permits discovery/switching across trusted environments only.
// It never grants cross-environment access to files, tools or generic maintenance.
func NewEnvironmentHandler(backend string, envs []protocol.GatewayEnvironment, start func(Request) (*Job, error)) http.Handler {
	if !protocol.ValidGatewayEnvironments(envs) {
		envs = nil
	}
	nonce := NewHandler(nil, nil).nonce
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Vary", "Origin")
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		origin := r.Header.Get("Origin")
		var target protocol.GatewayEnvironment
		for _, env := range envs {
			if env.AllowsOrigin(origin) {
				target = env
				break
			}
		}
		if (host != "127.0.0.1" && host != "localhost" && host != "::1") || target.ID == "" {
			writeError(w, "请从受信任的 ShipHelm 页面连接", 403)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-User-Id")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		if r.Method == http.MethodGet {
			json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"protocol": 1, "gateway_version": version.LocalVersion(), "capabilities": []string{"switch_environment"}, "nonce": nonce, "backend_url": backend, "target": target, "job": Inspect(Dir())}})
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+nonce)) != 1 {
			writeError(w, "连接凭证已过期，请重新检测", 403)
			return
		}
		var req Request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil {
			writeError(w, "请求无效", 400)
			return
		}
		env, ok := protocol.GatewayEnvironmentForBackend(envs, req.Backend)
		validAction := req.Action == "switch_environment" && req.Token != ""
		if !validAction || !ok || env.ID != target.ID {
			writeError(w, "目标环境与当前页面不一致", 403)
			return
		}

		req.Backend = env.BackendURL
		req.Origin = origin
		job, err := start(req)
		if err != nil {
			writeError(w, err.Error(), 409)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": job})
	})
}
