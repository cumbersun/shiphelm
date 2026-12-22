package console

import (
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"strings"
)

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if errors.As(err, &e) {
		lifecyclehttp.WriteErrorWithData(w, r, e.Status, e.Message, map[string]string{"reason": e.Reason})
		return
	}
	lifecyclehttp.WriteErrorWithData(w, r, 500, "后台服务暂时不可用", map[string]string{"reason": "INTERNAL_ERROR"})
}
func (s *Store) Handler(operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		if actor == "" {
			writeOperationError(w, r, operation, "session", problem(401, "SESSION_REQUIRED", "请先登录"))
			return
		}
		if s.DB == nil {
			writeOperationError(w, r, operation, "database", problem(503, "AUTH_UNAVAILABLE", "后台服务未配置"))
			return
		}
		if _, err := s.Authorize(r.Context(), actor, operation != "me"); err != nil {
			writeOperationError(w, r, operation, "authorize", err)
			return
		}
		var result any
		var err error
		status := 200
		if operation == "me" {
			result, err = s.Current(r.Context(), actor)
		} else if operation == "create" || operation == "update" {
			var input Mutation
			id := pathvar.Vars(r)["userId"]
			if operation == "create" {
				var body struct {
					UserID     string   `json:"userId"`
					Role       string   `json:"role"`
					ModuleKeys []string `json:"moduleKeys"`
				}
				if err = decodeBody(w, r, &body); err == nil {
					input = Mutation{Role: body.Role, Status: "active", ModuleKeys: body.ModuleKeys}
					id = body.UserID
					status = 201
				}
			} else {
				err = decodeBody(w, r, &input)
				if err == nil && input.ExpectedVersion < 1 {
					err = problem(400, "INVALID_ARGUMENT", "缺少有效版本号")
				}
			}
			if err == nil {
				if _, e := uuid.Parse(id); e != nil {
					err = problem(400, "INVALID_ARGUMENT", "用户标识无效")
				} else {
					result, err = s.Save(r.Context(), actor, id, input, operation == "create", strings.TrimSpace(r.Header.Get("X-Request-Id")))
				}
			}
		} else if operation == "audit" {
			id := pathvar.Vars(r)["id"]
			if _, e := uuid.Parse(id); e != nil {
				err = problem(400, "INVALID_ARGUMENT", "记录标识无效")
			} else {
				result, err = s.Audit(r.Context(), id)
			}
		} else {
			var filters Filters
			filters, err = parseFilters(r)
			if err == nil {
				switch operation {
				case "members":
					result, err = s.Members(r.Context(), filters)
				case "users":
					result, err = s.SearchUsers(r.Context(), filters)
				case "audits":
					result, err = s.Audits(r.Context(), filters)
				}
			}
		}
		if err != nil {
			writeOperationError(w, r, operation, "execute", err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, status, result)
	}
}
