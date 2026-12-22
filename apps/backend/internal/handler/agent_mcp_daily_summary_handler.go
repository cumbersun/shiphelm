package handler

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// The Lark message header is a scope hint, not an authorization claim. Logic
// fetches that message from Lark and matches its sender to the bearer user.
func GetAgentAbeeDailySummariesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start, end := strings.TrimSpace(r.URL.Query().Get("start_date")), strings.TrimSpace(r.URL.Query().Get("end_date"))
		from, e1 := time.Parse("2006-01-02", start)
		to, e2 := time.Parse("2006-01-02", end)
		if e1 != nil || e2 != nil || to.Before(from) || to.Sub(from) > 31*24*time.Hour {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "start_date and end_date must be an inclusive UTC+8 date range of at most 32 days")
			return
		}
		var exact *repo.AbeeDailyTimeRange
		startTime, endTime := strings.TrimSpace(r.URL.Query().Get("start_time")), strings.TrimSpace(r.URL.Query().Get("end_time"))
		if startTime != "" || endTime != "" {
			begin, firstErr := time.Parse(time.RFC3339, startTime)
			finish, secondErr := time.Parse(time.RFC3339, endTime)
			if firstErr != nil || secondErr != nil || !finish.After(begin) || finish.Sub(begin) > 24*time.Hour || begin.In(time.FixedZone("UTC+8", 8*3600)).Format("2006-01-02") < start || finish.Add(-time.Nanosecond).In(time.FixedZone("UTC+8", 8*3600)).Format("2006-01-02") > end {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "start_time and end_time must be a complete RFC3339 range of at most 24 hours within the selected UTC+8 dates")
				return
			}
			exact = &repo.AbeeDailyTimeRange{Start: begin, End: finish}
		}
		limit := 10
		if value := strings.TrimSpace(r.URL.Query().Get("limit")); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "limit must be an integer from 1 to 20")
				return
			}
			limit = parsed
		}
		recordType := strings.TrimSpace(r.URL.Query().Get("record_type"))
		if limit < 1 || limit > 20 || (recordType != "" && recordType != "published" && recordType != "processing") {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid daily summary page parameters")
			return
		}
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		items, err := logic.ReadAbeeDailySummaries(r.Context(), svcCtx, userID, r.Header.Get("X-Codrive-Lark-Message-Id"), start, end, r.Header.Get("X-Gate-Trace-Id"), exact)
		if err != nil {
			if errors.Is(err, logic.ErrAbeeDailyReadForbidden) {
				logAbeeDailyRead(r, "forbidden", 0, logic.AbeeDailyReadFailureReason(err))
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusForbidden, "FORBIDDEN", "verified Lark message or active summary task is required")
				return
			}
			logAbeeDailyRead(r, "failed", 0, "internal_error")
			writeAgentMCPError(w, r, err)
			return
		}
		logAbeeDailyRead(r, "succeeded", len(items), "")
		page, pageErr := logic.PaginateAbeeDailyReadItems(items, limit, strings.TrimSpace(r.URL.Query().Get("cursor")), recordType)
		if pageErr != nil {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadRequest, "VALIDATION_FAILED", "invalid or stale daily summary cursor; restart this scoped query")
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"start_date": start, "end_date": end, "items": page.Items, "total": page.Total, "has_more": page.HasMore, "next_cursor": page.NextCursor, "content_notice": page.ContentNotice})
	}
}

// logAbeeDailyRead records only correlation keys and aggregate outcome, never report contents or credentials.
func logAbeeDailyRead(r *http.Request, outcome string, resultCount int, reason string) {
	if r == nil {
		return
	}
	log.Printf("[abee_daily_read] outcome=%s request_id=%q trace_id=%q message_id=%q start_date=%q end_date=%q result_count=%d reason=%q",
		outcome,
		strings.TrimSpace(r.Header.Get("X-Request-ID")),
		strings.TrimSpace(r.Header.Get("X-Gate-Trace-Id")),
		strings.TrimSpace(r.Header.Get("X-Codrive-Lark-Message-Id")),
		strings.TrimSpace(r.URL.Query().Get("start_date")),
		strings.TrimSpace(r.URL.Query().Get("end_date")),
		resultCount,
		reason,
	)
}
