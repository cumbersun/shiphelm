package workflowexecution

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestManualCompletionPostgres(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("WORKFLOW_TEST_DSN not configured")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	schema := "manual_completion_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY);CREATE TABLE work_items(id uuid PRIMARY KEY,status text DEFAULT 'pending',deleted_at timestamptz);CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version int,graph jsonb);CREATE TABLE requirement_nodes(id uuid,default_task_rules jsonb);CREATE TABLE business(title text);`).Error)
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261023_workflow_restart_latest.sql", "20261023_workflow_manual_completion.sql", "20261028_workflow_manual_reopen.sql", "20261028_workflow_manual_reopen.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	task, user, pub := uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"form","type":"agent","name":"基本信息","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"}]}},{"id":"doc","type":"agent","outputs":[{"id":"doc","type":"FILE","required":true}]}],"edges":[{"source":"form","target":"doc"}]}`)
	must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
	must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, pub).Error)
	must(db.Exec("INSERT INTO business VALUES ('原始标题')").Error)
	if db.Exec("UPDATE work_items SET status='completed' WHERE id=?", task).Error == nil {
		t.Fatal("ordinary completion bypassed workflow")
	}
	instance := Instance{ID: uuid.NewString(), WorkItemID: task, PublicationID: pub, RoundNo: 1, Status: "ACTIVE", StateVersion: 1, CreationRequestID: uuid.NewString(), CreationRequestHash: "test", CreationReceipt: Values{}}
	must(db.Create(&instance).Error)
	step := Step{ID: uuid.NewString(), InstanceID: instance.ID, NodeKey: "form", StepOrder: 1, Status: "READY", InputRevision: 1, StateVersion: 1}
	must(db.Create(&step).Error)
	artifact := uuid.NewString()
	failComplete := false
	runtime := func(tx *gorm.DB) *Runtime {
		return &Runtime{DB: tx, TaskID: task, ActorID: user, TaskStatus: "pending", Publication: Publication{ID: pub, Graph: graph}, CheckWritable: func() error { return nil }, ReadValues: func() (Values, error) {
			var title string
			e := tx.Table("business").Select("title").Scan(&title).Error
			return Values{"title": title}, e
		}, WriteValues: func(v Values) error { return tx.Exec("UPDATE business SET title=?", v["title"]).Error }, ResolveManualArtifact: func(id string) (ManualArtifact, error) {
			if id != artifact {
				return ManualArtifact{}, errors.New("foreign artifact")
			}
			return ManualArtifact{ID: id}, nil
		}, CompleteManualTask: func() error {
			if failComplete {
				return errors.New("lifecycle failed")
			}
			if e := tx.Exec("SELECT set_config('app.workflow_manual_completion',?,true)", task).Error; e != nil {
				return e
			}
			return tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", task).Error
		}}
	}
	view, e := runtime(db).ManualCompletionView()
	must(e)
	req := ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: pub, BaseHash: view["baseHash"].(string), Values: map[string]Values{"form": {"title": "人工修改"}}, ArtifactIDs: []string{artifact}}
	submit := func(q ManualCompletionRequest) error {
		return db.Transaction(func(tx *gorm.DB) error { _, e := runtime(tx).CompleteManually(q); return e })
	}
	bad := req
	bad.ArtifactIDs = nil
	if submit(bad) == nil {
		t.Fatal("missing document accepted")
	}
	bad = req
	bad.ArtifactIDs = []string{uuid.NewString()}
	if submit(bad) == nil {
		t.Fatal("foreign document accepted")
	}
	bad = req
	bad.BaseHash = "old"
	if submit(bad) == nil {
		t.Fatal("stale business values accepted")
	}
	failComplete = true
	if submit(req) == nil {
		t.Fatal("expected lifecycle failure")
	}
	failComplete = false
	var title string
	must(db.Table("business").Select("title").Scan(&title).Error)
	if title != "原始标题" {
		t.Fatal("business write escaped rollback")
	}
	var count int64
	must(db.Model(&manualCompletion{}).Count(&count).Error)
	if count != 0 {
		t.Fatal("audit escaped rollback")
	}
	must(submit(req))
	must(submit(req))
	must(db.First(&step, "id=?", step.ID).Error)
	if step.Status != "READY" {
		t.Fatal("manual completion forged node status")
	}
	must(db.First(&instance, "id=?", instance.ID).Error)
	if instance.Status != "CANCELLED" {
		t.Fatal("instance not closed")
	}
	must(db.Model(&manualCompletion{}).Count(&count).Error)
	if count != 1 {
		t.Fatal("duplicate completion record")
	}
	bad = req
	bad.ArtifactIDs = nil
	if submit(bad) == nil {
		t.Fatal("idempotency payload mismatch accepted")
	}
	// Completed tasks allow corrections without re-emitting completion side effects.
	must(db.Transaction(func(tx *gorm.DB) error {
		r := runtime(tx)
		r.TaskStatus = "completed"
		r.CheckWritable = func() error { return errors.New("already completed") }
		r.CheckReprocessable = func() error { return nil }
		r.CompleteManualTask = func() error { t.Fatal("completion called twice"); return nil }
		v, e := r.ManualCompletionView()
		if e != nil {
			return e
		}
		q := req
		q.IdempotencyKey = uuid.NewString()
		q.BaseHash = v["baseHash"].(string)
		q.Values = map[string]Values{"form": {"title": "完成后修正"}}
		_, e = r.CompleteManually(q)
		return e
	}))
	must(db.Table("business").Select("title").Scan(&title).Error)
	if title != "完成后修正" {
		t.Fatal(title)
	}

	// The task status control may undo a manual completion only while the
	// current Workflow round remains unfinished, without reprocessing steps.
	migrationCancel, err := os.ReadFile("../../sql/migrations/20261030_workflow_cancel_manual_completion.sql")
	must(err)
	must(db.Exec(string(migrationCancel)).Error)
	must(db.Exec(string(migrationCancel)).Error)

	t.Run("completion before workflow starts without manual records", func(t *testing.T) {
		freshTask := uuid.NewString()
		must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", freshTask, pub).Error)
		must(db.Create(&manualCompletion{ID: uuid.NewString(), WorkItemID: freshTask, PublicationID: pub, ActorID: user, IdempotencyKey: uuid.NewString(), RequestHash: "fresh", Snapshot: Values{}}).Error)
		must(db.Transaction(func(tx *gorm.DB) error {
			if e := tx.Exec("SELECT set_config('app.workflow_manual_completion',?,true)", freshTask).Error; e != nil {
				return e
			}
			return tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", freshTask).Error
		}))
		must(db.Where("work_item_id=?", freshTask).Delete(&manualCompletion{}).Error)
		must(db.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", freshTask).Error)
	})

	// Undo depends only on task/Workflow state, even without manual records.
	rollbackNoManual := errors.New("rollback no-manual fixture")
	noManual := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Where("work_item_id=?", task).Delete(&manualCompletion{}).Error; e != nil {
			return e
		}
		if e := tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error; e != nil {
			return e
		}
		return rollbackNoManual
	})
	if !errors.Is(noManual, rollbackNoManual) {
		t.Fatalf("unfinished workflow without manual records must reopen: %v", noManual)
	}

	must(db.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error)
	must(db.First(&instance, "id=?", instance.ID).Error)
	must(db.First(&step, "id=?", step.ID).Error)
	if instance.Status != "CANCELLED" || step.Status != "READY" {
		t.Fatal("cancelling completion unexpectedly restarted workflow")
	}
	// Repeating manual completion after undo remains supported.
	must(db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT set_config('app.workflow_manual_completion',?,true)", task).Error; e != nil {
			return e
		}
		return tx.Exec("UPDATE work_items SET status='completed' WHERE id=?", task).Error
	}))
	must(db.Model(&Instance{}).Where("id=?", instance.ID).Update("status", "COMPLETED").Error)
	for _, withManualRecord := range []bool{true, false} {
		err := db.Transaction(func(tx *gorm.DB) error {
			if !withManualRecord {
				if e := tx.Where("work_item_id=?", task).Delete(&manualCompletion{}).Error; e != nil {
					return e
				}
			}
			return tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error
		})
		if err == nil {
			t.Fatalf("finished workflow reopened (manual records: %v)", withManualRecord)
		}
	}
	t.Run("current round determines completion", func(t *testing.T) {
		rollback := errors.New("rollback fixture")
		err := db.Transaction(func(tx *gorm.DB) error {
			next := Instance{ID: uuid.NewString(), WorkItemID: task, PublicationID: pub, RoundNo: 2, Status: "NOT_STARTED", StateVersion: 1, CreationRequestID: uuid.NewString(), CreationRequestHash: "next", CreationReceipt: Values{}}
			if e := tx.Create(&next).Error; e != nil {
				return e
			}
			if e := tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error; e != nil {
				return e
			}
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatalf("old completed round blocked current unfinished round: %v", err)
		}
	})

	must(db.Model(&Instance{}).Where("id=?", instance.ID).Update("status", "CANCELLED").Error)
	if db.Exec("UPDATE work_items SET status='pending' WHERE id=?", task).Error == nil {
		t.Fatal("manual undo must return to in_progress only")
	}

	// Closed manual workflows reopen through the production task trigger.
	must(db.Model(&Instance{}).Where("id=?", instance.ID).Update("status", "CANCELLED").Error)
	migration, e := os.ReadFile("../../sql/migrations/20261028_workflow_manual_reopen.sql")
	must(e)
	must(db.Exec(string(migration)).Error)
	must(db.Exec(string(migrationCancel)).Error)
	must(db.First(&instance, "id=?", instance.ID).Error)
	if instance.Status != "CANCELLED" {
		t.Fatal("migration changed closed workflow")
	}
	must(db.Model(&Step{}).Where("id=?", step.ID).Update("status", "CONFIRMED").Error)
	must(db.First(&step, "id=?", step.ID).Error)
	must(db.Transaction(func(tx *gorm.DB) error {
		r := runtime(tx)
		r.TaskStatus = "completed"
		r.ReopenTask = func() error {
			if e := tx.Exec("SELECT set_config('app.workflow_reopen', ?, true)", task).Error; e != nil {
				return e
			}
			return tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error
		}
		_, e := r.Reprocess(instance.ID, step.ID, ReprocessRequest{ExpectedInstanceVersion: instance.StateVersion, ExpectedStepVersion: step.StateVersion})
		return e
	}))
	var taskStatus string
	must(db.Table("work_items").Where("id=?", task).Select("status").Scan(&taskStatus).Error)
	if taskStatus != "in_progress" {
		t.Fatal("manual task not reopened")
	}

	for _, closedStatus := range []string{"cancelled", "skipped"} {
		must(db.Exec("UPDATE work_items SET status=? WHERE id=?", closedStatus, task).Error)
		must(db.First(&instance, "id=?", instance.ID).Error)
		if instance.Status != "CANCELLED" {
			t.Fatal("task close did not close workflow")
		}
		if db.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error == nil {
			t.Fatal("ordinary PATCH bypassed explicit reprocess")
		}
		must(db.First(&step, "id=?", step.ID).Error)
		must(db.Transaction(func(tx *gorm.DB) error {
			r := runtime(tx)
			r.TaskStatus = closedStatus
			r.ReopenTask = func() error {
				if e := tx.Exec("SELECT set_config('app.workflow_reopen', ?, true)", task).Error; e != nil {
					return e
				}
				return tx.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", task).Error
			}
			_, e := r.Reprocess(instance.ID, step.ID, ReprocessRequest{ExpectedInstanceVersion: instance.StateVersion, ExpectedStepVersion: step.StateVersion})
			return e
		}))
	}

}
