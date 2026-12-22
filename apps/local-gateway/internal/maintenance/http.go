package maintenance

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

type Handler struct {
	origins map[string]bool
	nonce   string
	start   func(Request) (*Job, error)
}

func NewHandler(origins []string, start func(Request) (*Job, error)) *Handler {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	h := &Handler{origins: map[string]bool{}, nonce: hex.EncodeToString(b), start: start}
	for _, o := range origins {
		if origin := trustedOrigin(o); origin != "" {
			h.origins[origin] = true
		}
	}
	return h
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.prepareBrowserRequest(w, r, "GET, POST") {
		return
	}
	if r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]any{"protocol": 1, "nonce": h.nonce, "job": Inspect(Dir()), "autostart": AutostartEnabled(), "autostart_supported": AutostartSupported()}})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if !bearerMatches(r, h.nonce) {
		writeError(w, "连接凭证已过期，请重新检测", 403)
		return
	}
	if !isJSONRequest(r) {
		writeError(w, "请求必须使用 application/json", http.StatusUnsupportedMediaType)
		return
	}
	var req Request
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req) != nil {
		writeError(w, "请求无效", 400)
		return
	}
	if req.Action == "switch_environment" {
		writeError(w, "请使用环境连接入口", 403)
		return
	}
	if req.Action == "cancel" {
		if err := Cancel(Dir()); err != nil {
			writeError(w, err.Error(), 409)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": Load(Dir())})
		return
	}
	job, err := h.start(req)
	if err != nil {
		writeError(w, err.Error(), 409)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": job})
}

func writeError(w http.ResponseWriter, message string, code int) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
}
