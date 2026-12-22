package repo

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newProfileRepoForAuthTest(t *testing.T) (ResourcePoolProfileRepository, sqlmock.Sqlmock, uuid.UUID, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	cleanup := func() { _ = sqlDB.Close() }
	return NewResourcePoolProfileRepository(db), mock, userID, cleanup
}

func profileAuthRows(userID uuid.UUID, status string) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"user_id", "employment_status"}).AddRow(userID, status)
}

func expectRoleAccessQuery(mock sqlmock.Sqlmock, userID uuid.UUID, hasActiveHRPMORole bool) {
	mock.ExpectQuery(`(?s)SELECT EXISTS \(.*FROM user_roles ur.*JOIN roles r ON r.id = ur.role_id.*upper\(trim\(r.role_key\)\) IN \('PMO', 'HR'\).*\)`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(hasActiveHRPMORole))
}

func TestIsHrOrPmoReadsUserRoles(t *testing.T) {
	cases := []struct {
		name      string
		status    string
		role      bool
		want      bool
		checkRole bool
	}{
		{name: "active PMO or HR", status: "ACTIVE", role: true, want: true, checkRole: true},
		{name: "active FE", status: "ACTIVE", role: false, want: false, checkRole: true},
		{name: "no role or manual clear", status: "ACTIVE", role: false, want: false, checkRole: true},
		{name: "inactive user", status: "INACTIVE", role: true, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repository, mock, userID, cleanup := newProfileRepoForAuthTest(t)
			defer cleanup()
			mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 .*ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
				WithArgs(userID, 1).
				WillReturnRows(profileAuthRows(userID, tc.status))
			if tc.checkRole {
				expectRoleAccessQuery(mock, userID, tc.role)
			}
			got, err := repository.IsHrOrPmo(context.Background(), userID)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("IsHrOrPmo = %v, want %v", got, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIsHrOrPmoMissingProfileDenied(t *testing.T) {
	repository, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).
		WithArgs(userID, 1).
		WillReturnError(gorm.ErrRecordNotFound)
	got, err := repository.IsHrOrPmo(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Fatal("missing profile must deny")
	}
}

func TestIsHrOrPmoMissingTableDeniedWithoutError(t *testing.T) {
	repository, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).
		WithArgs(userID, 1).
		WillReturnError(errors.New(`ERROR: relation "resource_pool_profiles" does not exist (SQLSTATE 42P01)`))
	got, err := repository.IsHrOrPmo(context.Background(), userID)
	if err != nil {
		t.Fatalf("missing table must not surface as error: %v", err)
	}
	if got {
		t.Fatal("missing table must deny")
	}
}

// REQ-9603：IsPmo 只认 PMO（含历史别名 PM），不放行 HR；离职档案不查角色直接拒绝。
func TestIsPmoReadsUserRolesWithoutAdmittingHR(t *testing.T) {
	cases := []struct {
		name      string
		status    string
		role      bool
		want      bool
		checkRole bool
	}{
		{name: "active PMO", status: "ACTIVE", role: true, want: true, checkRole: true},
		{name: "active without PMO role", status: "ACTIVE", role: false, want: false, checkRole: true},
		{name: "inactive PMO", status: "INACTIVE", role: true, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repository, mock, userID, cleanup := newProfileRepoForAuthTest(t)
			defer cleanup()
			mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles" WHERE user_id = \$1 .*ORDER BY "resource_pool_profiles"\."user_id" LIMIT \$2`).
				WithArgs(userID, 1).
				WillReturnRows(profileAuthRows(userID, tc.status))
			if tc.checkRole {
				// 形状断言：必须是 PMO/PM 两个 key，且不能出现 HR。
				mock.ExpectQuery(`(?s)SELECT EXISTS \(.*FROM user_roles ur.*JOIN roles r ON r.id = ur.role_id.*ur.deleted_at IS NULL.*r.status = 'ACTIVE'.*upper\(trim\(r.role_key\)\) IN \('PMO', 'PM'\)\s*\)`).
					WithArgs(userID).
					WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(tc.role))
			}
			got, err := repository.IsPmo(context.Background(), userID)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("IsPmo = %v, want %v", got, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestIsPmoMissingProfileDenied(t *testing.T) {
	repository, mock, userID, cleanup := newProfileRepoForAuthTest(t)
	defer cleanup()
	mock.ExpectQuery(`SELECT \* FROM "resource_pool_profiles"`).
		WithArgs(userID, 1).
		WillReturnError(gorm.ErrRecordNotFound)
	got, err := repository.IsPmo(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Fatal("missing profile must deny")
	}
}
