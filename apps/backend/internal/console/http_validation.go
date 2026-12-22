package console

import (
	"encoding/json"
	"github.com/google/uuid"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
)

func decodeBody(w http.ResponseWriter, r *http.Request, out any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return problem(400, "INVALID_ARGUMENT", "请求字段或 JSON 格式无效")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return problem(400, "INVALID_ARGUMENT", "只能提交一个 JSON 对象")
	}
	return nil
}
func parseFilters(r *http.Request) (Filters, error) {
	q := r.URL.Query()
	f := Filters{Q: q.Get("q"), Role: q.Get("role"), Status: q.Get("status"), ActorID: q.Get("actorId"), ResourceID: q.Get("resourceId"), ResourceType: q.Get("resourceType"), Action: q.Get("action"), Page: 1, PageSize: 20}
	invalid := problem(400, "INVALID_ARGUMENT", "筛选参数无效")
	for key, ptr := range map[string]*int{"page": &f.Page, "pageSize": &f.PageSize} {
		if q.Has(key) {
			n, e := strconv.Atoi(q.Get(key))
			if e != nil || n < 1 || n > 1000000 {
				return f, invalid
			}
			*ptr = n
		}
	}
	if f.PageSize > 100 || len(f.Q) > 200 {
		return f, invalid
	}
	if f.Role != "" && f.Role != "admin" && f.Role != "member" {
		return f, invalid
	}
	if f.Status != "" && f.Status != "active" && f.Status != "disabled" {
		return f, invalid
	}
	for _, id := range []string{f.ActorID, f.ResourceID} {
		if id != "" {
			if _, err := uuid.Parse(id); err != nil {
				return f, invalid
			}
		}
	}
	if f.ResourceType != "" && f.ResourceType != "member" && f.ResourceType != "announcement" {
		return f, invalid
	}
	if f.Action != "" && actionLabel(f.Action) == "" {
		return f, invalid
	}
	for key, ptr := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if q.Has(key) {
			v, e := time.Parse(time.RFC3339, q.Get(key))
			if e != nil {
				return f, invalid
			}
			v = v.UTC()
			*ptr = &v
		}
	}
	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		return f, invalid
	}
	return f, nil
}
func SameOrigin(origins []string) func(http.HandlerFunc) http.HandlerFunc {
	return sameOriginContentType(origins, "application/json")
}

// SameOriginFiles retains the same CSRF origin checks for raw file uploads.
func SameOriginFiles(origins []string) func(http.HandlerFunc) http.HandlerFunc {
	return sameOriginContentType(origins, "application/octet-stream")
}
func sameOriginContentType(origins []string, contentType string) func(http.HandlerFunc) http.HandlerFunc {
	allowed := map[string]bool{}
	for _, o := range origins {
		if o != "" {
			allowed[o] = true
		}
	}
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete || r.Method == http.MethodPatch {
				if !allowed[r.Header.Get("Origin")] {
					writeError(w, r, problem(403, "ORIGIN_FORBIDDEN", "请求来源未获允许"))
					return
				}
				kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if err != nil || kind != contentType {
					writeError(w, r, problem(415, "INVALID_CONTENT_TYPE", "请求内容类型无效"))
					return
				}
			}
			next(w, r)
		}
	}
}
