package repo

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

func NewAbeeDailyOrdinaryJobRepository(db *gorm.DB, environment, appID, sendTime string) *abeeDailySummaryJobRepository {
	return &abeeDailySummaryJobRepository{db: db, testEnvironment: environment, testAppID: appID,
		todoStatusSendTime: sendTime}
}

func (r *abeeDailySummaryJobRepository) ordinaryScope(environment, appID string, maxAge time.Duration) error {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		maxAge < time.Second || maxAge > time.Hour || !r.validOrdinaryMode() ||
		(r.testEnvironment != "" && (environment != r.testEnvironment || appID != r.testAppID)) {
		return fmt.Errorf("ordinary Abee daily job requires exact app scope and bounded membership freshness")
	}
	return nil
}

// ListOrdinaryBackfillJobs reads only pinned, due-to-collect ordinary days.
// It does not claim or publish them; the separate prefill worker serializes
// itself with a leader lease, while Advance rechecks scope at each write.
func (r *abeeDailySummaryJobRepository) ListOrdinaryBackfillJobs(ctx context.Context, environment, appID string,
	chatIDs []string, limit int, maxAge time.Duration,
) ([]AbeeDailySummaryJob, error) {
	if err := r.ordinaryScope(environment, appID, maxAge); err != nil {
		return nil, err
	}
	if len(chatIDs) == 0 || len(chatIDs) > 16 || limit < 1 || limit > 16 {
		return nil, fmt.Errorf("ordinary Abee prefill requires 1..16 pinned groups and bounded batch")
	}
	seen := make(map[string]bool, len(chatIDs))
	for _, chatID := range chatIDs {
		if !strings.HasPrefix(chatID, "oc_") || len(chatID) <= len("oc_") || chatID != strings.TrimSpace(chatID) || seen[chatID] ||
			(r.testChatID != "" && r.testChatID != chatID) {
			return nil, fmt.Errorf("ordinary Abee prefill has invalid or duplicate chat scope")
		}
		seen[chatID] = true
	}
	var jobs []AbeeDailySummaryJob
	err := r.db.WithContext(ctx).Raw(`
SELECT j.id::text, j.environment, j.app_id, j.chat_id, j.local_date, j.run_kind,
       j.debug_run_id, j.group_scope, j.membership_generation, j.membership_joined_at,
       j.window_start, j.window_end, j.status, j.phase, j.attempt_count, j.interruption_count, j.locked_until
FROM lark_abee_daily_summary_jobs j
JOIN lark_abee_group_memberships m
  ON m.environment = j.environment AND m.app_id = j.app_id AND m.chat_id = j.chat_id
 AND m.state = 'joined' AND m.generation = j.membership_generation
 AND m.joined_at = j.membership_joined_at
JOIN lark_abee_group_membership_refreshes f
  ON f.environment = j.environment AND f.app_id = j.app_id
 AND f.refreshed_at BETWEEN now() - (? * interval '1 second') AND now()
WHERE j.environment = ? AND j.app_id = ? AND j.chat_id IN ?
  AND j.group_scope = 'unbound' AND `+r.ordinaryRunSQL("j")+`
  AND j.status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE')
  AND j.window_end <= now() AND j.membership_joined_at < j.window_end
  AND NOT EXISTS (SELECT 1 FROM lark_chat_bindings b
                  WHERE b.chat_id = j.chat_id AND b.deleted_at IS NULL`+ordinaryBindingFilterSQL(r.ordinaryAllChats)+`)
  AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_ordinary_thread_coverage c
                  WHERE c.environment = j.environment AND c.app_id = j.app_id AND c.chat_id = j.chat_id
                    AND c.membership_generation = j.membership_generation
                    AND c.covered_from <= j.membership_joined_at AND c.covered_until >= j.window_end)
ORDER BY j.window_end, j.created_at, j.id
LIMIT ?`, maxAge.Seconds(), environment, appID, chatIDs, limit).Scan(&jobs).Error
	if err != nil {
		return nil, fmt.Errorf("list ordinary Abee prefill jobs: %w", err)
	}
	return jobs, nil
}

// OrdinaryDailyJobQualified is the read and send precondition for one active
// claim. Callers must check it again immediately before remote delivery.
func (r *abeeDailySummaryJobRepository) OrdinaryDailyJobQualified(ctx context.Context, job AbeeDailySummaryJob, maxAge time.Duration) (bool, error) {
	return r.ordinaryQualified(ctx, job, maxAge, false)
}
func (r *abeeDailySummaryJobRepository) OrdinaryDailyPublicationQualified(ctx context.Context, job AbeeDailySummaryJob, maxAge time.Duration) (bool, error) {
	return r.ordinaryQualified(ctx, job, maxAge, true)
}
func (r *abeeDailySummaryJobRepository) ordinaryQualified(ctx context.Context, job AbeeDailySummaryJob, maxAge time.Duration, publication bool) (bool, error) {
	if err := r.validOrdinaryThreadJob(job); err != nil {
		return false, err
	}
	if err := r.ordinaryScope(job.Environment, job.AppID, maxAge); err != nil {
		return false, err
	}
	if strings.TrimSpace(job.ID) == "" || job.AttemptCount < 1 {
		return false, fmt.Errorf("ordinary Abee daily qualification requires active claim identity")
	}
	claimCondition := "j.status = 'CLAIMED'"
	if publication {
		claimCondition = "j.status = 'READY_TO_SEND' AND j.delivery_lease_id IS NOT NULL"
	}
	var row struct {
		Qualified bool `gorm:"column:qualified"`
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT EXISTS (
  SELECT 1 FROM lark_abee_daily_summary_jobs j
  JOIN lark_abee_group_memberships m
    ON m.environment = j.environment AND m.app_id = j.app_id AND m.chat_id = j.chat_id
   AND m.state = 'joined' AND m.generation = j.membership_generation
   AND m.joined_at = j.membership_joined_at
  JOIN lark_abee_group_membership_refreshes f
    ON f.environment = j.environment AND f.app_id = j.app_id
   AND f.refreshed_at BETWEEN now() - (? * interval '1 second') AND now()
  JOIN lark_abee_daily_ordinary_thread_coverage c
    ON c.environment = j.environment AND c.app_id = j.app_id AND c.chat_id = j.chat_id
   AND c.membership_generation = j.membership_generation
   AND c.covered_from <= j.membership_joined_at AND c.covered_until >= j.window_end
  WHERE j.id = ?::uuid AND j.environment = ? AND j.app_id = ? AND j.chat_id = ?
    AND j.group_scope = 'unbound' AND `+r.ordinaryRunSQL("j")+`
    AND j.membership_generation = ? AND j.membership_joined_at = ?
    AND j.window_start = ? AND j.window_end = ?
    AND `+claimCondition+` AND j.attempt_count = ? AND j.locked_until > now()
    AND NOT EXISTS (SELECT 1 FROM lark_chat_bindings b
                    WHERE b.chat_id = j.chat_id AND b.deleted_at IS NULL`+ordinaryBindingFilterSQL(r.ordinaryAllChats)+`)
) AS qualified`, maxAge.Seconds(), job.ID, job.Environment, job.AppID, job.ChatID,
		job.MembershipGeneration, job.MembershipJoinedAt.UTC(), job.WindowStart.UTC(), job.WindowEnd.UTC(),
		job.AttemptCount).Scan(&row).Error
	if err != nil {
		return false, fmt.Errorf("qualify ordinary Abee daily claim: %w", err)
	}
	return row.Qualified, nil
}

// ClaimOrdinaryDailyJobs reserves only due, same-generation jobs with complete
// topic coverage and a fresh membership snapshot. Old auto-group workers use
// a separate claim and cannot receive these jobs.
func (r *abeeDailySummaryJobRepository) ClaimOrdinaryDailyJobs(ctx context.Context, environment, appID string,
	limit, leaseSeconds int, maxAge time.Duration,
) ([]AbeeDailySummaryJob, error) {
	if err := r.ordinaryScope(environment, appID, maxAge); err != nil {
		return nil, err
	}
	if limit < 1 || limit > 100 || leaseSeconds < 1 || leaseSeconds > 900 {
		return nil, fmt.Errorf("ordinary Abee daily claim requires bounded limit and lease")
	}
	chatFilter := ""
	args := []any{environment, appID, maxAbeeDailySummaryAttempts, maxAge.Seconds(), environment, appID, maxAbeeDailySummaryAttempts}
	if r.testChatID != "" {
		chatFilter = " AND j.chat_id = ?"
		args = append(args, r.testChatID)
	}
	args = append(args, limit, leaseSeconds)
	var jobs []AbeeDailySummaryJob
	// First attempts in both natural-day and short-window queues must remain
	// eligible while an older window waits for retry. Live claims still serialize
	// this exact membership generation; retries keep their original identity.
	claimOrder := "CASE WHEN j.status = 'PENDING' AND j.attempt_count = 0 THEN 0 ELSE 1 END, j.available_at, j.created_at, j.id"
	query := `
WITH exhausted AS (
  UPDATE lark_abee_daily_summary_jobs
  SET status = 'FAILED_FINAL', phase = 'DONE', locked_until = NULL,
      last_error_code = 'RETRY_LIMIT_REACHED', updated_at = now()
  WHERE environment = ? AND app_id = ? AND group_scope = 'unbound'
    AND ` + r.ordinaryRunSQL("") + r.ordinaryPinnedSQL("") + ` AND attempt_count - interruption_count >= ? AND NOT (` + dailyReplayAllowanceSQL("", "attempt_count - interruption_count", dailyReplayGeneration, maxAbeeDailySummaryAttempts) + `)
    AND ((status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND available_at <= now())
         OR (status = 'CLAIMED' AND locked_until <= now()))
  RETURNING id
), candidates AS (
  SELECT j.id FROM lark_abee_daily_summary_jobs AS j
  JOIN lark_abee_group_memberships AS m
    ON m.environment = j.environment AND m.app_id = j.app_id AND m.chat_id = j.chat_id
   AND m.state = 'joined' AND m.generation = j.membership_generation
   AND m.joined_at = j.membership_joined_at
  JOIN lark_abee_group_membership_refreshes AS f
    ON f.environment = j.environment AND f.app_id = j.app_id
   AND f.refreshed_at BETWEEN now() - (? * interval '1 second') AND now()
  JOIN lark_abee_daily_ordinary_thread_coverage AS c
    ON c.environment = j.environment AND c.app_id = j.app_id AND c.chat_id = j.chat_id
   AND c.membership_generation = j.membership_generation
   AND c.covered_from <= j.membership_joined_at
   AND c.covered_until >= j.window_end
  WHERE j.environment = ? AND j.app_id = ? AND j.group_scope = 'unbound'
    AND ` + r.ordinaryRunSQL("j") + ` AND j.window_end <= now()
    AND j.membership_joined_at < j.window_end
    AND ((j.status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND j.available_at <= now())
         OR (j.status = 'CLAIMED' AND j.locked_until <= now()))
    AND (j.attempt_count - j.interruption_count < ? OR ` + dailyReplayAllowanceSQL("j", "j.attempt_count - j.interruption_count", dailyReplayGeneration, maxAbeeDailySummaryAttempts) + `)`
	relatedRun := "related.debug_run_id=j.debug_run_id"
	if r.ordinaryRecurring {
		relatedRun = r.ordinaryRunSQL("related")
	}
	query += chatFilter + `
    AND NOT EXISTS (SELECT 1 FROM lark_chat_bindings b
                    WHERE b.chat_id = j.chat_id AND b.deleted_at IS NULL` + ordinaryBindingFilterSQL(r.ordinaryAllChats) + `)
    AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_jobs related
                    WHERE related.environment = j.environment AND related.app_id = j.app_id
                      AND related.chat_id = j.chat_id AND related.group_scope = 'unbound'
                      AND related.membership_generation = j.membership_generation
                      AND related.membership_joined_at = j.membership_joined_at AND related.run_kind=j.run_kind AND ` + relatedRun + `
                      AND related.id <> j.id
                      AND ((related.status = 'CLAIMED' AND related.locked_until > now())
                           OR (related.window_start < j.window_start
                               AND related.status = 'PENDING' AND related.available_at <= now())))
  ORDER BY ` + claimOrder + `
  LIMIT ? FOR UPDATE OF j SKIP LOCKED
)
UPDATE lark_abee_daily_summary_jobs AS jobs
SET status = 'CLAIMED', attempt_count = attempt_count + 1,
    locked_until = now() + make_interval(secs => ?), updated_at = now()
FROM candidates WHERE jobs.id = candidates.id
RETURNING jobs.id::text, jobs.environment, jobs.app_id, jobs.chat_id, jobs.local_date,
  jobs.run_kind, jobs.debug_run_id, jobs.group_scope, jobs.membership_generation,
  jobs.membership_joined_at, jobs.window_start, jobs.window_end, jobs.status,
  jobs.phase, jobs.attempt_count, jobs.interruption_count, jobs.locked_until, jobs.last_error_code, jobs.delivery_draft`
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&jobs).Error; err != nil {
		return nil, fmt.Errorf("claim ordinary Abee daily jobs: %w", err)
	}
	return jobs, nil
}

// CancelInvalidOrdinaryDailyJobs closes jobs whose membership generation or
// binding changed in a fresh complete snapshot. Stale/failed refresh is unknown
// and cannot authorize either cancellation or sending.
func (r *abeeDailySummaryJobRepository) CancelInvalidOrdinaryDailyJobs(ctx context.Context, environment, appID string,
	maxAge time.Duration, chatIDs ...string,
) (int64, error) {
	if err := r.ordinaryScope(environment, appID, maxAge); err != nil {
		return 0, err
	}
	chatFilter := ""
	args := []any{environment, appID, environment, appID, maxAge.Seconds()}
	if len(chatIDs) > 0 {
		if len(chatIDs) > 16 {
			return 0, fmt.Errorf("ordinary Abee cancellation exceeds pinned chat budget")
		}
		for _, chatID := range chatIDs {
			if !strings.HasPrefix(chatID, "oc_") || chatID != strings.TrimSpace(chatID) {
				return 0, fmt.Errorf("ordinary Abee cancellation has invalid chat scope")
			}
		}
		chatFilter = " AND j.chat_id IN ?"
		args = append(args, chatIDs)
	}
	if r.testChatID != "" {
		chatFilter += " AND j.chat_id = ?"
		args = append(args, r.testChatID)
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs AS j
SET status = 'CANCELLED', phase = 'DONE', locked_until = NULL,
    last_error_code = 'ORDINARY_SCOPE_LOST', updated_at = now()
WHERE j.environment = ? AND j.app_id = ? AND j.group_scope = 'unbound'
  AND `+r.ordinaryRunSQL("j")+` AND j.status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE', 'CLAIMED', 'READY_TO_SEND')
  AND EXISTS (SELECT 1 FROM lark_abee_group_membership_refreshes f
              WHERE f.environment = ? AND f.app_id = ?
                AND f.refreshed_at BETWEEN now() - (? * interval '1 second') AND now())
  AND (NOT EXISTS (SELECT 1 FROM lark_abee_group_memberships m
                   WHERE m.environment = j.environment AND m.app_id = j.app_id AND m.chat_id = j.chat_id
                     AND m.state = 'joined' AND m.generation = j.membership_generation
                     AND m.joined_at = j.membership_joined_at)
       OR EXISTS (SELECT 1 FROM lark_chat_bindings b WHERE b.chat_id = j.chat_id AND b.deleted_at IS NULL`+ordinaryBindingFilterSQL(r.ordinaryAllChats)+`))`+chatFilter, args...)
	if result.Error != nil {
		return 0, fmt.Errorf("cancel invalid ordinary Abee daily jobs: %w", result.Error)
	}
	return result.RowsAffected, nil
}

var ordinarySafeRunID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
var ordinarySafeChatID = regexp.MustCompile(`^oc_[a-zA-Z0-9_-]+$`)

func NewAbeeDailyOrdinaryScopedJobRepository(db *gorm.DB, environment, appID, chatID, debugRunID, sendTime string) *abeeDailySummaryJobRepository {
	return &abeeDailySummaryJobRepository{db: db, testEnvironment: environment, testAppID: appID, testChatID: chatID, ordinaryScoped: true, ordinaryDebugRunID: debugRunID, todoStatusSendTime: sendTime}
}
func (r *abeeDailySummaryJobRepository) validOrdinaryMode() bool {
	return r != nil && (!r.ordinaryAllChats || r.ordinaryScoped && r.ordinaryDebugRunID == "" && (r.testEnvironment == "prod" || r.testEnvironment == "test")) && r.validOrdinaryRecurring() && (!r.ordinaryScoped || ordinarySafeChatID.MatchString(r.testChatID)) && (r.ordinaryDebugRunID == "" || r.ordinaryScoped && r.testEnvironment == "test" && ordinarySafeRunID.MatchString(r.ordinaryDebugRunID))
}

// Values interpolated here have a strict ASCII identifier whitelist; all job values stay parameters.
func (r *abeeDailySummaryJobRepository) ordinaryRunSQL(alias string) string {
	if alias != "" {
		alias += "."
	}
	if r.ordinaryRecurring {
		return alias + "run_kind='debug' AND " + alias + "debug_run_id='" + r.ordinaryDebugRunID + "-' || to_char(" + alias + "window_start AT TIME ZONE 'Asia/Taipei','YYYYMMDD-HH24MI') AND now() < TIMESTAMPTZ '" + r.ordinaryDebugUntil.UTC().Format(time.RFC3339Nano) + "'"
	}
	if r.ordinaryDebugRunID != "" {
		return alias + "run_kind='debug' AND " + alias + "debug_run_id='" + r.ordinaryDebugRunID + "'"
	}
	return alias + "run_kind='daily' AND " + alias + "debug_run_id=''"
}
func (r *abeeDailySummaryJobRepository) ordinaryPinnedSQL(alias string) string {
	if r.testChatID == "" {
		return ""
	}
	if !ordinarySafeChatID.MatchString(r.testChatID) {
		return " AND FALSE"
	}
	if alias != "" {
		alias += "."
	}
	return " AND " + alias + "chat_id='" + r.testChatID + "'"
}
func (r *abeeDailySummaryJobRepository) EnqueueOrdinaryDebugChat(ctx context.Context, job AbeeDailySummaryJob, now time.Time, maxAge time.Duration) (bool, error) {
	if err := r.validOrdinaryThreadJob(job); err != nil {
		return false, err
	}
	if err := r.ordinaryScope(job.Environment, job.AppID, maxAge); err != nil {
		return false, err
	}
	if job.RunKind != "debug" || job.DebugRunID == "" || now.IsZero() || job.WindowEnd.After(now) || !job.WindowStart.Before(job.WindowEnd) || job.WindowEnd.Sub(job.WindowStart) > 24*time.Hour {
		return false, fmt.Errorf("ordinary debug requires exact completed bounded window")
	}
	res := r.db.WithContext(ctx).Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,group_scope,membership_generation,membership_joined_at,available_at)
 SELECT ?,?,?,?::date,'debug',?,?,?,'unbound',m.generation,m.joined_at,? FROM lark_abee_group_memberships m JOIN lark_abee_group_membership_refreshes f ON f.environment=m.environment AND f.app_id=m.app_id
 WHERE m.environment=? AND m.app_id=? AND m.chat_id=? AND m.state='joined' AND m.generation=? AND m.joined_at=? AND f.refreshed_at BETWEEN ? AND ? AND NOT EXISTS(SELECT 1 FROM lark_chat_bindings b WHERE b.chat_id=m.chat_id AND b.deleted_at IS NULL`+ordinaryBindingFilterSQL(r.ordinaryAllChats)+`) ON CONFLICT DO NOTHING`, job.Environment, job.AppID, job.ChatID, job.LocalDate.Format(time.DateOnly), job.DebugRunID, job.WindowStart, job.WindowEnd, now, job.Environment, job.AppID, job.ChatID, job.MembershipGeneration, *job.MembershipJoinedAt, now.Add(-maxAge), now)
	return res.RowsAffected == 1, res.Error
}
