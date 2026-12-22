// @description Console module endpoints. Authentication and SameOrigin are attached in route registration.
package announcements

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/console"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var validation *ValidationError
	if errors.As(err, &validation) {
		lifecyclehttp.WriteErrorWithData(w, r, 400, validation.Error(), map[string]any{"reason": "INVALID_ARGUMENT", "fieldErrors": validation.FieldErrors})
		return
	}
	var e *console.Error
	if errors.As(err, &e) {
		lifecyclehttp.WriteErrorWithData(w, r, e.Status, e.Message, map[string]string{"reason": e.Reason})
		return
	}
	lifecyclehttp.WriteErrorWithData(w, r, 503, "公告服务暂时不可用，请稍后重试", map[string]string{"reason": "SERVICE_UNAVAILABLE"})
}
func decode(w http.ResponseWriter, r *http.Request, to any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(to); e != nil {
		return problem(400, "INVALID_ARGUMENT", "请求内容无效或过大")
	}
	if d.Decode(&struct{}{}) != io.EOF {
		return problem(400, "INVALID_ARGUMENT", "请求内容无效")
	}
	return nil
}
func paging(r *http.Request) (int, int, error) {
	p, n := 1, 20
	var e error
	if v := r.URL.Query().Get("page"); v != "" {
		p, e = strconv.Atoi(v)
		if e != nil {
			return 0, 0, problem(400, "INVALID_ARGUMENT", "页码无效")
		}
	}
	if v := r.URL.Query().Get("pageSize"); v != "" {
		n, e = strconv.Atoi(v)
		if e != nil {
			return 0, 0, problem(400, "INVALID_ARGUMENT", "分页大小无效")
		}
	}
	if p < 1 || p > 100000 || n < 1 || n > 100 {
		return 0, 0, problem(400, "INVALID_ARGUMENT", "分页范围无效")
	}
	return p, n, nil
}
func (s *Store) Handler(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		actor, _ := ctx.Value(ctxkey.UserIDKey).(string)
		if actor == "" {
			WriteError(w, r, problem(401, "SESSION_REQUIRED", "请先登录"))
			return
		}
		if s.DB == nil {
			WriteError(w, r, problem(503, "SERVICE_UNAVAILABLE", "公告服务未配置"))
			return
		}
		if e := s.authorize(ctx, actor); e != nil {
			WriteError(w, r, e)
			return
		}
		id := pathvar.Vars(r)["id"]
		if id != "" {
			if _, e := uuid.Parse(id); e != nil {
				WriteError(w, r, problem(404, "NOT_FOUND", "记录不存在"))
				return
			}
		}
		p, n, e := paging(r)
		var out any
		status := 200
		if e == nil {
			switch action {
			case "list":
				out, e = s.List(ctx, Filters{Q: strings.TrimSpace(r.URL.Query().Get("q")), Type: r.URL.Query().Get("type"), Status: r.URL.Query().Get("status"), Page: p, PageSize: n})
			case "get":
				out, e = s.Get(ctx, id)
			case "users":
				out, e = s.SearchUsers(ctx, strings.TrimSpace(r.URL.Query().Get("q")), p, n)
			case "recipients", "preview-recipients":
				out, e = s.Recipients(ctx, actor, id, pathvar.Vars(r)["token"], p, n)
			case "preview":
				var in struct {
					ExpectedVersion int64 `json:"expectedVersion"`
				}
				if e = decode(w, r, &in); e == nil {
					out, e = s.Preview(ctx, actor, id, in.ExpectedVersion)
				}
			case "audits":
				var filters console.Filters
				filters, e = auditFilters(r, p, n)
				if e == nil {
					out, e = (&console.Store{DB: s.DB}).Audits(ctx, filters)
				}
			case "audit":
				var a console.Audit
				a, e = (&console.Store{DB: s.DB}).Audit(ctx, id)
				if e == nil && (a.ModuleKey != "announcements" || a.ResourceType != "announcement") {
					e = problem(404, "NOT_FOUND", "操作记录不存在")
				}
				out = a
			default:
				var in Mutation
				if e = decode(w, r, &in); e == nil {
					out, e = s.Mutate(ctx, actor, id, action, in, strings.TrimSpace(r.Header.Get("X-Request-Id")))
					if action == "create" || action == "copy" {
						status = 201
					}
				}
			}
		}
		if e != nil {
			WriteError(w, r, e)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, status, out)
	}
}

func auditFilters(r *http.Request, page, size int) (console.Filters, error) {
	q := r.URL.Query()
	f := console.Filters{ResourceType: "announcement", ResourceID: q.Get("resourceId"), Action: q.Get("action"), Page: page, PageSize: size}
	if f.ResourceID != "" {
		if _, e := uuid.Parse(f.ResourceID); e != nil {
			return f, fieldError("resourceId", "公告标识无效")
		}
	}
	if f.Action != "" && !map[string]bool{"announcement.create": true, "announcement.update": true, "announcement.delete": true, "announcement.publish": true, "announcement.copy": true, "announcement.withdraw": true, "announcement.stop-banner": true}[f.Action] {
		return f, fieldError("action", "操作类型无效")
	}
	for key, ptr := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if v := q.Get(key); v != "" {
			t, e := time.Parse(time.RFC3339, v)
			if e != nil {
				return f, fieldError(key, "时间格式无效")
			}
			*ptr = &t
		}
	}
	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		return f, fieldError("to", "结束时间需晚于开始时间")
	}
	return f, nil
}
