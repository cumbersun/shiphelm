package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/model"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Manual creation and post-draw recipient repairs must never rewrite sampling
// identity or denominator. Actual Mission creation/actions use the same store.
func TestManualAdditionAndReviewerRepairAccountingPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance accounting fixture")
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
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_accounting_") {
		t.Fatal("dedicated accounting fixture required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	ctx := context.Background()
	notified := []string{}
	store := NewStore(tx).WithTaskCreated(func(m *model.Mission, _ []model.MissionMember) { notified = append(notified, m.ID) })
	cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-24 * time.Hour)
	store.now = func() time.Time { return observed }
	opts := SourceOptions{Schedule: "17:00"}
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	business := uuid.NewString()
	exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	ids := []string{}
	for i := 0; i < 6; i++ {
		id, _ := seedManagementCandidate(t, tx, store)
		ids = append(ids, id)
		exec(`UPDATE requirements SET lead_business_id=?,info_review_complexity='L2' WHERE id=?`, business, id)
		exec(`INSERT INTO space_business(space_id,business_id) SELECT p.space_id,? FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=?`, business, id)
		if facts, err := store.RefreshRequirement(ctx, id, observed, opts); err != nil || facts.State != "eligible" {
			t.Fatal(facts, err)
		}
	}
	pmo, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{pmo, a, b} {
		exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, id)
	}
	actor := ManagementActor{UserID: pmo, CanManage: true}
	events := []Event{}
	write := func(bound *gorm.DB, e Event) error {
		if err := bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error; err != nil {
			return err
		}
		events = append(events, e)
		return nil
	}
	manualInput := ManualReviewInput{RequirementID: ids[0], Role: Owner, ReviewerID: a, IdempotencyKey: "manual-accounting"}
	if _, err := store.CreateManualReview(ctx, actor, manualInput, opts, "https://codrive.test/board/"+ids[0], write); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("manual reason required", err)
	}
	manualInput.Reason = "manual follow-up"
	manual, err := store.CreateManualReview(ctx, actor, manualInput, opts, "https://codrive.test/board/"+ids[0], write)
	if err != nil || manual.Mode != "manual" || manual.MissionID == "" {
		t.Fatal("manual creation", manual, err)
	}
	duplicate := manualInput
	duplicate.IdempotencyKey = "manual-accounting-duplicate"
	duplicate.ReviewerID = b
	again, err := store.CreateManualReview(ctx, actor, duplicate, opts, "https://codrive.test/board/"+ids[0], write)
	if err != nil || !again.Existing || again.MissionID != manual.MissionID || again.ReviewerID != a || again.Mode != "manual" {
		t.Fatal("duplicate arrangement changed manual identity or recipient", again, err)
	}
	if _, err := store.CreateManualReview(ctx, actor, manualInput, opts, "https://codrive.test/board/"+ids[0], write); err != nil {
		t.Fatal("manual idempotent replay", err)
	}
	if len(notified) != 1 || notified[0] != manual.MissionID {
		t.Fatal("manual replay duplicated or missed ordinary notification", notified)
	}
	var manualSelection struct {
		RunID              *string
		Mode               string
		GroupCounts        json.RawMessage
		AssignmentSnapshot json.RawMessage
		AssignmentReason   string
	}
	if err := tx.Table("product_acceptance_selections").Where("id=?", manual.SelectionID).Take(&manualSelection).Error; err != nil {
		t.Fatal(err)
	}
	var audit map[string]any
	if err := json.Unmarshal(manualSelection.AssignmentSnapshot, &audit); err != nil || manualSelection.RunID != nil || manualSelection.Mode != "manual" || string(manualSelection.GroupCounts) != "{}" || manualSelection.AssignmentReason != manualInput.Reason || audit["source"] != "manual" || audit["actorId"] != pmo || audit["reason"] != manualInput.Reason {
		t.Fatal("manual audit/statistics", manualSelection, audit, err)
	}
	run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "manual-accounting", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff, ConfigSnapshot: withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`)), Seed: 79})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := store.AcquireRunLease(ctx, run.ID, "manual-accounting-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	observed = cutoff.Add(time.Minute)
	if n, err := store.FreezeRun(ctx, run.ID, "manual-accounting-worker", lease.FencingToken); err != nil || n != 5 {
		t.Fatal("manual source occupied automatic denominator", n, err)
	}
	if err := store.SampleRun(ctx, run.ID, "manual-accounting-worker", lease.FencingToken); err != nil {
		t.Fatal(err)
	}
	type immutableDecision struct {
		ID, RequirementID        string
		Role                     Role
		Mode                     string
		RunID                    *string
		CandidateRevision        int64
		FrozenFacts, GroupCounts json.RawMessage
	}
	read := func() []immutableDecision {
		t.Helper()
		var rows []immutableDecision
		if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := read()
	if len(before) != 10 {
		t.Fatal("automatic decision population", len(before))
	}
	random := map[Role]int{}
	var selection string
	for _, row := range before {
		var g Group
		if err := json.Unmarshal(row.GroupCounts, &g); err != nil {
			t.Fatal(err)
		}
		requested := 1
		if row.Role == Owner {
			requested = 2
		}
		if row.RequirementID == ids[0] || g.Population != 5 || g.DistinctPDs != 5 || g.Requested != requested || g.Actual != requested {
			t.Fatal("manual entry changed random accounting", row, g)
		}
		if row.Mode == "random" {
			random[row.Role]++
			if row.Role == Owner {
				selection = row.ID
			}
		}
	}
	if random[Owner] != 2 || random[Leader] != 1 || selection == "" {
		t.Fatal("random quotas", random)
	}
	repair := OverrideAssignmentInput{SelectionID: selection, ReviewerID: a, Reason: "PMO recipient repair", IdempotencyKey: "accounting-repair", ExpectedVersion: 0}
	if _, err := store.OverrideSelectionAssignment(ctx, actor, repair); err != nil {
		t.Fatal(err)
	}
	var sourceID string
	if err := tx.Table("product_acceptance_selections").Select("requirement_id").Where("id=?", selection).Scan(&sourceID).Error; err != nil {
		t.Fatal(err)
	}
	mission, err := store.CreateReview(ctx, CreateReviewInput{RunOwner: "manual-accounting-worker", FencingToken: lease.FencingToken, SelectionID: selection, RequirementURL: "https://codrive.test/board/" + sourceID, CreatedAt: observed}, write)
	if err != nil {
		t.Fatal(err)
	}
	outcome, err := store.ApplyAction(ctx, ActionInput{MissionID: mission.ID, ActorID: pmo, CanManage: true, Action: AssignReviewer, Reason: "actual recipient changed", NewReviewerID: b, ExpectedResultVersion: 0, IdempotencyKey: "accounting-transfer"}, write)
	if err != nil || outcome.ReviewerID != b {
		t.Fatal("recipient transfer", outcome, err)
	}
	if after := read(); !reflect.DeepEqual(before, after) {
		t.Fatal("recipient repair/create/transfer rewrote random identity or full group statistics")
	}
	var record Record
	if err := tx.Where("mission_id=?", mission.ID).Take(&record).Error; err != nil || record.ReviewerID != b || record.AssignmentState != "assigned" {
		t.Fatal("current recipient", record, err)
	}
	existing, err := store.CreateManualReview(ctx, actor, ManualReviewInput{RequirementID: sourceID, Role: Owner, ReviewerID: a, Reason: "existing random arrangement", IdempotencyKey: "cannot-reclassify"}, opts, "https://codrive.test/board/"+sourceID, write)
	if err != nil || !existing.Existing || existing.Mode != "random" || existing.MissionID != mission.ID || existing.ReviewerID != b {
		t.Fatal("manual endpoint reclassified random task", existing, err)
	}
	changes := 0
	for _, e := range events {
		if e.MissionID == mission.ID && e.Type == "product_acceptance.mission_changed" {
			changes++
			if e.ActorID != pmo || e.RequirementID != sourceID || e.MissionChange == nil || e.MissionChange.BeforeReviewerID != a || e.MissionChange.AfterReviewerID != b || e.MissionChange.Reason != "actual recipient changed" {
				t.Fatal("recipient audit intent", e)
			}
		}
	}
	if changes != 1 || !strings.Contains(mission.Description, sourceID) {
		t.Fatal("recipient event or source link", changes, mission.Description)
	}
	var n int64
	if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='assignment' AND selection_id=? AND actor_id=? AND reason=?", selection, pmo, repair.Reason).Count(&n).Error; err != nil || n != 1 {
		t.Fatal("repair audit missing", n, err)
	}
	if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='management' AND actor_id=? AND reason=? AND idempotency_key=?", pmo, manualInput.Reason, manualInput.IdempotencyKey).Count(&n).Error; err != nil || n != 1 {
		t.Fatal("manual source audit missing", n, err)
	}
	if err := tx.Table("product_acceptance_action_receipts").Where("mission_id=? AND actor_id=? AND action='assign_reviewer' AND reason=?", mission.ID, pmo, "actual recipient changed").Count(&n).Error; err != nil || n != 1 {
		t.Fatal("transfer audit receipt missing", n, err)
	}
	observed = cutoff.AddDate(0, 0, 7).Add(time.Minute)
	next, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "manual-accounting", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff.AddDate(0, 0, 7), ConfigSnapshot: withFixtureSpaces(t, tx, json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`)), Seed: 83})
	if err != nil {
		t.Fatal(err)
	}
	nextLease, err := store.AcquireRunLease(ctx, next.ID, "manual-accounting-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := store.FreezeRun(ctx, next.ID, "manual-accounting-worker", nextLease.FencingToken); err != nil || n != 0 {
		t.Fatal("manual or previous automatic sources redrawn", n, err)
	}
}
