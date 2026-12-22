package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func ownerAssignmentFixtureDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires marked disposable acceptance database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatalf("isolated fixture required: %s %v %v", name, marker, err)
	}
	return db
}

func TestOwnerLoadAccountingPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, scenario := range []string{"all roles and businesses", "reservation promotion counted once", "oldest assignment", "stable identity tie", "never assigned", "latest explicit override", "latest task transfer", "leader history does not reset owner turn"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			ctx := context.Background()
			store := &Store{db: tx, inTx: true, now: time.Now}
			exec := func(query string, args ...any) {
				t.Helper()
				if err := tx.Exec(query, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			owners := []string{uuid.NewString(), uuid.NewString()}
			sort.Strings(owners)
			a, b := owners[0], owners[1]
			pd, pmo, business, other, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			for _, id := range []string{a, b, pd, pmo} {
				exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, id)
			}
			roster := ReviewerRoster{Owners: map[string][]string{business: {a, b}}, OwnerIdentities: map[string][]OwnerIdentity{business: {{UserID: a, SpaceID: space}, {UserID: b, SpaceID: space}}}, PMOUserID: pmo}
			now := time.Now().UTC()
			old := now.Add(-30 * 24 * time.Hour)
			recent := now.Add(-24 * time.Hour)
			// Fixtures are frozen roster/load facts. Qualification resolution is
			// independently exercised by the personnel integration tests.
			seed := func(user string, role Role, status string, deleted, reserved bool, line string, at *time.Time) (string, string) {
				t.Helper()
				req, selection := uuid.NewString(), uuid.NewString()
				exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
				var mission any
				if status != "" {
					mission = uuid.NewString()
					var deletedAt any
					if deleted {
						deletedAt = now
					}
					exec(`INSERT INTO missions(id,task_type,status,deleted_at) VALUES (?,'acceptance',?,?)`, mission, status, deletedAt)
				}
				facts, _ := json.Marshal(FrozenFacts{RequirementID: req, SpaceID: space, BusinessID: line, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
				exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,reservation_active,mission_id,assigned_at) VALUES (?,?,1,?,'manual',?::jsonb,'{}',?,'assigned',?,?,?)`, selection, req, role, string(facts), user, reserved, mission, at)
				if mission != nil {
					exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,?,?,?,'assigned','[]')`, mission, selection, req, role, user, pd)
					return selection, mission.(string)
				}
				return selection, ""
			}
			wantUser := b
			wantLoads := map[string]int{a: 0, b: 0}
			switch scenario {
			case "all roles and businesses":
				seed(a, Owner, "pending", false, false, business, &old)
				seed(a, Leader, "in_progress", false, false, other, &old)
				seed(a, Leader, "", false, true, other, &old)
				seed(a, Owner, "completed", false, false, other, &old)
				seed(a, Leader, "canceled", false, false, business, &old)
				seed(a, Owner, "pending", true, false, business, &old)
				wantLoads[a] = 3
			case "reservation promotion counted once":
				seed(a, Owner, "pending", false, true, business, &old)
				seed(b, Owner, "", false, true, other, &old)
				wantLoads[a] = 1
				wantLoads[b] = 1
				wantUser = a
			case "oldest assignment":
				seed(a, Owner, "completed", false, false, business, &recent)
				seed(b, Owner, "completed", false, false, other, &old)
			case "stable identity tie":
				seed(a, Owner, "completed", false, false, business, &old)
				seed(b, Owner, "completed", false, false, other, &old)
				wantUser = a
			case "never assigned":
				seed(a, Owner, "completed", false, false, business, &old)
			case "latest explicit override":
				selection, _ := seed(a, Owner, "completed", false, false, business, &old)
				seed(b, Owner, "completed", false, false, other, &old)
				exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,idempotency_key,selection_id,assignment_version,reviewer_id,actor_id,reason,created_at,action,request_fingerprint) VALUES ('assignment',?,'1',?,1,?,?,'historical management assignment',?,'override_assignment','fixture')`, selection, selection, a, pmo, recent)
			case "latest task transfer":
				_, mission := seed(a, Owner, "completed", false, false, business, &old)
				seed(b, Owner, "completed", false, false, other, &old)
				response, _ := json.Marshal(ActionOutcome{ReviewerID: a, Changed: true})
				exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,actor_id,request_fingerprint,action,response,reason,created_at) VALUES ('mission',?,?,'historical-transfer',?,'frozen-fingerprint','assign_reviewer',?::jsonb,'historical task transfer',?)`, mission, mission, pmo, string(response), recent)
			case "leader history does not reset owner turn":
				seed(a, Owner, "completed", false, false, business, &old)
				seed(b, Owner, "completed", false, false, other, &recent)
				seed(a, Leader, "completed", false, false, other, &now)
				wantUser = a
			}
			// The pending decision itself has no reserved load yet.
			req, selection := uuid.NewString(), uuid.NewString()
			facts, _ := json.Marshal(FrozenFacts{RequirementID: req, SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}})
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
			exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual',?::jsonb,'{}')`, selection, req, string(facts))
			assigned, err := store.AssignSelection(ctx, selection, roster, "", 0, now)
			if err != nil || assigned.ReviewerID != wantUser || assigned.PendingPMO {
				t.Fatalf("assignment got=%+v want=%s error=%v", assigned, wantUser, err)
			}
			var evidence struct{ AssignmentSnapshot json.RawMessage }
			if err := tx.Table("product_acceptance_selections").Select("assignment_snapshot").Where("id=?", selection).Take(&evidence).Error; err != nil {
				t.Fatal(err)
			}
			var snapshot struct {
				OwnerLoads []Reviewer `json:"ownerLoads"`
			}
			if err := json.Unmarshal(evidence.AssignmentSnapshot, &snapshot); err != nil {
				t.Fatal(err)
			}
			if len(snapshot.OwnerLoads) != 2 {
				t.Fatalf("missing load evidence: %+v", snapshot)
			}
			for _, load := range snapshot.OwnerLoads {
				if load.Unfinished != wantLoads[load.ID] {
					t.Fatalf("wrong cross-role/terminal/reservation load: %+v expected=%v", snapshot, wantLoads)
				}
			}
			retry, err := store.AssignSelection(ctx, selection, ReviewerRoster{}, "", 0, now.Add(time.Hour))
			if err != nil || retry != assigned {
				t.Fatalf("locked assignment changed on retry: %+v %v", retry, err)
			}
		})
	}
}

func TestPMOPlaceholderTransferAndSelfIdentityPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	store := &Store{db: tx, inTx: true, now: time.Now}
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := tx.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	mission, selection, req, pmo, pd, actual := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{pmo, pd, actual} {
		exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, id)
	}
	start := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	due := start.AddDate(0, 0, 7)
	exec(`INSERT INTO missions(id,status,task_type,planned_start_at,planned_end_at) VALUES (?,'pending','acceptance',?,?)`, mission, start, due)
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
	exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?,'pending_pmo',?)`, selection, req, pmo, mission)
	exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'pending_pmo','[]')`, mission, selection, req, pmo, pd)
	exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES (?,?,?,'OWNER')`, uuid.NewString(), mission, pmo)
	var events []Event
	writer := func(bound *gorm.DB, event Event) error {
		events = append(events, event)
		return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
	}
	result := ResultInput{MissionID: mission, ActorID: pmo, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "pending-result"}
	if _, err := store.SaveResult(ctx, result, writer); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("placeholder saved result: %v", err)
	}
	complete := ActionInput{MissionID: mission, ActorID: pmo, Action: Complete, ExpectedResultVersion: 0, IdempotencyKey: "pending-complete", ConfirmMissingResult: true}
	if _, err := store.ApplyAction(ctx, complete, writer); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("placeholder completed task: %v", err)
	}
	transfer := ActionInput{MissionID: mission, ActorID: pmo, Action: AssignReviewer, CanManage: true, Reason: "assign actual reviewer", ExpectedResultVersion: 0}
	inactive, deleted := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO users(id,status,deleted_at) VALUES (?,'INACTIVE',NULL),(?,'ACTIVE',clock_timestamp())`, inactive, deleted)
	for _, invalid := range []struct {
		name, target string
		manage       bool
		reason       string
		want         error
	}{
		{"malformed", "not-a-user", true, "invalid target", ErrInvalidInput},
		{"missing", uuid.NewString(), true, "missing target", ErrInvalidInput},
		{"inactive", inactive, true, "inactive target", ErrInvalidInput},
		{"deleted", deleted, true, "deleted target", ErrInvalidInput},
		{"no management permission", actual, false, "no permission", ErrForbidden},
		{"missing reason", actual, true, "  ", ErrInvalidInput},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			attempt := transfer
			attempt.NewReviewerID = invalid.target
			attempt.CanManage = invalid.manage
			attempt.Reason = invalid.reason
			attempt.IdempotencyKey = "invalid-" + invalid.name
			if _, err := store.ApplyAction(ctx, attempt, writer); !errors.Is(err, invalid.want) {
				t.Fatal("invalid transfer", err)
			}
			var current struct{ ReviewerID, AssignmentState string }
			if err := tx.Table("mission_acceptance_records").Where("mission_id=?", mission).Take(&current).Error; err != nil || current.ReviewerID != pmo || current.AssignmentState != "pending_pmo" {
				t.Fatal("rejected transfer changed identity", current, err)
			}
			var receipts int64
			if err := tx.Table("product_acceptance_action_receipts").Where("mission_id=?", mission).Count(&receipts).Error; err != nil || receipts != 0 || len(events) != 0 {
				t.Fatal("rejected transfer persisted receipt/event", receipts, err)
			}
		})
	}
	for i, id := range []string{strings.ToUpper(pd), strings.ReplaceAll(pd, "-", ""), "urn:uuid:" + pd} {
		transfer.NewReviewerID = id
		transfer.IdempotencyKey = "self-" + string(rune('a'+i))
		if _, err := store.ApplyAction(ctx, transfer, writer); !errors.Is(err, ErrForbidden) {
			t.Fatalf("self identity bypassed: %s %v", id, err)
		}
	}
	for i, id := range []string{strings.ToUpper(pmo), strings.ReplaceAll(pmo, "-", ""), "urn:uuid:" + pmo} {
		transfer.NewReviewerID = id
		transfer.IdempotencyKey = "placeholder-" + string(rune('a'+i))
		if _, err := store.ApplyAction(ctx, transfer, writer); !errors.Is(err, ErrInvalidState) {
			t.Fatalf("placeholder promoted without actual transfer: %v", err)
		}
	}
	if len(events) != 0 {
		t.Fatal("rejected operation emitted an event")
	}
	transfer.NewReviewerID = strings.ToUpper(actual)
	transfer.IdempotencyKey = "actual-transfer"
	assigned, err := store.ApplyAction(ctx, transfer, writer)
	if err != nil || assigned.ReviewerID != actual || assigned.AssignmentState != "assigned" {
		t.Fatalf("actual transfer: %+v %v", assigned, err)
	}
	var receipt struct {
		ActorID, Reason, Action string
		Response                json.RawMessage
	}
	if err := tx.Table("product_acceptance_action_receipts").Where("mission_id=? AND idempotency_key=?", mission, transfer.IdempotencyKey).Take(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	var audit ActionOutcome
	if err := json.Unmarshal(receipt.Response, &audit); err != nil || receipt.ActorID != pmo || receipt.Reason != transfer.Reason || receipt.Action != string(AssignReviewer) || audit.PreviousReviewerID != pmo || audit.ReviewerID != actual {
		t.Fatal("missing transfer audit", receipt, audit, err)
	}
	// Equivalent UUID spelling must reuse the same canonical receipt.
	transfer.NewReviewerID = actual
	if repeat, err := store.ApplyAction(ctx, transfer, writer); err != nil || repeat != assigned || len(events) != 1 {
		t.Fatalf("transfer replay changed state: %+v %v", repeat, err)
	}
	result.IdempotencyKey = "former-pmo-result"
	if _, err := store.SaveResult(ctx, result, writer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("former placeholder still writes result: %v", err)
	}
	complete.IdempotencyKey = "former-pmo-complete"
	complete.ExpectedMissionVersion = 2
	if _, err := store.ApplyAction(ctx, complete, writer); !errors.Is(err, ErrForbidden) {
		t.Fatalf("former placeholder still completes: %v", err)
	}
	result.ActorID = actual
	result.IdempotencyKey = "actual-result"
	if out, err := store.SaveResult(ctx, result, writer); err != nil || out.Result != Passed || out.ResultVersion != 1 {
		t.Fatalf("actual reviewer result: %+v %v", out, err)
	}
	complete.ActorID = actual
	complete.ExpectedMissionVersion = 3 // Saving a result already completes the task.
	complete.ExpectedResultVersion = 1
	complete.IdempotencyKey = "actual-complete"
	if out, err := store.ApplyAction(ctx, complete, writer); err != nil || out.Status != "completed" {
		t.Fatalf("actual reviewer completion: %+v %v", out, err)
	}
	var state struct {
		PlannedStartAt, PlannedEndAt time.Time
		Status                       string
	}
	if err := tx.Table("missions").Where("id=?", mission).Take(&state).Error; err != nil || !state.PlannedStartAt.Equal(start) || !state.PlannedEndAt.Equal(due) || state.Status != "completed" {
		t.Fatalf("original schedule changed: %+v %v", state, err)
	}
	var currentOwners []string
	if err := tx.Table("mission_members").Where("mission_id=? AND member_type='OWNER' AND deleted_at IS NULL", mission).Pluck("user_id", &currentOwners).Error; err != nil || len(currentOwners) != 1 || currentOwners[0] != actual {
		t.Fatalf("current owner projection: %+v %v", currentOwners, err)
	}
	if len(events) != 3 || events[0].Type != "product_acceptance.mission_changed" || events[1].Type != "product_acceptance.result_confirmed" || events[2].Type != "product_acceptance.task_completed" {
		t.Fatalf("unexpected domain events: %+v", events)
	}
}
