package handler

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackWorkbenchMentionsScopeHydrationAndUnread(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := gdb.Begin()
	defer tx.Rollback()
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	id := uuid.NewString()
	row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "工作台问题反馈", CreatedBy: actor, UpdatedBy: actor}
	if err := repo.NewFeedbackRepository(tx).Create(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: tx}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	items := []logic.ActivityMentionInboxItem{{ID: "feedback-comment", ObjectType: "feedback", ObjectID: id, Content: "@我处理反馈", OccurredAt: time.Now()}}
	visible, err := visibleWorkbenchActivityObjects(ctx, service, items)
	if err != nil || !visible[activityMentionObjectKey("feedback", id)] {
		t.Fatalf("feedback mention hidden: %v %v", visible, err)
	}
	hydration, err := loadActivityMentionHydration(ctx, service, items, visible)
	if err != nil {
		t.Fatal(err)
	}
	result := &workbench.MentionsResponse{}
	mergeActivityMentions(result, items, visible, hydration)
	if len(result.List) != 1 || result.UnreadCount != 1 || result.List[0].ObjectNo != row.FeedbackNo || result.List[0].SpaceID != space || result.List[0].ObjectTitle != row.Title {
		t.Fatalf("missing feedback identity: %+v", result)
	}
	for _, denied := range []context.Context{context.Background(), context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{uuid.NewString()}})} {
		visible, err := visibleWorkbenchActivityObjects(denied, service, items)
		if err != nil || visible[activityMentionObjectKey("feedback", id)] {
			t.Fatalf("scope widened: %v %v", visible, err)
		}
	}
	service.Config.Workbench = config.WorkbenchConf{ExcludedSpaceIDs: []string{space}}
	visible, err = visibleWorkbenchActivityObjects(ctx, service, items)
	if err != nil || visible[activityMentionObjectKey("feedback", id)] {
		t.Fatalf("excluded space visible: %v %v", visible, err)
	}
}
