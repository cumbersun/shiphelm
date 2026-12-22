package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type AbeeDailySummaryJob struct {
	DeliveryDraft json.RawMessage `gorm:"column:delivery_draft"`

	ID                   string     `gorm:"column:id"`
	Environment          string     `gorm:"column:environment"`
	AppID                string     `gorm:"column:app_id"`
	ChatID               string     `gorm:"column:chat_id"`
	LocalDate            time.Time  `gorm:"column:local_date"`
	RunKind              string     `gorm:"column:run_kind"`
	DebugRunID           string     `gorm:"column:debug_run_id"`
	GroupScope           string     `gorm:"column:group_scope"`
	MembershipGeneration int        `gorm:"column:membership_generation"`
	MembershipJoinedAt   *time.Time `gorm:"column:membership_joined_at"`
	WindowStart          time.Time  `gorm:"column:window_start"`
	WindowEnd            time.Time  `gorm:"column:window_end"`
	Status               string     `gorm:"column:status"`
	Phase                string     `gorm:"column:phase"`
	AttemptCount         int        `gorm:"column:attempt_count"`
	InterruptionCount    int        `gorm:"column:interruption_count"`
	LockedUntil          *time.Time `gorm:"column:locked_until"`
	LastErrorCode        string     `gorm:"column:last_error_code"`
	NoPublishReason      string     `gorm:"column:no_publish_reason"`
}

const (
	AbeeDailyNoMessages      = "NO_MESSAGES"
	AbeeDailyAgentSkipped    = "AGENT_SKIPPED"
	AbeeDailyNoVisibleChange = "NO_VISIBLE_CHANGE"
)

func validAbeeDailyNoPublishReason(reason string) bool {
	switch reason {
	case AbeeDailyNoMessages, AbeeDailyAgentSkipped, AbeeDailyNoVisibleChange:
		return true
	}
	return false
}

const maxAbeeDailySummaryAttempts = 4 // processing attempts; graceful releases do not consume this budget

type AbeeDailySummaryJobRepository interface {
	CreatorForChat(context.Context, string) (string, string, error)
	UserForKey(context.Context, string) (string, string, error)
	Enqueue(context.Context, AbeeDailySummaryJob) (bool, error)
	EnqueueEligibleDailyChats(context.Context, string, string, time.Time, time.Time, time.Time) (int64, error)
	CancelPendingDailyJobsForChat(context.Context, string, string, string) error
	CancelExpiredDailyJobs(context.Context, string, string) error
	Claim(context.Context, int, int) ([]AbeeDailySummaryJob, error)
	SetPhase(context.Context, AbeeDailySummaryJob, string) (bool, error)
	ExtendLease(context.Context, AbeeDailySummaryJob, int) (bool, error)
	Finish(context.Context, AbeeDailySummaryJob, string, time.Time, string) (bool, error)
	FinishNoChangeWithSnapshot(context.Context, AbeeDailySummaryJob, []byte, string) (bool, error)
	FinishDebugNoChangeWithSnapshot(context.Context, AbeeDailySummaryJob, []byte, string) (bool, error)
	MarkSentWithSnapshot(context.Context, AbeeDailySummaryJob, string, []byte) error
	MarkDebugSentWithSnapshot(context.Context, AbeeDailySummaryJob, string, []byte) error
	LatestPublishedItems(context.Context, AbeeDailySummaryJob) ([]byte, error)
}

// LatestPublishedOrdinaryItems never inherits a previous join generation or
// an auto-bound group's summary. A missing baseline starts at an empty list.
func (r *abeeDailySummaryJobRepository) LatestPublishedOrdinaryItems(ctx context.Context, job AbeeDailySummaryJob) ([]byte, error) {
	if r == nil || r.db == nil || job.GroupScope != "unbound" || !r.validOrdinaryMode() ||
		(job.RunKind != "daily" && job.RunKind != "debug") || (job.RunKind == "daily" && (job.DebugRunID != "" || r.ordinaryDebugRunID != "")) ||
		(job.RunKind == "debug" && (job.Environment != "test" || job.DebugRunID == "" || !r.ordinaryDebugMatches(job) || job.WindowStart.IsZero())) ||
		(r.testChatID != "" && job.ChatID != r.testChatID) || (r.testEnvironment != "" && (job.Environment != r.testEnvironment || job.AppID != r.testAppID)) ||
		job.MembershipGeneration < 1 || job.MembershipJoinedAt == nil || job.LocalDate.IsZero() ||
		strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" || strings.TrimSpace(job.ChatID) == "" {
		return nil, fmt.Errorf("ordinary Abee daily state requires exact join generation")
	}
	var row struct {
		State []byte `gorm:"column:state_snapshot"`
	}
	query := `SELECT state_snapshot FROM lark_abee_daily_summary_jobs WHERE environment=? AND app_id=? AND chat_id=? AND group_scope='unbound' AND membership_generation=? AND membership_joined_at=? AND status IN ('SENT','NO_CHANGE')`
	args := []any{job.Environment, job.AppID, job.ChatID, job.MembershipGeneration, job.MembershipJoinedAt.UTC()}
	if job.RunKind == "debug" && r.ordinaryRecurring {
		query += ` AND run_kind='debug' AND debug_run_id=? || '-' || to_char(window_start AT TIME ZONE 'Asia/Taipei','YYYYMMDD-HH24MI') AND window_end<=?`
		args = append(args, r.ordinaryDebugRunID, job.WindowStart)
	} else if job.RunKind == "debug" {
		query += ` AND run_kind='debug' AND debug_run_id=? AND window_end<=?`
		args = append(args, job.DebugRunID, job.WindowStart)
	} else {
		query += ` AND run_kind='daily' AND local_date<?::date`
		args = append(args, job.LocalDate.Format(time.DateOnly))
	}
	result := r.db.WithContext(ctx).Raw(query+` ORDER BY window_end DESC,id DESC LIMIT 1`, args...).Scan(&row)
	if result.Error != nil {
		return nil, fmt.Errorf("load ordinary Abee daily state: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return []byte("[]"), nil
	}
	if err := validateAbeeDailySnapshot(row.State); err != nil {
		return nil, fmt.Errorf("ordinary Abee daily state is invalid: %w", err)
	}
	return row.State, nil
}

// FinishNoChangeWithSnapshot atomically records a quiet day and advances the
// compact group state. It is used when the day is complete but emits no card.
func (r *abeeDailySummaryJobRepository) FinishNoChangeWithSnapshot(ctx context.Context, job AbeeDailySummaryJob, snapshot []byte, reason string) (bool, error) {
	if r == nil || r.db == nil || job.RunKind != "daily" || !validAbeeDailyNoPublishReason(reason) || validateAbeeDailySnapshot(snapshot) != nil || validateClaimedAbeeDailySummaryJob(job) != nil {
		return false, fmt.Errorf("valid claimed Abee daily job and JSON item snapshot are required")
	}
	tx := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs
SET status = 'NO_CHANGE', phase = 'DONE', state_snapshot = ?::jsonb, no_publish_reason = ?, locked_until = NULL, updated_at = now()
WHERE id = ?::uuid AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`, string(snapshot), reason, job.ID, job.AttemptCount)
	if tx.Error != nil {
		return false, fmt.Errorf("finish quiet Abee daily job with state: %w", tx.Error)
	}
	return tx.RowsAffected == 1, nil
}

// FinishDebugNoChange closes a one-off test run without advancing the daily state snapshot.
func (r *abeeDailySummaryJobRepository) FinishDebugNoChange(ctx context.Context, job AbeeDailySummaryJob) (bool, error) {
	if r == nil || r.db == nil || job.RunKind != "debug" || validateClaimedAbeeDailySummaryJob(job) != nil {
		return false, fmt.Errorf("valid claimed Abee debug job is required")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'NO_CHANGE', phase = 'DONE', locked_until = NULL, updated_at = now() WHERE id = ?::uuid AND run_kind = 'debug' AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`, job.ID, job.AttemptCount)
	if result.Error != nil {
		return false, fmt.Errorf("finish quiet Abee debug job: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// FinishDebugNoChangeWithSnapshot advances only the debug campaign's state
// after a validated no-change result; it never alters a daily job's snapshot.
func (r *abeeDailySummaryJobRepository) FinishDebugNoChangeWithSnapshot(ctx context.Context, job AbeeDailySummaryJob, snapshot []byte, reason string) (bool, error) {
	if r == nil || r.db == nil || job.RunKind != "debug" || !validAbeeDailyNoPublishReason(reason) || validateAbeeDailySnapshot(snapshot) != nil || validateClaimedAbeeDailySummaryJob(job) != nil {
		return false, fmt.Errorf("valid claimed Abee debug job and JSON item snapshot are required")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'NO_CHANGE', phase = 'DONE', state_snapshot = ?::jsonb, no_publish_reason = ?, locked_until = NULL, updated_at = now() WHERE id = ?::uuid AND run_kind = 'debug' AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`, string(snapshot), reason, job.ID, job.AttemptCount)
	if result.Error != nil {
		return false, fmt.Errorf("finish quiet Abee debug job with state: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// MarkSentWithSnapshot advances item state only after Lark confirms delivery.
// The intent and job transition share one transaction so retries cannot expose
// an unpublished result as the comparison baseline.
func (r *abeeDailySummaryJobRepository) MarkSentWithSnapshot(ctx context.Context, job AbeeDailySummaryJob, messageID string, snapshot []byte) error {
	if r == nil || r.db == nil || job.RunKind != "daily" || validateAbeeDailySnapshot(snapshot) != nil || validateClaimedAbeeDailySummaryJob(job) != nil || strings.TrimSpace(messageID) == "" {
		return fmt.Errorf("valid claimed Abee daily job, message id and JSON item snapshot are required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		intent := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT', message_id = ?, sent_at = now(), updated_at = now() WHERE job_id = ?::uuid AND status IN ('PREPARED', 'SEND_UNKNOWN')`, strings.TrimSpace(messageID), job.ID)
		if intent.Error != nil {
			return fmt.Errorf("mark Abee daily send intent sent: %w", intent.Error)
		}
		if intent.RowsAffected != 1 {
			return fmt.Errorf("Abee daily send intent cannot be marked sent")
		}
		updated := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', state_snapshot = ?::jsonb, locked_until = NULL, updated_at = now() WHERE id = ?::uuid AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`, string(snapshot), job.ID, job.AttemptCount)
		if updated.Error != nil {
			return fmt.Errorf("finish sent Abee daily job with state: %w", updated.Error)
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("Abee daily job claim expired before delivery state commit")
		}
		return nil
	})
}

// MarkDebugSent records test publication delivery without changing daily comparison state.
func (r *abeeDailySummaryJobRepository) MarkDebugSent(ctx context.Context, job AbeeDailySummaryJob, messageID string) error {
	if r == nil || r.db == nil || job.RunKind != "debug" || validateClaimedAbeeDailySummaryJob(job) != nil || strings.TrimSpace(messageID) == "" {
		return fmt.Errorf("valid claimed Abee debug job and message id are required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		intent := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT', message_id = ?, sent_at = now(), updated_at = now() WHERE job_id = ?::uuid AND status IN ('PREPARED', 'SEND_UNKNOWN')`, strings.TrimSpace(messageID), job.ID)
		if intent.Error != nil {
			return fmt.Errorf("mark Abee debug send intent sent: %w", intent.Error)
		}
		if intent.RowsAffected != 1 {
			return fmt.Errorf("Abee debug send intent cannot be marked sent")
		}
		updated := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', locked_until = NULL, updated_at = now() WHERE id = ?::uuid AND run_kind = 'debug' AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`, job.ID, job.AttemptCount)
		if updated.Error != nil {
			return fmt.Errorf("finish sent Abee debug job: %w", updated.Error)
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("Abee debug job claim expired before delivery state commit")
		}
		return nil
	})
}

// MarkDebugSentWithSnapshot advances debug comparison state only after Lark
// confirms delivery. Daily summaries remain isolated from debug snapshots.
func (r *abeeDailySummaryJobRepository) MarkDebugSentWithSnapshot(ctx context.Context, job AbeeDailySummaryJob, messageID string, snapshot []byte) error {
	if r == nil || r.db == nil || job.RunKind != "debug" || validateAbeeDailySnapshot(snapshot) != nil || validateClaimedAbeeDailySummaryJob(job) != nil || strings.TrimSpace(messageID) == "" {
		return fmt.Errorf("valid claimed Abee debug job, message id and JSON item snapshot are required")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		intent := tx.Exec(`UPDATE lark_abee_daily_summary_send_intents SET status = 'SENT', message_id = ?, sent_at = now(), updated_at = now() WHERE job_id = ?::uuid AND status IN ('PREPARED', 'SEND_UNKNOWN')`, strings.TrimSpace(messageID), job.ID)
		if intent.Error != nil {
			return fmt.Errorf("mark Abee debug send intent sent: %w", intent.Error)
		}
		if intent.RowsAffected != 1 {
			return fmt.Errorf("Abee debug send intent cannot be marked sent")
		}
		updated := tx.Exec(`UPDATE lark_abee_daily_summary_jobs SET status = 'SENT', phase = 'DONE', state_snapshot = ?::jsonb, locked_until = NULL, updated_at = now() WHERE id = ?::uuid AND run_kind = 'debug' AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`, string(snapshot), job.ID, job.AttemptCount)
		if updated.Error != nil {
			return fmt.Errorf("finish sent Abee debug job with state: %w", updated.Error)
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("Abee debug job claim expired before delivery state commit")
		}
		return nil
	})
}

func validateAbeeDailySnapshot(snapshot []byte) error {
	var items []struct {
		Key     string `json:"key"`
		Title   string `json:"title"`
		Change  string `json:"change"`
		Summary string `json:"summary"`
	}
	if !json.Valid(snapshot) || json.Unmarshal(snapshot, &items) != nil || items == nil {
		return fmt.Errorf("Abee daily state snapshot must be a JSON array")
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" || strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.Summary) == "" || seen[item.Key] {
			return fmt.Errorf("Abee daily state snapshot contains an invalid or duplicate item")
		}
		switch item.Change {
		case "new", "updated", "completed", "withdrawn", "resolved":
		default:
			return fmt.Errorf("Abee daily state snapshot contains an unknown item state")
		}
		seen[item.Key] = true
	}
	return nil
}

// LatestPublishedItems returns the most recent successful daily state for this
// exact environment/app/group before localDate. Debug or failed jobs are never
// eligible; no row is represented by an empty JSON array.
func (r *abeeDailySummaryJobRepository) LatestPublishedItems(ctx context.Context, job AbeeDailySummaryJob) ([]byte, error) {
	if r == nil || r.db == nil || strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" || strings.TrimSpace(job.ChatID) == "" || job.LocalDate.IsZero() || (job.RunKind != "daily" && job.RunKind != "debug") {
		return nil, fmt.Errorf("Abee daily state requires database and complete scope")
	}
	var row struct {
		State []byte `gorm:"column:state_snapshot"`
	}
	var query string
	args := []any{strings.TrimSpace(job.Environment), strings.TrimSpace(job.AppID), strings.TrimSpace(job.ChatID)}
	if job.RunKind == "daily" {
		query = `SELECT state_snapshot FROM lark_abee_daily_summary_jobs WHERE environment = ? AND app_id = ? AND chat_id = ? AND run_kind = 'daily' AND group_scope = 'auto_requirement' AND local_date < ?::date AND status IN ('SENT', 'NO_CHANGE') ORDER BY local_date DESC LIMIT 1`
		args = append(args, job.LocalDate.Format("2006-01-02"))
	} else {
		prefix := abeeDailyDebugStatePrefix(job.DebugRunID)
		if prefix == "" || job.WindowStart.IsZero() {
			return nil, fmt.Errorf("Abee debug state requires run id and window start")
		}
		query = `SELECT state_snapshot FROM lark_abee_daily_summary_jobs WHERE environment = ? AND app_id = ? AND chat_id = ? AND run_kind = 'debug' AND group_scope = 'auto_requirement' AND local_date = ?::date AND (debug_run_id = ? OR (left(debug_run_id, length(?) + 1) = ? || '-' AND right(debug_run_id, 13) ~ '^[0-9]{8}-[0-9]{4}$')) AND window_end <= ? AND status IN ('SENT', 'NO_CHANGE') ORDER BY window_end DESC LIMIT 1`
		args = append(args, job.LocalDate.Format("2006-01-02"), prefix, prefix, prefix, job.WindowStart.UTC())
	}
	err := r.db.WithContext(ctx).Raw(query, args...).Scan(&row).Error
	if err != nil {
		return nil, fmt.Errorf("load prior Abee daily item state: %w", err)
	}
	if len(row.State) == 0 {
		return []byte("[]"), nil
	}
	if err := validateAbeeDailySnapshot(row.State); err != nil {
		return nil, fmt.Errorf("decode prior Abee daily item state: %w", err)
	}
	return row.State, nil
}

func abeeDailyDebugStatePrefix(runID string) string {
	runID = strings.TrimSpace(runID)
	const suffixLength = len("-20060102-1504")
	if len(runID) <= suffixLength {
		return runID
	}
	prefix, suffix := runID[:len(runID)-suffixLength], runID[len(runID)-suffixLength:]
	if _, err := time.Parse("-20060102-1504", suffix); err == nil {
		return prefix
	}
	return runID
}

type abeeDailySummaryJobRepository struct {
	requirementScope    *abeeDailyRequirementDebugScope
	db                  *gorm.DB
	testEnvironment     string
	testAppID           string
	testChatID          string
	maxAgeMonths        int
	todoStatusSendTime  string
	ordinaryAllChats    bool
	ordinaryScoped      bool
	ordinaryRecurring   bool
	ordinaryDebugUntil  time.Time
	ordinaryDebugRunID  string
	recurringDebugClaim bool
}

func NewAbeeDailySummaryJobRepository(db *gorm.DB) AbeeDailySummaryJobRepository {
	return &abeeDailySummaryJobRepository{db: db}
}

func NewAbeeDailySummaryJobRepositoryForChat(db *gorm.DB, environment, appID, chatID string, maxAgeMonths ...int) AbeeDailySummaryJobRepository {
	r := &abeeDailySummaryJobRepository{db: db, testEnvironment: strings.TrimSpace(environment), testAppID: strings.TrimSpace(appID), testChatID: strings.TrimSpace(chatID)}
	if len(maxAgeMonths) > 0 {
		r.maxAgeMonths = maxAgeMonths[0]
	}
	return r
}

// NewAbeeDailySummaryJobRepositoryForChatWithTodoStatus delays a fresh job's
// claim until its configured publication clock, so the Lark status GET occurs
// near delivery rather than at the 06:00 enqueue boundary.
func NewAbeeDailySummaryJobRepositoryForChatWithTodoStatus(db *gorm.DB, environment, appID, chatID, sendTime string, maxAgeMonths int) AbeeDailySummaryJobRepository {
	r := &abeeDailySummaryJobRepository{db: db, testEnvironment: strings.TrimSpace(environment),
		testAppID: strings.TrimSpace(appID), testChatID: strings.TrimSpace(chatID),
		maxAgeMonths: maxAgeMonths, todoStatusSendTime: strings.TrimSpace(sendTime)}
	return r
}

func (r *abeeDailySummaryJobRepository) todoStatusAvailableAt(windowEnd time.Time) (time.Time, error) {
	clock := strings.TrimSpace(r.todoStatusSendTime)
	if clock == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse("15:04", clock)
	if err != nil || parsed.Format("15:04") != clock || windowEnd.IsZero() {
		return time.Time{}, fmt.Errorf("Abee daily TODO status requires valid publication clock")
	}
	zone := time.FixedZone("UTC+08:00", 8*3600)
	day := windowEnd.In(zone)
	available := time.Date(day.Year(), day.Month(), day.Day(), parsed.Hour(), parsed.Minute(), 0, 0, zone)
	if !available.After(windowEnd) {
		return time.Time{}, fmt.Errorf("Abee daily TODO status publication must follow source window")
	}
	return available, nil
}

func (r *abeeDailySummaryJobRepository) CreatorForChat(ctx context.Context, chatID string) (string, string, error) {
	if r == nil || r.db == nil || strings.TrimSpace(chatID) == "" {
		return "", "", fmt.Errorf("Abee daily chat creator lookup requires database and chat ID")
	}
	var rows []struct {
		UserID  string `gorm:"column:user_id"`
		UserKey string `gorm:"column:user_key"`
	}
	predicate := "b.bind_source = 'auto'"
	userJoin := "JOIN"
	if r.requirementScope != nil {
		predicate = r.requirementScope.bindingPredicate("b")
		// Do not discard an unknown creator and borrow another binding's
		// known identity for a newly included manual group.
		userJoin = "LEFT JOIN"
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT DISTINCT u.id::text AS user_id, u.user_key
FROM lark_chat_bindings AS b
`+userJoin+` users AS u ON u.id = b.created_by AND u.deleted_at IS NULL
WHERE b.chat_id = ? AND b.object_type = 'requirement' AND `+predicate+` AND b.deleted_at IS NULL
LIMIT 2`, strings.TrimSpace(chatID)).Scan(&rows).Error
	if err != nil {
		return "", "", fmt.Errorf("load Abee daily chat creator: %w", err)
	}
	if len(rows) != 1 || strings.TrimSpace(rows[0].UserKey) == "" {
		return "", "", fmt.Errorf("Abee daily chat must have exactly one known creator")
	}
	return rows[0].UserID, rows[0].UserKey, nil
}

func (r *abeeDailySummaryJobRepository) UserForKey(ctx context.Context, userKey string) (string, string, error) {
	if r == nil || r.db == nil || strings.TrimSpace(userKey) == "" {
		return "", "", fmt.Errorf("Abee daily debug creator lookup requires database and user key")
	}
	var rows []struct {
		UserID  string `gorm:"column:user_id"`
		UserKey string `gorm:"column:user_key"`
	}
	err := r.db.WithContext(ctx).Raw(`
SELECT id::text AS user_id, user_key FROM users
WHERE lower(btrim(user_key)) = lower(?) AND deleted_at IS NULL
LIMIT 2`, strings.TrimSpace(userKey)).Scan(&rows).Error
	if err != nil {
		return "", "", fmt.Errorf("load Abee daily debug creator: %w", err)
	}
	if len(rows) != 1 || strings.TrimSpace(rows[0].UserKey) == "" {
		return "", "", fmt.Errorf("Abee daily debug creator must match exactly one Codrive user")
	}
	return rows[0].UserID, rows[0].UserKey, nil
}

func (r *abeeDailySummaryJobRepository) Enqueue(ctx context.Context, job AbeeDailySummaryJob) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("Abee daily summary job repository is not configured")
	}
	if err := validateAbeeDailySummaryJob(job); err != nil {
		return false, err
	}
	if s := r.requirementScope; s != nil {
		if !s.active() || job.Environment != s.environment || job.AppID != s.appID || job.WindowEnd.After(s.end) || dailyRecurringDebugPrefix(job) != s.prefix {
			return false, fmt.Errorf("daily requirement enqueue outside bounded campaign")
		}
		var allowed bool
		if err := r.db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM lark_chat_bindings b WHERE b.chat_id=? AND b.object_type='requirement' AND b.deleted_at IS NULL AND `+s.forJob(job).bindingPredicate("b")+`)`, job.ChatID).Scan(&allowed).Error; err != nil {
			return false, err
		}
		if !allowed {
			return false, nil
		}
	}
	var inserted struct {
		ID string `gorm:"column:id"`
	}
	available, err := r.todoStatusAvailableAt(job.WindowEnd)
	if err != nil {
		return false, err
	}
	query := `
INSERT INTO lark_abee_daily_summary_jobs
	(environment, app_id, chat_id, local_date, run_kind, debug_run_id, window_start, window_end)
VALUES (?, ?, ?, ?::date, ?, ?, ?, ?)
ON CONFLICT DO NOTHING
RETURNING id::text`
	args := []any{strings.TrimSpace(job.Environment), strings.TrimSpace(job.AppID),
		strings.TrimSpace(job.ChatID), job.LocalDate.Format("2006-01-02"), job.RunKind,
		strings.TrimSpace(job.DebugRunID), job.WindowStart.UTC(), job.WindowEnd.UTC()}
	if !available.IsZero() {
		query = `
INSERT INTO lark_abee_daily_summary_jobs
	(environment, app_id, chat_id, local_date, run_kind, debug_run_id, window_start, window_end, available_at)
VALUES (?, ?, ?, ?::date, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING
RETURNING id::text`
		args = append(args, available.UTC())
	}
	err = r.db.WithContext(ctx).Raw(query, args...).Scan(&inserted).Error
	if err != nil {
		return false, fmt.Errorf("enqueue Abee daily summary job: %w", err)
	}
	return inserted.ID != "", nil
}

// EnqueueEligibleDailyChats freezes one daily task for each active auto-created
// requirement chat. Whether Abee is still a member is checked by the processor
// immediately before reading or sending; the persisted joined flag is not used.
func (r *abeeDailySummaryJobRepository) EnqueueEligibleDailyChats(ctx context.Context, environment, appID string, localDate, windowStart, windowEnd time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, fmt.Errorf("Abee daily summary job repository is not configured")
	}
	if err := validateAbeeDailySummaryJob(AbeeDailySummaryJob{
		Environment: environment, AppID: appID, ChatID: "validation-only", LocalDate: localDate,
		RunKind: "daily", WindowStart: windowStart, WindowEnd: windowEnd,
	}); err != nil {
		return 0, err
	}
	chatFilter := ""
	if r.testEnvironment != "" && r.testAppID != "" && (environment != r.testEnvironment || appID != r.testAppID) {
		return 0, fmt.Errorf("Abee daily scope does not match environment and app")
	}
	if r.testChatID != "" {
		chatFilter = " AND b.chat_id = ?"
	}
	available, err := r.todoStatusAvailableAt(windowEnd)
	if err != nil {
		return 0, err
	}
	query := `
INSERT INTO lark_abee_daily_summary_jobs
	(environment, app_id, chat_id, local_date, run_kind, debug_run_id, window_start, window_end)
SELECT ?, ?, b.chat_id, ?::date, 'daily', '', ?, ?
FROM lark_chat_bindings AS b
WHERE b.object_type = 'requirement'
  AND b.bind_source = 'auto'
  AND b.deleted_at IS NULL
  AND NULLIF(BTRIM(b.chat_id), '') IS NOT NULL
	` + chatFilter + `
GROUP BY b.chat_id
HAVING date_trunc('day', MIN(b.created_at) AT TIME ZONE 'Asia/Shanghai')
       AT TIME ZONE 'Asia/Shanghai' <= ?`
	if !available.IsZero() {
		query = `
INSERT INTO lark_abee_daily_summary_jobs
	(environment, app_id, chat_id, local_date, run_kind, debug_run_id, window_start, window_end, available_at)
SELECT ?, ?, b.chat_id, ?::date, 'daily', '', ?, ?, ?
FROM lark_chat_bindings AS b
WHERE b.object_type = 'requirement'
  AND b.bind_source = 'auto'
  AND b.deleted_at IS NULL
  AND NULLIF(BTRIM(b.chat_id), '') IS NOT NULL
	` + chatFilter + `
GROUP BY b.chat_id
HAVING date_trunc('day', MIN(b.created_at) AT TIME ZONE 'Asia/Shanghai')
       AT TIME ZONE 'Asia/Shanghai' <= ?`
	}
	if r.maxAgeMonths > 0 {
		query += ` AND (SELECT MIN(old.created_at) FROM lark_chat_bindings old
                   WHERE old.chat_id = b.chat_id AND old.object_type = 'requirement'
                     AND old.bind_source = 'auto') + make_interval(months => ?) >= now()`
	}
	query += `
ON CONFLICT DO NOTHING`
	args := []any{strings.TrimSpace(environment), strings.TrimSpace(appID), localDate.Format("2006-01-02"), windowStart.UTC(), windowEnd.UTC()}
	if !available.IsZero() {
		args = append(args, available.UTC())
	}
	if r.testChatID != "" {
		args = append(args, r.testChatID)
	}
	args = append(args, windowStart.UTC())
	if r.maxAgeMonths > 0 {
		args = append(args, r.maxAgeMonths)
	}
	result := r.db.WithContext(ctx).Exec(query, args...)
	if result.Error != nil {
		return 0, fmt.Errorf("enqueue eligible Abee daily summary jobs: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// EnqueueOrdinaryDailyChat reserves one ordinary-group day per join generation.
// A current complete membership snapshot and absence of an active binding are
// checked in the same INSERT. Existing auto-group workers do not claim it yet.
func (r *abeeDailySummaryJobRepository) EnqueueOrdinaryDailyChat(ctx context.Context, environment, appID string,
	candidate AbeeDailyChatCandidate, localDate, windowStart, windowEnd, now time.Time, maxAge time.Duration,
) (bool, error) {
	job := AbeeDailySummaryJob{Environment: environment, AppID: appID, ChatID: candidate.ChatID,
		LocalDate: localDate, RunKind: "daily", WindowStart: windowStart, WindowEnd: windowEnd}
	if r == nil || r.db == nil || !r.validOrdinaryMode() || r.ordinaryDebugRunID != "" || validateAbeeDailySummaryJob(job) != nil || (candidate.Scope != "unbound" && !(r.ordinaryAllChats && candidate.Scope == "other_binding")) ||
		candidate.Generation < 1 || candidate.JoinedAt.IsZero() || !candidate.JoinedAt.Before(windowEnd) ||
		now.IsZero() || now.Before(windowEnd) || candidate.JoinedAt.After(now) ||
		maxAge <= 0 || strings.TrimSpace(r.todoStatusSendTime) == "" ||
		(r.testEnvironment != "" && (environment != r.testEnvironment || appID != r.testAppID)) ||
		(r.testChatID != "" && candidate.ChatID != r.testChatID) {
		return false, fmt.Errorf("ordinary Abee daily job requires fresh unbound generation, exact scope and delivery clock")
	}
	available := now.UTC()
	var inserted struct {
		ID string `gorm:"column:id"`
	}
	err := r.db.WithContext(ctx).Raw(`
INSERT INTO lark_abee_daily_summary_jobs
  (environment, app_id, chat_id, local_date, run_kind, debug_run_id,
   window_start, window_end, group_scope, membership_generation, membership_joined_at, available_at)
SELECT ?, ?, m.chat_id, ?::date, 'daily', '', ?, ?, 'unbound', m.generation, m.joined_at, ?
FROM lark_abee_group_memberships AS m
JOIN lark_abee_group_membership_refreshes AS f
  ON f.environment = m.environment AND f.app_id = m.app_id
WHERE m.environment = ? AND m.app_id = ? AND m.chat_id = ?
  AND m.state = 'joined' AND m.generation = ? AND m.joined_at = ?
  AND f.refreshed_at BETWEEN ? AND ?
  AND NOT EXISTS (SELECT 1 FROM lark_chat_bindings AS b
                  WHERE b.chat_id = m.chat_id AND b.deleted_at IS NULL`+ordinaryBindingFilterSQL(r.ordinaryAllChats)+`)
ON CONFLICT DO NOTHING RETURNING id::text`, environment, appID, localDate.Format("2006-01-02"),
		windowStart.UTC(), windowEnd.UTC(), available.UTC(), environment, appID, candidate.ChatID,
		candidate.Generation, candidate.JoinedAt.UTC(), now.UTC().Add(-maxAge), now.UTC()).Scan(&inserted).Error
	if err != nil {
		return false, fmt.Errorf("enqueue ordinary Abee daily job: %w", err)
	}
	return inserted.ID != "", nil
}

// CancelExpiredDailyJobs stops pending generation and staged delivery when an
// auto-created requirement group crosses its calendar-month lifetime.
func (r *abeeDailySummaryJobRepository) CancelExpiredDailyJobs(ctx context.Context, environment, appID string) error {
	if r == nil || r.db == nil || r.maxAgeMonths <= 0 || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return fmt.Errorf("Abee daily expiry requires database, scope and age limit")
	}
	chatFilter := ""
	args := []any{environment, appID, r.maxAgeMonths}
	if r.testChatID != "" {
		chatFilter = " AND jobs.chat_id = ?"
		args = append(args, r.testChatID)
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs AS jobs
SET status = 'CANCELLED', phase = 'DONE', locked_until = NULL,
    last_error_code = 'AUTO_CHAT_AGE_EXPIRED', updated_at = now()
WHERE jobs.environment = ? AND jobs.app_id = ? AND jobs.run_kind = 'daily'
  AND jobs.group_scope = 'auto_requirement'
  AND jobs.status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE', 'CLAIMED', 'READY_TO_SEND')
  AND EXISTS (SELECT 1 FROM lark_chat_bindings historical
              WHERE historical.chat_id = jobs.chat_id AND historical.object_type = 'requirement'
                AND historical.bind_source = 'auto')
  AND (NOT EXISTS (SELECT 1 FROM lark_chat_bindings active
                   WHERE active.chat_id = jobs.chat_id AND active.object_type = 'requirement'
                     AND active.bind_source = 'auto' AND active.deleted_at IS NULL)
       OR (SELECT MIN(old.created_at) FROM lark_chat_bindings old
           WHERE old.chat_id = jobs.chat_id AND old.object_type = 'requirement'
             AND old.bind_source = 'auto') + make_interval(months => ?) < now())`+chatFilter, args...)
	if result.Error != nil {
		return fmt.Errorf("cancel expired Abee daily jobs: %w", result.Error)
	}
	return nil
}

func (r *abeeDailySummaryJobRepository) CancelPendingDailyJobsForChat(ctx context.Context, environment, appID, chatID string) error {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(chatID) == "" {
		return fmt.Errorf("Abee daily job cancellation requires database and complete scope")
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs
SET status = 'CANCELLED', phase = 'DONE', last_error_code = 'BOT_NOT_IN_CHAT', updated_at = now()
WHERE environment = ? AND app_id = ? AND chat_id = ? AND run_kind = 'daily'
  AND status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE')`, strings.TrimSpace(environment), strings.TrimSpace(appID), strings.TrimSpace(chatID))
	if result.Error != nil {
		return fmt.Errorf("cancel Abee daily jobs for inaccessible chat: %w", result.Error)
	}
	return nil
}

// Claim atomically claims due jobs (including incomplete reads awaiting retry)
// and expired claims. attempt_count fences off stale workers after lease expiry.
func (r *abeeDailySummaryJobRepository) Claim(ctx context.Context, limit, leaseSeconds int) ([]AbeeDailySummaryJob, error) {
	return r.claim(ctx, "", "", limit, leaseSeconds, nil, nil)
}

// ClaimDebug claims only the explicitly named debug run, leaving automatic jobs untouched.
func (r *abeeDailySummaryJobRepository) ClaimDebug(ctx context.Context, runID string, limit, leaseSeconds int) ([]AbeeDailySummaryJob, error) {
	if strings.TrimSpace(runID) == "" {
		return nil, fmt.Errorf("Abee debug run id is required")
	}
	return r.claim(ctx, strings.TrimSpace(runID), "", limit, leaseSeconds, nil, nil)
}

// ClaimDebugPrefix claims due runs owned by a recurring test schedule, including older retryable windows.
func (r *abeeDailySummaryJobRepository) ClaimDebugPrefix(ctx context.Context, runIDPrefix string, limit, leaseSeconds int) ([]AbeeDailySummaryJob, error) {
	prefix := strings.TrimSpace(runIDPrefix)
	if prefix == "" {
		return nil, fmt.Errorf("Abee debug run id prefix is required")
	}
	return r.claim(ctx, "", prefix, limit, leaseSeconds, nil, nil)
}

func (r *abeeDailySummaryJobRepository) claim(ctx context.Context, debugRunID, debugRunPrefix string, limit, leaseSeconds int, recovery *AbeeDailySummaryJob, chatIDs []string) ([]AbeeDailySummaryJob, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("Abee daily summary job repository is not configured")
	}
	if limit < 1 || limit > 100 || leaseSeconds < 1 || leaseSeconds > 900 {
		return nil, fmt.Errorf("valid Abee daily summary claim limit and lease are required")
	}
	jobs := make([]AbeeDailySummaryJob, 0, limit)
	debugFilter := " AND lark_abee_daily_summary_jobs.group_scope = 'auto_requirement'"
	filterArgs := []any{}
	if debugRunID != "" {
		debugFilter += " AND run_kind = 'debug' AND debug_run_id = ?"
		filterArgs = append(filterArgs, debugRunID)
	} else if debugRunPrefix != "" {
		debugFilter += " AND run_kind = 'debug' AND (debug_run_id = ? OR left(debug_run_id, length(?) + 1) = ? || '-')"
		filterArgs = append(filterArgs, debugRunPrefix, debugRunPrefix, debugRunPrefix)
	} else if r.testChatID != "" {
		debugFilter += " AND lark_abee_daily_summary_jobs.environment = ? AND lark_abee_daily_summary_jobs.app_id = ? AND lark_abee_daily_summary_jobs.chat_id = ? AND run_kind = 'daily'"
		filterArgs = append(filterArgs, r.testEnvironment, r.testAppID, r.testChatID)
	} else if r.testEnvironment != "" && r.testAppID != "" {
		debugFilter += " AND lark_abee_daily_summary_jobs.environment = ? AND lark_abee_daily_summary_jobs.app_id = ? AND run_kind = 'daily'"
		filterArgs = append(filterArgs, r.testEnvironment, r.testAppID)
	}
	if r.recurringDebugClaim && r.requirementScope != nil {
		scope := r.requirementScope
		if !scope.active() {
			return nil, nil
		}
		if debugRunPrefix != scope.prefix {
			return nil, fmt.Errorf("daily debug requirement campaign mismatch")
		}
		qualifier, args := scope.jobQualifier("lark_abee_daily_summary_jobs")
		debugFilter += " AND " + qualifier
		filterArgs = append(filterArgs, args...)
	}
	if r.recurringDebugClaim {
		bindingPredicate := "binding.bind_source='auto'"
		if r.requirementScope != nil {
			bindingPredicate = r.requirementScope.bindingPredicate("binding")
		}
		debugFilter += ` AND environment = ? AND app_id = ? AND debug_run_id = ? || '-' || to_char(window_start AT TIME ZONE 'Asia/Taipei', 'YYYYMMDD-HH24MI')
 AND EXISTS (SELECT 1 FROM lark_abee_daily_thread_coverage coverage
  WHERE coverage.environment=lark_abee_daily_summary_jobs.environment
   AND coverage.app_id=lark_abee_daily_summary_jobs.app_id
   AND coverage.chat_id=lark_abee_daily_summary_jobs.chat_id
   AND coverage.covered_until>=lark_abee_daily_summary_jobs.window_start
   AND coverage.covered_from<=(SELECT date_trunc('day',MIN(binding.created_at) AT TIME ZONE 'Asia/Shanghai') AT TIME ZONE 'Asia/Shanghai'
    FROM lark_chat_bindings binding WHERE binding.chat_id=lark_abee_daily_summary_jobs.chat_id
     AND binding.object_type='requirement' AND ` + bindingPredicate + ` AND binding.deleted_at IS NULL))
 AND NOT EXISTS (SELECT 1 FROM lark_abee_daily_summary_jobs prior
  WHERE prior.environment=lark_abee_daily_summary_jobs.environment AND prior.app_id=lark_abee_daily_summary_jobs.app_id
   AND prior.chat_id=lark_abee_daily_summary_jobs.chat_id AND prior.group_scope='auto_requirement' AND prior.run_kind='debug'
   AND prior.debug_run_id=? || '-' || to_char(prior.window_start AT TIME ZONE 'Asia/Taipei', 'YYYYMMDD-HH24MI')
   AND prior.window_start<lark_abee_daily_summary_jobs.window_start
   AND ((prior.status='PENDING' AND prior.available_at<=now()) OR (prior.status='CLAIMED' AND prior.locked_until>now())))`
		filterArgs = append(filterArgs, r.testEnvironment, r.testAppID, debugRunPrefix, debugRunPrefix)
	}
	if recovery != nil {
		debugFilter += " AND environment = ? AND app_id = ? AND window_start = ? AND window_end = ? AND chat_id IN ?"
		filterArgs = append(filterArgs, recovery.Environment, recovery.AppID, recovery.WindowStart.UTC(), recovery.WindowEnd.UTC(), chatIDs)
	}
	args := append(append([]any{}, filterArgs...), filterArgs...)

	query := fmt.Sprintf(`
WITH exhausted AS (
    UPDATE lark_abee_daily_summary_jobs
    SET status = 'FAILED_FINAL', phase = 'DONE', locked_until = NULL,
        last_error_code = CASE WHEN status = 'CLAIMED' THEN 'LEASE_EXHAUSTED' ELSE 'RETRY_LIMIT_REACHED' END,
        updated_at = now()
    WHERE ((status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND available_at <= now())
           OR (status = 'CLAIMED' AND locked_until <= now()))
      AND attempt_count - interruption_count >= %d
      AND NOT (`+dailyReplayAllowanceSQL("", "attempt_count - interruption_count", dailyReplayGeneration, maxAbeeDailySummaryAttempts)+`)
      %s
      AND (run_kind = 'debug' OR EXISTS (
          SELECT 1 FROM lark_abee_daily_thread_coverage AS coverage
          WHERE coverage.environment = lark_abee_daily_summary_jobs.environment
            AND coverage.app_id = lark_abee_daily_summary_jobs.app_id
            AND coverage.chat_id = lark_abee_daily_summary_jobs.chat_id
            AND coverage.covered_until >= lark_abee_daily_summary_jobs.window_start
            AND coverage.covered_from <= (
                SELECT date_trunc('day', MIN(binding.created_at) AT TIME ZONE 'Asia/Shanghai')
                       AT TIME ZONE 'Asia/Shanghai' FROM lark_chat_bindings AS binding
                WHERE binding.chat_id = lark_abee_daily_summary_jobs.chat_id
                  AND binding.object_type = 'requirement'
                  AND binding.bind_source = 'auto' AND binding.deleted_at IS NULL
            )
      ))
    RETURNING id
), candidates AS (
    SELECT lark_abee_daily_summary_jobs.id
    FROM lark_abee_daily_summary_jobs
    WHERE ((status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND available_at <= now())
           OR (status = 'CLAIMED' AND locked_until <= now()))
      AND (attempt_count - interruption_count < %d OR `+dailyReplayAllowanceSQL("", "attempt_count - interruption_count", dailyReplayGeneration, maxAbeeDailySummaryAttempts)+`)
      %s
      -- Preserve first-attempt order and active ownership only. Deferred retry,
      -- incomplete input and buffered delivery must not hold later windows.
      AND (lark_abee_daily_summary_jobs.run_kind <> 'daily' OR NOT EXISTS (
          SELECT 1 FROM lark_abee_daily_summary_jobs AS related
          WHERE related.environment = lark_abee_daily_summary_jobs.environment
            AND related.app_id = lark_abee_daily_summary_jobs.app_id
            AND related.chat_id = lark_abee_daily_summary_jobs.chat_id
            AND related.run_kind = 'daily'
            AND related.group_scope = 'auto_requirement'
            AND related.id <> lark_abee_daily_summary_jobs.id
            AND ((related.status = 'CLAIMED' AND related.locked_until > now())
                 OR (related.window_start < lark_abee_daily_summary_jobs.window_start
                     AND related.status = 'PENDING' AND related.available_at <= now()))
      ))
      AND (run_kind = 'debug' OR EXISTS (
          SELECT 1 FROM lark_abee_daily_thread_coverage AS coverage
          WHERE coverage.environment = lark_abee_daily_summary_jobs.environment
            AND coverage.app_id = lark_abee_daily_summary_jobs.app_id
            AND coverage.chat_id = lark_abee_daily_summary_jobs.chat_id
            AND coverage.covered_until >= lark_abee_daily_summary_jobs.window_start
            AND coverage.covered_from <= (
                SELECT date_trunc('day', MIN(binding.created_at) AT TIME ZONE 'Asia/Shanghai')
                       AT TIME ZONE 'Asia/Shanghai' FROM lark_chat_bindings AS binding
                WHERE binding.chat_id = lark_abee_daily_summary_jobs.chat_id
                  AND binding.object_type = 'requirement'
                  AND binding.bind_source = 'auto' AND binding.deleted_at IS NULL
            )
      ))
    ORDER BY available_at ASC, created_at ASC, id ASC
    LIMIT ? FOR UPDATE SKIP LOCKED
)
UPDATE lark_abee_daily_summary_jobs AS jobs
SET status = 'CLAIMED', locked_until = now() + make_interval(secs => ?),
    attempt_count = attempt_count + 1, updated_at = now()
FROM candidates
WHERE jobs.id = candidates.id
RETURNING jobs.id::text, jobs.environment, jobs.app_id, jobs.chat_id, jobs.local_date,
          jobs.run_kind, jobs.debug_run_id, jobs.window_start, jobs.window_end,
		  jobs.group_scope, jobs.membership_generation, jobs.membership_joined_at,
		  jobs.status, jobs.phase, jobs.attempt_count, jobs.interruption_count, jobs.locked_until, jobs.last_error_code, jobs.delivery_draft`,
		maxAbeeDailySummaryAttempts, debugFilter, maxAbeeDailySummaryAttempts, debugFilter)
	args = append(args, limit, leaseSeconds)
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&jobs).Error; err != nil {
		return nil, fmt.Errorf("claim Abee daily summary jobs: %w", err)
	}
	return jobs, nil
}

// SetPhase updates progress without releasing the claim lease.
func (r *abeeDailySummaryJobRepository) SetPhase(ctx context.Context, job AbeeDailySummaryJob, phase string) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("Abee daily summary job repository is not configured")
	}
	if err := validateClaimedAbeeDailySummaryJob(job); err != nil {
		return false, err
	}
	if !validAbeeDailySummaryPhase(phase) || phase == "DONE" {
		return false, fmt.Errorf("invalid Abee daily summary phase")
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs
	SET phase = ?, updated_at = now()
WHERE id = ?::uuid AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`,
		phase, job.ID, job.AttemptCount)
	if result.Error != nil {
		return false, fmt.Errorf("update Abee daily summary job phase: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (r *abeeDailySummaryJobRepository) ExtendLease(ctx context.Context, job AbeeDailySummaryJob, leaseSeconds int) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("Abee daily summary job repository is not configured")
	}
	if err := validateClaimedAbeeDailySummaryJob(job); err != nil {
		return false, err
	}
	if leaseSeconds < 1 || leaseSeconds > 900 {
		return false, fmt.Errorf("valid Abee daily summary lease is required")
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs
SET locked_until = now() + make_interval(secs => ?), updated_at = now()
WHERE id = ?::uuid AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`,
		leaseSeconds, job.ID, job.AttemptCount)
	if result.Error != nil {
		return false, fmt.Errorf("extend Abee daily summary job lease: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

// Finish releases the claim. RETRYABLE and INCOMPLETE jobs become eligible at
// availableAt; terminal outcomes become ineligible for automatic claim.
func (r *abeeDailySummaryJobRepository) Finish(ctx context.Context, job AbeeDailySummaryJob, status string, availableAt time.Time, errorCode string) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("Abee daily summary job repository is not configured")
	}
	if err := validateClaimedAbeeDailySummaryJob(job); err != nil {
		return false, err
	}
	if !validAbeeDailySummaryFinishStatus(status) || status == "SENT" || status == "NO_CHANGE" ||
		(status == "RETRYABLE" && availableAt.IsZero() && !job.LastProcessingAttempt()) {
		return false, fmt.Errorf("invalid Abee daily summary finish status or retry time")
	}
	errorCode = strings.TrimSpace(errorCode)
	errorCode = dailyRepairErrorCode(job, errorCode)
	if !validAbeeDailySummaryErrorCode(errorCode) {
		return false, fmt.Errorf("Abee daily summary error code must be a short uppercase identifier")
	}
	if availableAt.IsZero() {
		availableAt = time.Now()
	}
	if (status == "RETRYABLE" || status == "INCOMPLETE") && job.LastProcessingAttempt() {
		status = "FAILED_FINAL"
		availableAt = time.Now()
	}
	// SetPhase advances the persisted claim after this snapshot was obtained.
	// Preserve that stage on a retry; only terminal outcomes become DONE.
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_daily_summary_jobs
SET status = ?, phase = CASE WHEN ? IN ('RETRYABLE', 'INCOMPLETE') THEN phase ELSE 'DONE' END,
    available_at = ?, last_error_code = ?, locked_until = NULL, updated_at = now()
WHERE id = ?::uuid AND status = 'CLAIMED' AND attempt_count = ? AND locked_until > now()`,
		status, status, availableAt.UTC(), errorCode, job.ID, job.AttemptCount)
	if result.Error != nil {
		return false, fmt.Errorf("finish Abee daily summary job: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func validateClaimedAbeeDailySummaryJob(job AbeeDailySummaryJob) error {
	if strings.TrimSpace(job.ID) == "" || job.AttemptCount < 1 || job.InterruptionCount < 0 || job.InterruptionCount >= job.AttemptCount {
		return fmt.Errorf("claimed Abee daily summary job id and attempt are required")
	}
	return nil
}

func validateAbeeDailySummaryJob(job AbeeDailySummaryJob) error {
	if strings.TrimSpace(job.Environment) == "" || strings.TrimSpace(job.AppID) == "" ||
		strings.TrimSpace(job.ChatID) == "" || job.LocalDate.IsZero() ||
		strings.TrimSpace(job.RunKind) == "" || job.WindowStart.IsZero() || job.WindowEnd.IsZero() ||
		!job.WindowStart.Before(job.WindowEnd) {
		return fmt.Errorf("Abee daily summary job identity and valid window are required")
	}
	if job.RunKind != "daily" && job.RunKind != "debug" {
		return fmt.Errorf("Abee daily summary run_kind must be daily or debug")
	}
	if (job.RunKind == "daily" && strings.TrimSpace(job.DebugRunID) != "") ||
		(job.RunKind == "debug" && strings.TrimSpace(job.DebugRunID) == "") {
		return fmt.Errorf("Abee daily summary debug_run_id must match run_kind")
	}
	if job.RunKind == "daily" {
		utc8 := time.FixedZone("UTC+08:00", 8*60*60)
		dayStart := time.Date(job.LocalDate.Year(), job.LocalDate.Month(), job.LocalDate.Day(), 0, 0, 0, 0, utc8)
		if !job.WindowStart.Equal(dayStart) || !job.WindowEnd.Equal(dayStart.AddDate(0, 0, 1)) {
			return fmt.Errorf("daily Abee summary job must cover one complete UTC+08:00 natural day")
		}
	}
	return nil
}

func validAbeeDailySummaryFinishStatus(status string) bool {
	switch status {
	case "RETRYABLE", "INCOMPLETE", "NO_CHANGE", "SENT", "SEND_UNKNOWN", "FAILED_FINAL", "CANCELLED":
		return true
	default:
		return false
	}
}

func validAbeeDailySummaryErrorCode(code string) bool {
	if len(code) > 64 {
		return false
	}
	for _, r := range code {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

func validAbeeDailySummaryPhase(phase string) bool {
	switch phase {
	case "COLLECTING", "VERIFYING", "GENERATING", "SENDING", "DONE":
		return true
	default:
		return false
	}
}
