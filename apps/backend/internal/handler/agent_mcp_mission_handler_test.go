package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAcceptanceAgentMissionGetContract(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	service := &svc.ServiceContext{DefaultDB: db}
	service.MissionsModel = model.NewMissionModel(db)
	mission := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "task_type", "mission_no", "title", "status"}).AddRow(id, "acceptance", "12", "复核", "pending")
	}
	mock.ExpectQuery(`SELECT .*missions`).WillReturnRows(mission())
	mock.ExpectQuery(`SELECT .*mission_business`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "business_id"}))
	mock.ExpectQuery(`SELECT .*mission_members`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "user_id"}))
	mock.ExpectQuery(`SELECT .*missions`).WillReturnRows(mission())
	mock.ExpectQuery(`SELECT .*mission_acceptance_records`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "requirement_id", "role", "reviewer_id", "assignment_state", "result_version"}).AddRow(id, "req", "owner", "reviewer", "assigned", 3))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reviewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	r := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/agent/missions/"+id, nil).WithContext(ctx), map[string]string{"id": id})
	w := httptest.NewRecorder()
	GetAgentMissionHandler(service)(w, r)
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	for _, value := range []string{`"taskType":"acceptance"`, `"resultVersion":3`, `"canSubmitAcceptance":true`, `"canComplete":true`, `"result":null`} {
		if !strings.Contains(w.Body.String(), value) {
			t.Fatalf("missing %s: %s", value, w.Body.String())
		}
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("private response cached")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestAcceptanceAgentMissionRejectsInvalidID(t *testing.T) {
	r := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/agent/missions/not-a-mission", nil), map[string]string{"id": "not-a-mission"})
	w := httptest.NewRecorder()
	GetAgentMissionHandler(&svc.ServiceContext{})(w, r)
	if w.Code != 400 {
		t.Fatalf("invalid reference status=%d", w.Code)
	}
}

func TestAcceptanceAgentMissionDeniesOrdinaryUnrelatedReader(t *testing.T) {
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: db}
	service.MissionsModel = model.NewMissionModel(db)
	id := "11111111-1111-4111-8111-111111111111"
	mock.ExpectQuery(`SELECT .*missions`).WillReturnRows(sqlmock.NewRows([]string{"id", "task_type", "status"}).AddRow(id, "acceptance", "pending"))
	mock.ExpectQuery(`SELECT .*mission_acceptance_records`).WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
	mock.ExpectQuery(`SELECT .*mission_members`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "user_id"}))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "unrelated")
	r := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/agent/missions/"+id, nil).WithContext(ctx), map[string]string{"id": id})
	w := httptest.NewRecorder()
	GetAgentMissionHandler(service)(w, r)
	if w.Code != 403 || strings.Contains(w.Body.String(), "reviewerId") {
		t.Fatalf("private detail leaked: %d %s", w.Code, w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
