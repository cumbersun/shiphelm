package productacceptance

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
	"time"
)

func testBootstrapCandidates(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	project, business, pd := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := db.Exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO business(id) VALUES (?)`, business).Error; err != nil {
		t.Fatal(err)
	}
	observed := time.Date(2026, 11, 5, 4, 0, 0, 0, time.UTC)
	ids := []string{}
	old := uuid.NewString()
	for i := 0; i < 202; i++ {
		id := uuid.NewString()
		completed := observed.Add(-time.Hour)
		if i == 201 {
			id = old
			completed = observed.AddDate(0, 0, -7)
		} else {
			ids = append(ids, id)
		}
		if err := db.Exec(`INSERT INTO requirements(id,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,'REQ-BOOTSTRAP','bootstrap',?,?,'L2')`, id, project, business).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO work_items(id,requirement_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,'PD验收','task','completed',?)`, uuid.NewString(), id, pd, completed).Error; err != nil {
			t.Fatal(err)
		}
	}
	var beforeEvents int64
	db.Table("acceptance_test_events").Count(&beforeEvents)
	progress, err := store.BootstrapCandidates(ctx, BootstrapInput{InitialWeekStart: "2026-11-02", Source: SourceOptions{Schedule: "17:00"}, Now: func() time.Time { return observed }})
	if err != nil || progress.Refreshed < 201 {
		t.Fatalf("bootstrap %+v %v", progress, err)
	}
	var captured, excluded, events int64
	db.Table("product_acceptance_candidates").Where("requirement_id IN ? AND state='quarantined'", ids).Count(&captured)
	db.Table("product_acceptance_candidates").Where("requirement_id=?", old).Count(&excluded)
	db.Table("acceptance_test_events").Count(&events)
	if captured != 201 || excluded != 0 || events != beforeEvents {
		t.Fatalf("pagination/scope/blind boundary captured=%d old=%d events=%d->%d", captured, excluded, beforeEvents, events)
	}
	var revision int64
	db.Table("product_acceptance_candidates").Select("revision").Where("requirement_id=?", ids[0]).Scan(&revision)
	if _, err := store.BootstrapCandidates(ctx, BootstrapInput{InitialWeekStart: "2026-11-02", Source: SourceOptions{Schedule: "17:00"}, Now: func() time.Time { return observed.Add(time.Minute) }}); err != nil {
		t.Fatal(err)
	}
	var after int64
	db.Table("product_acceptance_candidates").Select("revision").Where("requirement_id=?", ids[0]).Scan(&after)
	if after != revision {
		t.Fatal("bootstrap retry changed unchanged source history")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.BootstrapCandidates(canceled, BootstrapInput{InitialWeekStart: "2026-11-02", Source: SourceOptions{Schedule: "17:00"}, Now: func() time.Time { return observed }}); err == nil {
		t.Fatal("canceled bootstrap marked ready")
	}
}
