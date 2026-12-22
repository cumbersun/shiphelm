package logic

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type dashboardArrayContaining string

func (want dashboardArrayContaining) Match(value driver.Value) bool {
	raw, ok := value.(string)
	return ok && strings.Contains(raw, string(want))
}

func TestResolveReleaseDashboardScopeUsesOnlyManagedAndNonExcludedSpaces(t *testing.T) {
	const (
		selectedID     = "6c6c376f-d0c1-49e3-a708-64c7b11f43fc"
		otherAllowedID = "30452330-a76f-41d6-a2b5-7fb849ed7972"
		excludedID     = "b06ca973-334b-49ef-93ac-18d1760f66d5"
	)
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(`(?is)SELECT id::text AS id, name FROM "spaces" WHERE deleted_at IS NULL AND TRIM\(name\) <> \$1 AND id::text = ANY\(\$2::text\[\]\) ORDER BY name ASC, id ASC`).
		WithArgs("测试空间", dashboardArrayContaining(selectedID)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow(selectedID, "研发空间").
			AddRow(otherAllowedID, "业务空间").
			AddRow(excludedID, "隔离空间"))

	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":   false,
		"managed_space_ids": []string{selectedID, otherAllowedID, excludedID},
	})
	logic := NewReleaseDashboardLogic(ctx, &svc.ServiceContext{
		DefaultDB: db,
		Config: config.Config{ReleaseDashboard: config.ReleaseDashboardConf{
			ExcludedSpaceIDs: []string{excludedID},
		}},
	})

	scope, err := logic.resolveScope([]string{selectedID, otherAllowedID})
	if err != nil {
		t.Fatal(err)
	}
	if len(scope.SpaceIDs) != 2 || scope.SpaceIDs[0] != selectedID || scope.SpaceIDs[1] != otherAllowedID {
		t.Fatalf("unexpected query scope: %v", scope.SpaceIDs)
	}
	if len(scope.SpaceOptions) != 2 || scope.SpaceOptions[0].ID != selectedID || scope.SpaceOptions[0].Name != "研发空间" || scope.SpaceOptions[1].ID != otherAllowedID {
		t.Fatalf("unexpected visible spaces: %#v", scope.SpaceOptions)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
