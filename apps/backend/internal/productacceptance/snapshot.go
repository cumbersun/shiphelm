package productacceptance

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"time"
)

// CanManage is trusted server authorization, never a request field. Even
// managers use this public report entry only after a role task is committed.
type SnapshotViewer struct {
	UserID    string
	CanManage bool
}
type SnapshotMetadata struct {
	ID            string    `json:"id"`
	RequirementID string    `json:"requirementId"`
	WorkItemID    string    `json:"workItemId"`
	ReportVersion int64     `json:"reportVersion"`
	SubmittedBy   string    `json:"submittedBy"`
	SubmittedAt   time.Time `json:"submittedAt"`
	CompletedAt   time.Time `json:"completedAt"`
}
type Snapshot struct {
	SnapshotMetadata
	Content     json.RawMessage `json:"-" gorm:"type:jsonb"`
	Attachments json.RawMessage `json:"-" gorm:"type:jsonb"`
}

func (Snapshot) TableName() string { return "product_acceptance_snapshots" }
func (s *Store) snapshotRecords(ctx context.Context, req string, viewer SnapshotViewer) *gorm.DB {
	q := s.db.WithContext(ctx).Table("mission_acceptance_records ar").Joins("JOIN missions m ON m.id=ar.mission_id AND m.deleted_at IS NULL AND m.task_type='acceptance'").Where("ar.requirement_id=?", req)
	if !viewer.CanManage {
		q = q.Where("ar.reviewer_id=? AND ar.assignment_state='assigned'", viewer.UserID)
	}
	return q
}
func (s *Store) authorizeSnapshots(ctx context.Context, req string, viewer SnapshotViewer) error {
	if _, err := uuid.Parse(req); err != nil {
		return ErrInvalidInput
	}
	if strings.TrimSpace(viewer.UserID) == "" {
		return ErrForbidden
	}
	var count int64
	if err := s.snapshotRecords(ctx, req, viewer).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrForbidden
	}
	return nil
}
func (s *Store) snapshotRows(ctx context.Context, req string, viewer SnapshotViewer) *gorm.DB {
	record := s.snapshotRecords(ctx, req, viewer).Select("1").Where("ar.snapshot_ids @> jsonb_build_array(sn.id::text)")
	return s.db.WithContext(ctx).Table("product_acceptance_snapshots sn").Where("sn.requirement_id=? AND EXISTS(?)", req, record)
}
func (s *Store) ListSnapshots(ctx context.Context, req string, viewer SnapshotViewer) ([]SnapshotMetadata, error) {
	if err := s.authorizeSnapshots(ctx, req, viewer); err != nil {
		return nil, err
	}
	rows := []SnapshotMetadata{}
	err := s.snapshotRows(ctx, req, viewer).Select("sn.id,sn.requirement_id,sn.work_item_id,sn.report_version,sn.submitted_by,sn.submitted_at,sn.completed_at").Order("sn.completed_at DESC,sn.work_item_id,sn.id").Scan(&rows).Error
	return rows, err
}
func (s *Store) ReadSnapshot(ctx context.Context, req, id string, viewer SnapshotViewer) (*Snapshot, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrInvalidInput
	}
	if err := s.authorizeSnapshots(ctx, req, viewer); err != nil {
		return nil, err
	}
	var row Snapshot
	err := s.snapshotRows(ctx, req, viewer).Where("sn.id=?", id).Select("sn.*").Take(&row).Error
	return &row, err
}

// ReviewContext intentionally excludes the mutable requirement, workflow,
// candidates and unpublished roles. It grants no general requirement access.
type ReviewContext struct {
	RequirementID string             `json:"requirementId"`
	RequirementNo string             `json:"requirementNo"`
	Title         string             `json:"title"`
	SpaceID       string             `json:"spaceId"`
	ReadOnly      bool               `json:"readOnly"`
	Snapshots     []SnapshotMetadata `json:"snapshots"`
}

func (s *Store) ReviewContext(ctx context.Context, req string, viewer SnapshotViewer) (*ReviewContext, error) {
	snapshots, err := s.ListSnapshots(ctx, req, viewer)
	if err != nil {
		return nil, err
	}
	var raw struct{ FrozenFacts json.RawMessage }
	if err := s.snapshotRecords(ctx, req, viewer).Joins("JOIN product_acceptance_selections se ON se.id=ar.selection_id").Select("se.frozen_facts").Order("ar.mission_id").Take(&raw).Error; err != nil {
		return nil, err
	}
	var facts FrozenFacts
	if err := json.Unmarshal(raw.FrozenFacts, &facts); err != nil {
		return nil, err
	}
	return &ReviewContext{RequirementID: req, RequirementNo: facts.RequirementNo, Title: facts.Title, SpaceID: facts.SpaceID, ReadOnly: true, Snapshots: snapshots}, nil
}
