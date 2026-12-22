package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
	"sync"
	"testing"
	"time"
)

func seedManagementCandidate(t *testing.T, db *gorm.DB, store *Store) (string, string) {
	t.Helper()
	ctx := context.Background()
	req, pd, task, project, business, space := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	at := store.now().Add(-time.Hour)
	submitted := at.Add(-time.Minute)
	node := uuid.NewString()
	var role string
	if err := db.Raw(`SELECT id FROM roles WHERE role_key='PD' LIMIT 1`).Scan(&role).Error; err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{pd}},
		{`INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,now())`, []any{uuid.NewString(), pd, role}},
		{`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, []any{pd}},
		{`INSERT INTO business(id) VALUES (?)`, []any{business}},
		{`INSERT INTO projects(id,space_id) VALUES (?,?)`, []any{project, space}},
		{`INSERT INTO requirements(id,created_by,requirement_no,title,project_id,lead_business_id,info_review_complexity) VALUES (?,?,'REQ-MANAGE','managed source',?,?,'L3')`, []any{req, pd, project, business}},
		{`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,is_primary,member_type) VALUES (?,?,?,?,true,'PARTICIPANT')`, []any{uuid.NewString(), req, pd, role}},
		{`INSERT INTO requirement_nodes(id,title) VALUES (?,'测试验证')`, []any{node}},
		{`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','task','completed',?)`, []any{task, req, node, pd, at}},
		{`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"resultHtml":"<p>ok</p>"}',1,1,?,'{"resultHtml":"<p>ok</p>"}',?,?)`, []any{uuid.NewString(), task, req, submitted, pd, submitted}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedCreationScope(t, db, space, business)
	if facts, err := store.RefreshRequirement(ctx, req, store.now(), SourceOptions{Schedule: "17:00"}); err != nil || facts.State != "eligible" {
		t.Fatalf("candidate %+v %v", facts, err)
	}
	return req, pd
}
func testManagementManualAndBlindFilter(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	store.now = func() time.Time { return time.Date(2026, 11, 5, 7, 0, 0, 0, time.UTC) }
	req, pd := seedManagementCandidate(t, db, store)
	var pmo, reviewer string
	db.Raw(`SELECT id FROM users WHERE user_key='pmo-key'`).Scan(&pmo)
	db.Raw(`SELECT id FROM users WHERE user_key='owner-a'`).Scan(&reviewer)
	actor := ManagementActor{UserID: pmo, CanManage: true}
	input := ManualReviewInput{RequirementID: req, Role: Owner, ReviewerID: reviewer, Reason: "manual quality check", IdempotencyKey: "manual-1"}
	fail := errors.New("outbox unavailable")
	if _, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, func(*gorm.DB, Event) error { return fail }); !errors.Is(err, fail) {
		t.Fatalf("manual failure %v", err)
	}
	var leaked int64
	db.Table("product_acceptance_claims").Where("requirement_id=?", req).Count(&leaked)
	if leaked != 0 {
		t.Fatal("manual failure consumed claim")
	}
	calls := 0
	enqueue := func(tx *gorm.DB, e Event) error {
		calls++
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	first, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, enqueue)
	if err != nil || first.MissionID == "" || first.Mode != "manual" {
		t.Fatalf("manual %+v %v", first, err)
	}
	again, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, enqueue)
	if err != nil || again.MissionID != first.MissionID || calls != 1 {
		t.Fatalf("manual replay %+v %v calls=%d", again, err, calls)
	}
	changed := input
	changed.ReviewerID = pmo
	if _, err := store.CreateManualReview(ctx, actor, changed, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, enqueue); !errors.Is(err, ErrConflict) {
		t.Fatalf("manual key conflict %v", err)
	}
	changed.IdempotencyKey = "manual-other-key"
	existing, err := store.CreateManualReview(ctx, actor, changed, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, enqueue)
	if err != nil || !existing.Existing || existing.MissionID != first.MissionID || calls != 1 {
		t.Fatalf("repeated arrangement %+v %v", existing, err)
	}
	input.Role = Leader
	input.ReviewerID = pd
	input.IdempotencyKey = "manual-self-review"
	if _, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, enqueue); !errors.Is(err, ErrForbidden) {
		t.Fatalf("manual self review %v", err)
	}
	input.ReviewerID = strings.ToUpper(pd)
	input.IdempotencyKey = "manual-self-review-uppercase"
	if _, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, enqueue); !errors.Is(err, ErrForbidden) {
		t.Fatalf("uppercase identity bypassed self review: %v", err)
	}
	if _, err := store.Diagnostics(ctx, ManagementActor{UserID: pmo}, DiagnosticsQuery{RequirementID: req, PageSize: 20}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ordinary manager access %v", err)
	}
	hidden, exec := seedManagementCandidate(t, db, store)
	if err := db.Exec(`UPDATE resource_pool_profiles SET in_sync_scope=false WHERE user_id=?`, exec).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := store.RefreshRequirement(ctx, hidden, store.now().Add(time.Minute), SourceOptions{Schedule: "17:00"}); err != nil {
		t.Fatal(err)
	}
	own, err := store.Diagnostics(ctx, ManagementActor{UserID: exec, CanManage: true}, DiagnosticsQuery{RequirementID: hidden, PageSize: 20})
	if err != nil || len(own.Entries) != 0 || own.HasMore {
		t.Fatalf("unpublished own diagnostics leaked %+v %v", own, err)
	}
	other, err := store.Diagnostics(ctx, actor, DiagnosticsQuery{RequirementID: hidden, PageSize: 20})
	if err != nil || len(other.Entries) != 1 || other.Entries[0].Kind != "candidate" {
		t.Fatalf("PMO lost isolated candidate %+v %v", other, err)
	}
	var mode string
	db.Table("product_acceptance_selections").Select("mode").Where("id=?", first.SelectionID).Scan(&mode)
	if mode != "manual" {
		t.Fatal("manual identity rewritten")
	}
	var facts map[string]any
	body, _ := json.Marshal(first)
	_ = json.Unmarshal(body, &facts)
	if facts["missionId"] == nil {
		t.Fatal("management response has no task link identity")
	}
	action := ActionInput{MissionID: first.MissionID, ActorID: pmo, CanManage: true, Action: AssignReviewer, Reason: "actual reviewer", NewReviewerID: uuid.NewString(), ExpectedResultVersion: 0, IdempotencyKey: "invalid-active-reviewer"}
	if _, err := store.ApplyAction(ctx, action, enqueue); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nonexistent actual reviewer accepted: %v", err)
	}
	inactive := uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'INACTIVE')`, inactive).Error; err != nil {
		t.Fatal(err)
	}
	action.NewReviewerID = inactive
	action.IdempotencyKey = "inactive-actual-reviewer"
	if _, err := store.ApplyAction(ctx, action, enqueue); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("inactive actual reviewer accepted: %v", err)
	}
	action.NewReviewerID = strings.ToUpper(pd)
	action.IdempotencyKey = "uppercase-self-transfer"
	if _, err := store.ApplyAction(ctx, action, enqueue); !errors.Is(err, ErrForbidden) {
		t.Fatalf("uppercase self transfer accepted: %v", err)
	}
	action.NewReviewerID = pmo
	action.IdempotencyKey = "active-platform-reviewer"
	if assigned, err := store.ApplyAction(ctx, action, enqueue); err != nil || assigned.ReviewerID != pmo {
		t.Fatalf("active platform reviewer without resource-pool role denied: %+v %v", assigned, err)
	}

}

func testManagementOverride(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	at := time.Date(2026, 11, 5, 7, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return at }
	req, pd := seedManagementCandidate(t, db, store)
	var pmo, a, b string
	db.Raw(`SELECT id FROM users WHERE user_key='pmo-key'`).Scan(&pmo)
	db.Raw(`SELECT id FROM users WHERE user_key='owner-a'`).Scan(&a)
	db.Raw(`SELECT id FROM users WHERE user_key='owner-b'`).Scan(&b)
	raw, _ := json.Marshal(map[string]any{"Schedule": "17:00", "PMOUserID": pmo, "LeaderBusinesses": map[string][]string{}})
	run, _, err := store.EstablishPreparedRun(ctx, EstablishRunInput{Environment: "override-tests", PolicyKey: "weekly", InitialWeekStart: "2026-11-02", ScheduledAt: time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC), ConfigSnapshot: raw, Seed: 45}, "override-worker", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SampleRun(ctx, run.ID, "override-worker", run.FencingToken); err != nil {
		t.Fatal(err)
	}
	var selected SelectionRecord
	if err := db.Where("requirement_id=? AND role='leader'", req).Take(&selected).Error; err != nil {
		t.Fatal(err)
	}
	actor := ManagementActor{UserID: pmo, CanManage: true}
	input := OverrideAssignmentInput{SelectionID: selected.ID, ReviewerID: a, Reason: "explicit mapping repair", IdempotencyKey: "override-1", ExpectedVersion: 0}
	if err := db.Exec(`UPDATE product_acceptance_selections SET effective_reviewer_id=? WHERE id=?`, a, selected.ID).Error; err == nil {
		t.Fatal("unaudited effective assignment accepted")
	}
	invalid := input
	invalid.IdempotencyKey = "inactive-repair"
	invalid.ReviewerID = uuid.NewString()
	if _, err := store.OverrideSelectionAssignment(ctx, actor, invalid); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing reviewer accepted: %v", err)
	}
	invalid.ReviewerID = pd
	invalid.IdempotencyKey = "self-repair"
	if _, err := store.OverrideSelectionAssignment(ctx, actor, invalid); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self repair accepted: %v", err)
	}
	first, err := store.OverrideSelectionAssignment(ctx, actor, input)
	if err != nil || first.AssignmentVersion != 1 || first.Mode != "random" {
		t.Fatalf("override %+v %v", first, err)
	}
	if _, err := store.OverrideSelectionAssignment(ctx, ManagementActor{UserID: pd, CanManage: true}, OverrideAssignmentInput{SelectionID: selected.ID, ReviewerID: b, Reason: "own unpublished", IdempotencyKey: "own", ExpectedVersion: 1}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self unpublished management %v", err)
	}
	again, err := store.OverrideSelectionAssignment(ctx, actor, input)
	if err != nil || again != first {
		t.Fatalf("override replay %+v %v", again, err)
	}
	input.IdempotencyKey = "override-2"
	input.ReviewerID = b
	if _, err := store.OverrideSelectionAssignment(ctx, actor, input); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale override version %v", err)
	}
	input.ExpectedVersion = 1
	second, err := store.OverrideSelectionAssignment(ctx, actor, input)
	if err != nil || second.AssignmentVersion != 2 {
		t.Fatalf("second override %+v %v", second, err)
	}
	var wg sync.WaitGroup
	outcomes := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			attempt := input
			attempt.ExpectedVersion = 2
			attempt.IdempotencyKey = fmt.Sprintf("concurrent-override-%d", index)
			_, err := store.OverrideSelectionAssignment(ctx, actor, attempt)
			outcomes <- err
		}(i)
	}
	wg.Wait()
	close(outcomes)
	success, conflict := 0, 0
	for err := range outcomes {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent override success=%d conflict=%d", success, conflict)
	}
	assignment, err := store.AssignSelection(ctx, selected.ID, ReviewerRoster{}, "override-worker", run.FencingToken, at)
	if err != nil || assignment.ReviewerID != b {
		t.Fatalf("worker ignored explicit repair %+v %v", assignment, err)
	}
	mission, err := store.CreateReview(ctx, CreateReviewInput{SelectionID: selected.ID, RequirementURL: "https://codrive.test/board/" + req, CreatedAt: at, RunOwner: "override-worker", FencingToken: run.FencingToken}, func(tx *gorm.DB, e Event) error {
		return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	var record Record
	if err := db.Where("mission_id=?", mission.ID).Take(&record).Error; err != nil || record.ReviewerID != b {
		t.Fatalf("created reviewer %+v %v", record, err)
	}
	var unchanged SelectionRecord
	if err := db.Where("id=?", selected.ID).Take(&unchanged).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.Mode != selected.Mode || unchanged.ReviewerID != nil || string(unchanged.FrozenFacts) != string(selected.FrozenFacts) {
		t.Fatal("explicit repair rewrote original selection")
	}
	replayed, err := store.OverrideSelectionAssignment(ctx, actor, OverrideAssignmentInput{SelectionID: selected.ID, ReviewerID: a, Reason: "explicit mapping repair", IdempotencyKey: "override-1", ExpectedVersion: 0})
	if err != nil || replayed != first {
		t.Fatalf("published receipt replay %+v %v", replayed, err)
	}
	input.IdempotencyKey = "after-publish"
	input.ExpectedVersion = 3
	if _, err := store.OverrideSelectionAssignment(ctx, actor, input); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("published task bypassed normal transfer: %v", err)
	}
	if err := db.Exec(`UPDATE product_acceptance_assignment_overrides SET reason='rewritten' WHERE selection_id=?`, selected.ID).Error; err == nil {
		t.Fatal("override history mutable")
	}
	ownPage, err := store.Diagnostics(ctx, ManagementActor{UserID: pd, CanManage: true}, DiagnosticsQuery{RequirementID: req, PageSize: 20})
	if err != nil || len(ownPage.Entries) != 0 {
		t.Fatalf("uncreated other role disclosed after leader publication %+v %v", ownPage, err)
	}
}
