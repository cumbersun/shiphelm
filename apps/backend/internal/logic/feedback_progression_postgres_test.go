package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// This test owns a disposable database; it never connects to configured app DBs.
func feedbackProgressionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("FEEDBACK_PROGRESSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable progression database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "req4364_tests" {
		t.Fatalf("refuse non-test DB %s %v", name, err)
	}
	ddl := `CREATE TABLE IF NOT EXISTS spaces(id UUID PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS users(id UUID PRIMARY KEY, username TEXT, avatar_url TEXT, deleted_at TIMESTAMPTZ);
 CREATE TABLE IF NOT EXISTS business(id UUID PRIMARY KEY);
 CREATE TABLE IF NOT EXISTS space_business(space_id UUID NOT NULL, business_id UUID NOT NULL, deleted_at TIMESTAMPTZ);
 CREATE TABLE IF NOT EXISTS projects(id UUID PRIMARY KEY, space_id UUID, deleted_at TIMESTAMPTZ);
 CREATE TABLE IF NOT EXISTS requirements(id UUID PRIMARY KEY, requirement_no TEXT, title TEXT, status TEXT, project_id UUID, updated_at TIMESTAMPTZ DEFAULT now(), deleted_at TIMESTAMPTZ);
 CREATE TABLE IF NOT EXISTS bugs(id UUID PRIMARY KEY, bug_no TEXT, title TEXT, status TEXT, space_id UUID, requirement_id UUID, updated_at TIMESTAMPTZ DEFAULT now(), deleted_at TIMESTAMPTZ);
 ALTER TABLE bugs ADD COLUMN IF NOT EXISTS primary_business_id TEXT NOT NULL DEFAULT '';
 CREATE TABLE IF NOT EXISTS storage_objects(id UUID PRIMARY KEY, size_bytes BIGINT, content_type TEXT, object_key TEXT, provider TEXT, bucket TEXT, region TEXT, status TEXT, deleted_at TIMESTAMPTZ);
 CREATE TABLE IF NOT EXISTS attachments(id UUID PRIMARY KEY, entity_type TEXT, entity_id UUID, file_name TEXT, size_bytes BIGINT, content_type TEXT, created_at TIMESTAMPTZ DEFAULT now());
 CREATE TABLE IF NOT EXISTS audit_logs(id UUID PRIMARY KEY DEFAULT gen_random_uuid(), resource_type TEXT, resource_id UUID, actor_id UUID, action_type TEXT, prev_state JSONB, context JSONB, created_at TIMESTAMPTZ DEFAULT now());
 ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor_name TEXT;`
	if _, err = db.Exec(ddl + `ALTER TABLE storage_objects ADD COLUMN IF NOT EXISTS size_bytes BIGINT, ADD COLUMN IF NOT EXISTS content_type TEXT;`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"add_feedback_center.sql", "add_feedback_progression.sql", "add_activity_outbox.sql", "add_feedback_progression.sql", "20261109_feedback_optimizations.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + path)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(string(raw)); e != nil {
			t.Fatalf("%s: %v", path, e)
		}
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return gdb
}

type feedbackProgressionRequirements struct {
	model.RequirementsModel
	db *gorm.DB
}

func (f feedbackProgressionRequirements) FindOne(ctx context.Context, id string) (*model.Requirements, error) {
	var target struct{ ID, RequirementNo, Title, Status string }
	err := f.db.WithContext(ctx).Table("requirements").Where("id=?", id).Take(&target).Error
	return &model.Requirements{Id: target.ID, RequirementNo: target.RequirementNo, Title: target.Title, Status: target.Status, Extra: "{}"}, err
}
func (f feedbackProgressionRequirements) GetSpaceIDByRequirementID(ctx context.Context, id string) (string, error) {
	var value string
	err := f.db.WithContext(ctx).Raw("SELECT p.space_id FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?", id).Scan(&value).Error
	return value, err
}

type feedbackProgressionBugs struct {
	model.BugsModel
	db *gorm.DB
}

func (f feedbackProgressionBugs) FindOne(ctx context.Context, id string) (*model.Bugs, error) {
	var target struct {
		ID, BugNo, Title, Status, PrimaryBusinessID string
		SpaceID                                     sql.NullString
	}
	err := f.db.WithContext(ctx).Table("bugs").Where("id=?", id).Take(&target).Error
	return &model.Bugs{Id: target.ID, BugNo: target.BugNo, Title: target.Title, Status: target.Status, SpaceId: target.SpaceID, PrimaryBusinessId: target.PrimaryBusinessID}, err
}
func feedbackProgressionManualLogic(ctx context.Context, db *gorm.DB, actor string) *LifecycleAPILogic {
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
	service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db)}
	service.RequirementsModel = feedbackProgressionRequirements{db: db}
	service.BugsModel = feedbackProgressionBugs{db: db}
	return NewLifecycleAPILogic(ctx, service)
}

func TestFeedbackProgressionPostgres(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	ctx := context.Background()
	for _, scenario := range []struct {
		name, kind string
		legacyBug  bool
	}{
		{"suggestion", "suggestion", false}, {"issue", "issue", false}, {"legacy Bug", "issue", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			kind := scenario.kind
			space, actor, project, id, target := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			for _, q := range []struct {
				sql  string
				args []any
			}{{"INSERT INTO spaces(id) VALUES (?)", []any{space}}, {"INSERT INTO users(id, username) VALUES (?, 'PD/QC')", []any{actor}}, {"INSERT INTO projects(id, space_id) VALUES (?,?)", []any{project, space}}} {
				if err := db.Exec(q.sql, q.args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			table, done, number := "requirements", "DONE", "REQ-1"
			if kind == "issue" {
				table, done, number = "bugs", "closed", "BUG-1"
			}
			if kind == "suggestion" {
				db.Exec("INSERT INTO requirements(id, requirement_no, title, status, project_id) VALUES (?,?,'关联需求','ACTIVE',?)", target, number, project)
			} else if scenario.legacyBug {
				business := uuid.NewString()
				if err := db.Exec("INSERT INTO space_business(space_id,business_id) VALUES(?,?)", space, business).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Exec("INSERT INTO bugs(id,bug_no,title,status,primary_business_id) VALUES(?,?,'历史关联 Bug','resolved',?)", target, number, business).Error; err != nil {
					t.Fatal(err)
				}
			} else {
				db.Exec("INSERT INTO bugs(id, bug_no, title, status, space_id) VALUES (?,?,'关联 Bug','resolved',?)", target, number, space)
			}
			row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: kind, Title: "推进测试", Description: "测试", CreatedBy: actor, UpdatedBy: actor}
			if err := db.Transaction(func(tx *gorm.DB) error {
				r := repo.NewFeedbackRepository(tx)
				if err := r.Create(ctx, row); err != nil {
					return err
				}
				if err := acceptFeedback(row); err != nil {
					return err
				}
				row.ProcessingSubmitted = false
				row.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"有效建议","suggestionType":"功能优化","priority":"P1","complexity":"L1"}}`)
				link := &repo.FeedbackLinkRecord{FeedbackID: id, RequirementID: &target, Source: "existing", CreatedBy: actor}
				if kind == "issue" {
					row.CurrentStep = "issue_evaluation"
					row.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"确认 Bug","issueType":"代码类问题","comment":"测试评估回复"},"issueProcessing":{"hasFinancialLoss":false,"rootCause":"已修复"}}`)
					link.RequirementID = nil
					link.BugID = &target
				}
				if err := r.CreateLink(ctx, link); err != nil {
					return err
				}
				request, err := feedbackProgressionRequest(row)
				if err != nil {
					return err
				}
				result, err := executeFeedbackWorkflow(feedbackProgressionManualLogic(ctx, tx, actor), row, request)
				if err != nil {
					return err
				}
				if row.Stage != "processing" || !row.ProcessingSubmitted || result.SubmissionID != "" {
					t.Fatal("manual submit bypassed the completion gate")
				}
				if err := r.Save(ctx, row, row.Version); err != nil {
					return err
				}
				for _, role := range []string{"TS", "TS"} {
					if err := tx.Exec("INSERT INTO feedback_participants(id,feedback_id,role_code,user_id,created_by) VALUES (?,?,?,?,?) ON CONFLICT DO NOTHING", uuid.NewString(), id, role, actor, actor).Error; err != nil {
						return err
					}
				}
				return repo.NewFeedbackProgressionRepository(tx).Schedule(ctx, row)
			}); err != nil {
				t.Fatal(err)
			}
			loadJob := func() repo.FeedbackProgressionJob {
				var j repo.FeedbackProgressionJob
				if err := db.Where("feedback_id = ? AND processing_generation = ?", id, row.ProcessingGeneration).Take(&j).Error; err != nil {
					t.Fatal(err)
				}
				return j
			}
			run := func() {
				db.Model(&repo.FeedbackProgressionJob{}).Where("feedback_id = ?", id).Update("next_retry_at", time.Now().Add(-time.Second))
				if err := processFeedbackProgression(ctx, service, loadJob()); err != nil {
					t.Fatal(err)
				}
			}
			run()
			current, _ := service.FeedbackRepo.FindOne(ctx, id)
			if current.Stage != "processing" || loadJob().Status != "waiting" {
				t.Fatalf("unfinished target advanced: %+v", current)
			}
			var n int64
			db.Model(&repo.FeedbackSubmissionRecord{}).Where("feedback_id = ?", id).Count(&n)
			if n != 0 {
				t.Fatal("waiting wrote completed snapshot")
			}
			// Deleted/cancelled associations require manual compensation, not completion.
			db.Exec("UPDATE "+table+" SET deleted_at=now() WHERE id=?", target)
			run()
			current, _ = service.FeedbackRepo.FindOne(ctx, id)
			if current.Stage != "processing" || loadJob().Status != "blocked" || loadJob().LastError == "" {
				t.Fatalf("deleted target was not blocked: %+v", loadJob())
			}
			db.Exec("UPDATE "+table+" SET deleted_at=NULL WHERE id=?", target)
			if err := repo.NewFeedbackProgressionRepository(db).Schedule(ctx, current); err != nil {
				t.Fatal(err)
			}
			db.Exec("UPDATE "+table+" SET status=?,updated_at=now() WHERE id=?", done, target)
			// Frozen tickets observe state notifications but never advance.
			if kind == "suggestion" {
				db.Exec("UPDATE feedback_tickets SET is_suspended=true WHERE id=?", id)
				run()
				current, _ = service.FeedbackRepo.FindOne(ctx, id)
				if current.Stage != "processing" {
					t.Fatal("suspended advanced")
				}
				db.Exec("UPDATE feedback_tickets SET is_suspended=false WHERE id=?", id)
			}
			// Force a failed snapshot/outbox transaction, then verify durable retry.
			db.Exec(`CREATE OR REPLACE FUNCTION fail_b3_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected outbox failure'; END $$`)
			db.Exec(`CREATE TRIGGER fail_b3_outbox BEFORE INSERT ON activity_outbox FOR EACH ROW EXECUTE FUNCTION fail_b3_outbox()`)
			db.Model(&repo.FeedbackProgressionJob{}).Where("feedback_id = ?", id).Update("next_retry_at", time.Now().Add(-time.Second))
			dispatchFeedbackProgression(ctx, service)
			db.Exec(`DROP TRIGGER fail_b3_outbox ON activity_outbox`)
			current, _ = service.FeedbackRepo.FindOne(ctx, id)
			if current.Stage != "processing" || loadJob().Status != "retry" || loadJob().RetryCount != 1 || loadJob().LastError == "" {
				t.Fatalf("failure not retained: %+v %+v", current, loadJob())
			}
			db.Model(&repo.FeedbackSubmissionRecord{}).Where("feedback_id = ?", id).Count(&n)
			if n != 0 {
				t.Fatal("snapshot escaped rollback")
			}
			otherEditor := uuid.NewString()
			db.Exec("INSERT INTO users(id,username) VALUES (?, '基础资料编辑人')", otherEditor)
			db.Exec("UPDATE feedback_tickets SET updated_by=? WHERE id=?", otherEditor, id)
			// Two workers delivering the same revision create exactly one completion.
			db.Model(&repo.FeedbackProgressionJob{}).Where("feedback_id = ?", id).Update("next_retry_at", time.Now().Add(-time.Second))
			job := loadJob()
			var wg sync.WaitGroup
			errs := make(chan error, 2)
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func() { defer wg.Done(); errs <- processFeedbackProgression(ctx, service, job) }()
			}
			wg.Wait()
			close(errs)
			for e := range errs {
				if e != nil {
					t.Fatal(e)
				}
			}
			current, _ = service.FeedbackRepo.FindOne(ctx, id)
			if current.Stage != "pending_confirmation" || loadJob().Status != "done" {
				t.Fatalf("all complete not advanced %+v %+v", current, loadJob())
			}
			db.Model(&repo.FeedbackSubmissionRecord{}).Where("feedback_id = ?", id).Count(&n)
			if n != 1 {
				t.Fatalf("snapshots=%d", n)
			}
			var submission repo.FeedbackSubmissionRecord
			db.Where("feedback_id = ?", id).Take(&submission)
			if submission.SubmittedBy != actor {
				t.Fatalf("lost original submitter: %s", submission.SubmittedBy)
			}
			var snapshot struct {
				Links []map[string]any `json:"links"`
			}
			json.Unmarshal(submission.Snapshot, &snapshot)
			if len(snapshot.Links) != 1 || snapshot.Links[0]["status"] != done {
				t.Fatalf("snapshot %+v", snapshot)
			}
			db.Table("activity_outbox").Where("event_payload->>'objectId' = ? AND event_payload->>'actionType' = 'auto_advance'", id).Count(&n)
			if n != 1 {
				t.Fatalf("stage notifications=%d", n)
			}
			timelineCtx := context.WithValue(ctx, ctxkey.UserIDKey, actor)
			timelineCtx = context.WithValue(timelineCtx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
			timeline := NewActivityLogic(timelineCtx, service)
			timeline.store = &fakeActivityStore{}
			activity, err := timeline.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: id, ItemTypes: "system_event"})
			if err != nil || len(activity.Items) != 1 || activity.NextCursor != "" {
				t.Fatalf("want one automatic transition before outbox delivery: %+v %v", activity, err)
			}
			item := activity.Items[0]
			detail, _ := item.Detail.(*ActivityEventDetailInput)
			if item.EventType != "feedback_auto_advance" || item.Actor == nil || item.Actor.SystemKey != "feedback_progression" ||
				detail == nil || detail.DetailTarget["sourceEventId"] != submission.OperationID ||
				len(detail.Changes) != 1 || detail.Changes[0].OldValue != "processing" || detail.Changes[0].NewValue != "pending_confirmation" {
				t.Fatalf("wrong automatic transition: %+v detail=%+v", item, detail)
			}
			// Old generation deliveries after return must not advance the new draft.
			db.Exec("UPDATE feedback_tickets SET stage='processing',current_step=?,processing_generation=processing_generation+1,processing_submitted=false,node_attempt=node_attempt+1 WHERE id=?", map[string]string{"suggestion": "suggestion_evaluation", "issue": "issue_evaluation"}[kind], id)
			if err := processFeedbackProgression(ctx, service, job); err != nil {
				t.Fatal(err)
			}
			current, _ = service.FeedbackRepo.FindOne(ctx, id)
			if current.Stage != "processing" {
				t.Fatal("old generation advanced")
			}
			// Already-completed dependencies may advance in the same manual submit.
			if err := db.Transaction(func(tx *gorm.DB) error {
				request, err := feedbackProgressionRequest(current)
				if err != nil {
					return err
				}
				result, err := executeFeedbackWorkflow(feedbackProgressionManualLogic(ctx, tx, actor), current, request)
				if err != nil {
					return err
				}
				if current.Stage != "pending_confirmation" || result.SubmissionID == "" {
					t.Fatal("complete manual submit did not finish")
				}
				return repo.NewFeedbackRepository(tx).Save(ctx, current, current.Version)
			}); err != nil {
				t.Fatal(err)
			}

		})
	}
}

func TestFeedbackLinkedStatusPostgresObservesEveryStageWithoutAdvancing(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	for _, kind := range []string{"issue", "suggestion"} {
		for _, tc := range []struct{ stage, step string }{{"processing", ""}, {"pending_confirmation", "ts_confirmation"}, {"pending_review", "ts_review"}, {"closed", "closed"}} {
			t.Run(kind+"/"+tc.stage, func(t *testing.T) {
				space, actor, project, target := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
				db.Exec("INSERT INTO spaces(id) VALUES (?)", space)
				db.Exec("INSERT INTO users(id,username) VALUES (?, '通知测试人')", actor)
				db.Exec("INSERT INTO projects(id,space_id) VALUES (?,?)", project, space)
				row := &repo.FeedbackTicketRecord{ID: uuid.NewString(), SpaceID: space, FeedbackType: kind, Title: "关联状态通知测试", Description: "测试", CreatedBy: actor, UpdatedBy: actor}
				if err := db.Transaction(func(tx *gorm.DB) error { return repo.NewFeedbackRepository(tx).Create(ctx, row) }); err != nil {
					t.Fatal(err)
				}
				step := tc.step
				if step == "" {
					step = map[string]string{"issue": "issue_evaluation", "suggestion": "suggestion_evaluation"}[kind]
				}
				if err := db.Exec("UPDATE feedback_tickets SET stage=?,current_step=? WHERE id=?", tc.stage, step, row.ID).Error; err != nil {
					t.Fatal(err)
				}
				row.Stage, row.CurrentStep = tc.stage, step
				link := &repo.FeedbackLinkRecord{FeedbackID: row.ID, Source: "existing", CreatedBy: actor}
				table, done := "bugs", "closed"
				if kind == "issue" {
					link.BugID = &target
					db.Exec("INSERT INTO bugs(id,bug_no,title,status,space_id) VALUES (?,'BUG-1','通知测试','new',?)", target, space)
				} else {
					link.RequirementID = &target
					table, done = "requirements", "DONE"
					db.Exec("INSERT INTO requirements(id,requirement_no,title,status,project_id) VALUES (?,'REQ-1','通知测试','ACTIVE',?)", target, project)
				}
				if err := db.Transaction(func(tx *gorm.DB) error { return repo.NewFeedbackRepository(tx).CreateLink(ctx, link) }); err != nil {
					t.Fatal(err)
				}
				db.Exec("INSERT INTO feedback_participants(id,feedback_id,role_code,user_id,created_by) VALUES (?,?, 'WATCHER',?,?)", uuid.NewString(), row.ID, actor, actor)
				// Existing linked feedback must acquire a baseline without a user edit,
				// including drafts and feedback already beyond the processing gate.
				dispatchFeedbackProgression(ctx, service)
				var job repo.FeedbackProgressionJob
				if err := db.Where("feedback_id=? AND processing_generation=?", row.ID, row.ProcessingGeneration).Take(&job).Error; err != nil {
					t.Fatalf("linked status subscription missing: %v", err)
				}
				var n int64
				db.Table("activity_outbox").Where("event_payload->>'objectId'=?", row.ID).Count(&n)
				if n != 0 {
					t.Fatal("baseline sent a fictitious status change")
				}
				// An older progression process marks current non-processing jobs obsolete.
				db.Model(&job).Update("status", "obsolete")
				stale := job
				stale.ID = uuid.NewString()
				stale.ProcessingGeneration += 100
				stale.Status = "obsolete"
				stale.NextRetryAt = time.Now().Add(-time.Second)
				if err := db.Create(&stale).Error; err != nil {
					t.Fatal(err)
				}
				due, err := repo.NewFeedbackProgressionRepository(db).Due(ctx, 1000)
				if err != nil {
					t.Fatal(err)
				}
				for _, candidate := range due {
					if candidate.ID == stale.ID {
						t.Fatal("obsolete non-current generation was resurrected")
					}
				}
				db.Exec("UPDATE "+table+" SET status=?,updated_at=now() WHERE id=?", done, target)
				// The source callback announces completion before a later AI/node
				// update touches the same completed requirement/Bug timestamp.
				if err := db.Transaction(func(tx *gorm.DB) error {
					txService := &svc.ServiceContext{DefaultDB: tx, FeedbackRepo: repo.NewFeedbackRepository(tx), ActivityOutboxRepo: repo.NewActivityOutboxRepository(tx)}
					objectType, old := "bug", "new"
					if kind == "suggestion" {
						objectType, old = "requirement", "ACTIVE"
					}
					return enqueueFeedbackDependencyNotifications(ctx, txService, CreateActivityEventCommand{ObjectType: objectType, ObjectID: target, EventType: objectType + "_status_changed", OperationID: uuid.NewString(), Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "status", OldValue: old, NewValue: done}}}})
				}); err != nil {
					t.Fatal(err)
				}
				if err := db.Exec("UPDATE "+table+" SET updated_at=clock_timestamp() WHERE id=?", target).Error; err != nil {
					t.Fatal(err)
				}
				// Force the next poll due without changing the last observation time.
				db.Model(&job).UpdateColumn("next_retry_at", time.Now().Add(-time.Second))
				dispatchFeedbackProgression(ctx, service)
				dispatchFeedbackProgression(ctx, service)
				current, err := service.FeedbackRepo.FindOne(ctx, row.ID)
				if err != nil || current.Stage != tc.stage || current.ProcessingSubmitted || current.Version != row.Version {
					t.Fatalf("observation changed draft/stage: %+v %v", current, err)
				}
				db.Table("activity_outbox").Where("event_payload->>'objectId'=? AND event_payload->>'actionType'='linked_status_changed'", row.ID).Count(&n)
				if n != 1 {
					t.Fatalf("want one status notification, got %d", n)
				}
				db.Model(&repo.FeedbackSubmissionRecord{}).Where("feedback_id=?", row.ID).Count(&n)
				if n != 0 {
					t.Fatal("status observer wrote a completion snapshot")
				}
			})
		}
	}
}
