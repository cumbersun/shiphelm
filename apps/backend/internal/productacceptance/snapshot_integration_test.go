package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
	"time"
)

func testSnapshotReadAuthorization(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	var record Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := json.Unmarshal(record.SnapshotIDs, &ids); err != nil || len(ids) == 0 {
		t.Fatal("fixture has no frozen IDs")
	}
	snapshot := ids[0]
	at := time.Now().UTC()
	if err := db.Exec(`INSERT INTO product_acceptance_snapshots(id,requirement_id,work_item_id,report_id,report_version,submitted_by,submitted_at,completed_at,content) VALUES (?,?,?,?,3,?,?,?,'{"report":{"resultHtml":"<p>frozen</p>"},"bugIds":[]}')`, snapshot, record.RequirementID, uuid.NewString(), uuid.NewString(), record.ExecutionPDID, at, at).Error; err != nil {
		t.Fatal(err)
	}
	reviewer := SnapshotViewer{UserID: record.ReviewerID}
	rows, err := store.ListSnapshots(ctx, record.RequirementID, reviewer)
	if err != nil || len(rows) != 1 || rows[0].ID != snapshot {
		t.Fatalf("reviewer list %+v %v", rows, err)
	}
	frozen, err := store.ReadSnapshot(ctx, record.RequirementID, snapshot, reviewer)
	if err != nil || frozen.ReportVersion != 3 {
		t.Fatalf("reviewer frozen %+v %v", frozen, err)
	}
	if _, err := store.ReadSnapshot(ctx, record.RequirementID, snapshot, SnapshotViewer{UserID: uuid.NewString()}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ordinary requirement reader got snapshot: %v", err)
	}
	if _, err := store.ReadSnapshot(ctx, uuid.NewString(), snapshot, reviewer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("cross-requirement snapshot: %v", err)
	}
	if _, err := store.ReadSnapshot(ctx, record.RequirementID, snapshot, SnapshotViewer{UserID: uuid.NewString(), CanManage: true}); err != nil {
		t.Fatalf("designated PMO/admin denied: %v", err)
	}
	privateReq, privateID := uuid.NewString(), uuid.NewString()
	if err := db.Exec(`INSERT INTO product_acceptance_snapshots(id,requirement_id,work_item_id,report_id,report_version,submitted_by,submitted_at,completed_at,content) VALUES (?,?,?,?,1,?,?,?,'{}')`, privateID, privateReq, uuid.NewString(), uuid.NewString(), record.ExecutionPDID, at, at).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadSnapshot(ctx, privateReq, privateID, SnapshotViewer{UserID: record.ExecutionPDID, CanManage: true}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unpublished self snapshot disclosed: %v", err)
	}
	replacement := uuid.NewString()
	if err := db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, replacement, record.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadSnapshot(ctx, record.RequirementID, snapshot, reviewer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("former reviewer retained access: %v", err)
	}
	if _, err := store.ReadSnapshot(ctx, record.RequirementID, snapshot, SnapshotViewer{UserID: replacement}); err != nil {
		t.Fatalf("current reviewer denied: %v", err)
	}
	if err := db.Exec(`UPDATE mission_acceptance_records SET reviewer_id=? WHERE mission_id=?`, record.ReviewerID, record.MissionID).Error; err != nil {
		t.Fatal(err)
	}
}
