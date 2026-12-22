// Package ishadminproxy exposes only ISH management routes through a fixed, authenticated origin.
package ishadminproxy

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const Prefix = "/api/ish/admin"

// MaxRequestBytes includes the JSON/base64 envelope of a bounded original expert ZIP.
const MaxRequestBytes = 3 * 1024 * 1024

// MaxUploadBytes matches ISH's five 2 MiB files plus bounded multipart overhead.
const MaxUploadBytes = 10*1024*1024 + 65536

var chatAssetName = regexp.MustCompile(`^(script|[A-Za-z0-9_-]{1,190}-(js|css|woff2|woff|ttf))$`)
var entrySpaceID = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

// Routes is the complete management allowlist. No business or filesystem wildcard is forwarded.
func Routes() map[string]string {
	paths := map[string]string{Prefix: "GET", Prefix + "/": "GET", Prefix + "/app.js": "GET", Prefix + "/style.css": "GET", Prefix + "/assets/script": "GET", Prefix + "/assets/style": "GET", Prefix + "/assets/chat/:asset": "GET"}
	for _, p := range []string{"public-config", "me", "catalog"} {
		paths[Prefix+"/api/"+p] = "GET"
	}
	for _, p := range []string{"experts/read", "system-mcps/list", "system-mcps/read", "system-mcps/sync", "system-mcps/save", "system-mcps/archive", "experts/export", "experts/create", "experts/copy", "imports/preview", "imports/commit", "experts/lifecycle", "experts/lifecycle/change", "trial/run", "trial/status", "trial/threads", "trial/history", "trial/cancel", "trial/files/download", "login", "logout", "experts/publication", "experts/activate", "drafts/publish-live", "experts/access/read", "experts/access/save", "experts/access/assign", "debug/cancel", "debug/run", "debug/status", "drafts/create", "drafts/read", "drafts/history", "drafts/compare", "drafts/save", "drafts/publish", "assistants/apply", "assistants/save", "releases/revoke", "releases/review", "releases/activate"} {
		paths[Prefix+"/api/"+p] = "POST"
	}
	for _, action := range []string{"list", "read", "file", "inspect", "preview", "commit", "archive", "export", "applyPreview", "apply", "accessRead", "accessSave"} {
		paths[Prefix+"/api/skills/"+action] = "POST"
	}
	for _, action := range []string{"list", "read", "options", "history", "save", "refs", "archive", "restore", "applyPreview", "apply"} {
		paths[Prefix+"/api/subagents/"+action] = "POST"
	}
	for _, action := range []string{"", "/config", "/preview", "/download"} {
		paths[Prefix+"/api/trial/uploads"+action] = "POST"
	}
	return paths
}

// IsTrialRoute permits only the existing authenticated public-expert trial protocol.
// Static management pages, Prompt reads, exports, debug and all configuration mutations stay private.
func IsTrialRoute(path, method string) bool {
	if expected, ok := Routes()[path]; !ok || expected != method {
		return false
	}
	if strings.HasPrefix(path, Prefix+"/api/trial/uploads?") {
		path = Prefix + "/api/trial/uploads"
	}
	expected, ok := Routes()[path]
	if !ok || expected != method {
		return false
	}
	for _, name := range []string{"public-config", "me", "catalog", "login", "logout"} {
		if path == Prefix+"/api/"+name {
			return true
		}
	}
	return strings.HasPrefix(path, Prefix+"/api/trial/")
}

// New forwards to a deployment-configured endpoint after authenticating every request.
// authenticate must verify the live platform session and return its stable user key, never browser identity headers.
func New(baseURL, publicOrigin string, authenticate func(*http.Request) (string, string, error)) (http.Handler, error) {
	target, err := url.Parse(baseURL)
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") || target.User != nil || target.RawQuery != "" || target.Fragment != "" || (target.Path != "" && target.Path != "/") {
		return nil, errors.New("ISH_ADMIN_UPSTREAM_INVALID")
	}
	origin, err := url.Parse(publicOrigin)
	if err != nil || origin.Scheme != "https" || origin.Host == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || authenticate == nil {
		return nil, errors.New("ISH_ADMIN_ORIGIN_INVALID")
	}
	routes := Routes()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 15 * time.Second
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		method, ok := routes[r.URL.Path]
		if strings.HasPrefix(r.URL.Path, Prefix+"/assets/chat/") {
			name := strings.TrimPrefix(r.URL.Path, Prefix+"/assets/chat/")
			method, ok = http.MethodGet, chatAssetName.MatchString(name)
		}
		upload := r.URL.Path == Prefix+"/api/trial/uploads"
		queryAllowed := r.URL.RawQuery == ""
		pageQuery := r.Method == http.MethodGet && (r.URL.Path == Prefix || r.URL.Path == Prefix+"/") && r.URL.RawQuery != ""
		if pageQuery {
			query, queryErr := url.ParseQuery(r.URL.RawQuery)
			queryAllowed = queryErr == nil && len(query) == 1 && len(query["spaceId"]) == 1 && entrySpaceID.MatchString(query.Get("spaceId"))
		}
		if upload {
			query, err := url.ParseQuery(r.URL.RawQuery)
			queryAllowed = err == nil && len(r.URL.RawQuery) <= 512 && len(query) == 3 && len(query["threadId"]) == 1 && len(query["expert"]) == 1 && len(query["spaceId"]) == 1
		}
		if !ok || r.URL.RawPath != "" || !queryAllowed {
			http.Error(w, "NOT_FOUND", 404)
			return
		}
		if r.Method != method {
			http.Error(w, "METHOD_NOT_ALLOWED", 405)
			return
		}
		if r.Method != "GET" && r.Header.Get("Origin") != publicOrigin {
			http.Error(w, "ISH_ADMIN_ORIGIN_DENIED", 403)
			return
		}
		username, token, err := authenticate(r)
		if err != nil || strings.TrimSpace(username) == "" || token == "" {
			http.Error(w, "AUTH_REQUIRED", 401)
			return
		}
		if r.Method == http.MethodPost {
			limit := int64(256 * 1024)
			switch r.URL.Path {
			case Prefix + "/api/trial/uploads":
				limit = MaxUploadBytes
			case Prefix + "/api/imports/preview", Prefix + "/api/imports/commit",
				Prefix + "/api/skills/inspect", Prefix + "/api/skills/preview", Prefix + "/api/skills/commit":
				limit = MaxRequestBytes
			case Prefix + "/api/drafts/save", Prefix + "/api/drafts/publish-live", Prefix + "/api/subagents/save":
				limit = 2 * 1024 * 1024
			}
			// Reject both sized and streamed oversized bodies before any upstream mutation.
			bounded := http.MaxBytesReader(w, r.Body, limit)
			defer bounded.Close()
			body, err := io.ReadAll(bounded)
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					http.Error(w, "REQUEST_TOO_LARGE", http.StatusRequestEntityTooLarge)
				} else {
					http.Error(w, "INVALID_REQUEST_BODY", http.StatusBadRequest)
				}
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
			r.TransferEncoding = nil
		}
		proxy := &httputil.ReverseProxy{Transport: transport, Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// The browser keeps this selection hint; ISH's static route accepts no query.
			if pageQuery {
				pr.Out.URL.RawQuery = ""
			}
			pr.Out.Host = origin.Host
			pr.Out.Header = make(http.Header)
			for _, key := range []string{"Content-Type", "X-CSRF-Token", "Origin"} {
				if value := pr.In.Header.Get(key); value != "" {
					pr.Out.Header.Set(key, value)
				}
			}
			for _, cookie := range pr.In.Cookies() {
				if cookie.Name == "__Host-ish_admin" {
					pr.Out.AddCookie(cookie)
				}
			}
			if strings.HasPrefix(pr.In.URL.Path, Prefix+"/api/") {
				pr.Out.Header.Set("Auth-Username", username)
				pr.Out.Header.Set("Auth-Token", token)
			}
		}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) { http.Error(w, "ISH_ADMIN_UNAVAILABLE", 502) }}
		// Management endpoints return complete documents or polled JSON, never SSE.
		// Hide Flusher/Unwrap: go-zero v1.10.1 timeoutWriter.Flush writes the
		// buffered body before the saved status, turning upstream errors into 200.
		proxy.ServeHTTP(struct{ http.ResponseWriter }{w}, r)
	}), nil
}
