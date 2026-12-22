package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

var abeeTodoDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// AbeeTodoRun is an inference receipt, not authorization to create a Lark task.
// It stores no message body or raw model reply; durable material storage still
// needs to be connected before production processing.
type AbeeTodoRun struct {
	ResourcePartition    string     `gorm:"column:resource_partition"`
	ID                   string     `gorm:"column:id"`
	Environment          string     `gorm:"column:environment"`
	AppID                string     `gorm:"column:app_id"`
	ChatID               string     `gorm:"column:chat_id"`
	MembershipGeneration int        `gorm:"column:membership_generation"`
	RunKind              string     `gorm:"column:run_kind"`
	DebugRunID           string     `gorm:"column:debug_run_id"`
	SourceEditMessageID  string     `gorm:"column:source_edit_message_id"`
	WindowStart          time.Time  `gorm:"column:window_start"`
	WindowEnd            time.Time  `gorm:"column:window_end"`
	EvidenceDigest       string     `gorm:"column:evidence_digest"`
	ContractDigest       string     `gorm:"column:contract_digest"`
	ReviewDigest         string     `gorm:"column:review_digest"`
	ReviewDisposition    string     `gorm:"column:review_disposition"`
	ReviewedAt           time.Time  `gorm:"column:reviewed_at"`
	SubmittedAt          *time.Time `gorm:"column:submitted_at"`
}

type AbeeTodoRunReviewState struct {
	SourceFailures string     `gorm:"column:source_failures"`
	Digest         string     `gorm:"column:review_digest"`
	Disposition    string     `gorm:"column:review_disposition"`
	ReviewedAt     time.Time  `gorm:"column:reviewed_at"`
	SubmittedAt    *time.Time `gorm:"column:submitted_at"`
}

type AbeeTodoRunRepository struct {
	db                   *gorm.DB
	maxInferenceAttempts int
}

func NewAbeeTodoRunRepository(db *gorm.DB, limits ...int) *AbeeTodoRunRepository {
	limit := 4
	if len(limits) > 0 && limits[0] > 0 {
		limit = limits[0]
	}
	if limit > 20 {
		limit = 20
	}
	return &AbeeTodoRunRepository{db: db, maxInferenceAttempts: limit}
}

// Charge before invoking either expert. A crash cannot refund the attempt;
// submitted/business-terminal receipts never spend again. New evidence has its
// own immutable run identity and budget; historical attempts are never reset.
func (r *AbeeTodoRunRepository) ReserveInferenceAttempt(ctx context.Context, id, environment, app, digest string) (bool, error) {
	if r == nil || r.db == nil || id == "" || environment == "" || app == "" || !abeeTodoDigestPattern.MatchString(digest) {
		return false, fmt.Errorf("inference budget requires exact frozen scope")
	}
	limit := r.maxInferenceAttempts
	if limit <= 0 {
		limit = 4
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todo_runs SET inference_attempt_count=inference_attempt_count+1
 WHERE id=?::uuid AND environment=? AND app_id=? AND evidence_digest=? AND review_disposition IS NULL AND submitted_at IS NULL AND inference_attempt_count<?`, id, environment, app, digest, limit)
	return result.RowsAffected == 1, result.Error
}

// Load returns the immutable window and its review receipt for a claimed item.
// Both app coordinates are required so a guessed run ID cannot cross tenants.
func (r *AbeeTodoRunRepository) Load(ctx context.Context, id, environment, appID string) (AbeeTodoRun, error) {
	if r == nil || r.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(environment) == "" ||
		strings.TrimSpace(appID) == "" || id != strings.TrimSpace(id) ||
		environment != strings.TrimSpace(environment) || appID != strings.TrimSpace(appID) {
		return AbeeTodoRun{}, fmt.Errorf("Abee TODO run load requires exact app scope")
	}
	var run AbeeTodoRun
	result := r.db.WithContext(ctx).Raw(`SELECT id, environment, app_id, chat_id, membership_generation,
    run_kind, debug_run_id, window_start, window_end, evidence_digest, contract_digest,
    source_edit_message_id, coalesce(review_digest, '') AS review_digest,
    coalesce(review_disposition, '') AS review_disposition,
    reviewed_at, submitted_at, resource_partition::text AS resource_partition
FROM lark_abee_group_todo_runs WHERE id = ?::uuid AND environment = ? AND app_id = ?`,
		id, environment, appID).Scan(&run)
	if result.Error != nil {
		return AbeeTodoRun{}, fmt.Errorf("load Abee TODO run: %w", result.Error)
	}
	if result.RowsAffected != 1 || run.ID == "" {
		return AbeeTodoRun{}, fmt.Errorf("Abee TODO run is outside app scope")
	}
	return run, nil
}

func validAbeeTodoRun(run AbeeTodoRun) bool {
	if strings.TrimSpace(run.Environment) == "" || run.Environment != strings.TrimSpace(run.Environment) ||
		strings.TrimSpace(run.AppID) == "" || run.AppID != strings.TrimSpace(run.AppID) ||
		strings.TrimSpace(run.ChatID) == "" || run.ChatID != strings.TrimSpace(run.ChatID) ||
		run.MembershipGeneration < 1 || run.WindowStart.IsZero() || !run.WindowStart.Before(run.WindowEnd) ||
		run.SourceEditMessageID != strings.TrimSpace(run.SourceEditMessageID) ||
		!abeeTodoDigestPattern.MatchString(run.EvidenceDigest) || !abeeTodoDigestPattern.MatchString(run.ContractDigest) {
		return false
	}
	return (run.RunKind == "daily" && run.DebugRunID == "") ||
		(run.RunKind == "debug" && run.Environment == "test" && run.DebugRunID != "" && run.DebugRunID == strings.TrimSpace(run.DebugRunID))
}

// Freeze returns the same run identity on an exact replay. A changed evidence
// or expert contract creates a new revision of the window, so normal source
// edits and expert deployments can be re-evaluated without overwriting history.
func (r *AbeeTodoRunRepository) Freeze(ctx context.Context, run AbeeTodoRun) (string, error) {
	if r == nil || r.db == nil || !validAbeeTodoRun(run) {
		return "", fmt.Errorf("Abee TODO run requires exact scope, window and digests")
	}
	if run.ResourcePartition == "" {
		run.ResourcePartition = "{}"
	}
	var row struct {
		ID string `gorm:"column:id"`
	}
	result := r.db.WithContext(ctx).Raw(`
INSERT INTO lark_abee_group_todo_runs (
    environment, app_id, chat_id, membership_generation, run_kind, debug_run_id,
    window_start, window_end, evidence_digest, contract_digest, source_edit_message_id, resource_partition
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb)
ON CONFLICT (environment, app_id, chat_id, membership_generation, run_kind, debug_run_id, window_start, window_end, evidence_digest, contract_digest)
DO UPDATE SET evidence_digest = lark_abee_group_todo_runs.evidence_digest
WHERE lark_abee_group_todo_runs.source_edit_message_id=EXCLUDED.source_edit_message_id
RETURNING id`, run.Environment, run.AppID, run.ChatID, run.MembershipGeneration,
		run.RunKind, run.DebugRunID, run.WindowStart.UTC(), run.WindowEnd.UTC(),
		run.EvidenceDigest, run.ContractDigest, run.SourceEditMessageID, run.ResourcePartition).Scan(&row)
	if result.Error != nil {
		return "", fmt.Errorf("freeze Abee TODO run: %w", result.Error)
	}
	if result.RowsAffected != 1 || row.ID == "" {
		return "", fmt.Errorf("Abee TODO run could not freeze its evidence revision")
	}
	return row.ID, nil
}

// LoadReviewState reads the receipt after Freeze. A submitted ready run may be
// replayed without another model call; no_todo and deferred are also terminal
// for this immutable evidence version.
func (r *AbeeTodoRunRepository) LoadReviewState(ctx context.Context, id, environment, appID, evidenceDigest string) (AbeeTodoRunReviewState, error) {
	if r == nil || r.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(environment) == "" ||
		strings.TrimSpace(appID) == "" || !abeeTodoDigestPattern.MatchString(evidenceDigest) {
		return AbeeTodoRunReviewState{}, fmt.Errorf("Abee TODO review state requires exact run scope")
	}
	var state AbeeTodoRunReviewState
	result := r.db.WithContext(ctx).Raw(`SELECT review_digest, review_disposition, reviewed_at, submitted_at,
 coalesce(resource_partition->>'review_source_failures', '{}') AS source_failures
FROM lark_abee_group_todo_runs WHERE id = ?::uuid AND environment = ? AND app_id = ? AND evidence_digest = ?`,
		id, environment, appID, evidenceDigest).Scan(&state)
	if result.Error != nil {
		return AbeeTodoRunReviewState{}, fmt.Errorf("load Abee TODO review state: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return AbeeTodoRunReviewState{}, fmt.Errorf("Abee TODO review state is outside frozen run scope")
	}
	return state, nil
}

// RecordReview is only for outcomes that cannot create items. A ready receipt
// must be written atomically with all accepted creation intents.
func (r *AbeeTodoRunRepository) RecordReview(ctx context.Context, id, environment, appID, evidenceDigest, reviewDigest, disposition string) (time.Time, error) {
	if r == nil || r.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		!abeeTodoDigestPattern.MatchString(evidenceDigest) || !abeeTodoDigestPattern.MatchString(reviewDigest) ||
		(disposition != "deferred" && disposition != "no_todo") {
		return time.Time{}, fmt.Errorf("Abee TODO review receipt requires exact run, digest and disposition")
	}
	var row struct {
		ID         string    `gorm:"column:id"`
		ReviewedAt time.Time `gorm:"column:reviewed_at"`
	}
	result := r.db.WithContext(ctx).Raw(`
UPDATE lark_abee_group_todo_runs
SET review_digest = coalesce(review_digest, ?),
    review_disposition = coalesce(review_disposition, ?),
    reviewed_at = coalesce(reviewed_at, now())
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND evidence_digest = ?
  AND (review_digest IS NULL OR (review_digest = ? AND review_disposition = ?))
RETURNING id, reviewed_at`, reviewDigest, disposition, id, environment, appID, evidenceDigest,
		reviewDigest, disposition).Scan(&row)
	if result.Error != nil {
		return time.Time{}, fmt.Errorf("record Abee TODO review: %w", result.Error)
	}
	if result.RowsAffected != 1 || row.ID == "" || row.ReviewedAt.IsZero() {
		return time.Time{}, fmt.Errorf("Abee TODO review conflicts with frozen run or prior result")
	}
	return row.ReviewedAt, nil
}

// Preserve structured gaps alongside the immutable deferred receipt so a Pod
// restart can reconstruct the same smaller partition without parsing prose.
func (r *AbeeTodoRunRepository) RecordDeferredSources(ctx context.Context, id, environment, app string, failures map[string]string) error {
	if r == nil || r.db == nil || id == "" || environment == "" || app == "" || len(failures) == 0 {
		return fmt.Errorf("deferred sources require exact run scope")
	}
	raw, err := json.Marshal(map[string]any{"review_source_failures": failures})
	if err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todo_runs SET resource_partition=resource_partition || ?::jsonb WHERE id=?::uuid AND environment=? AND app_id=? AND submitted_at IS NULL AND review_disposition IS NULL`, string(raw), id, environment, app)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("deferred source receipt changed concurrently")
	}
	return nil
}
