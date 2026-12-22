package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestTodoRecentContextPostgresBoundsScopeAndReportsTruncation(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	store := repo.NewAbeeTodoRepository(db)
	now := time.Now().UTC()
	app := "lookup-context"
	base := repo.AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_group", SourceVersion: "v1", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", Summary: "会议", AssigneeOpenID: "ou_sender", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Minute)}
	for n := 0; n < 26; n++ {
		i := base
		i.SourceMessageID = fmt.Sprintf("om_%02d", n)
		i.SourceItemKey = "one"
		i.RecognizedAt = base.RecognizedAt.Add(-time.Duration(n) * time.Second)
		switch n {
		case 21:
			i.Environment = "other"
			i.RunKind, i.DebugRunID = "daily", ""
		case 22:
			i.ChatID = "oc_foreign"
		case 23:
			i.MembershipGeneration = 4
		case 24:
			i.DebugRunID = "other-campaign"
		case 25:
			i.RecognizedAt = now.Add(time.Minute)
		}
		if ok, err := store.Enqueue(ctx, i); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err := db.Exec(`UPDATE lark_abee_group_todos SET status='CREATED',task_guid=? WHERE environment=? AND app_id=? AND source_message_id=?`, "guid-"+i.SourceMessageID, i.Environment, app, i.SourceMessageID).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, more, err := store.RecentCreatedTaskSources(ctx, "test", app, "oc_group", "debug", "campaign", 3, now, 20)
	if err != nil || len(rows) != 20 || !more {
		t.Fatalf("bounded trusted candidates missing: rows=%d more=%v err=%v", len(rows), more, err)
	}
	if rows[0].SourceMessageID != "om_00" || rows[19].SourceMessageID != "om_19" {
		t.Fatalf("wrong order or foreign row: %+v", rows)
	}
	if err := db.Exec(`UPDATE lark_abee_group_todos SET status='COMPLETED' WHERE app_id=? AND source_message_id IN ('om_00','om_01')`, app).Error; err != nil {
		t.Fatal(err)
	}
	rows, more, err = store.RecentCreatedTaskSources(ctx, "test", app, "oc_group", "debug", "campaign", 3, now, 20)
	if err != nil || more || len(rows) != 19 {
		t.Fatalf("completed or foreign tasks leaked: rows=%d more=%v err=%v", len(rows), more, err)
	}
	for _, v := range rows {
		if v.SourceMessageID == "om_00" || v.SourceMessageID == "om_01" || !strings.HasPrefix(v.SourceMessageID, "om_") {
			t.Fatal(v)
		}
	}
}

// More than twenty active sources must be discoverable without fetching all messages.
func TestTodoTaskDirectoryPostgresIncludesAllActionsBeyondTwenty(t *testing.T) {
	db := tasklistPipelineDB(t)
	now := time.Now().UTC()
	store := repo.NewAbeeTodoRepository(db)
	for n := 0; n < 131; n++ {
		source := fmt.Sprintf("om_%03d", n)
		if n == 130 {
			source = "om_125"
		}
		item := repo.AbeeTodoItem{Environment: "test", AppID: "directory", ChatID: "oc_group", SourceMessageID: source, SourceVersion: "v1", SourceItemKey: fmt.Sprint(n), MembershipGeneration: 1, RunKind: "daily", Summary: fmt.Sprintf("独立交付%d", n), AssigneeOpenID: "ou_owner", DueDate: now.AddDate(0, 0, 1).Format(time.DateOnly), RecognizedAt: now.Add(-time.Minute), CreateAfter: now.Add(time.Hour)}
		if _, err := store.Enqueue(context.Background(), item); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("UPDATE lark_abee_group_todos SET status='CREATED',task_guid='test-'||id::text WHERE app_id='directory'").Error; err != nil {
		t.Fatal(err)
	}
	rows, more, err := store.RecentCreatedTaskSources(context.Background(), "test", "directory", "oc_group", "daily", "", 1, now, 200)
	for _, row := range rows {
		if row.SourceMessageID == "om_125" && (!strings.Contains(row.ActionsJSON, "独立交付125") || !strings.Contains(row.ActionsJSON, "独立交付130")) {
			t.Fatal("same-source actions omitted from directory")
		}
	}
	if err != nil || more || len(rows) != 130 {
		t.Fatalf("complete metadata directory missing: count=%d more=%v err=%v", len(rows), more, err)
	}
}
