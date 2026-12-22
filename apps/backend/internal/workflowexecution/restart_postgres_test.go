package workflowexecution

import (
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
)

func TestRestartLatestPostgres(t *testing.T) {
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	schema := "workflow_documents_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)

	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY);CREATE TABLE work_items(id uuid PRIMARY KEY,status text DEFAULT 'pending',deleted_at timestamptz);CREATE TABLE workflows(id uuid PRIMARY KEY,scope_type text,status text,owner_user_id uuid,deleted_at timestamptz);CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version integer,graph jsonb);CREATE TABLE requirement_nodes(id uuid,default_task_rules jsonb);CREATE TABLE local_conversations(id uuid PRIMARY KEY,work_item_id uuid,workflow_step_id uuid);CREATE TABLE local_conversation_runs(id uuid PRIMARY KEY,conversation_id uuid,status text,workflow_projection_status text);CREATE TABLE local_conversation_messages(id uuid PRIMARY KEY,conversation_id uuid,content text,content_meta jsonb)`).Error)
	for _, name := range []string{"20261016_workflow_manual_execution.sql", "20261019_workflow_documents.sql", "20261021_workflow_reprocess.sql", "20261023_workflow_restart_latest.sql", "20261023_workflow_restart_latest.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + name)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	seed := func() (*Runtime, *Instance, Publication) {
		task, user, w, p1, p2 := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		old := json.RawMessage(`{"nodes":[{"id":"a","name":"旧节点","type":"agent","outputs":[{"id":"doc","type":"FILE"}]}],"edges":[]}`)
		next := json.RawMessage(`{"nodes":[{"id":"b","name":"新节点","type":"agent","outputs":[{"id":"doc2","type":"FILE"}]}],"edges":[]}`)
		must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
		must(db.Exec("INSERT INTO workflows VALUES (?,'ORGANIZATION','PUBLISHED',?,NULL)", w, user).Error)
		must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb),(?,?,2,?::jsonb)", p1, w, string(old), p2, w, string(next)).Error)
		must(db.Exec("INSERT INTO work_items(id,workflow_publication_id) VALUES (?,?)", task, p1).Error)
		rt := &Runtime{DB: db, TaskID: task, ActorID: user, TaskStatus: "pending", Publication: Publication{ID: p1, WorkflowID: w, Version: 1, Graph: old}}
		_, e := rt.Create(uuid.NewString())
		must(e)
		i, e := rt.Latest()
		must(e)
		return rt, i, Publication{ID: p2, WorkflowID: w, Version: 2, Graph: next}
	}
	restart := func(rt *Runtime, req RestartRequest) (Values, error) {
		var result Values
		err := db.Transaction(func(tx *gorm.DB) error {
			r := *rt
			r.DB = tx
			var id string
			if e := tx.Raw("SELECT id FROM work_items WHERE id=? FOR UPDATE", r.TaskID).Scan(&id).Error; e != nil {
				return e
			}
			var e error
			result, e = r.Restart(req)
			return e
		})
		return result, err
	}
	t.Run("untouched initialization switches without destructive confirmation", func(t *testing.T) {
		rt, i, p := seed()
		_, e := rt.Init(i.ID, i.Steps[0].ID, 1)
		must(e)
		info, e := rt.AvailableUpdate()
		must(e)
		if info == nil || info.Processed || info.Running {
			t.Fatalf("unexpected update %+v", info)
		}
		req := RestartRequest{ClientRequestID: uuid.NewString(), ExpectedPublicationID: rt.Publication.ID, TargetPublicationID: p.ID, ExpectedInstanceID: i.ID}
		result, e := restart(rt, req)
		must(e)
		latest, e := rt.Latest()
		must(e)
		if latest.ID == i.ID || latest.PublicationID != p.ID || latest.RoundNo != 2 || latest.Steps[0].NodeKey != "b" || latest.Steps[0].Status != "READY" {
			t.Fatalf("bad new instance %+v", latest)
		}
		replay, e := restart(rt, req)
		must(e)
		if Hash(replay) != Hash(result) {
			t.Fatal("retry created different instance")
		}
		var count int64
		must(db.Model(&Instance{}).Where("work_item_id=?", rt.TaskID).Count(&count).Error)
		if count != 2 {
			t.Fatal("duplicate restart")
		}
		var old Instance
		must(db.First(&old, "id=?", i.ID).Error)
		if old.Status != "SUPERSEDED" || old.PublicationID != rt.Publication.ID {
			t.Fatalf("lost old snapshot %+v", old)
		}
		if e := db.Model(&Instance{}).Where("id=?", old.ID).Update("status", "ACTIVE").Error; e == nil {
			t.Fatal("history reopened")
		}
		var binding string
		must(db.Table("work_items").Select("workflow_publication_id").Where("id=?", rt.TaskID).Scan(&binding).Error)
		if binding != p.ID {
			t.Fatal("task binding not switched")
		}
	})
	t.Run("processed history preserved and active AI blocked", func(t *testing.T) {
		rt, i, p := seed()
		_, e := rt.Init(i.ID, i.Steps[0].ID, 1)
		must(e)
		conv, run, msg := uuid.NewString(), uuid.NewString(), uuid.NewString()
		must(db.Exec("INSERT INTO local_conversations VALUES (?,?,?)", conv, rt.TaskID, i.Steps[0].ID).Error)
		must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,status) VALUES (?,?,'running')", run, conv).Error)
		must(db.Exec("INSERT INTO local_conversation_messages(id,conversation_id,content) VALUES (?,?,?)", msg, conv, "old conversation").Error)
		var out Output
		must(db.Where("step_id=?", i.Steps[0].ID).First(&out).Error)
		out.Materials = []DocumentMaterial{{MaterialRef: MaterialRef{OutputRecordID: out.ID, MaterialID: "old-file", ContentVersion: "v1"}, Title: "旧文档", SourceType: "LOCAL_FILE", LocalFileRef: &LocalDocumentRef{RelativePath: "docs/original.md"}}}
		must(db.Save(&out).Error)
		req := RestartRequest{ClientRequestID: uuid.NewString(), ExpectedPublicationID: rt.Publication.ID, TargetPublicationID: p.ID, ExpectedInstanceID: i.ID, ConfirmRestart: true}
		for _, status := range []string{"queued", "dispatched", "running", "running_unconfirmed", "stopping"} {
			must(db.Exec("UPDATE local_conversation_runs SET status=? WHERE id=?", status, run).Error)
			if _, e = restart(rt, req); e == nil {
				t.Fatalf("allowed %s", status)
			}
		}
		must(db.Exec("UPDATE local_conversation_runs SET status='completed' WHERE id=?", run).Error)
		must(db.Exec("UPDATE local_conversation_runs SET workflow_projection_status='PENDING' WHERE id=?", run).Error)
		if _, e = restart(rt, req); e == nil {
			t.Fatal("pending result projection must block restart")
		}
		must(db.Exec("UPDATE local_conversation_runs SET workflow_projection_status='APPLIED' WHERE id=?", run).Error)
		req.ConfirmRestart = false
		if _, e = restart(rt, req); e == nil {
			t.Fatal("processed workflow restarted without confirmation")
		}
		req.ConfirmRestart = true
		wrong := req
		wrong.TargetPublicationID = uuid.NewString()
		if _, e = restart(rt, wrong); e == nil {
			t.Fatal("stale target accepted")
		}
		_, e = restart(rt, req)
		must(e)
		var preserved Output
		must(db.First(&preserved, "id=?", out.ID).Error)
		if Hash(preserved.Materials) != Hash(out.Materials) {
			t.Fatal("documents changed")
		}
		var text string
		must(db.Table("local_conversation_messages").Select("content").Where("id=?", msg).Scan(&text).Error)
		if text != "old conversation" {
			t.Fatal("conversation deleted")
		}
		history, e := rt.History()
		must(e)
		if len(history) != 2 || history[1].Version != 1 || history[0].Version != 2 {
			t.Fatalf("bad history %+v", history)
		}
		rt.Publication = p
		current, e := rt.Latest()
		must(e)
		_, e = rt.Init(current.ID, current.Steps[0].ID, current.StateVersion)
		must(e)
		references, e := rt.DocumentUpdateContext(current.ID, current.Steps[0].ID)
		must(e)
		if len(references) != 1 || references[0]["protected"] != true || references[0]["historical"] != true || references[0]["relativePath"] != "docs/original.md" {
			t.Fatalf("old document overwrite protection missing: %+v", references)
		}
		oldRuntime := *rt
		oldRuntime.Publication = Publication{}
		must(db.Table("workflow_publications").First(&oldRuntime.Publication, "id=?", i.PublicationID).Error)
		detail, e := oldRuntime.Detail(i.ID, i.Steps[0].ID)
		must(e)
		if detail["config"].(Node).Name != "旧节点" {
			t.Fatal("history read newer configuration")
		}
	})
	t.Run("completed task reopens and old publication stays immutable", func(t *testing.T) {
		rt, i, p := seed()
		must(db.Model(&Step{}).Where("instance_id=?", i.ID).Update("status", "CONFIRMED").Error)
		must(db.Model(&Instance{}).Where("id=?", i.ID).Update("status", "COMPLETED").Error)
		must(db.Exec("UPDATE work_items SET status='completed' WHERE id=?", rt.TaskID).Error)
		rt.TaskStatus = "completed"
		reopened := false
		rt.ReopenTask = func() error { reopened = true; return nil }
		_, e := restart(rt, RestartRequest{ClientRequestID: uuid.NewString(), ExpectedPublicationID: rt.Publication.ID, TargetPublicationID: p.ID, ExpectedInstanceID: i.ID, ConfirmRestart: true})
		must(e)
		if !reopened {
			t.Fatal("completed task did not invoke lifecycle reopening")
		}
		must(db.Exec("UPDATE work_items SET status='in_progress' WHERE id=?", rt.TaskID).Error)
		if e := db.Model(&Instance{}).Where("id=?", i.ID).Update("publication_id", p.ID).Error; e == nil {
			t.Fatal("old snapshot overwritten")
		}
		if e := db.Exec("UPDATE work_items SET status='completed' WHERE id=?", rt.TaskID).Error; e == nil {
			t.Fatal("old completion incorrectly completed new round")
		}
	})
	t.Run("permissions and terminal guard rollback", func(t *testing.T) {
		rt, i, p := seed()
		rt.CheckReprocessable = func() error { return fail(403, "FORBIDDEN", "forbidden") }
		if _, e := restart(rt, RestartRequest{ClientRequestID: uuid.NewString(), ExpectedPublicationID: rt.Publication.ID, ExpectedInstanceID: i.ID, TargetPublicationID: p.ID}); e == nil {
			t.Fatal("permission bypass")
		}
		latest, e := rt.Latest()
		must(e)
		if latest.ID != i.ID || latest.Status != "ACTIVE" {
			t.Fatal("failure mutated instance")
		}
	})
}
