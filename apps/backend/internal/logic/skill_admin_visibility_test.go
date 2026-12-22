package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestGlobalSkillSystemAdminVisibility(t *testing.T) {
	for _, flag := range []string{"is_system_admin", "is_super_admin", "is_space_admin", "ordinary"} {
		t.Run(flag, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			admin := flag == "is_system_admin" || flag == "is_super_admin"
			mock.ExpectQuery(`SELECT s.id FROM skills s WHERE s.deleted_at IS NULL AND s.status = 'ACTIVE' AND s.visibility = 'PUBLIC'`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("public"))
			if admin {
				mock.ExpectQuery(`SELECT s.id FROM skills s WHERE s.deleted_at IS NULL AND s.status = 'ACTIVE' AND s.visibility = 'PRIVATE'$`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("own").AddRow("other"))
			} else {
				mock.ExpectQuery(`SELECT s.id FROM skills s WHERE s.deleted_at IS NULL AND s.status = 'ACTIVE' AND s.visibility = 'PRIVATE' AND s.created_by = \$1`).WithArgs("viewer").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("own"))
			}
			ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{flag: true})
			l := NewLifecycleAPILogic(ctx, &svc.ServiceContext{DefaultDB: db})
			ids, err := l.authorizedSkillIDsGlobal("viewer")
			if err != nil {
				t.Fatal(err)
			}
			if !ids["own"] || !ids["public"] || ids["other"] != admin {
				t.Fatalf("visibility=%v", ids)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
