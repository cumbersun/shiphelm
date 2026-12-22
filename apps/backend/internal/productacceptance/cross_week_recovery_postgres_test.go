package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestCrossWeekFailedGenerationKeepsParticipationPostgres(t *testing.T) {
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
	store := NewStore(tx)
	cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
	observed := cutoff.Add(-24 * time.Hour)
	store.now = func() time.Time { return observed }
	exec := func(q string, args ...any) {
		t.Helper()
		if err := tx.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	business, pmo, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	pmoRole := uuid.NewString()
	exec(`ALTER TABLE requirements ALTER COLUMN requirement_type SET DEFAULT 'PRODUCT'`)
	exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PMO','ACTIVE')`, pmoRole)
	exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, pmo, reviewer)
	ids := []string{}
	for i := 0; i < 5; i++ {
		id, _ := seedManagementCandidate(t, tx, store)
		ids = append(ids, id)
		exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type) VALUES (?,?,?,?,'PARTICIPANT')`, uuid.NewString(), id, pmo, pmoRole)
		exec(`UPDATE requirements SET lead_business_id=?,info_review_complexity='L2' WHERE id=?`, business, id)
		exec(`INSERT INTO space_business(space_id,business_id) SELECT p.space_id,? FROM projects p JOIN requirements r ON r.project_id=p.id WHERE r.id=?`, business, id)
		seedQualifiedReviewOwnerForRequirement(t, tx, id)
		if facts, err := store.RefreshRequirement(ctx, id, observed, SourceOptions{Schedule: "17:00"}); err != nil || facts.State != "eligible" {
			t.Fatal(facts, err)
		}
	}
	var missionsBefore int64
	if err := tx.Table("missions").Count(&missionsBefore).Error; err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE users SET user_key='cross-week-leader' WHERE id=?`, pmo)
	config, err := json.Marshal(map[string]any{"Schedule": "17:00", "RevalidateSources": true, "PMOUserID": pmo, "LeaderBusinesses": map[string][]string{"cross-week-leader": {business}}})
	if err != nil {
		t.Fatal(err)
	}
	input := EstablishRunInput{Environment: "cross-week-failure", PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff, ConfigSnapshot: withFixtureSpaces(t, tx, config), Seed: 101}
	run, _, err := store.EstablishPreparedRun(ctx, input, "failed-assignment-worker", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	observed = cutoff.Add(time.Minute)
	// Configure a Leader so this still exercises cross-week generation recovery
	// through a real transactional event failure, rather than the skip path.
	failLeader := true
	write := func(bound *gorm.DB, e Event) error {
		var record Record
		if err := bound.Where("mission_id=?", e.MissionID).Take(&record).Error; err != nil {
			return err
		}
		if failLeader && record.Role == Leader {
			return errors.New("leader outbox unavailable")
		}
		return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
	}
	resume := ResumeRunInput{RunID: run.ID, Owner: "failed-assignment-worker", FencingToken: run.FencingToken, Now: func() time.Time { return observed }, RequirementURL: func(f FrozenFacts) (string, error) { return "https://codrive.test/board/" + f.RequirementID, nil }}
	progress, err := store.ResumeRun(ctx, resume, write)
	if err == nil || !strings.Contains(err.Error(), "leader outbox unavailable") || progress.Failed != 1 || progress.Created != 2 || progress.State != "completed_with_errors" {
		t.Fatal("expected real Leader outbox failure and two Owner tasks", progress, err)
	}
	var failed SelectionRecord
	if err := tx.Where("run_id=? AND role='leader' AND state='error'", run.ID).Take(&failed).Error; err != nil || failed.MissionID != nil || failed.Mode != "random" {
		t.Fatal("failed assignment state", failed, err)
	}
	var notSelected, claims int64
	if err := tx.Table("product_acceptance_selections").Where("run_id=? AND mode='not_selected'", run.ID).Count(&notSelected).Error; err != nil || notSelected != 7 {
		t.Fatal("unselected identities", notSelected, err)
	}
	if err := tx.Table("product_acceptance_claims").Where("run_id=? AND state='committed'", run.ID).Count(&claims).Error; err != nil || claims != 5 {
		t.Fatal("entire population must be permanently participated", claims, err)
	}
	type decision struct {
		ID, RequirementID        string
		Role                     Role
		Mode                     string
		CandidateRevision        int64
		FrozenFacts, GroupCounts json.RawMessage
	}
	read := func() []decision {
		t.Helper()
		var rows []decision
		if err := tx.Table("product_acceptance_selections").Where("run_id=?", run.ID).Order("role,requirement_id").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := read()
	// A request to establish/sample the same occurrence must ignore a new seed.
	replay := input
	replay.Seed = 999
	existing, created, err := store.EstablishRun(ctx, replay)
	if err != nil || created || existing.ID != run.ID || !reflect.DeepEqual(existing.RandomState, run.RandomState) {
		t.Fatal("manual rerun replaced original draw", existing, created, err)
	}
	if err := store.SampleRun(ctx, run.ID, "failed-assignment-worker", run.FencingToken); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, read()) {
		t.Fatal("rerun changed decisions")
	}
	observed = cutoff.AddDate(0, 0, 7).Add(time.Minute)
	nextInput := input
	nextInput.ScheduledAt = cutoff.AddDate(0, 0, 7)
	nextInput.Seed = 103
	next, _, err := store.EstablishPreparedRun(ctx, nextInput, "next-week-worker", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := tx.Table("product_acceptance_run_candidates").Where("run_id=?", next.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("unselected or assignment-failed source redrawn next week", count, err)
	}
	// Model the old lease having expired before another worker repairs the
	// established batch. AcquireRunLease still executes against PostgreSQL.
	exec(`UPDATE product_acceptance_runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?`, run.ID)
	recoveryLease, err := store.AcquireRunLease(ctx, run.ID, "recovered-original-worker", time.Minute)
	if err != nil || recoveryLease.FencingToken <= run.FencingToken {
		t.Fatal("original batch lease was not taken over", recoveryLease, err)
	}
	resume.Owner = "recovered-original-worker"
	resume.FencingToken = recoveryLease.FencingToken
	failLeader = false
	if _, err := store.OverrideSelectionAssignment(ctx, ManagementActor{UserID: pmo, CanManage: true}, OverrideAssignmentInput{SelectionID: failed.ID, ReviewerID: reviewer, Reason: "repair original failed assignment", IdempotencyKey: "cross-week-repair", ExpectedVersion: 0}); err != nil {
		t.Fatal(err)
	}
	// A fresh Store resumes the original batch, not the empty next-week batch.
	recovered := NewStore(tx)
	recovered.now = func() time.Time { return observed }
	progress, err = recovered.ResumeRun(ctx, resume, write)
	if err != nil || progress.Created != 1 || progress.Failed != 0 || progress.State != "completed" {
		t.Fatal("original failed batch did not resume", progress, err)
	}
	if !reflect.DeepEqual(before, read()) {
		t.Fatal("assignment recovery changed random identity/accounting")
	}
	if err := tx.Where("id=?", failed.ID).Take(&failed).Error; err != nil || failed.MissionID == nil || failed.State != "created" || failed.RunID == nil || *failed.RunID != run.ID {
		t.Fatal("repaired task not in original batch", failed, err)
	}
	var record Record
	if err := tx.Where("mission_id=?", *failed.MissionID).Take(&record).Error; err != nil || record.ReviewerID != reviewer || record.RequirementID != failed.RequirementID {
		t.Fatal("recovered reviewer", record, err)
	}
	if err := tx.Table("missions").Count(&count).Error; err != nil || count-missionsBefore != 3 {
		t.Fatal("recovery duplicated or orphaned Mission", count-missionsBefore, err)
	}
	progress, err = recovered.ResumeRun(ctx, resume, write)
	if err != nil || progress.Created != 0 || progress.Failed != 0 || progress.State != "completed" {
		t.Fatal("completed batch replay", progress, err)
	}
	if err := tx.Table("mission_acceptance_records").Where("requirement_id IN ?", ids).Count(&count).Error; err != nil || count != 3 {
		t.Fatal("wrong final review count", count, err)
	}
}
