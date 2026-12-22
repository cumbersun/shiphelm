package handler

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type abeeTodoQueryReaderFunc func(context.Context, string, string, string, string, int, ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error)

func GetAgentAbeeTodosHandler(s *svc.ServiceContext) http.HandlerFunc {
	return getAgentAbeeTodosHandler(func(ctx context.Context, user, msg, view, cursor string, limit int, options ...logic.AbeeTodoQueryOptions) (logic.AbeeTodoQueryResult, error) {
		return logic.ReadAbeeTodos(ctx, s, user, msg, view, cursor, limit, options...)
	})
}
func getAgentAbeeTodosHandler(read abeeTodoQueryReaderFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		invalid := func() {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "view must be mine/current_group, limit 1..20, cursor opaque, and optional task_created_since a non-future RFC3339 UTC+8 time; caller-supplied scope is forbidden")
		}
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			invalid()
			return
		}
		for key, values := range query {
			if (key != "view" && key != "limit" && key != "cursor" && key != "task_created_since") || len(values) != 1 {
				invalid()
				return
			}
		}
		view := query.Get("view")
		if view == "" {
			view = "mine"
		}
		limit := 10
		if query.Has("limit") {
			limit, err = strconv.Atoi(query.Get("limit"))
			if err != nil {
				invalid()
				return
			}
		}
		cursor := query.Get("cursor")
		since, err := logic.ParseAbeeTodoQueryCreatedSince(query.Get("task_created_since"), time.Now())
		if err != nil || query.Has("task_created_since") && query.Get("task_created_since") == "" {
			invalid()
			return
		}
		if (view != "mine" && view != "current_group") || limit < 1 || limit > 20 || len(cursor) > 2048 {
			invalid()
			return
		}
		user, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		result, err := read(r.Context(), user, r.Header.Get("X-Codrive-Lark-Message-Id"), view, cursor, limit, logic.AbeeTodoQueryOptions{TaskCreatedSince: since})
		if errors.Is(err, logic.ErrAbeeTodoQueryCursorInvalid) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 400, "CURSOR_INVALID", "continuation is invalid or expired; start a new query")
			return
		}
		if errors.Is(err, logic.ErrAbeeTodoQueryForbidden) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 403, "PERMISSION_DENIED", "verified current Lark context is required")
			return
		}
		if errors.Is(err, logic.ErrAbeeTodoQueryUnavailable) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, 503, "BACKEND_UNAVAILABLE", "current Lark context could not be verified; retry later")
			return
		}
		if err != nil {
			writeAgentMCPError(w, r, err)
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}
