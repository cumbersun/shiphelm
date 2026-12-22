package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestFeedbackAuditDisplayDoesNotExposeReceiptControls(t *testing.T) {
	for _, resource := range []string{"FEEDBACK", "REQUIREMENT"} {
		t.Run(resource, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			conn := sqlx.NewSqlConnFromDB(db)
			ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
			service := &svc.ServiceContext{}
			if resource == "FEEDBACK" {
				ctx = context.WithValue(ctx, ctxkey.UserIDKey, "actor")
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space"}})
				service.FeedbackRepo = &feedbackAuditReader{ticket: &repo.FeedbackTicketRecord{ID: "ticket", SpaceID: "space", CreatedBy: "actor"}}
			}
			service.AuditLogsModel = model.NewAuditLogsModel(conn)
			service.AuditRulesModel = model.NewAuditRulesModel(conn)
			mock.ExpectQuery(`select count\(\*\) from .*audit_logs`).WithArgs(resource, "ticket").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			contextJSON := `{"recordKind":"feedback_mutation","idempotencyKey":"PRIVATE-KEY","requestFingerprint":"PRIVATE-HASH","receipt":{"feedbackId":"ticket","submissionId":"submission","operationId":"op","httpStatus":200},"operationId":"op","spaceId":"space","versionBefore":1,"versionAfter":2,"changes":[{"field":"title","newValue":"公开变化"}]}`
			mock.ExpectQuery(`select .* from .*audit_logs.*order by created_at desc`).WithArgs(resource, "ticket").WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).AddRow("audit", resource, "ticket", "save", "actor", "用户", nil, `{"stage":"processing","version":1}`, contextJSON, time.Now()))
			mock.ExpectQuery(`select .* from .*audit_rules`).WillReturnRows(sqlmock.NewRows([]string{"id", "method", "path_pattern", "enabled", "resource_type", "action_type", "description", "priority", "field_extractors", "display_fields", "prev_state_config", "created_at", "updated_at"}).AddRow("rule", "PATCH", "/api/feedbacks/:id", true, resource, "save", nil, 1, "{}", `[{"key":"requestFingerprint","label":"内部指纹"},{"key":"versionAfter","label":"版本"},{"key":"submissionId","label":"提交结果"}]`, "{}", time.Now(), time.Now()))
			items, total, err := NewAuditLogLogic(ctx, service).ListAuditLogs(resource, "ticket", "", 1, 20)
			if err != nil || total != 1 || len(items) != 1 {
				t.Fatalf("items=%+v total=%d err=%v", items, total, err)
			}
			body, err := json.Marshal(items)
			if err != nil {
				t.Fatal(err)
			}
			if resource == "FEEDBACK" {
				for _, hidden := range []string{"PRIVATE-KEY", "PRIVATE-HASH", "recordKind", "httpStatus"} {
					if strings.Contains(string(body), hidden) {
						t.Fatalf("feedback audit leaked %s: %s", hidden, body)
					}
				}
				if items[0].Context["submissionId"] != "submission" || items[0].Context["operationId"] != "op" || items[0].Context["changes"] == nil {
					t.Fatalf("public operation summary lost: %+v", items[0].Context)
				}
				if len(items[0].DisplayFields) != 2 {
					t.Fatalf("audit rule bypassed receipt redaction: %+v", items[0].DisplayFields)
				}
			} else if !strings.Contains(string(body), "PRIVATE-KEY") {
				t.Fatal("ordinary audit changed")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
