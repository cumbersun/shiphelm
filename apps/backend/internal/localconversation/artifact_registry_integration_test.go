package localconversation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestArtifactRegistryPostgreSQL(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated test PostgreSQL required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	schema := pq.QuoteIdentifier("artifact_it_" + randomHex(t, 6))
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer conn.ExecContext(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	exec("SET search_path TO " + schema)
	for _, name := range []string{"add_local_cli_conversation_v1.sql", "add_local_conversation_artifacts.sql", "add_local_conversation_artifacts.sql", "add_local_artifact_deleted_at.sql", "add_local_artifact_deleted_at.sql"} {
		data, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(data))
	}
	orm, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := NewArtifactRegistry(orm)
	owner, task, req, gateway := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash) VALUES($1,$2,'darwin','arm64','test')`, gateway, owner)
	seed := func(conv string, when time.Time) string {
		run, msg := uuid.NewString(), uuid.NewString()
		exec(`INSERT INTO local_conversations(id,user_id,work_item_id,requirement_id,title) VALUES($1,$2,$3,$4,'test') ON CONFLICT DO NOTHING`, conv, owner, task, req)
		exec(`INSERT INTO local_conversation_messages(id,conversation_id,role,content) VALUES($1,$2,'user','write')`, msg, conv)
		exec(`INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,gateway_id,provider,prompt_snapshot,status,final_text,finished_at) VALUES($1,$2,$3,$4,$5,'codex','write','completed','[file](/project/docs/秋天.md)',$6)`, run, conv, owner, msg, gateway, when)
		return run
	}
	a, b := uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	ra, rb := seed(a, now), seed(b, now.Add(time.Second))
	evidence := func(run string) []ArtifactEvidence {
		return []ArtifactEvidence{{RunID: run, Source: "reply_link", RawPath: "/project/docs/秋天.md"}}
	}
	for _, run := range []string{ra, rb, ra} {
		if err := service.Sync(ctx, owner, task, evidence(run)); err != nil {
			t.Fatal(err)
		}
	}
	list := func(user, work, conv, status, dir string) []ArtifactAssociation {
		t.Helper()
		rows, err := service.List(ctx, user, work, conv, status, dir, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := list(owner, task, "", "", "/project/docs")
	if len(rows) != 1 {
		t.Fatalf("same device/file should merge: %+v", rows)
	}
	var sources map[string]ArtifactSource
	if json.Unmarshal(rows[0].Sources, &sources) != nil || len(sources) != 2 {
		t.Fatalf("sources: %s", rows[0].Sources)
	}
	for _, conv := range []string{a, b} {
		if len(list(owner, task, conv, "unpublished", "")) != 1 {
			t.Fatal("conversation filter")
		}
	}
	if len(list(uuid.NewString(), task, "", "", "")) != 0 || len(list(owner, uuid.NewString(), "", "", "")) != 0 || len(list(owner, task, "", "", "/project/doc")) != 0 {
		t.Fatal("scope leak")
	}
	if !errors.Is(service.Sync(ctx, uuid.NewString(), task, evidence(ra)), ErrArtifactNotFound) {
		t.Fatal("foreign owner accepted")
	}
	if !errors.Is(service.Sync(ctx, owner, uuid.NewString(), evidence(ra)), ErrArtifactNotFound) {
		t.Fatal("foreign task accepted")
	}
	bad := evidence(ra)
	bad[0].RawPath = "/project/docs/unmentioned.md"
	if !errors.Is(service.Sync(ctx, owner, task, bad), ErrArtifactEvidence) {
		t.Fatal("unproven file accepted")
	}
	doc := uuid.NewString()
	exec(`UPDATE local_conversation_artifacts SET status='published',last_published_artifact_id=$1,published_at=now() WHERE id=$2`, doc, rows[0].ID)
	newer := seed(a, now.Add(2*time.Second))
	for _, run := range []string{newer, ra} {
		if err := service.Sync(ctx, owner, task, evidence(run)); err != nil {
			t.Fatal(err)
		}
	}
	rows = list(owner, task, "", "published", "")
	if len(rows) != 1 || rows[0].LastPublishedArtifactID == nil || *rows[0].LastPublishedArtifactID != doc {
		t.Fatal("resync reset publication")
	}
	_ = json.Unmarshal(rows[0].Sources, &sources)
	if sources[a].RunID != newer {
		t.Fatal("old backfill overwrote latest run")
	}
	if len(list(owner, task, "", "unpublished", "")) != 0 {
		t.Fatal("status filter")
	}
	if _, err := service.GetForPublish(ctx, owner, task, uuid.NewString(), rows[0].ID); !errors.Is(err, ErrArtifactNotFound) {
		t.Fatal("publish requirement leak")
	}
	runs, err := service.Runs(ctx, owner, task, 0, 100)
	if err != nil || len(runs) != 3 {
		t.Fatalf("task history: %d %v", len(runs), err)
	}
	exec(`UPDATE local_conversation_runs SET final_text=NULL`)
	if len(list(owner, task, a, "published", "")) != 1 {
		t.Fatal("association depends on retained reply")
	}
	data, _ := json.Marshal(map[string]any{"tool_name": "fileChange", "output": `[{"path":"docs/plan.md","kind":"add"},{"path":"docs/deleted.md","kind":"delete"}]`})
	exec(`INSERT INTO local_conversation_run_events(run_id,seq,conversation_id,event_type,event_name,execution_boot_id,data,payload_sha256,emitted_at) VALUES($1,1,$2,'tool_result','tool_result.completed',$3,$4,'test',now())`, rb, b, uuid.NewString(), string(data))
	eventEvidence := []ArtifactEvidence{{RunID: rb, Source: "file_change", RawPath: "docs/plan.md", Root: "/project", EventSeq: 1}}
	if err := service.Sync(ctx, owner, task, eventEvidence); err != nil {
		t.Fatal(err)
	}
	if len(list(owner, task, b, "unpublished", "/project/docs")) != 1 {
		t.Fatal("file event not associated")
	}
	eventEvidence[0].RawPath = "docs/deleted.md"
	if !errors.Is(service.Sync(ctx, owner, task, eventEvidence), ErrArtifactEvidence) {
		t.Fatal("deleted file accepted")
	}
	t.Run("request_context_and_images_persist_atomically", func(t *testing.T) {
		exec(`UPDATE local_gateway_devices SET last_seen_at=now(),capabilities='["conversation_ws_v1","conversation_permissions_v1"]'::jsonb,provider_capabilities='[{"provider":"codex","available":true}]'::jsonb WHERE id=$1`, gateway)
		exec(`UPDATE local_conversations SET gateway_id=$1,provider='codex' WHERE id=$2`, gateway, a)
		ref := protocol.ImageRef{ID: strings.Repeat("a", 64), GatewayID: gateway, Name: "image.png", MIMEType: "image/png", SizeBytes: 10}
		prepared, err := ResolveRequestContext(ctx, "hello", RequestSelection{AgentID: "role", SkillIDs: []string{"skill"}, SkillMentions: []SkillMention{{SkillID: "skill", Offset: 2}}, Images: []protocol.ImageRef{ref}}, func(_ context.Context, kind, id string) (InstructionSnapshot, error) {
			if kind == "skill" {
				return InstructionSnapshot{ID: id, Name: kind, Package: &protocol.SkillRef{SkillID: id, Version: "1", Digest: strings.Repeat("b", 64), Source: "platform", PackageObjectID: "frozen-package"}}, nil
			}
			return InstructionSnapshot{ID: id, Name: kind, Version: "1", Content: "selected " + id, SkillIDs: []string{"skill"}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		repo := NewRepository(orm)
		input := CreateMessageRunInput{UserID: owner, ConversationID: a, ClientRequestID: uuid.NewString(), Content: "hello", RequestContext: prepared}
		message, run, err := repo.CreateMessageRun(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := repo.ListMessages(ctx, owner, a, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, m := range saved {
			if m.ID == message.ID {
				found = true
				var meta struct {
					Selection RequestSelection `json:"selection"`
				}
				if err := json.Unmarshal(m.ContentMeta, &meta); err != nil || len(meta.Selection.SkillMentions) != 1 || meta.Selection.SkillMentions[0] != (SkillMention{SkillID: "skill", Offset: 2}) {
					t.Fatalf("position not persisted: %s (%v)", m.ContentMeta, err)
				}
				if !strings.Contains(string(m.ContentMeta), ref.ID) || !strings.Contains(string(m.ContentMeta), `"skills"`) {
					t.Fatal("metadata missing", string(m.ContentMeta))
				}
			}
		}
		if !found {
			t.Fatal("message not persisted")
		}
		persisted, err := repo.GetRun(ctx, owner, run.ID)
		if err != nil || persisted.PromptSnapshot != prepared.Prompt || !strings.Contains(string(persisted.FileRefs), ref.ID) || !strings.Contains(string(persisted.AgentSnapshot), "selected role") || !strings.Contains(string(persisted.SkillRefs), "frozen-package") {
			t.Fatal("run snapshot missing", err)
		}
		input.RequestContext.Prompt = "must not replace persisted snapshot"
		_, replayed, err := repo.CreateMessageRun(ctx, input)
		if err != nil || replayed.ID != run.ID || replayed.PromptSnapshot != prepared.Prompt {
			t.Fatal("idempotent retry changed request", err)
		}
		input.ClientRequestID = uuid.NewString()
		input.RequestContext.Images[0].GatewayID = uuid.NewString()
		if _, _, err := repo.CreateMessageRun(ctx, input); !errors.Is(err, ErrImageBinding) {
			t.Fatal("foreign gateway image accepted", err)
		}
	})
	exec(`UPDATE local_conversation_runs SET final_text='[file](/project/docs/秋天.md)' WHERE id=$1`, ra)
	if err := service.Remove(ctx, uuid.NewString(), task, rows[0].ID); !errors.Is(err, ErrArtifactNotFound) {
		t.Fatal("foreign delete allowed")
	}
	if err := service.Remove(ctx, owner, uuid.NewString(), rows[0].ID); !errors.Is(err, ErrArtifactNotFound) {
		t.Fatal("foreign task delete allowed")
	}
	if err := service.Remove(ctx, owner, task, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := service.Sync(ctx, owner, task, evidence(ra)); err != nil {
		t.Fatal(err)
	}
	remaining := list(owner, task, "", "", "")
	for _, item := range remaining {
		if item.ID == rows[0].ID {
			t.Fatal("backfill restored removed artifact")
		}
	}
	if _, err := service.GetForPublish(ctx, owner, task, req, rows[0].ID); !errors.Is(err, ErrArtifactNotFound) {
		t.Fatal("removed artifact can publish")
	}

}
