package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestMissionActionsWithoutTaskVersionPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	compactExec(t, tx, `ALTER TABLE missions DROP COLUMN IF EXISTS mission_version`)
	ctx := context.Background()
	store := NewStore(tx)
	req, _ := seedManagementCandidate(t, tx, store)
	actor, reviewer := uuid.NewString(), uuid.NewString()
	for _, id := range []string{actor, reviewer} {
		compactExec(t, tx, `INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, id)
	}
	events := 0
	write := func(bound *gorm.DB, e Event) error {
		if err := bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error; err != nil {
			return err
		}
		events++
		return nil
	}
	created, err := store.CreateManualReview(ctx, ManagementActor{UserID: actor, CanManage: true}, ManualReviewInput{RequirementID: req, Role: Owner, ReviewerID: reviewer, Reason: "no task version", IdempotencyKey: "create"}, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, write)
	if err != nil {
		t.Fatal(err)
	}
	start := ActionInput{MissionID: created.MissionID, ActorID: reviewer, Action: Start, ExpectedResultVersion: 0, IdempotencyKey: "start"}
	out, err := store.ApplyAction(ctx, start, write)
	if err != nil || out.Status != "in_progress" || !out.Changed {
		t.Fatal(out, err)
	}
	count := events
	if repeat, err := store.ApplyAction(ctx, start, write); err != nil || repeat != out || events != count {
		t.Fatal("start replay", repeat, err)
	}
	// Old clients may still send the parameter; it must no longer reject writes.
	legacy := int64(-9)
	result := ResultInput{MissionID: created.MissionID, ActorID: reviewer, Result: Passed, ExpectedVersion: 0, ExpectedMissionVersion: &legacy, IdempotencyKey: "result"}
	saved, err := store.SaveResult(ctx, result, write)
	if err != nil || saved.Status != "completed" || saved.ResultVersion != 1 {
		t.Fatal(saved, err)
	}
	count = events
	if repeat, err := store.SaveResult(ctx, result, write); err != nil || repeat != saved || events != count {
		t.Fatal("result replay", repeat, err)
	}
	raw, _ := json.Marshal(saved)
	var response map[string]any
	_ = json.Unmarshal(raw, &response)
	if _, ok := response["missionVersion"]; ok {
		t.Fatal("task version leaked into response")
	}
	result.IdempotencyKey = "stale-result"
	if _, err := store.SaveResult(ctx, result, write); !errors.Is(err, ErrConflict) {
		t.Fatal("result conflict protection lost", err)
	}
	// Event persistence failure must roll back the state and the newly written receipt.
	reopen := ActionInput{MissionID: created.MissionID, ActorID: actor, CanManage: true, Action: Reopen, Reason: "retry", ExpectedResultVersion: 1, IdempotencyKey: "reopen"}
	failure := errors.New("event write failed")
	if _, err := store.ApplyAction(ctx, reopen, func(*gorm.DB, Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var state string
	if err := tx.Table("missions").Select("status").Where("id=?", created.MissionID).Scan(&state).Error; err != nil || state != "completed" {
		t.Fatal(state, err)
	}
	if out, err := store.ApplyAction(ctx, reopen, write); err != nil || out.Status != "pending" {
		t.Fatal("recovery", out, err)
	}
}

func TestRemoveMissionVersionMigrationPostgres(t *testing.T) {
	tx := compactTestTransaction(t)
	compactExec(t, tx, `ALTER TABLE missions ADD COLUMN title text,ADD COLUMN mission_version bigint NOT NULL DEFAULT 1 CONSTRAINT chk_missions_version CHECK(mission_version>0); INSERT INTO missions(id,title,status,mission_version) VALUES (gen_random_uuid(),'ordinary','pending',7)`)
	var before, after string
	if err := tx.Raw(`SELECT (to_jsonb(m)-'mission_version')::text FROM missions m`).Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	migration := compactSQL(t, "../../sql/migrations/20261106_product_acceptance_remove_mission_version.sql")
	compactExec(t, tx, `CREATE VIEW task_version_dependency AS SELECT mission_version FROM missions; SAVEPOINT dependency_probe`)
	if err := tx.Exec(migration).Error; err == nil {
		t.Fatal("unexpected dependency was cascaded")
	}
	compactExec(t, tx, `ROLLBACK TO SAVEPOINT dependency_probe; DROP VIEW task_version_dependency`)
	compactExec(t, tx, migration)
	compactExec(t, tx, migration)
	var n int64
	if err := tx.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='missions' AND column_name='mission_version'`).Scan(&n).Error; err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err := tx.Raw(`SELECT to_jsonb(m)::text FROM missions m`).Scan(&after).Error; err != nil || before != after {
		t.Fatal("ordinary task changed", before, after, err)
	}
}
