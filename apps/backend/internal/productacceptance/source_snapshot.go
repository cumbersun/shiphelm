package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

type sourceReport struct {
	ID, RequirementID, Environment string
	Content                        []byte
	Version                        int64
	SubmissionCount                int
	LastSubmittedAt                *time.Time
	LastSubmittedBy                *string
}

// Archive the report, version and Bug links observed when the pool is built.
// Reuse an existing archive for this completion; later source edits never replace it.
// Missing valid source evidence remains quarantined; SQL failures roll back the pool.
func (s *Store) captureReportSnapshot(ctx context.Context, requirementID, taskID string, completed, observed time.Time, sources []AssetSource) (string, error) {
	var existing struct{ ID string }
	result := s.db.WithContext(ctx).Table("product_acceptance_snapshots").Select("id").Where("work_item_id=? AND completed_at=?", taskID, completed).Limit(1).Find(&existing)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected > 0 {
		return existing.ID, nil
	}
	var report sourceReport
	result = s.db.WithContext(ctx).Raw(`SELECT id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_by FROM work_item_acceptance_reports WHERE work_item_id=? FOR UPDATE`, taskID).Scan(&report)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected == 0 || report.RequirementID != requirementID || report.Environment != "test" || report.SubmissionCount < 1 || report.LastSubmittedAt == nil || report.LastSubmittedAt.After(completed) || report.LastSubmittedBy == nil {
		return "", nil
	}
	if parsed, err := uuid.Parse(*report.LastSubmittedBy); err != nil || parsed == uuid.Nil {
		return "", nil
	}
	var content map[string]json.RawMessage
	if json.Unmarshal(report.Content, &content) != nil || content == nil {
		return "", nil
	}
	version := report.Version
	if version < 1 {
		return "", nil
	}
	bugIDs := []string{}
	if err := s.db.WithContext(ctx).Table("work_item_acceptance_report_bugs").Where("report_id=?", report.ID).Order("sort_order,bug_id").Pluck("bug_id", &bugIDs).Error; err != nil {
		return "", err
	}
	assets, err := s.freezeReportAssets(ctx, report.Content, *report.LastSubmittedBy, observed, sources)
	if errors.Is(err, ErrSnapshotEvidenceUnavailable) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	assetJSON, err := json.Marshal(assets)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(struct {
		Report json.RawMessage `json:"report"`
		BugIDs []string        `json:"bugIds"`
	}{json.RawMessage(report.Content), bugIDs})
	if err != nil {
		return "", err
	}
	row := map[string]any{"id": uuid.NewString(), "requirement_id": requirementID, "work_item_id": taskID, "report_id": report.ID, "report_version": version, "submitted_by": *report.LastSubmittedBy, "submitted_at": *report.LastSubmittedAt, "completed_at": completed, "content": string(payload), "attachments": string(assetJSON), "created_at": observed}
	if err := s.db.WithContext(ctx).Table("product_acceptance_snapshots").Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
		return "", err
	}
	if err := s.db.WithContext(ctx).Table("product_acceptance_snapshots").Select("id").Where("work_item_id=? AND completed_at=?", taskID, completed).Take(&existing).Error; err != nil {
		return "", err
	}
	return existing.ID, nil
}
