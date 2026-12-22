package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type directoryUsersStub struct {
	model.UsersModel
	rows   []*model.UserDirectoryRow
	params model.DirectoryUsersParams
	called bool
}

func (m *directoryUsersStub) CountDirectoryUsers(_ context.Context, params model.DirectoryUsersParams) (int64, error) {
	m.called = true
	m.params = params
	return int64(len(m.rows)), nil
}

func (m *directoryUsersStub) FindDirectoryUsers(_ context.Context, params model.DirectoryUsersParams) ([]*model.UserDirectoryRow, error) {
	m.params = params
	if params.Limit > 0 && params.Offset >= len(m.rows) {
		return []*model.UserDirectoryRow{}, nil
	}
	return m.rows, nil
}

func TestListLifecycleUsersIgnoresScheduledType(t *testing.T) {
	users := &directoryUsersStub{rows: []*model.UserDirectoryRow{{
		Users: model.Users{
			Id:        "helen-id",
			UserKey:   "helen",
			Username:  "Helen",
			Status:    "ACTIVE",
			CreatedAt: time.Unix(1, 0).UTC(),
			UpdatedAt: time.Unix(1, 0).UTC(),
		},
		RolesJSON: "[]",
	}}}
	handler := ListLifecycleUsersHandler(&svc.ServiceContext{
		ModelStores: svc.ModelStores{UsersModel: users},
	})
	req := httptest.NewRequest(http.MethodGet, "/api/users?status=ACTIVE&keyword=Hele&type=has_scheduled&startDate=2026-08-01&endDate=2027-08-01&page=1&pageSize=30", nil)
	rec := httptest.NewRecorder()

	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !users.called {
		t.Fatal("GET /api/users with type=has_scheduled still bypassed the user directory")
	}
	if users.params.Keyword != "Hele" || users.params.Status != "ACTIVE" {
		t.Fatalf("directory params = %+v", users.params)
	}
	var body struct {
		Data struct {
			List []struct {
				Username string `json:"username"`
			} `json:"list"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 1 || len(body.Data.List) != 1 || body.Data.List[0].Username != "Helen" {
		t.Fatalf("response = %s", rec.Body.String())
	}
}

func TestListScheduledUsersReturnsAssigneesInRange(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)FROM "work_items".*planned_end_at >= \$1 AND planned_start_at <= \$2`).
		WithArgs("2026-08-01", "2027-08-01").
		WillReturnRows(sqlmock.NewRows([]string{"assignee_user_id"}).AddRow("helen-id"))
	mock.ExpectQuery(`(?s)FROM "users" WHERE id IN \(\$1\) AND deleted_at IS NULL`).
		WithArgs("helen-id").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_key", "username", "avatar_url", "department"}).
			AddRow("helen-id", "helen", "Helen", "", ""))

	handler := ListScheduledUsersHandler(&svc.ServiceContext{DefaultDB: gormDB})
	req := httptest.NewRequest(http.MethodGet, "/api/scheduled-users?keyword=Hele&startDate=2026-08-01&endDate=2027-08-01", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			List []struct {
				ID       string `json:"id"`
				Username string `json:"username"`
			} `json:"list"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 1 || len(body.Data.List) != 1 || body.Data.List[0].ID != "helen-id" || body.Data.List[0].Username != "Helen" {
		t.Fatalf("response = %s", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListScheduledUsersEmptyWhenNoSchedule(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)FROM "work_items"`).
		WillReturnRows(sqlmock.NewRows([]string{"assignee_user_id"}))

	handler := ListScheduledUsersHandler(&svc.ServiceContext{DefaultDB: gormDB})
	req := httptest.NewRequest(http.MethodGet, "/api/scheduled-users?startDate=2026-08-01&endDate=2027-08-01", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			List  []any `json:"list"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 0 || len(body.Data.List) != 0 {
		t.Fatalf("response = %s", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
