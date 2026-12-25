package maintenance

import (
	"crypto/subtle"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// The nonce grants a trusted page access to this local process. It is not a
// platform login or authorization for a task, user, or workspace.
var legacyMethods = map[string]string{
	"/api/chat":               "POST",
	"/api/usage":              "GET",
	"/api/usage/claude/login": "POST",
	"/api/launch":             "GET, POST",
	"/api/fs/ls":              "POST",
	"/api/workspace":          "GET, POST",
	"/api/gateway/enable":     "PUT",
}

// GuardLegacy must wrap CORS and ServeMux so neither preflight nor path-cleaning
// redirects can bypass the local capability boundary. Other protocols retain
// their own authentication and CORS policies.
func (h *Handler) GuardLegacy(next http.Handler, bridgeSecret string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := path.Clean(r.URL.Path)
		methods, legacy := legacyMethods[cleanPath]
		management := cleanPath == "/api/gateway/maintenance" ||
			(cleanPath == "/api/gateway/upgrade" && (r.Method == http.MethodPost || r.Method == http.MethodOptions))
		if !legacy && !management {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != cleanPath {
			writeError(w, "连接路径无效", http.StatusForbidden)
			return
		}
		if management {
			methods = "GET, POST"
		}
		// Only the native enable/disable command may omit Origin. The secret is
		// already held in the user's private bridge-token file; never return it
		// from the browser handshake or accept it on other legacy endpoints.
		nativeToggle := cleanPath == "/api/gateway/enable" && r.Method == http.MethodPut && len(r.Header.Values("Origin")) == 0
		if nativeToggle {
			if !localRequest(r) || !bearerMatches(r, bridgeSecret) {
				writeError(w, "本机连接凭证无效", http.StatusForbidden)
				return
			}
		} else {
			if !h.prepareBrowserRequest(w, r, methods) {
				return
			}
			if management {
				// The existing maintenance handler validates its own nonce and body.
				next.ServeHTTP(w, r)
				return
			}
			// Progress and saved-directory reads retain the browser/local-origin
			// boundary above. Usage still needs a nonce: it may rotate OAuth tokens.
			readWithoutNonce := r.Method == http.MethodGet && (cleanPath == "/api/launch" || cleanPath == "/api/workspace")
			if !readWithoutNonce && !bearerMatches(r, h.nonce) {
				writeError(w, "连接凭证已过期，请重新检测", http.StatusForbidden)
				return
			}
		}
		if r.Method != http.MethodGet && !isJSONRequest(r) {
			writeError(w, "请求必须使用 application/json", http.StatusUnsupportedMediaType)
			return
		}
		// Business handlers need neither credential. Remove it before invoking
		// them so future diagnostics cannot accidentally log a local capability.
		r.Header.Del("Authorization")
		next.ServeHTTP(w, r)
	})
}

func trustedOrigin(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Hostname() == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "*") {
		return ""
	}
	return raw
}

func localRequest(r *http.Request) bool {
	host := r.Host
	if value, port, err := net.SplitHostPort(host); err == nil {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
		host = value
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return false
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip = net.ParseIP(peer)
	return ip != nil && ip.IsLoopback()
}

func bearerMatches(r *http.Request, secret string) bool {
	values := r.Header.Values("Authorization")
	return secret != "" && len(values) == 1 && subtle.ConstantTimeCompare([]byte(values[0]), []byte("Bearer "+secret)) == 1
}

func isJSONRequest(r *http.Request) bool {
	values := r.Header.Values("Content-Type")
	if len(values) != 1 {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(values[0])
	return err == nil && mediaType == "application/json"
}

func (h *Handler) prepareBrowserRequest(w http.ResponseWriter, r *http.Request, methods string) bool {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	origins := r.Header.Values("Origin")
	if !localRequest(r) || len(origins) != 1 || !h.origins[origins[0]] {
		writeError(w, "请从已配置的 ShipHelm 页面连接本机", http.StatusForbidden)
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origins[0])
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	w.Header().Set("Vary", "Origin")
	method := r.Method
	if method == http.MethodOptions {
		requested := r.Header.Values("Access-Control-Request-Method")
		if len(requested) != 1 {
			writeError(w, "预检请求无效", http.StatusForbidden)
			return false
		}
		method = requested[0]
	}
	allowed := false
	for _, candidate := range strings.Split(methods, ", ") {
		allowed = allowed || candidate == method
	}
	if !allowed {
		writeError(w, "请求方法不支持", http.StatusMethodNotAllowed)
		return false
	}
	if r.Method != http.MethodOptions {
		return true
	}
	for _, values := range r.Header.Values("Access-Control-Request-Headers") {
		for _, header := range strings.Split(values, ",") {
			switch strings.ToLower(strings.TrimSpace(header)) {
			case "", "authorization", "content-type", "x-user-id":
			default:
				writeError(w, "预检请求头不支持", http.StatusForbidden)
				return false
			}
		}
	}
	w.Header().Set("Access-Control-Allow-Methods", methods+", OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-User-Id")
	w.WriteHeader(http.StatusNoContent)
	return false
}
