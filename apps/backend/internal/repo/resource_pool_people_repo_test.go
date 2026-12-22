package repo

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/rolecatalog"
)

func TestListPeopleBuildsORFiltersAndReadsLatestUserRole(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("(?s)WITH RECURSIVE business_ancestors.*unselected_child.*UPPER\\(TRIM\\(active_user_role.role_key\\)\\)").
		WithArgs("%Ada%", "%Ada%", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "FE").
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "user_key", "name", "avatar_url", "business_id", "business_name", "business_parent_id", "business_top_id", "business_top_name", "module_id", "module_name", "module_business_id", "effective_role", "has_role", "business_is_owner", "version"}).
			AddRow("user-1", "ada", "Ada", "", "biz-1", "Child", "root-1", "root-1", "Top", "", "", "", "FE", true, false, 3))

	result, err := NewResourcePoolPeopleRepository(db).ListPeople(context.Background(), ResourcePoolPeopleQuery{
		Name: "Ada", BusinessIDs: []string{"biz-1", " biz-1 "}, NoBusiness: true, Role: "FE", NoRole: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.List) != 1 || result.List[0].Role == nil || *result.List[0].Role != "FE" {
		t.Fatalf("result = %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListPeopleReturnsAllAssignedModules(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	columns := []string{"user_id", "user_key", "name", "avatar_url", "business_id", "business_name", "business_parent_id", "business_top_id", "business_top_name", "module_id", "module_name", "module_business_id", "effective_role", "has_role", "business_is_owner", "version"}
	mock.ExpectQuery(`(?s)WITH RECURSIVE business_ancestors.*resource_pool_business_owners owner_binding.*resource_pool_profile_modules rpm.*business_modules m ON m.id = rpm.module_id`).
		WillReturnRows(sqlmock.NewRows(columns).
			AddRow("user-1", "ada", "Ada", "", "business-a-level3", "业务线 A 三级", "business-a-level2", "business-root-a", "业务线 A", "module-a", "模块 A", "business-a-level3", "FE", true, true, 3).
			AddRow("user-1", "ada", "Ada", "", "business-a-level3", "业务线 A 三级", "business-a-level2", "business-root-a", "业务线 A", "module-b", "模块 B", "business-b-level2", "FE", true, true, 3).
			AddRow("user-1", "ada", "Ada", "", "business-b-level2", "业务线 B 二级", "business-root-b", "business-root-b", "业务线 B", "module-a", "模块 A", "business-a-level3", "FE", true, false, 3).
			AddRow("user-1", "ada", "Ada", "", "business-b-level2", "业务线 B 二级", "business-root-b", "business-root-b", "业务线 B", "module-b", "模块 B", "business-b-level2", "FE", true, false, 3))

	result, err := NewResourcePoolPeopleRepository(db).ListPeople(context.Background(), ResourcePoolPeopleQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.List) != 1 || len(result.List[0].Businesses) != 2 {
		t.Fatalf("people = %+v, want one person with two business bindings", result.List)
	}
	if !result.List[0].IsOwner || !result.List[0].Businesses[0].IsOwner || result.List[0].Businesses[1].IsOwner {
		t.Fatalf("business Owner values = %+v, want business A Owner and business B not Owner", result.List[0].Businesses)
	}
	if result.List[0].Businesses[0].TopLevelID != "business-root-a" || result.List[0].Businesses[0].TopLevelName != "业务线 A" {
		t.Fatalf("third-level business root = %+v, want first-level business A", result.List[0].Businesses[0])
	}
	encoded, err := json.Marshal(result.List[0])
	if err != nil {
		t.Fatal(err)
	}
	var person map[string]any
	if err := json.Unmarshal(encoded, &person); err != nil {
		t.Fatal(err)
	}
	modules, ok := person["modules"].([]any)
	if !ok || len(modules) != 2 {
		t.Fatalf("modules = %#v, want both assigned modules", person["modules"])
	}
	legacyModule, ok := person["module"].(map[string]any)
	if !ok || legacyModule["id"] != "module-a" {
		t.Fatalf("legacy module = %#v, want first assigned module", person["module"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGroupResourcePoolPeopleUsesTopBusinessAndRoleOnly(t *testing.T) {
	fe := "FE"
	people := []ResourcePoolPerson{
		{UserID: "u1", Role: &fe, Businesses: []ResourcePoolBusinessRef{{ID: "child-1", Name: "Child 1", ParentID: "root", TopLevelID: "root", TopLevelName: "Root"}, {ID: "child-2", Name: "Child 2", ParentID: "root", TopLevelID: "root", TopLevelName: "Root"}}},
		{UserID: "u2", Businesses: []ResourcePoolBusinessRef{}},
	}
	groups := GroupResourcePoolPeople(people)
	if len(groups) != 2 {
		t.Fatalf("group count=%d, want root and no-business", len(groups))
	}
	if groups[0].Key != "root" || groups[0].Name != "Root" || len(groups[0].Children) != 1 || groups[0].Children[0].Key != "FE" || len(groups[0].Children[0].People) != 1 {
		t.Fatalf("root group = %+v", groups[0])
	}
	if groups[1].Key != "" || len(groups[1].Children) != 1 || groups[1].Children[0].Name != "无角色" {
		t.Fatalf("unassigned group = %+v", groups[1])
	}
	if len(groups[0].Children[0].Children) != 0 {
		t.Fatal("group projection must not have a third level")
	}
}

func TestGroupResourcePoolPeopleUsesSelectedDimensions(t *testing.T) {
	fe := "FE"
	people := []ResourcePoolPerson{
		{UserID: "u1", Role: &fe, Businesses: []ResourcePoolBusinessRef{{ID: "child-1", Name: "Child 1", ParentID: "root", TopLevelID: "root", TopLevelName: "Root"}, {ID: "child-2", Name: "Child 2", ParentID: "root", TopLevelID: "root", TopLevelName: "Root"}}},
		{UserID: "u2", Businesses: []ResourcePoolBusinessRef{}},
	}

	businessGroups := GroupResourcePoolPeople(people, ResourcePoolGroupDimensionBusiness)
	if len(businessGroups) != 2 || len(businessGroups[0].People) != 1 || businessGroups[0].People[0].UserID != "u1" || len(businessGroups[0].Children) != 0 {
		t.Fatalf("business-only groups = %+v", businessGroups)
	}

	roleGroups := GroupResourcePoolPeople(people, ResourcePoolGroupDimensionRole)
	if len(roleGroups) != 2 || roleGroups[0].Key != "FE" || len(roleGroups[0].People) != 1 || roleGroups[0].People[0].UserID != "u1" {
		t.Fatalf("role-only groups = %+v", roleGroups)
	}

	roleBusinessGroups := GroupResourcePoolPeople(people, ResourcePoolGroupDimensionRole, ResourcePoolGroupDimensionBusiness)
	if len(roleBusinessGroups) != 2 || roleBusinessGroups[0].Key != "FE" || len(roleBusinessGroups[0].Children) != 1 || roleBusinessGroups[0].Children[0].Key != "root" {
		t.Fatalf("role then business groups = %+v", roleBusinessGroups)
	}
}

func TestResourcePoolOptionsReturnsPrdRolesInPrdOrder(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(`SELECT b\.id::text AS id, b\.name.*FROM business b LEFT JOIN space_business sb.*LEFT JOIN spaces s.*测试空间.*96db050c-e893-4e76-89d2-41554ed2da69`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id", "space_id", "space_name"}).
			AddRow("business-scoped", "Scoped", "", "space-1", "Space One").
			AddRow("business-unscoped", "Unscoped", "", "", ""))
	mock.ExpectQuery(`SELECT m\.id::text AS id, m\.name.*FROM business_modules m`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "business_id", "status"}))

	definitions := rolecatalog.Definitions()
	keys := rolecatalog.Keys()
	args := make([]driver.Value, len(keys))
	for i, key := range keys {
		args[i] = strings.ToUpper(key)
	}
	rows := sqlmock.NewRows([]string{"role_id", "role_key", "description", "category", "sort_order"})
	for i := len(definitions) - 1; i >= 0; i-- {
		definition := definitions[i]
		if definition.Key == "ADMIN" {
			// A duplicate case variant must not outrank the exact canonical row.
			rows.AddRow("role-id-Admin", "Admin", definition.Description, "OTHER", i+1)
		}
		roleKey := definition.Key
		if definition.Key == "Design" {
			// The existing global role catalog stores this key in uppercase.
			roleKey = "DESIGN"
		}
		rows.AddRow("role-id-"+roleKey, roleKey, definition.Description, "OTHER", i+1)
	}
	mock.ExpectQuery(`(?s)SELECT r\.id::text AS role_id.*FROM public\.roles r.*UPPER\(TRIM\(r\.role_key\)\) IN`).
		WithArgs(args...).WillReturnRows(rows)

	result, err := NewResourcePoolPeopleRepository(db).Options(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Roles) != len(definitions) {
		t.Fatalf("role count = %d, want %d", len(result.Roles), len(definitions))
	}
	for i, definition := range definitions {
		if result.Roles[i].RoleKey != definition.Key || result.Roles[i].RoleName != definition.Key || result.Roles[i].Description != definition.Description {
			t.Errorf("role[%d] = %+v, want key/name/description %q/%q/%q", i, result.Roles[i], definition.Key, definition.Key, definition.Description)
		}
		wantRoleID := "role-id-" + definition.Key
		if definition.Key == "Design" {
			wantRoleID = "role-id-DESIGN"
		}
		if result.Roles[i].RoleID != wantRoleID {
			t.Errorf("role[%d].RoleID = %q, want %q", i, result.Roles[i].RoleID, wantRoleID)
		}
	}
	dataRoleFound := false
	for _, role := range result.Roles {
		if role.RoleKey == "DATA" && role.RoleName == "DATA" {
			dataRoleFound = true
			break
		}
	}
	if !dataRoleFound {
		t.Fatal("resource pool options must include the DATA role")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestResourcePoolOptionsKeepsBusinessesWithoutSpaceBinding(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(`SELECT b\.id::text AS id, b\.name.*FROM business b.*测试空间.*96db050c-e893-4e76-89d2-41554ed2da69`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id", "space_id", "space_name"}).
			AddRow("business-scoped", "Scoped", "", "space-1", "Space One").
			AddRow("business-unscoped", "Unscoped", "parent-1", "", ""))
	mock.ExpectQuery(`SELECT m\.id::text AS id, m\.name.*FROM business_modules m`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "business_id", "status"}))
	definitions := rolecatalog.Definitions()
	roleArgs := make([]driver.Value, len(definitions))
	roles := sqlmock.NewRows([]string{"role_id", "role_key", "description", "category", "sort_order"})
	for i, definition := range definitions {
		roleArgs[i] = strings.ToUpper(definition.Key)
		roles.AddRow("role-id-"+definition.Key, definition.Key, definition.Description, "OTHER", i+1)
	}
	mock.ExpectQuery(`(?s)SELECT r\.id::text AS role_id.*FROM public\.roles r.*UPPER\(TRIM\(r\.role_key\)\) IN`).
		WithArgs(roleArgs...).WillReturnRows(roles)

	result, err := NewResourcePoolPeopleRepository(db).Options(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Businesses) != 2 {
		t.Fatalf("businesses = %+v, want both bound and unbound entries", result.Businesses)
	}
	if result.Businesses[0].SpaceID != "space-1" || result.Businesses[0].SpaceName != "Space One" {
		t.Fatalf("scoped business = %+v, want space-1/Space One", result.Businesses[0])
	}
	if result.Businesses[1].SpaceID != "" || result.Businesses[1].SpaceName != "" || result.Businesses[1].ParentID != "parent-1" {
		t.Fatalf("unbound business = %+v, want empty space and preserved parent", result.Businesses[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAggregateResourcePoolPeopleNormalizesLegacyRoleCasing(t *testing.T) {
	people := aggregateResourcePoolPeople([]resourcePoolPersonRow{
		{UserID: "user-1", UserKey: "ada", Name: "Ada", Role: "DESIGN", HasRole: true, Version: 3},
		{UserID: "user-2", UserKey: "bob", Name: "Bob", Role: "BE", HasRole: true, Version: 1},
		{UserID: "user-3", UserKey: "cy", Name: "Cy", Version: 1},
	})

	if len(people) != 3 {
		t.Fatalf("people = %+v", people)
	}
	if people[0].Role == nil || *people[0].Role != "Design" {
		t.Fatalf("legacy DESIGN role = %v, want canonical Design", people[0].Role)
	}
	if people[1].Role == nil || *people[1].Role != "BE" {
		t.Fatalf("role = %v, want BE", people[1].Role)
	}
	if people[2].Role != nil {
		t.Fatalf("role without a binding = %v, want nil", *people[2].Role)
	}
}

func TestResourcePoolOptionsKeepsTestSpaceUntilExclusionIsEnabled(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(`(?s)SELECT b\.id::text AS id, b\.name.*WHERE b\.deleted_at IS NULL AND b\.status = 'ACTIVE'\s+ORDER BY`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id", "space_id", "space_name"}).
			AddRow("business-test", "Hidden Until Enabled", "", "space-test", "测试空间"))
	mock.ExpectQuery(`SELECT m\.id::text AS id, m\.name.*FROM business_modules m`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "business_id", "status"}))
	definitions := rolecatalog.Definitions()
	roleArgs := make([]driver.Value, len(definitions))
	roles := sqlmock.NewRows([]string{"role_id", "role_key", "description", "category", "sort_order"})
	for i, definition := range definitions {
		roleArgs[i] = strings.ToUpper(definition.Key)
		roles.AddRow("role-id-"+definition.Key, definition.Key, definition.Description, "OTHER", i+1)
	}
	mock.ExpectQuery(`(?s)SELECT r\.id::text AS role_id.*FROM public\.roles r.*UPPER\(TRIM\(r\.role_key\)\) IN`).
		WithArgs(roleArgs...).WillReturnRows(roles)

	if _, err := NewResourcePoolPeopleRepository(db).Options(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
