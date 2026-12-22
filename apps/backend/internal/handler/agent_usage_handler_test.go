package handler

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestLoadAgentUsageRecordsReturnsCurrentUsersTasks(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	createdAt := time.Date(2026, 9, 9, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`SELECT rt\.id AS task_id,.+COALESCE\(rt\.triggered_by_user_id::text, rt\.assignee_user_id::text, rt\.created_by::text, ''\) AS user_id.+FROM public\.requirement_tasks rt.+jsonb_exists.+ORDER BY rt\.created_at DESC LIMIT \$3`).
		WithArgs("agent-1", "user-1", 20).
		WillReturnRows(sqlmock.NewRows([]string{"task_id", "work_item_id", "task_title", "user_id", "user_name", "user_avatar_url", "created_at"}).
			AddRow("task-1", "work-item-1", "REQ-3281 · 能力中心基础体验统一", "user-1", "Mikin-UI", "avatar.png", createdAt))

	records := loadAgentUsageRecords(context.Background(), &svc.ServiceContext{DefaultDB: db}, "agent-1", "user-1")
	if len(records) != 1 {
		t.Fatalf("records = %#v, want one record", records)
	}
	if records[0].TaskTitle != "REQ-3281 · 能力中心基础体验统一" || records[0].UserName != "Mikin-UI" || records[0].CreatedAt != createdAt.Unix() {
		t.Fatalf("record metadata = %#v", records[0])
	}
}

func TestLoadAgentUsageRecordsReturnsEmptyWithoutContext(t *testing.T) {
	if records := loadAgentUsageRecords(context.Background(), nil, "agent-1", "user-1"); len(records) != 0 {
		t.Fatalf("records = %#v, want empty", records)
	}
}
