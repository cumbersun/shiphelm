package productacceptance

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Production keeps a unique membership tuple even after soft deletion.
func TestReviewerTransferRoundtripPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE UNIQUE INDEX IF NOT EXISTS uk_mission_member_unique ON mission_members(mission_id,user_id,member_type)`)
	ctx := context.Background()
	store := NewStore(db)
	mission, req, selection, a, b, pd, actor, member := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	start := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	due := start.AddDate(0, 0, 7)
	exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, a, b)
	exec(`INSERT INTO missions(id,status,task_type,planned_start_at,planned_end_at) VALUES (?,'pending','acceptance',?,?)`, mission, start, due)
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
	exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'assigned',?)`, selection, req, a, mission)
	exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids,result,result_version) VALUES (?,?,?,'owner',?,?,'assigned','[]','passed',2)`, mission, selection, req, a, pd)
	exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type,created_by) VALUES (?,?,?,'OWNER',?)`, member, mission, a, actor)
	var originalSelection string
	db.Raw(`SELECT to_jsonb(s)::text FROM product_acceptance_selections s WHERE id=?`, selection).Scan(&originalSelection)
	writer := func(tx *gorm.DB, e Event) error {
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	assertOwner := func(want string, version int64) {
		t.Helper()
		var state struct {
			ReviewerID, Result           string
			ResultVersion                int64
			PlannedStartAt, PlannedEndAt time.Time
		}
		if err := db.Raw(`SELECT r.reviewer_id,r.result,r.result_version,m.planned_start_at,m.planned_end_at FROM mission_acceptance_records r JOIN missions m ON m.id=r.mission_id WHERE m.id=?`, mission).Scan(&state).Error; err != nil {
			t.Fatal(err)
		}
		if state.ReviewerID != want || state.Result != "passed" || state.ResultVersion != 2 || !state.PlannedStartAt.Equal(start) || !state.PlannedEndAt.Equal(due) {
			t.Fatalf("state %+v", state)
		}
		var owners []string
		if err := db.Table("mission_members").Where("mission_id=? AND member_type='OWNER' AND deleted_at IS NULL", mission).Pluck("user_id", &owners).Error; err != nil || len(owners) != 1 || owners[0] != want {
			t.Fatal("active owners", owners, err)
		}
		var frozen string
		if err := db.Raw(`SELECT to_jsonb(s)::text FROM product_acceptance_selections s WHERE id=?`, selection).Scan(&frozen).Error; err != nil || frozen != originalSelection {
			t.Fatal("selection changed", err)
		}
	}
	for i, target := range []string{b, a, b} {
		input := ActionInput{MissionID: mission, ActorID: actor, CanManage: true, Action: AssignReviewer, Reason: "roundtrip", NewReviewerID: target, ExpectedMissionVersion: int64(i + 1), ExpectedResultVersion: 2, IdempotencyKey: fmt.Sprintf("roundtrip-%d", i)}
		got, err := store.ApplyAction(ctx, input, writer)
		if err != nil {
			t.Fatalf("transfer %d: %v", i, err)
		}
		assertOwner(target, int64(i+2))
		if replay, err := store.ApplyAction(ctx, input, writer); err != nil || replay != got {
			t.Fatal("replay", replay, err)
		}
	}
	var keptID string
	if err := db.Table("mission_members").Select("id").Where("mission_id=? AND user_id=? AND member_type='OWNER'", mission, a).Scan(&keptID).Error; err != nil || keptID != member {
		t.Fatal("original member identity replaced", keptID, err)
	}
	failure := errors.New("outbox failed")
	last := ActionInput{MissionID: mission, ActorID: actor, CanManage: true, Action: AssignReviewer, Reason: "restore with rollback", NewReviewerID: a, ExpectedResultVersion: 2, IdempotencyKey: "roundtrip-failure"}
	if _, err := store.ApplyAction(ctx, last, func(*gorm.DB, Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatal("injected failure", err)
	}
	assertOwner(b, 4)
	var receipts int64
	db.Table("product_acceptance_action_receipts").Where("mission_id=?", mission).Count(&receipts)
	if receipts != 3 {
		t.Fatalf("failed or repeated transfer created receipt: %d", receipts)
	}
	if _, err := store.ApplyAction(ctx, last, writer); err != nil {
		t.Fatal(err)
	}
	assertOwner(a, 5)
}
