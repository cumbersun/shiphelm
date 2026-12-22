package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAbeeTodoQueryPostgresScopeAndPagination(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := "query-" + uuid.NewString()
	now := time.Now().UTC()
	store := NewAbeeTodoRepository(db)
	t.Cleanup(func() {
		db.Exec("DELETE FROM lark_abee_group_todos WHERE app_id IN (?, ?)", app, app+"-other")
		db.Exec("DELETE FROM lark_abee_group_todo_sources WHERE app_id IN (?, ?)", app, app+"-other")
	})
	for _, row := range []struct {
		chat, actor, app, env, kind string
		generation                  int
	}{
		{"oc_a", "ou_me", app, "test", "daily", 1}, {"oc_b", "ou_me", app, "test", "daily", 2}, {"oc_b", "ou_me", app, "test", "debug", 2},
		{"oc_a", "ou_other", app, "test", "daily", 1}, {"oc_foreign", "ou_me", app, "test", "daily", 1}, {"oc_b", "ou_me", app, "test", "daily", 1},
		{"oc_a", "ou_me", app + "-other", "test", "daily", 1}, {"oc_a", "ou_me", app, "prod", "daily", 1},
	} {
		item := AbeeTodoItem{Environment: row.env, AppID: row.app, ChatID: row.chat, SourceMessageID: "om_" + uuid.NewString(), SourceItemKey: "one", SourceVersion: "v1", MembershipGeneration: row.generation, RunKind: row.kind, Summary: "整理验收", AssigneeOpenID: row.actor, DueDate: "2026-10-21", RecognizedAt: now.Add(-time.Hour), CreateAfter: now.Add(time.Hour)}
		if row.kind == "debug" {
			item.DebugRunID = "smoke"
		}
		if ok, err := store.Enqueue(ctx, item); err != nil || !ok {
			t.Fatalf("seed: %v", err)
		}
	}
	filter := AbeeTodoQueryFilter{Environment: "test", AppID: app, Groups: []AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}, {ChatID: "oc_b", Generation: 2}}, AssigneeOpenID: "ou_me", Cutoff: now, Limit: 2, IncludeDebug: true}
	rows, next, more, err := store.ListQueryCandidates(ctx, filter)
	if err != nil || len(rows) != 2 || !more {
		t.Fatalf("first page=%d more=%v err=%v", len(rows), more, err)
	}
	filter.After = next
	last, _, more, err := store.ListQueryCandidates(ctx, filter)
	if err != nil || len(last) != 1 || more {
		t.Fatalf("second page=%d more=%v err=%v", len(last), more, err)
	}
	for _, row := range append(rows, last...) {
		if row.AppID != app || row.Environment != "test" || row.AssigneeOpenID != "ou_me" || row.ChatID == "oc_foreign" || row.ChatID == "oc_b" && row.MembershipGeneration != 2 {
			t.Fatalf("scope escaped: %+v", row)
		}
	}
	filter.After = AbeeTodoStatusCursor{}
	filter.IncludeDebug = false
	rows, _, more, err = store.ListQueryCandidates(ctx, filter)
	if err != nil || len(rows) != 2 || more {
		t.Fatalf("daily only rows=%d more=%v err=%v", len(rows), more, err)
	}
	// A task reassigned in Lark must not be excluded by the original owner.
	if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid=? WHERE app_id=? AND assignee_open_id='ou_other'", uuid.NewString(), app).Error; err != nil {
		t.Fatal(err)
	}
	filter.Limit = 20
	candidates, _, more, err := store.ListQueryCandidates(ctx, filter)
	if err != nil || more || len(candidates) != 3 {
		t.Fatalf("remote reassignment candidate missed: %d %v %v", len(candidates), more, err)
	}
	foundOther := false
	for _, r := range candidates {
		if r.AssigneeOpenID == "ou_other" && r.Status == "CREATED" {
			foundOther = true
		}
	}
	if !foundOther {
		t.Fatal("original owner filter hid remote task")
	}
	filter.Groups = nil
	rows, _, more, err = store.ListQueryCandidates(ctx, filter)
	if err != nil || len(rows) != 0 || more {
		t.Fatalf("empty authorized scope is not empty")
	}
}
