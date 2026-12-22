package logic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type acceptanceOrderingOutbox struct {
	repo.ActivityOutboxRepository
	commands []CreateActivityEventCommand
}

func (out *acceptanceOrderingOutbox) CreateInTx(ctx context.Context, tx *gorm.DB, input repo.CreateActivityOutboxInput) (repo.ActivityOutboxRecord, error) {
	record, err := out.ActivityOutboxRepository.CreateInTx(ctx, tx, input)
	if err != nil {
		return record, err
	}
	var command CreateActivityEventCommand
	if err := json.Unmarshal(input.EventPayload, &command); err != nil {
		return record, err
	}
	out.commands = append(out.commands, command)
	return record, nil
}

// Mongo boundary fake: round dates to BSON millisecond precision, apply the
// real unique dedupe-key contract, and allocate legacy sequences on arrival.
type acceptanceOrderingSink struct {
	sequence  int64
	documents map[string]activityEventDocument
}

func (sink *acceptanceOrderingSink) NextSequence(context.Context) (int64, error) {
	sink.sequence++
	return sink.sequence, nil
}
func (sink *acceptanceOrderingSink) Insert(_ context.Context, document activityEventDocument) error {
	if _, exists := sink.documents[document.DedupeKey]; exists {
		return nil
	}
	data, err := bson.Marshal(document)
	if err != nil {
		return err
	}
	var stored activityEventDocument
	if err := bson.Unmarshal(data, &stored); err != nil {
		return err
	}
	sink.documents[stored.DedupeKey] = stored
	return nil
}

func TestAcceptanceOutboxReverseDeliveryKeepsBusinessOrderPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated acceptance fixture missing")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TABLE IF NOT EXISTS activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	// Own the source fixture and rollback all changes; no dependency on a
	// previously generated Mission or on the retired task-version column.
	if err := tx.Exec(`ALTER TABLE missions DROP COLUMN IF EXISTS mission_version; ALTER TABLE users ADD COLUMN IF NOT EXISTS username text`).Error; err != nil {
		t.Fatal(err)
	}
	mission, reviewer, requirement, selection := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users(id,status,username) VALUES (?,'ACTIVE','reviewer')`, reviewer)
	exec(`INSERT INTO missions(id,space_id,title,status,task_type,mission_no) VALUES (?,?,'review','pending','acceptance','ORDER-TEST')`, mission, uuid.NewString())
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, requirement)
	exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?)`, selection, requirement, reviewer, mission)
	exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, mission, selection, requirement, reviewer, uuid.NewString())
	var record productacceptance.Record
	if err := tx.Where("mission_id=?", mission).Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
	outbox := &acceptanceOrderingOutbox{ActivityOutboxRepository: repo.NewActivityOutboxRepository(tx)}
	logic := NewMissionService(ctx, &svc.ServiceContext{DefaultDB: tx, ActivityOutboxRepo: outbox})
	store := productacceptance.NewStore(tx)
	if err := logic.acceptanceEventWriter(tx, productacceptance.Event{ID: uuid.NewString(), Type: "product_acceptance.task_created", MissionID: record.MissionID, RequirementID: record.RequirementID, ReviewerID: record.ReviewerID, Version: 1, OccurredAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	for index, result := range []productacceptance.Result{productacceptance.Passed, productacceptance.ConditionalPassed} {
		if _, err := store.SaveResult(ctx, productacceptance.ResultInput{MissionID: record.MissionID, ActorID: record.ReviewerID, Result: result, ExpectedVersion: int64(index), IdempotencyKey: uuid.NewString()}, logic.acceptanceEventWriter); err != nil {
			t.Fatal(err)
		}
	}
	action := productacceptance.ActionInput{MissionID: record.MissionID, ActorID: record.ReviewerID, Action: productacceptance.Complete, ExpectedResultVersion: 2, IdempotencyKey: "order-complete"}
	if _, err := store.ApplyAction(ctx, action, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	action.Action = productacceptance.Reopen
	action.CanManage = true
	action.Reason = "更正结果"
	action.ExpectedMissionVersion = 2
	action.IdempotencyKey = "order-reopen"
	if _, err := store.ApplyAction(ctx, action, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveResult(ctx, productacceptance.ResultInput{MissionID: record.MissionID, ActorID: record.ReviewerID, Result: productacceptance.Failed, ExpectedVersion: 2, IdempotencyKey: "order-failed"}, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	action.Action = productacceptance.Complete
	action.ExpectedMissionVersion = 3
	action.ExpectedResultVersion = 3
	action.IdempotencyKey = "order-recomplete"
	if _, err := store.ApplyAction(ctx, action, logic.acceptanceEventWriter); err != nil {
		t.Fatal(err)
	}
	beforeRetry := len(outbox.commands)
	if _, err := store.ApplyAction(ctx, action, logic.acceptanceEventWriter); err != nil || len(outbox.commands) != beforeRetry {
		t.Fatalf("business retry duplicated outbox: %v", err)
	}

	var persisted []struct{ EventPayload json.RawMessage }
	if err := tx.Table("activity_outbox").Select("event_payload").Find(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if len(persisted) != len(outbox.commands) {
		t.Fatal("outbox did not persist all subject commands")
	}
	storedSequence := map[string]int64{}
	for _, row := range persisted {
		var command CreateActivityEventCommand
		if err := json.Unmarshal(row.EventPayload, &command); err != nil {
			t.Fatal(err)
		}
		if command.SourceSequence <= 0 {
			t.Fatal("business order missing from durable outbox payload")
		}
		storedSequence[command.DedupeKey] = command.SourceSequence
	}
	groups := map[string][]CreateActivityEventCommand{}
	for _, command := range outbox.commands {
		if storedSequence[command.DedupeKey] != command.SourceSequence {
			t.Fatal("producer and persisted sequence differ")
		}
		groups[command.ObjectType] = append(groups[command.ObjectType], command)
	}
	if len(groups["requirement"]) != 6 || len(groups["mission"]) != 7 {
		t.Fatalf("subject event counts: requirement=%d mission=%d", len(groups["requirement"]), len(groups["mission"]))
	}
	for objectType, commands := range groups {
		t.Run(objectType, func(t *testing.T) { testAcceptanceReverseDelivery(t, ctx, record.ReviewerID, commands) })
	}
}

func testAcceptanceReverseDelivery(t *testing.T, ctx context.Context, reviewer string, commands []CreateActivityEventCommand) {
	t.Helper()
	previous := int64(0)
	for _, command := range commands {
		if command.SourceSequence <= previous {
			t.Fatal("real mutation did not advance business order")
		}
		previous = command.SourceSequence
	}
	sink := &acceptanceOrderingSink{documents: map[string]activityEventDocument{}}
	consumer := newActivityEventService(activityEventTestUsers{user: &model.Users{Id: reviewer, Username: "reviewer"}}, sink)
	// Make every business operation share one BSON millisecond. Different
	// sub-millisecond values are deliberately lost by the storage boundary.
	at := time.Date(2026, 11, 6, 9, 0, 0, 123000000, time.UTC)
	for index := len(commands) - 1; index >= 0; index-- {
		command := commands[index]
		command.OccurredAt = at.Add(time.Duration(index) * time.Nanosecond)
		payload, err := json.Marshal(command)
		if err != nil {
			t.Fatal(err)
		}
		queue := &activityOutboxWorkerTestRepo{record: repo.ActivityOutboxRecord{ID: uuid.NewString(), EventPayload: payload, Status: repo.ActivityOutboxStatusPending}}
		service := &svc.ServiceContext{ActivityOutboxRepo: queue}
		audits := 0
		writeEvent := func(ctx context.Context, _ *svc.ServiceContext, value CreateActivityEventCommand) error {
			return consumer.CreateActivityEvent(ctx, value)
		}
		writeAudit := func(context.Context, *svc.ServiceContext, CreateActivityAuditLogCommand) error {
			audits++
			if audits == 1 {
				return errors.New("fake audit temporarily unavailable")
			}
			return nil
		}
		dispatchActivityOutboxWithWriters(ctx, service, 1, writeEvent, writeAudit)
		if queue.record.Status != repo.ActivityOutboxStatusPending || len(queue.failures) != 1 {
			t.Fatal("audit failure did not retain original event for retry")
		}
		dispatchActivityOutboxWithWriters(ctx, service, 1, writeEvent, writeAudit)
		if queue.record.Status != repo.ActivityOutboxStatusDone || queue.done != 1 {
			t.Fatal("event retry did not finish original outbox item")
		}
	}
	var documents []activityEventDocument
	for _, document := range sink.documents {
		documents = append(documents, document)
	}
	// A comment may have the same millisecond and numeric sequence from the
	// existing global allocator; the ID tie-breaker must retain cursor stability.
	entries := mergeActivityTimelineEntries([]activityCommentDocument{{ID: uuid.NewString(), OccurredAt: at, Sequence: commands[1].SourceSequence}}, documents)
	if len(entries) != len(commands)+1 {
		t.Fatalf("delivery retry duplicated events: %d", len(entries))
	}
	index := 0
	for _, entry := range entries {
		if entry.event == nil {
			continue
		}
		if entry.event.DedupeKey != commands[len(commands)-1-index].DedupeKey {
			t.Fatalf("delivery order replaced business order at %d: got %s want %s", index, entry.event.EventType, commands[len(commands)-1-index].EventType)
		}
		index++
	}
	seen := map[string]bool{}
	var cursor *activityCursor
	for len(seen) < len(entries) {
		var page []activityTimelineEntry
		for _, entry := range entries {
			if activityCursorAllows(entry, cursor, false) {
				page = append(page, entry)
				if len(page) == 2 {
					break
				}
			}
		}
		if len(page) == 0 {
			t.Fatal("cursor skipped remaining same-millisecond events")
		}
		for _, entry := range page {
			if seen[entry.id] {
				t.Fatal("cursor repeated event")
			}
			seen[entry.id] = true
		}
		next := page[len(page)-1].cursor()
		cursor = &next
	}
}
