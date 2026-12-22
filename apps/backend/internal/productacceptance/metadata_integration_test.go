package productacceptance

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
)

func testMetadataMutations(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	store.now = func() time.Time { return time.Date(2026, 11, 5, 7, 0, 0, 0, time.UTC) }
	req, _ := seedManagementCandidate(t, db, store)
	var pmo, reviewer string
	db.Raw(`SELECT id FROM users WHERE user_key='pmo-key'`).Scan(&pmo)
	db.Raw(`SELECT id FROM users WHERE user_key='owner-a'`).Scan(&reviewer)
	writer := func(tx *gorm.DB, e Event) error {
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	created, err := store.CreateManualReview(ctx, ManagementActor{UserID: pmo, CanManage: true}, ManualReviewInput{RequirementID: req, Role: Owner, ReviewerID: reviewer, Reason: "metadata fixture", IdempotencyKey: "metadata-create"}, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, writer)
	if err != nil {
		t.Fatal(err)
	}
	p, estimate := "P1", 2.3
	input := ActionInput{MissionID: created.MissionID, ActorID: reviewer, Action: Edit, Priority: &p, EstimateDays: &estimate, ExpectedResultVersion: 0, IdempotencyKey: "metadata-edit"}
	stale := input
	stale.ExpectedResultVersion = 1
	stale.IdempotencyKey = "metadata-stale-result"
	if _, err := store.ApplyAction(ctx, stale, writer); !errors.Is(err, ErrConflict) {
		t.Fatalf("metadata ignored result version: %v", err)
	}
	actual, err := store.ApplyAction(ctx, input, func(tx *gorm.DB, e Event) error {
		if e.Type != "product_acceptance.mission_changed" || e.MissionChange == nil {
			t.Fatalf("metadata leaked source event %+v", e)
		}
		return writer(tx, e)
	})
	if err != nil || actual.Status != "pending" || actual.ResultVersion != 0 {
		t.Fatalf("metadata %+v %v", actual, err)
	}
	input.ExpectedMissionVersion = 2
	input.IdempotencyKey = "metadata-same"
	same, err := store.ApplyAction(ctx, input, writer)
	if err != nil || same.Changed {
		t.Fatalf("same metadata changed %+v %v", same, err)
	}
	input.Priority = nil
	input.EstimateDays = nil
	input.ClearEstimate = true
	input.IdempotencyKey = "metadata-clear"
	cleared, err := store.ApplyAction(ctx, input, writer)
	if err != nil {
		t.Fatalf("clear estimate %+v %v", cleared, err)
	}
	var row struct {
		EstimateDays *float64
		Priority     string
	}
	if err := db.Table("missions").Where("id=?", created.MissionID).Take(&row).Error; err != nil || row.EstimateDays != nil || row.Priority != "P1" {
		t.Fatalf("clear projection %+v %v", row, err)
	}
	input.ClearEstimate = false
	input.EstimateDays = &estimate
	input.ExpectedMissionVersion = 3
	for _, invalid := range []float64{-1, 1.23} {
		input.IdempotencyKey = "invalid-metadata"
		input.EstimateDays = &invalid
		if _, err := store.ApplyAction(ctx, input, writer); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid estimate %v: %v", invalid, err)
		}
	}
	input.EstimateDays = &estimate
	input.ActorID = pmo
	input.IdempotencyKey = "unauthorized-metadata"
	if _, err := store.ApplyAction(ctx, input, writer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("nonreviewer metadata %v", err)
	}
	input.CanManage = true
	input.IdempotencyKey = "manager-metadata"
	failure := errors.New("outbox failed")
	if _, err := store.ApplyAction(ctx, input, func(*gorm.DB, Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("metadata outbox %v", err)
	}
	if err := db.Table("missions").Where("id=?", created.MissionID).Take(&row).Error; err != nil || row.EstimateDays != nil || row.Priority != "P1" {
		t.Fatal("failed metadata event partially committed", row, err)
	}
}
