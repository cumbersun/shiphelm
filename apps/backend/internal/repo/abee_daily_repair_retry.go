package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const dailyTestRepairPrefix = "TEST_REPAIR_"
const dailyTestRepairMaxAttempts = 8

// Only an explicit test/debug repair marker grants a second bounded cycle.
// Formal jobs never inherit a debug repair cycle.
func dailyTestRepairAllowanceSQL(alias, attempts string) string {
	if alias != "" {
		alias += "."
	}
	return fmt.Sprintf("(%senvironment='test' AND %srun_kind='debug' AND left(%slast_error_code,12)='TEST_REPAIR_' AND %s < %d)", alias, alias, alias, attempts, dailyTestRepairMaxAttempts)
}

// A formal replay is granted on an existing terminal, zero-intent job by
// an operator. The generation and preparation grants are not interchangeable.
const dailyReplayGeneration = "DAILY_REPLAY_GENERATION_GRANTED"
const dailyReplayPrepare = "DAILY_REPLAY_PREPARE_GRANTED"

func dailyReplayAllowanceSQL(alias, attempts, grant string, exhausted int) string {
	debug := dailyTestRepairAllowanceSQL(alias, attempts)
	if alias != "" {
		alias += "."
	}
	return fmt.Sprintf("(%s OR (%senvironment IN ('test','prod') AND %srun_kind='daily' AND %slast_error_code='%s' AND (%s)=%d))",
		debug, alias, alias, alias, grant, attempts, exhausted)
}

func dailyTestRepairJob(j AbeeDailySummaryJob) bool {
	return j.Environment == "test" && j.RunKind == "debug" && strings.HasPrefix(j.LastErrorCode, dailyTestRepairPrefix)
}
func dailyJobAttemptLimit(j AbeeDailySummaryJob) int {
	if dailyTestRepairJob(j) {
		return dailyTestRepairMaxAttempts
	}
	return maxAbeeDailySummaryAttempts
}

// LastProcessingAttempt uses the same budget as the durable retry transition.
func (j AbeeDailySummaryJob) LastProcessingAttempt() bool {
	return j.AttemptCount-j.InterruptionCount >= dailyJobAttemptLimit(j)
}

func dailyRepairErrorCode(j AbeeDailySummaryJob, code string) string {
	if dailyTestRepairJob(j) && !strings.HasPrefix(code, dailyTestRepairPrefix) {
		return dailyTestRepairPrefix + code
	}
	return code
}

// A repair is an operator-authorized bounded retry of an existing zero-intent
// test window. It never changes attempts, content, snapshots, tasks or receipts.
type AbeeDailyDebugRepairScope struct {
	Environment string
	AppID       string
	ChatID      string
	Campaign    string
	Start       time.Time
	End         time.Time
}
type AbeeDailyDebugRepairSnapshot struct {
	Job              AbeeDailySummaryJob `gorm:"embedded"`
	UpdatedAt        time.Time           `gorm:"column:updated_at"`
	DeliveryAttempts int                 `gorm:"column:delivery_attempt_count"`
	HasDraft         bool                `gorm:"column:has_draft"`
}
type AbeeDailyDebugRepairRepository struct{ db *gorm.DB }

func NewAbeeDailyDebugRepairRepository(db *gorm.DB) *AbeeDailyDebugRepairRepository {
	return &AbeeDailyDebugRepairRepository{db: db}
}

func validDailyDebugRepairScope(s AbeeDailyDebugRepairScope) bool {
	return s.Environment == "test" && s.AppID != "" && s.AppID == strings.TrimSpace(s.AppID) && strings.HasPrefix(s.ChatID, "oc_") && len(s.ChatID) > 3 && s.ChatID == strings.TrimSpace(s.ChatID) && ordinarySafeRunID.MatchString(s.Campaign) && len(s.Campaign) <= 96 && !s.Start.IsZero() && s.Start.Before(time.Now()) && time.Now().Before(s.End) && s.Start.Before(s.End) && s.End.Sub(s.Start) <= 120*time.Hour
}
func repairableDailyError(code string) bool {
	code = strings.TrimPrefix(code, dailyTestRepairPrefix)
	switch code {
	case "PROCESSING_ERROR", "RETRY_LIMIT_REACHED", "LEASE_EXHAUSTED", "DELIVERY_PRECHECK_FAILED", "DELIVERY_PREPARE_EXHAUSTED", "DELIVERY_FREEZE_FAILED":
		return true
	}
	return false
}
func dailyRepairScopeSQL() string {
	return `j.environment='test' AND j.app_id=? AND j.chat_id=? AND j.run_kind='debug' AND (j.debug_run_id=? OR left(j.debug_run_id,length(?)+1)=? || '-') AND j.window_start>=? AND j.window_end<=? AND j.window_end<=now()`
}
func dailyRepairScopeArgs(s AbeeDailyDebugRepairScope) []any {
	return []any{s.AppID, s.ChatID, s.Campaign, s.Campaign, s.Campaign, s.Start.UTC(), s.End.UTC()}
}
func validDailyRepairSnapshot(s AbeeDailyDebugRepairScope, v AbeeDailyDebugRepairSnapshot) bool {
	j := v.Job
	if j.Status != "FAILED_FINAL" || j.Environment != "test" || j.RunKind != "debug" || j.AppID != s.AppID || j.ChatID != s.ChatID || j.WindowStart.Before(s.Start) || j.WindowEnd.After(s.End) || j.WindowEnd.After(time.Now()) || j.AttemptCount < 1 || j.InterruptionCount < 0 || j.InterruptionCount >= j.AttemptCount || v.UpdatedAt.IsZero() || !repairableDailyError(j.LastErrorCode) {
		return false
	}
	if j.DebugRunID != s.Campaign && !strings.HasPrefix(j.DebugRunID, s.Campaign+"-") {
		return false
	}
	if v.HasDraft {
		return v.DeliveryAttempts >= dailyDraftMaxAttempts && v.DeliveryAttempts < dailyTestRepairMaxAttempts
	}
	n := j.AttemptCount - j.InterruptionCount
	return n >= maxAbeeDailySummaryAttempts && n < dailyTestRepairMaxAttempts
}
func (r *AbeeDailyDebugRepairRepository) Load(ctx context.Context, s AbeeDailyDebugRepairScope, id string) (AbeeDailyDebugRepairSnapshot, error) {
	var out AbeeDailyDebugRepairSnapshot
	if r == nil || r.db == nil || !validDailyDebugRepairScope(s) {
		return out, fmt.Errorf("repair preview requires a live bounded test campaign")
	}
	if _, err := uuid.Parse(id); err != nil {
		return out, fmt.Errorf("exact job UUID required")
	}
	args := []any{id}
	args = append(args, dailyRepairScopeArgs(s)...)
	result := r.db.WithContext(ctx).Raw(`SELECT j.*, (j.delivery_draft IS NOT NULL AND j.delivery_draft<>'null'::jsonb) AS has_draft FROM lark_abee_daily_summary_jobs j WHERE j.id=?::uuid AND `+dailyRepairScopeSQL()+` AND j.status='FAILED_FINAL' AND (j.locked_until IS NULL OR j.locked_until<=now()) AND NOT EXISTS(SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id)`, args...).Scan(&out)
	if result.Error != nil {
		return out, fmt.Errorf("repair preview unavailable: %w", result.Error)
	}
	if result.RowsAffected != 1 || !validDailyRepairSnapshot(s, out) {
		return AbeeDailyDebugRepairSnapshot{}, fmt.Errorf("no repairable zero-intent terminal window in exact scope")
	}
	return out, nil
}
func (r *AbeeDailyDebugRepairRepository) Grant(ctx context.Context, s AbeeDailyDebugRepairScope, v AbeeDailyDebugRepairSnapshot) (bool, error) {
	if r == nil || r.db == nil || !validDailyDebugRepairScope(s) || !validDailyRepairSnapshot(s, v) {
		return false, fmt.Errorf("repair grant requires exact fresh preview and bounded test campaign")
	}
	status := "RETRYABLE"
	if v.HasDraft {
		status = "READY_TO_SEND"
	}
	args := []any{status, v.Job.ID}
	args = append(args, dailyRepairScopeArgs(s)...)
	args = append(args, v.Job.DebugRunID, v.Job.AttemptCount, v.Job.InterruptionCount, v.DeliveryAttempts, v.Job.LastErrorCode, v.UpdatedAt.UTC(), v.HasDraft)
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_daily_summary_jobs j SET status=?,last_error_code='TEST_REPAIR_GRANTED',available_at=now(),locked_until=NULL,delivery_lease_id=NULL,updated_at=clock_timestamp() WHERE j.id=?::uuid AND `+dailyRepairScopeSQL()+` AND j.debug_run_id=? AND j.status='FAILED_FINAL' AND j.attempt_count=? AND j.interruption_count=? AND j.delivery_attempt_count=? AND j.last_error_code=? AND j.updated_at=? AND (j.delivery_draft IS NOT NULL AND j.delivery_draft<>'null'::jsonb)=? AND (j.locked_until IS NULL OR j.locked_until<=now()) AND NOT EXISTS(SELECT 1 FROM lark_abee_daily_summary_send_intents i WHERE i.job_id=j.id)`, args...)
	if result.Error != nil {
		return false, fmt.Errorf("repair grant failed: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}
