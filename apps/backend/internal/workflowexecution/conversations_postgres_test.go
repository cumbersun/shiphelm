package workflowexecution

import (
	"encoding/json"
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/url"
	"os"
	"sync"
	"testing"
)

func TestWorkflowConversationsPostgres(t *testing.T) {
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
	schema := "multichat_" + uuid.NewString()[:8]
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.Exec(`CREATE TABLE users(id uuid PRIMARY KEY); CREATE TABLE requirements(id uuid PRIMARY KEY,deleted_at timestamptz); CREATE TABLE work_items(id uuid PRIMARY KEY,status text DEFAULT 'pending',requirement_id text,deleted_at timestamptz); CREATE TABLE workflow_publications(id uuid PRIMARY KEY,workflow_id uuid,version int,graph jsonb); CREATE TABLE requirement_nodes(id uuid,default_task_rules jsonb);`).Error)
	for _, file := range []string{"add_local_cli_conversation_v1.sql", "add_local_conversation_queue.sql", "20261016_workflow_manual_execution.sql", "20261016_workflow_form_ai.sql", "20261019_workflow_documents.sql", "20261023_workflow_multichat.sql", "20261023_workflow_multichat.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + file)
		must(e)
		must(db.Exec(string(raw)).Error)
	}
	user, task, pub, req := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"prd","type":"FILE"}]},{"id":"b","type":"human-check","checkInstruction":"检查","conversationPolicy":{"allowMultiple":true}}],"edges":[{"source":"a","target":"b"}]}`)
	must(db.Exec("INSERT INTO users VALUES (?)", user).Error)
	must(db.Exec("INSERT INTO requirements(id) VALUES (?)", req).Error)
	must(db.Exec("INSERT INTO workflow_publications VALUES (?,?,1,?::jsonb)", pub, uuid.NewString(), string(graph)).Error)
	must(db.Exec("INSERT INTO work_items(id,requirement_id,workflow_publication_id) VALUES (?,?,?)", task, req, pub).Error)
	rt := Runtime{DB: db, ActorID: user, TaskID: task, Publication: Publication{ID: pub, Graph: graph}, CheckWritable: func() error { return nil }}
	transact := func(fn func(*Runtime) error) error {
		return db.Transaction(func(tx *gorm.DB) error { r := rt; r.DB = tx; return fn(&r) })
	}
	must(transact(func(r *Runtime) error { _, e := r.Create(uuid.NewString()); return e }))
	inst, e := rt.Latest()
	must(e)
	step := inst.Steps[0].ID
	create := func(op, source, key string) (lc.Conversation, error) {
		var row lc.Conversation
		err := transact(func(r *Runtime) error {
			var e error
			row, e = r.NewConversation(inst.ID, step, op, source, lc.CreateConversationInput{ClientRequestID: key}, inst.Steps[0].InputRevision, inst.Steps[0].StateVersion)
			return e
		})
		return row, err
	}
	wrongRequirement := uuid.NewString()
	if e := transact(func(r *Runtime) error {
		_, e := r.NewConversation(inst.ID, step, "ensure", "", lc.CreateConversationInput{ClientRequestID: uuid.NewString(), RequirementID: &wrongRequirement}, inst.Steps[0].InputRevision, inst.Steps[0].StateVersion)
		return e
	}); e == nil {
		t.Fatal("accepted requirement from another task")
	}
	first, key := lc.Conversation{}, uuid.NewString()
	first, e = create("ensure", "", key)
	must(e)
	again, e := create("ensure", "", key)
	must(e)
	if first.ID != again.ID {
		t.Fatal("retry duplicated")
	}
	if _, e = create("create", "", uuid.NewString()); e == nil {
		t.Fatal("single mode allowed create")
	}
	must(db.Model(&first).Updates(map[string]any{"current_provider_session_id": "old-native-session", "workspace_ref": "same-workspace"}).Error)
	second, e := create("restart", first.ID, uuid.NewString())
	must(e)
	if second.CurrentProviderSessionID != nil || second.WorkspaceRef == nil || *second.WorkspaceRef != "same-workspace" {
		t.Fatalf("restart inherited wrong context: %+v", second)
	}
	var old lc.Conversation
	must(db.Where("id=?", first.ID).Take(&old).Error)
	if old.Status != "archived" {
		t.Fatal("old chat not archived")
	}
	var count int64
	must(db.Table("local_conversation_runs").Count(&count).Error)
	if count != 0 {
		t.Fatal("empty chat executed")
	}
	archive := func(id string, value bool) error {
		return transact(func(r *Runtime) error { return r.ArchiveConversation(inst.ID, step, id, value) })
	}
	if e = archive(first.ID, false); e == nil {
		t.Fatal("restore replaced active conversation")
	}
	must(archive(second.ID, true))
	must(archive(first.ID, false))
	if _, e = create("restart", first.ID, key); e == nil {
		t.Fatal("same key changed parameters")
	}
	if e = transact(func(r *Runtime) error {
		_, err := r.NewConversation(inst.ID, step, "restart", first.ID, lc.CreateConversationInput{ClientRequestID: uuid.NewString()}, 999, 999)
		return err
	}); e == nil {
		t.Fatal("stale node version accepted")
	}
	if e = transact(func(r *Runtime) error {
		r.ActorID = uuid.NewString()
		return r.ArchiveConversation(inst.ID, step, first.ID, true)
	}); e == nil {
		t.Fatal("other user's chat archived")
	}
	// Human Check uses the same policy; an enabled node permits independent empty chats.
	originalStep := step
	step = inst.Steps[1].ID
	must(db.Exec("UPDATE workflow_execution_steps SET status='READY' WHERE id=?", step).Error)
	multi, e := create("create", "", uuid.NewString())
	must(e)
	another, e := create("restart", multi.ID, uuid.NewString())
	must(e)
	if multi.ID == another.ID {
		t.Fatal("native conversation reused")
	}
	var multiOld lc.Conversation
	must(db.Where("id=?", multi.ID).Take(&multiOld).Error)
	if multiOld.Status != "active" {
		t.Fatal("multi restart archived original")
	}
	// Independent connections exercise receipt deduplication under concurrent retries.
	parsed, e := url.Parse(dsn)
	must(e)
	options := parsed.Query()
	options.Set("search_path", schema)
	parsed.RawQuery = options.Encode()
	concurrentDB, e := gorm.Open(postgres.New(postgres.Config{DSN: parsed.String(), PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(e)
	pool, e := concurrentDB.DB()
	must(e)
	defer pool.Close()
	pool.SetMaxOpenConns(2)
	var group sync.WaitGroup
	results := make([]lc.Conversation, 2)
	failures := make([]error, 2)
	concurrentKey := uuid.NewString()
	for index := range results {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			failures[index] = concurrentDB.Transaction(func(tx *gorm.DB) error {
				r := rt
				r.DB = tx
				var err error
				results[index], err = r.NewConversation(inst.ID, step, "create", "", lc.CreateConversationInput{ClientRequestID: concurrentKey}, inst.Steps[1].InputRevision, inst.Steps[1].StateVersion)
				return err
			})
		}(index)
	}
	group.Wait()
	for _, failure := range failures {
		must(failure)
	}
	if results[0].ID != results[1].ID {
		t.Fatal("concurrent retry created duplicate conversations")
	}
	step = originalStep
	// The migration retains queued work on confirmation and still cancels on explicit instance cancellation.
	message, run := uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO local_conversation_messages(id,conversation_id,role,content) VALUES (?,?,'user','pending')", message, first.ID).Error)
	must(db.Exec("INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,provider,status,prompt_snapshot) VALUES (?,?,?,?,'codex','queued','pending')", run, first.ID, user, message).Error)
	must(archive(first.ID, true))
	must(db.Exec("UPDATE workflow_execution_steps SET status='CONFIRMED' WHERE id=?", step).Error)
	var status string
	must(db.Table("local_conversation_runs").Select("status").Where("id=?", run).Scan(&status).Error)
	if status != "queued" {
		t.Fatalf("confirmation cancelled %s", status)
	}
	if _, e = create("restart", first.ID, uuid.NewString()); e == nil {
		t.Fatal("completed node restarted without reprocess")
	}
	must(db.Exec("UPDATE workflow_execution_instances SET status='CANCELLED' WHERE id=?", inst.ID).Error)
	must(db.Table("local_conversation_runs").Select("status").Where("id=?", run).Scan(&status).Error)
	if status != "cancelled" {
		t.Fatal("instance cancellation lost")
	}
}
