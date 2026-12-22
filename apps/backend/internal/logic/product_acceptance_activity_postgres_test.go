package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
)

type rejectMissionAcceptanceOutbox struct {
	repo.ActivityOutboxRepository
	failure error
}

func (r rejectMissionAcceptanceOutbox) CreateInTx(ctx context.Context, tx *gorm.DB, in repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	var event CreateActivityEventCommand
	if err := json.Unmarshal(in.EventPayload, &event); err != nil {
		return repo.ActivityOutboxRecord{}, err
	}
	if event.ObjectType == "mission" {
		return repo.ActivityOutboxRecord{}, r.failure
	}
	return r.ActivityOutboxRepository.CreateInTx(ctx, tx, in)
}
func TestAcceptanceActivityOutboxAtomicityPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rawDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer rawDB.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture marker missing")
	}
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TABLE activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	var record productacceptance.Record
	if err := tx.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner'").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
	actual := repo.NewActivityOutboxRepository(tx)
	failure := errors.New("task-side outbox unavailable")
	service := &svc.ServiceContext{DefaultDB: tx, ActivityOutboxRepo: rejectMissionAcceptanceOutbox{actual, failure}}
	logic := NewMissionService(ctx, service)
	store := productacceptance.NewStore(tx)
	if err := tx.Exec(`UPDATE mission_acceptance_records SET result='passed' WHERE mission_id=?`, record.MissionID).Error; err != nil {
		t.Fatal(err)
	}
	input := productacceptance.ActionInput{MissionID: record.MissionID, ActorID: record.ReviewerID, Action: productacceptance.Complete, ExpectedResultVersion: 0, IdempotencyKey: "activity-complete", ConfirmMissingResult: true}
	if _, err := store.ApplyAction(ctx, input, logic.acceptanceEventWriter); !errors.Is(err, failure) {
		t.Fatalf("task-side failure not surfaced: %v", err)
	}
	var count int64
	tx.Table("activity_outbox").Count(&count)
	var state string
	tx.Table("missions").Select("status").Where("id=?", record.MissionID).Scan(&state)
	if count != 0 || state != "pending" {
		t.Fatalf("partial source event/mission commit count=%d state=%s", count, state)
	}
	service.ActivityOutboxRepo = actual
	if _, err := store.ApplyAction(ctx, input, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApplyAction(ctx, input, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	input.Action = productacceptance.Reopen
	input.CanManage = true
	input.Reason = "correct evidence"
	input.IdempotencyKey = "activity-reopen"
	input.ExpectedMissionVersion = 2
	if _, err := store.ApplyAction(ctx, input, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	var sourceEvents, missionEvents int64
	tx.Table("activity_outbox").Where("event_payload->>'objectType'='requirement'").Count(&sourceEvents)
	tx.Table("activity_outbox").Where("event_payload->>'objectType'='mission'").Count(&missionEvents)
	if sourceEvents != 1 || missionEvents != 2 {
		t.Fatalf("subject separation source=%d mission=%d", sourceEvents, missionEvents)
	}
}
