package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	lc "gateai_aicp/apps/backend/internal/localconversation"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestWorkflowSendKeepsGeneratedAndOptionalMaterialsSeparate(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&we.Instance{}, &we.Step{}, &we.Output{}, &we.Confirmation{}))
	must(db.Exec("CREATE TABLE local_conversation_runs (id TEXT, conversation_id TEXT, status TEXT, final_text TEXT)").Error)
	must(db.Exec("CREATE TABLE local_conversations (id TEXT, workflow_step_id TEXT, work_item_id TEXT)").Error)
	graph := json.RawMessage(`{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"doc","type":"TEXT"}]},{"id":"b","type":"agent","outputs":[{"id":"doc","type":"TEXT"}]}],"edges":[{"source":"a","target":"b"}]}`)
	must(db.Create(&we.Instance{ID: "instance", WorkItemID: "task", Status: "ACTIVE"}).Error)
	must(db.Create(&[]we.Step{{ID: "a", InstanceID: "instance", NodeKey: "a", StepOrder: 1, InputRevision: 1}, {ID: "b", InstanceID: "instance", NodeKey: "b", StepOrder: 2, Status: "READY", InputRevision: 1, InputSnapshot: we.Snapshot{InitializedRevision: 1}}}).Error)
	generated := we.DocumentMaterial{MaterialRef: we.MaterialRef{OutputRecordID: "out", MaterialID: "generated", ContentVersion: "v1"}, SourceType: "RUN_INLINE", SourceRunID: "run", OutputID: "doc", Type: "TEXT", Title: "生成文档"}
	manual := we.DocumentMaterial{MaterialRef: we.MaterialRef{OutputRecordID: "out", MaterialID: "manual-output", ContentVersion: "v1"}, SourceType: "BROWSER_FILE", Title: "用户添加的文件"}
	must(db.Create(&we.Output{ID: "out", StepID: "a", OutputID: "doc", InputRevision: 1, Materials: []we.DocumentMaterial{generated, manual}}).Error)
	body := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"instance","stepId":"a","inputRevision":1,"outputs":[{"outputId":"doc","type":"TEXT","content":"生成文档正文"}]}` + "\n```"
	must(db.Exec("INSERT INTO local_conversations VALUES (?,?,?)", "conv", "a", "task").Error)
	must(db.Exec("INSERT INTO local_conversation_runs VALUES (?,?,?,?)", "run", "conv", "completed", body).Error)
	rt := &we.Runtime{DB: db, TaskID: "task", Publication: we.Publication{Graph: graph}}
	failManual := false
	h := &ExecutionHandler{materialsLoader: func(_ *http.Request, _, _, id string) ([]lc.Material, error) {
		if failManual {
			return nil, errors.New("unavailable")
		}
		return []lc.Material{{ID: id, Name: "本地资料", Content: "手动资料正文"}}, nil
	}}
	send := func(ids []string, automatic bool) ([]string, error) {
		p, err := h.appendSelectedWorkflowMaterials(httptest.NewRequest("POST", "/", nil), rt, lc.PreparedRequestContext{}, "instance", "b", ids, automatic)
		if err != nil {
			return nil, err
		}
		var meta struct {
			Materials []lc.Material `json:"materials"`
		}
		if len(p.Meta) > 0 {
			must(json.Unmarshal(p.Meta, &meta))
		}
		result := []string{}
		for _, m := range meta.Materials {
			result = append(result, m.ID)
		}
		return result, nil
	}
	for _, tc := range []struct{ ids, want []string }{
		{nil, []string{"generated"}},
		{[]string{"local"}, []string{"local", "generated"}},
		{[]string{"generated", "generated"}, []string{"generated"}},
		{nil, []string{"generated"}},
	} {
		got, err := send(tc.ids, true)
		must(err)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("ids=%v got=%v want=%v", tc.ids, got, tc.want)
		}
	}
	for _, tc := range []struct{ ids, want []string }{
		{nil, []string{}},
		{[]string{"generated"}, []string{"generated"}},
		{[]string{"local"}, []string{"local"}},
	} {
		got, err := send(tc.ids, false)
		must(err)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("follow-up ids=%v got=%v want=%v", tc.ids, got, tc.want)
		}
	}
	failManual = true
	if _, err := send([]string{"local"}, true); err == nil {
		t.Fatal("unavailable explicit material accepted")
	}
	got, err := send(nil, true)
	must(err)
	if !reflect.DeepEqual(got, []string{"generated"}) {
		t.Fatal("removing unavailable optional material still blocks mandatory reference")
	}
}

func TestWorkflowAutomaticMaterialsOnlyOnFirstAcceptedMessage(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err = db.AutoMigrate(&lc.Message{}); err != nil {
		t.Fatal(err)
	}
	first, err := workflowFirstMaterialTurn(db, "c", "")
	if err != nil || !first {
		t.Fatalf("new conversation: %v %v", first, err)
	}
	run := "run1"
	message := lc.Message{ID: "m1", ConversationID: "c", Role: "user", RunID: &run}
	if err = db.Create(&message).Error; err != nil {
		t.Fatal(err)
	}
	first, err = workflowFirstMaterialTurn(db, "c", "")
	if err != nil || first {
		t.Fatalf("accepted send was repeated: %v %v", first, err)
	}
	first, err = workflowFirstMaterialTurn(db, "c", "run1")
	if err != nil || !first {
		t.Fatalf("editing initial message lost materials: %v %v", first, err)
	}
	run2 := "run2"
	if err = db.Create(&lc.Message{ID: "m2", ConversationID: "c", Role: "user", RunID: &run2, CreatedAt: message.CreatedAt.Add(time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	first, err = workflowFirstMaterialTurn(db, "c", "run2")
	if err != nil || first {
		t.Fatalf("editing follow-up injected materials: %v %v", first, err)
	}
	first, err = workflowFirstMaterialTurn(db, "new", "")
	if err != nil || !first {
		t.Fatalf("other conversation: %v %v", first, err)
	}
}

func TestWorkflowResourcesFollowAcceptedMessagesAndKeepManualChoices(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := db.AutoMigrate(&lc.Message{}); err != nil {
		t.Fatal(err)
	}
	// No run/session receipt is needed: even a stopped/failed run has an accepted message.
	run := "initial"
	first := lc.Message{ID: "m1", ConversationID: "chat", Role: "user", RunID: &run}
	if err := db.Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	run2 := "followup"
	if err := db.Create(&lc.Message{ID: "m2", ConversationID: "chat", Role: "user", RunID: &run2, CreatedAt: first.CreatedAt.Add(time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	node := we.Node{AgentID: "automatic", SkillIDs: []string{"automatic-skill"}, Capabilities: &we.Capabilities{Agents: []we.AgentConfig{{ID: "library", SourceAgentID: "hub"}}}}
	for _, tc := range []struct {
		conversation, editing string
		wantFirst             bool
	}{
		{"chat", "", false}, {"chat", "initial", true}, {"chat", "followup", false}, {"new", "", true},
	} {
		got, err := workflowConversationResources(db, node, tc.conversation, tc.editing)
		if err != nil {
			t.Fatal(err)
		}
		if (got.Capabilities != nil) != tc.wantFirst || (got.AgentID != "") != tc.wantFirst || (len(got.SkillIDs) > 0) != tc.wantFirst {
			t.Fatalf("wrong resources for %+v: %+v", tc, got)
		}
	}
	h := &ExecutionHandler{contextResolver: func(*http.Request, string) lc.InstructionResolver {
		return func(_ context.Context, kind, id string) (lc.InstructionSnapshot, error) {
			if kind != "agent" || id != "manual" {
				t.Fatalf("automatic resource resolved: %s %s", kind, id)
			}
			return lc.InstructionSnapshot{ID: id, Name: "Manual", Content: "explicit follow-up instruction"}, nil
		}
	}}
	got, err := h.prepareWorkflowTurn(httptest.NewRequest("POST", "/", nil), "user", db, node, lc.RequestSelection{AgentID: "manual"}, "chat", "")
	if err != nil || !strings.Contains(got.Prompt, "explicit follow-up instruction") {
		t.Fatalf("manual selection lost: %+v %v", got, err)
	}
}
