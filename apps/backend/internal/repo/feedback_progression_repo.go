package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// A durable status subscription for one processing generation. Observation
// continues after completion; only an explicitly submitted processing node
// can advance. Callback payloads never decide a transition.
type FeedbackProgressionJob struct {
	ID                   string `gorm:"primaryKey"`
	FeedbackID           string
	ProcessingGeneration int64
	SubmittedBy          *string
	Status               string
	RetryCount           int
	LastError            string
	RequestID            string
	LastRevision         string
	LastState            string
	NextRetryAt          time.Time
	UpdatedAt            time.Time
}

func (FeedbackProgressionJob) TableName() string { return "feedback_progression_jobs" }

type FeedbackDependency struct {
	ID, Kind, Number, Title, SpaceID, Status string
	LinkID, Source                           string
	Deleted, Missing                         bool
	UpdatedAt                                time.Time
}

type FeedbackProgressionRepository struct{ DB *gorm.DB }

func NewFeedbackProgressionRepository(db *gorm.DB) *FeedbackProgressionRepository {
	return &FeedbackProgressionRepository{DB: db}
}

func (r *FeedbackProgressionRepository) Schedule(ctx context.Context, row *FeedbackTicketRecord, submitted ...bool) error {
	if row.DeletedAt != nil || row.TerminatedAt != nil {
		return r.DB.WithContext(ctx).Model(&FeedbackProgressionJob{}).Where("feedback_id=?", row.ID).Updates(map[string]any{"status": "obsolete", "updated_at": time.Now().UTC()}).Error
	}
	now := time.Now().UTC()
	targets, err := r.Dependencies(ctx, row, false)
	if err != nil {
		return err
	}
	if len(targets) == 0 && (!row.ProcessingSubmitted || row.Stage != "processing") {
		return nil
	}
	job := FeedbackProgressionJob{ID: uuid.NewString(), FeedbackID: row.ID, ProcessingGeneration: row.ProcessingGeneration, Status: "pending", SubmittedBy: &row.UpdatedBy, LastRevision: FeedbackDependencyRevision(targets), LastState: FeedbackDependencyState(targets), NextRetryAt: now, UpdatedAt: now}
	updates := map[string]any{"status": "pending", "next_retry_at": now, "updated_at": now, "retry_count": 0, "last_error": ""}
	if len(submitted) > 0 && submitted[0] {
		updates["submitted_by"] = row.UpdatedBy
	}
	return r.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "feedback_id"}, {Name: "processing_generation"}}, DoUpdates: clause.Assignments(updates)}).Create(&job).Error
}

// Existing links acquire a baseline without replaying historical messages.
// Reuse the existing queue; never submit or advance an old draft here.
func (r *FeedbackProgressionRepository) EnsureLinkedSubscriptions(ctx context.Context, limit int) error {
	return r.DB.WithContext(ctx).Exec(`
		INSERT INTO feedback_progression_jobs (id, feedback_id, processing_generation, status, next_retry_at, updated_at)
		SELECT gen_random_uuid(), f.id, f.processing_generation, 'pending', now(), now()
		FROM feedback_tickets f
		WHERE f.deleted_at IS NULL AND f.terminated_at IS NULL AND EXISTS (SELECT 1 FROM feedback_links l WHERE l.feedback_id=f.id AND l.deleted_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM feedback_progression_jobs j WHERE j.feedback_id=f.id AND j.processing_generation=f.processing_generation)
		ORDER BY f.created_at, f.id LIMIT ?
		ON CONFLICT (feedback_id, processing_generation) DO NOTHING`, limit).Error
}

func (r *FeedbackProgressionRepository) Due(ctx context.Context, limit int) ([]FeedbackProgressionJob, error) {
	var jobs []FeedbackProgressionJob
	err := r.DB.WithContext(ctx).Where(`EXISTS (SELECT 1 FROM feedback_tickets active_feedback WHERE active_feedback.id=feedback_progression_jobs.feedback_id AND active_feedback.deleted_at IS NULL AND active_feedback.terminated_at IS NULL)
        AND next_retry_at <= ? AND (status IN ('pending','waiting','retry') OR
		(status IN ('done','blocked','obsolete') AND EXISTS (SELECT 1 FROM feedback_tickets f JOIN feedback_links l ON l.feedback_id=f.id AND l.deleted_at IS NULL WHERE f.id=feedback_progression_jobs.feedback_id AND f.processing_generation=feedback_progression_jobs.processing_generation)))`, time.Now().UTC()).Order("next_retry_at, id").Limit(limit).Find(&jobs).Error
	return jobs, err
}
func (r *FeedbackProgressionRepository) Lock(ctx context.Context, id string) (*FeedbackProgressionJob, error) {
	var job FeedbackProgressionJob
	err := r.DB.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&job).Error
	return &job, err
}
func (r *FeedbackProgressionRepository) Save(ctx context.Context, job *FeedbackProgressionJob) error {
	job.UpdatedAt = time.Now().UTC()
	return r.DB.WithContext(ctx).Save(job).Error
}

// Locks are ordered by target ID. The feedback row must already be locked, so
// association edits and concurrent completion/reopen cannot race the gate.
func (r *FeedbackProgressionRepository) Dependencies(ctx context.Context, row *FeedbackTicketRecord, lock bool) ([]FeedbackDependency, error) {
	var links []FeedbackLinkRecord
	if err := r.DB.WithContext(ctx).Where("feedback_id = ? AND deleted_at IS NULL", row.ID).Order("COALESCE(requirement_id, bug_id)").Find(&links).Error; err != nil {
		return nil, err
	}
	result := make([]FeedbackDependency, 0, len(links))
	for _, link := range links {
		target := FeedbackDependency{LinkID: link.ID, Source: link.Source}
		query := r.DB.WithContext(ctx)
		if lock {
			query = query.Clauses(clause.Locking{Strength: "SHARE", Table: clause.Table{Name: clause.CurrentTable}})
		}
		if link.RequirementID != nil && link.BugID == nil {
			target.ID, target.Kind = *link.RequirementID, "requirement"
			query = query.Table("requirements").Select("requirements.id, requirement_no AS number, title, status, requirements.updated_at, (requirements.deleted_at IS NOT NULL) AS deleted, COALESCE((SELECT space_id::text FROM projects WHERE id = requirements.project_id AND deleted_at IS NULL), '') AS space_id").Where("requirements.id = ?", target.ID)
		} else if link.BugID != nil && link.RequirementID == nil {
			target.ID, target.Kind = *link.BugID, "bug"
			// The parent fallback keeps links made before candidate and write scopes were aligned usable.
			query = query.Table("bugs").Select(`bugs.id, bug_no AS number, title, status, bugs.updated_at, (bugs.deleted_at IS NOT NULL) AS deleted,
				COALESCE(bugs.space_id::text,
					CASE WHEN `+model.BugPrimaryBusinessInSpaceSQL("bugs.primary_business_id::text", "?")+` THEN ?::text END,
					(SELECT p.space_id::text FROM requirements r JOIN projects p ON r.project_id = p.id
					 WHERE r.id = bugs.requirement_id AND r.deleted_at IS NULL AND p.deleted_at IS NULL), '') AS space_id`,
				row.SpaceID, row.SpaceID).Where("bugs.id = ?", target.ID)
		} else {
			return nil, fmt.Errorf("invalid feedback association %s", link.ID)
		}
		err := query.Take(&target).Error
		if err == gorm.ErrRecordNotFound {
			target.Missing = true
		} else if err != nil {
			return nil, err
		}
		// A dependency revision describes an instant, independently of connection timezone.
		target.UpdatedAt = target.UpdatedAt.UTC()
		result = append(result, target)
	}
	return result, nil
}

func FeedbackDependencyRevision(targets []FeedbackDependency) string {
	type state struct {
		ID, Kind, Status string
		Deleted, Missing bool
		UpdatedAt        time.Time
	}
	states := make([]state, 0, len(targets))
	for _, t := range targets {
		states = append(states, state{t.ID, t.Kind, t.Status, t.Deleted, t.Missing, t.UpdatedAt})
	}
	raw, _ := json.Marshal(states)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// Ignore titles and unrelated edits when deciding whether to send a status notice.
func FeedbackDependencyState(targets []FeedbackDependency) string {
	copy := append([]FeedbackDependency{}, targets...)
	for i := range copy {
		copy[i].UpdatedAt = time.Time{}
	}
	return FeedbackDependencyRevision(copy)
}
