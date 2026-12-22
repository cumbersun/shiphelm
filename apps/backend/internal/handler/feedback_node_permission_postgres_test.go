package handler

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackNodePermissionPostgresAcceptanceRejectsTSWithoutWrites(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_PERMISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated permission fixture schema")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var schema string
	if err := db.QueryRow("SELECT current_schema()").Scan(&schema); err != nil || !strings.HasPrefix(schema, "req4364_permissions_") {
		t.Fatal("refusing shared schema", err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	space, ts, assignee, admin := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := gdb.Exec("INSERT INTO users(id,username) VALUES(?,'TS'),(?,'经办人'),(?,'超管')", ts, assignee, admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec("INSERT INTO spaces(id,name) VALUES(?,'权限回归')", space).Error; err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb), Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: true, SpaceIDs: []string{space}}}}
	call := func(id, actor string, isAdmin bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/feedbacks/"+id+"/actions", strings.NewReader(`{"action":"accept","expectedVersion":1}`))
		r = pathvar.WithVars(r, map[string]string{"id": id})
		r.Header.Set("Idempotency-Key", uuid.NewString())
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}, "is_system_admin": isAdmin})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		ExecuteFeedbackActionHandler(service)(w, r.WithContext(ctx))
		return w
	}
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		for _, byAdmin := range []bool{false, true} {
			row := &repo.FeedbackTicketRecord{ID: uuid.NewString(), SpaceID: space, FeedbackType: kind, Title: "受理权限", CreatedBy: ts, UpdatedBy: ts}
			if err := gdb.Transaction(func(tx *gorm.DB) error { return repo.NewFeedbackRepository(tx).Create(context.Background(), row) }); err != nil {
				t.Fatal(err)
			}
			if err := gdb.Create(&[]repo.FeedbackParticipantRecord{{ID: uuid.NewString(), FeedbackID: row.ID, RoleCode: "TS", UserID: ts, CreatedBy: ts}, {ID: uuid.NewString(), FeedbackID: row.ID, RoleCode: role, UserID: assignee, CreatedBy: ts}}).Error; err != nil {
				t.Fatal(err)
			}
			w := call(row.ID, ts, false)
			if w.Code != http.StatusForbidden {
				t.Fatal("TS accepted", kind, w.Code, w.Body.String())
			}
			fresh, err := service.FeedbackRepo.FindOne(context.Background(), row.ID)
			if err != nil || fresh.Stage != "pending_acceptance" || fresh.Version != 1 {
				t.Fatal("denied call changed state", fresh, err)
			}
			for _, query := range []string{"SELECT count(*) FROM audit_logs WHERE resource_id=$1", "SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=$1", "SELECT count(*) FROM feedback_node_submissions WHERE feedback_id=$1"} {
				var count int
				if err := db.QueryRow(query, row.ID).Scan(&count); err != nil || count != 0 {
					t.Fatal("denied call left side effects", count, err)
				}
			}
			actor := assignee
			if byAdmin {
				actor = admin
			}
			w = call(row.ID, actor, byAdmin)
			if w.Code != http.StatusOK {
				t.Fatal("assigned/admin cannot accept", kind, byAdmin, w.Code, w.Body.String())
			}
			fresh, err = service.FeedbackRepo.FindOne(context.Background(), row.ID)
			if err != nil || fresh.Stage != "processing" || fresh.Version != 2 {
				t.Fatal("allowed acceptance did not advance", fresh, err)
			}
		}
	}
}
