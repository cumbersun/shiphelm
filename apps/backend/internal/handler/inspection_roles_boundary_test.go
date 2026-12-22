package handler

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/testutil/inspectionstore"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func inspectionRoleMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

func TestInspectionRoleBindingFailureRollsBackUser(t *testing.T) {
	db, mock := inspectionRoleMockDB(t)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WithArgs("inspection:roles").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT .* FROM "users"`).WithArgs("inspection:roles", 1).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec(`INSERT INTO users`).WithArgs(sqlmock.AnyArg(), "inspection:roles", "probe").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id FROM roles .* FOR SHARE`).WithArgs("QC").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("22222222-2222-4222-8222-222222222222"))
	mock.ExpectExec(`UPDATE user_roles`).WithArgs(sqlmock.AnyArg(), "22222222-2222-4222-8222-222222222222").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO user_roles`).WithArgs(sqlmock.AnyArg(), "22222222-2222-4222-8222-222222222222").WillReturnError(errors.New("binding failed"))
	mock.ExpectRollback()
	credentials, repo, _ := inspectionstore.New()
	w := callInspectionUser(PutInspectionUserHandler(&svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials}), "roles", `{"displayName":"probe","roleKey":"QC"}`)
	if w.Code != 500 || strings.Contains(w.Body.String(), "insp_") {
		t.Fatal("failed transaction exposed a token")
	}
	rows, err := repo.List(httptest.NewRequest("GET", "/", nil).Context())
	if err != nil || len(rows) != 0 {
		t.Fatal("failed user transaction created credentials")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInspectionRoleListDatabaseFailure(t *testing.T) {
	db, mock := inspectionRoleMockDB(t)
	const userID = "11111111-1111-4111-8111-111111111111"
	// Multiple credentials for one user still issue a single batched query.
	credentials, _, _ := inspectionstore.New(
		inspectionauth.Credential{ID: "one", UserID: userID, Token: "insp_secret", Enabled: true},
		inspectionauth.Credential{ID: "two", UserID: userID, Token: "insp_secret2", Enabled: true})
	mock.ExpectQuery(`SELECT .* FROM user_roles ur JOIN roles`).WithArgs(userID, "ACTIVE").WillReturnError(errors.New("postgres unavailable"))
	w := httptest.NewRecorder()
	ListInspectionCredentialsHandler(&svc.ServiceContext{DefaultDB: db, InspectionCredentials: credentials})(w, httptest.NewRequest("GET", "/internal/v1/inspection/credentials", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "insp_") {
		t.Fatal("role query failure must not return incomplete credentials")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
