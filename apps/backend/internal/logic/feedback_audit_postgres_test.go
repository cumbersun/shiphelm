package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type feedbackAuditActorNames struct{ model.UsersModel }

func (feedbackAuditActorNames) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	users := make([]*model.Users, 0, len(ids))
	for _, id := range ids {
		users = append(users, &model.Users{Id: id, Username: "测试读取者"})
	}
	return users, nil
}

type feedbackAuditDisplayRules struct{ model.AuditRulesModel }

func (feedbackAuditDisplayRules) FindAllEnabled(context.Context) ([]*model.AuditRules, error) {
	return []*model.AuditRules{}, nil
}

func TestFeedbackAuditReadPostgres(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	// The migration fixture only included audit write columns. Add the existing
	// audit-read columns to this disposable fixture; production schema is unchanged.
	if _, err := db.Exec(`ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor_name TEXT, ADD COLUMN IF NOT EXISTS actor_ip TEXT`); err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const allowedSpace = "00000000-0000-0000-0000-000000000002"
	foreignSpace := uuid.NewString()
	if _, err := db.Exec("INSERT INTO spaces (id) VALUES ($1)", foreignSpace); err != nil {
		t.Fatal(err)
	}
	ids := []string{uuid.NewString(), uuid.NewString()}
	for i, spaceID := range []string{allowedSpace, foreignSpace} {
		err := gdb.Transaction(func(tx *gorm.DB) error {
			feedbackRepo := repo.NewFeedbackRepository(tx)
			row := &repo.FeedbackTicketRecord{ID: ids[i], SpaceID: spaceID, FeedbackType: "issue", Title: "审计读取测试", CreatedBy: actor, UpdatedBy: actor}
			if err := feedbackRepo.Create(context.Background(), row); err != nil {
				return err
			}
			return feedbackRepo.AppendReceipt(context.Background(), repo.FeedbackReceiptInput{
				FeedbackID: ids[i], ActorID: actor, Action: "create",
				Context: repo.FeedbackAuditContext{
					SpaceID: spaceID, OperationID: "public-operation", IdempotencyKey: "PRIVATE-KEY-" + uuid.NewString(), RequestFingerprint: "PRIVATE-FINGERPRINT", VersionAfter: 1,
					Changes: json.RawMessage(`[{"field":"title","newValue":"审计读取测试"}]`),
					Receipt: repo.FeedbackMutationReceipt{FeedbackID: ids[i], OperationID: "public-operation", HTTPStatus: 201},
				},
			})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	service := &svc.ServiceContext{FeedbackRepo: repo.NewFeedbackRepository(gdb)}
	service.AuditLogsModel = model.NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	service.UsersModel = feedbackAuditActorNames{}
	service.AuditRulesModel = feedbackAuditDisplayRules{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{allowedSpace}})
	items, total, err := NewAuditLogLogic(ctx, service).ListAuditLogs("FEEDBACK", ids[0], "create", 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("items=%+v total=%d error=%v", items, total, err)
	}
	if items[0].ResourceID == nil || *items[0].ResourceID != ids[0] || items[0].ActorName != "测试读取者" || items[0].Context["operationId"] != "public-operation" || items[0].Context["changes"] == nil {
		t.Fatalf("audit result lost public fields: %+v", items[0])
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"PRIVATE-KEY", "PRIVATE-FINGERPRINT", "requestFingerprint", "idempotencyKey", "httpStatus", "recordKind"} {
		if strings.Contains(string(encoded), hidden) {
			t.Fatalf("audit leaked %s", hidden)
		}
	}
	// The creator of a feedback in another space still cannot read its audit.
	if _, _, err := NewAuditLogLogic(ctx, service).ListAuditLogs("FEEDBACK", ids[1], "", 1, 20); !errors.Is(err, ErrFeedbackReadDenied) {
		t.Fatalf("foreign feedback audit=%v", err)
	}
	revoked := context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{}})
	if _, _, err := NewAuditLogLogic(revoked, service).ListAuditLogs("FEEDBACK", ids[0], "", 1, 20); !errors.Is(err, ErrFeedbackReadDenied) {
		t.Fatalf("revoked audit permission=%v", err)
	}
}
