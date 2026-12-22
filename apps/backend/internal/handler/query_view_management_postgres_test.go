/*
 * @file internal/handler/query_view_management_postgres_test.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestQueryViewManagementPostgresHTTPContract(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	var database string
	db.Raw(`SELECT current_database()`).Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	fixture, e := os.ReadFile("../queryviews/testdata/fixture.sql")
	must(e)
	must(db.Exec(string(fixture)).Error)
	migration, e := os.ReadFile("../../sql/migrations/add_query_view_management.sql")
	must(e)
	must(db.Exec(string(migration)).Error)
	scopeMigration, scopeErr := os.ReadFile("../../sql/migrations/add_query_view_folder_scopes.sql")
	must(scopeErr)
	must(db.Exec(string(scopeMigration)).Error)

	sqldb, e := db.DB()
	must(e)
	conn := sqlx.NewSqlConnFromDB(sqldb)
	spaces := newFakeSpaceRepository()
	service := &svc.ServiceContext{RoleAssignmentsModel: model.NewRoleAssignmentsModel(conn), DefaultDB: db, Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}}, SpaceRepo: spaces,
		ModelStores: svc.ModelStores{QueryViewModel: model.NewQueryViewModel(conn), QueryViewMembersModel: model.NewQueryViewMembersModel(conn), QueryViewQuickFilterModel: model.NewQueryViewQuickFilterModel(conn), ViewSpacesModel: model.NewViewSpacesModel(conn), UserRolesModel: model.NewUserRolesModel(conn), UserGroupMembersModel: model.NewUserGroupMembersModel(conn)}}
	actor, member, space, business, group := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec(`INSERT INTO users VALUES(?),(?)`, actor, member).Error)
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, space).Error)
	must(db.Exec(`INSERT INTO business(id,name,status) VALUES(?,'业务线','ACTIVE')`, business).Error)
	must(db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?)`, space, business).Error)
	must(db.Exec(`INSERT INTO user_groups(id,space_id) VALUES(?,?)`, group, space).Error)
	must(db.Exec(`INSERT INTO user_group_members(id,user_group_id,user_id) VALUES(?,?,?)`, uuid.NewString(), group, member).Error)
	must(db.Exec(`INSERT INTO business_user_group_permissions(id,user_group_id,business_id) VALUES(?,?,?)`, uuid.NewString(), group, business).Error)
	spaces.seedSpace(repo.SpaceRecord{ID: space, Name: "测试空间", Status: "ACTIVE"})
	sourceSpace := uuid.NewString()
	must(db.Exec(`INSERT INTO spaces VALUES(?)`, sourceSpace).Error)
	spaces.seedSpace(repo.SpaceRecord{ID: sourceSpace, Name: "跨空间数据源", Status: "ACTIVE"})
	authorizedSpaces := []string{space}
	call := func(handler http.HandlerFunc, method, path, id, user string, admin bool, body any, want int) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": admin, "authorized_space_ids": authorizedSpaces})
		r = r.WithContext(ctx)
		if id != "" {
			r = pathvar.WithVars(r, map[string]string{"id": id, "viewId": id})
		}
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: status %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		var out map[string]any
		must(json.Unmarshal(w.Body.Bytes(), &out))
		if data, ok := out["data"].(map[string]any); ok {
			return data
		}
		return out
	}
	root := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "businessId": business, "name": "平台"}, 200)
	folder := root["id"].(string)
	nestedBusiness := uuid.NewString()
	must(db.Exec(`INSERT INTO business(id,name,status,parent_id) VALUES(?,'二级业务线','ACTIVE',?)`, nestedBusiness, business).Error)
	childCatalog := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", actor, true, nil, 200)
	foundChildBusiness := false
	for _, raw := range childCatalog["businesses"].([]any) {
		b := raw.(map[string]any)
		if b["id"] == nestedBusiness && b["parentId"] == business {
			foundChildBusiness = true
		}
	}
	if !foundChildBusiness {
		t.Fatal("HTTP catalog omitted child business parent path")
	}
	childBusinessFolder := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "businessId": nestedBusiness, "name": "二级业务线"}, 200)
	if childBusinessFolder["businessId"] != nestedBusiness || childBusinessFolder["parentId"] != "" {
		t.Fatal("child business did not create a root folder")
	}

	// Folder PATCH accepts placement edits and keeps name-only clients compatible.
	destinationBusiness := uuid.NewString()
	must(db.Exec(`INSERT INTO business(id,name,status) VALUES(?,'目标业务线','ACTIVE')`, destinationBusiness).Error)
	must(db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?)`, space, destinationBusiness).Error)
	destination := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "businessId": destinationBusiness, "name": "目标目录"}, 200)
	child := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "parentId": folder, "name": "迁移目录"}, 200)
	childID := child["id"].(string)
	moved := call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+childID, childID, actor, true, map[string]any{"name": "新目录", "businessId": destinationBusiness, "parentId": destination["id"]}, 200)
	if moved["businessId"] != destinationBusiness || moved["parentId"] != destination["id"] || moved["name"] != "新目录" {
		t.Fatalf("folder patch lost fields: %+v", moved)
	}
	renamed := call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+childID, childID, actor, true, map[string]any{"name": "兼容名称"}, 200)
	if renamed["parentId"] != destination["id"] {
		t.Fatal("name-only patch changed placement")
	}
	call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+childID, childID, member, false, map[string]any{"name": "越权编辑"}, 403)

	call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "businessId": business, "name": "越权"}, 403)
	created := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"groupBy": []map[string]string{{"key": "priority"}, {"key": "view_task__status"}, {"key": "view_project__status"}}, "name": "联调视图", "entity": "requirement", "scope": "space", "visibility": "all", "spaceIds": []string{space}, "filter": map[string]any{}, "management": map[string]any{"folderId": folder, "viewType": "condition", "color": "none", "sourceSpaceId": sourceSpace}}, 201)
	view := created["id"].(string)
	separateOwner := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "所属与可见空间独立", "entity": "requirement", "scope": "space", "visibility": "all", "spaceId": space, "spaceIds": []string{sourceSpace}, "management": map[string]any{"folderId": folder, "sourceSpaceId": sourceSpace}}, 201)
	if separateOwner["spaceId"] != space {
		t.Fatal("visible space changed owner")
	}
	separateOwner = call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+separateOwner["id"].(string), separateOwner["id"].(string), actor, true, map[string]any{"spaceIds": []string{sourceSpace}, "management": separateOwner["management"]}, 200)
	if separateOwner["spaceId"] != space {
		t.Fatal("visibility patch changed owner")
	}
	teamView := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "指定团队", "entity": "requirement", "scope": "space", "visibility": "custom", "spaceId": space, "spaceIds": []string{sourceSpace}, "readGroupIds": []string{group}, "management": map[string]any{"folderId": folder, "sourceSpaceId": sourceSpace}}, 201)
	service.Config.Auth.DisableMiddleware = false
	authorizedSpaces = []string{sourceSpace}
	call(GetQueryViewHandler(service), "GET", "/api/query/views/"+separateOwner["id"].(string), separateOwner["id"].(string), member, false, nil, 200)
	call(GetQueryViewHandler(service), "GET", "/api/query/views/"+teamView["id"].(string), teamView["id"].(string), member, false, nil, 200)
	authorizedSpaces = []string{space}
	call(GetQueryViewHandler(service), "GET", "/api/query/views/"+teamView["id"].(string), teamView["id"].(string), member, false, nil, 403)
	service.Config.Auth.DisableMiddleware = true
	call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "拒绝无目录空间视图", "entity": "requirement", "scope": "space", "visibility": "all", "spaceIds": []string{space}}, 403)
	// Existing unfiled views remain readable; only new creation is restricted.
	legacyID := uuid.NewString()
	must(db.Exec(`INSERT INTO query_views(id,name,entity,scope,visibility,space_id,filter,group_by,sort,columns,page_size,created_by,created_at,updated_at) VALUES(?,'旧版多空间','requirement','space','all',?,'{}','[]','[]','[]',20,?,now(),now())`, legacyID, space, actor).Error)
	must(db.Exec(`INSERT INTO view_spaces(view_id,space_id) VALUES(?,?),(?,?)`, legacyID, space, legacyID, sourceSpace).Error)
	legacy := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+legacyID, legacyID, actor, true, nil, 200)
	if len(legacy["spaceIds"].([]any)) != 2 || legacy["management"].(map[string]any)["sourceSpaceId"] != "" {
		t.Fatal("legacy range changed")
	}
	settings := created["management"].(map[string]any)
	if settings["sourceSpaceId"] != sourceSpace || created["spaceId"] != space {
		t.Fatal("source overwrote owner or was not persisted")
	}
	service.Config.Auth.DisableMiddleware = false
	call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", member, false, map[string]any{"name": "越权数据源", "entity": "requirement", "scope": "space", "visibility": "all", "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "sourceSpaceId": sourceSpace}}, 403)
	service.Config.Auth.DisableMiddleware = true
	call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "无效数据源", "entity": "requirement", "scope": "space", "visibility": "all", "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "sourceSpaceId": uuid.NewString()}}, 400)
	settings["sourceSpaceId"] = space
	switched := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"management": settings}, 200)
	if switched["management"].(map[string]any)["sourceSpaceId"] != space || switched["spaceId"] != space {
		t.Fatal("source switch lost owner or source")
	}
	settings = switched["management"].(map[string]any)
	settings["sourceSpaceId"] = sourceSpace
	reverted := call(QueryViewManagementHandler(service, "settings"), "PATCH", "/api/query/views/"+view+"/settings", view, actor, true, settings, 200)
	settings = reverted
	// Invalid configuration must not mutate the source or revision.
	settings["sourceSpaceId"] = space
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"management": settings, "columns": []string{"missing_field"}}, 400)
	unchangedSource := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+view, view, actor, true, nil, 200)
	if unchangedSource["management"].(map[string]any)["sourceSpaceId"] != sourceSpace || unchangedSource["management"].(map[string]any)["revision"] != settings["revision"] {
		t.Fatal("invalid switch committed")
	}
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"management": settings, "entity": "bug"}, 400)
	// Existing quick filters are validated as well.
	badQuick := uuid.NewString()
	must(db.Exec(`INSERT INTO query_view_quick_filters(id,view_id,name,combine_logic,filter,created_by) VALUES(?,?,'失效筛选','AND','{"field":"missing_field","operator":"equals","value":"x"}',?)`, badQuick, view, actor).Error)
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"management": settings}, 400)
	must(db.Exec(`DELETE FROM query_view_quick_filters WHERE id=?`, badQuick).Error)
	service.Config.Auth.DisableMiddleware = false
	authorizedSpaces = []string{sourceSpace}
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, false, map[string]any{"management": settings}, 403)
	service.Config.Auth.DisableMiddleware = true
	authorizedSpaces = []string{space}
	settings["sourceSpaceId"] = uuid.NewString()
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"management": settings}, 400)
	settings["sourceSpaceId"] = sourceSpace
	if settings["columnNames"] == nil || settings["columnWidths"] == nil || settings["itemIds"] == nil || settings["fixedLeft"] == nil {
		t.Fatal("management collections serialized as null")
	}
	call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", member, false, map[string]any{"kind": "view", "id": view, "favorite": true}, 200)
	call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", member, false, map[string]any{"kind": "view", "id": uuid.NewString(), "favorite": true}, 404)
	call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", member, false, map[string]any{"kind": "view", "id": view, "favorite": false}, 200)
	favoriteCatalog := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", member, false, nil, 200)
	hasRemovedView := false
	for _, raw := range favoriteCatalog["favorites"].([]any) {
		favorite := raw.(map[string]any)
		if favorite["id"] == view {
			hasRemovedView = true
		}
	}
	if hasRemovedView {
		t.Fatal("HTTP catalog restored independently removed favorite")
	}
	// Folder subscribers receive independent favorites for subsequently created views.
	for _, user := range []string{actor, member} {
		call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", user, user == actor, map[string]any{"kind": "folder", "id": folder, "favorite": true}, 200)
	}
	newFavoriteView := func(name string) string {
		t.Helper()
		out := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": name, "entity": "requirement", "scope": "space", "visibility": "all", "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "sourceSpaceId": sourceSpace}}, 201)
		return out["id"].(string)
	}
	hasFavorite := func(user, kind, id string) bool {
		t.Helper()
		out := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", user, user == actor, nil, 200)
		for _, raw := range out["favorites"].([]any) {
			favorite := raw.(map[string]any)
			if favorite["kind"] == kind && favorite["id"] == id {
				return true
			}
		}
		return false
	}
	laterView := newFavoriteView("收藏文件夹后新建")
	if !hasFavorite(actor, "view", laterView) || !hasFavorite(member, "view", laterView) {
		t.Fatal("HTTP new view omitted folder subscribers' favorites")
	}
	call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", member, false, map[string]any{"kind": "view", "id": laterView, "favorite": false}, 200)
	nextView := newFavoriteView("单独取消后再次新建")
	if hasFavorite(member, "view", laterView) || !hasFavorite(member, "folder", folder) || !hasFavorite(actor, "view", laterView) || !hasFavorite(member, "view", nextView) {
		t.Fatal("HTTP individual cancellation changed folder, another user, or a subsequent view")
	}
	call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", member, false, map[string]any{"kind": "view", "id": view, "favorite": true}, 200)
	settings["description"] = "shared description"
	updated := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"name": "更新视图", "management": settings}, 200)
	if updated["name"] != "更新视图" || updated["management"].(map[string]any)["description"] != "shared description" {
		t.Fatal("lost atomic update")
	}
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"name": "stale overwrite", "management": settings}, 409)
	withoutSource := map[string]any{}
	for key, value := range updated["management"].(map[string]any) {
		if key != "sourceSpaceId" {
			withoutSource[key] = value
		}
	}
	updated = call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, actor, true, map[string]any{"management": withoutSource}, 200)
	if updated["management"].(map[string]any)["sourceSpaceId"] != sourceSpace {
		t.Fatal("old client erased source")
	}
	tampered := map[string]any{}
	for key, value := range updated["management"].(map[string]any) {
		tampered[key] = value
	}
	tampered["sourceSpaceId"] = space
	call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+view+"/save-as", view, actor, true, map[string]any{"name": "篡改数据源", "scope": "space", "visibility": "all", "management": tampered}, 400)
	call(DeleteQueryViewHandler(service), "DELETE", "/api/query/views/"+view, view, member, false, nil, 403)
	call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+view+"/save-as", view, member, false, map[string]any{"name": "普通成员空间副本", "scope": "space", "visibility": "all", "management": updated["management"]}, 403)
	call(QueryViewManagementHandler(service, "copy-view"), "POST", "/api/query/views/"+view+"/copy", view, member, false, nil, 403)
	call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+view+"/save-as", view, member, false, map[string]any{"name": "普通成员个人副本", "scope": "personal", "visibility": "custom", "management": updated["management"]}, 201)
	snapshot := call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+view+"/save-as", view, actor, true, map[string]any{"name": "另存快照", "scope": "space", "visibility": "all", "management": updated["management"], "columns": []string{"summary"}}, 201)
	if snapshot["management"].(map[string]any)["description"] != "shared description" || snapshot["management"].(map[string]any)["sourceSpaceId"] != sourceSpace {
		t.Fatal("save-as lost shared settings")
	}
	source := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+view, view, actor, true, nil, 200)
	if source["name"] != "更新视图" {
		t.Fatal("save-as modified source")
	}
	clone := call(QueryViewManagementHandler(service, "copy-view"), "POST", "/api/query/views/"+view+"/copy", view, actor, true, nil, 200)
	if clone["id"] == view || clone["name"] != "更新视图 副本" || clone["management"].(map[string]any)["sourceSpaceId"] != sourceSpace {
		t.Fatal("copy response invalid")
	}
	for _, response := range []map[string]any{source, clone, snapshot} {
		if groups, ok := response["groupBy"].([]any); !ok || len(groups) != 3 {
			t.Fatalf("three-level config lost on read/copy/save-as: %+v", response["groupBy"])
		}
	}
	t.Run("multiple_source_spaces", func(t *testing.T) {
		multi := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{
			"name": "多空间数据源", "entity": "requirement", "scope": "space", "visibility": "all", "spaceId": space, "spaceIds": []string{space},
			"management": map[string]any{"folderId": folder, "sourceSpaceIds": []string{space, sourceSpace}}}, 201)
		multiID := multi["id"].(string)
		check := func(dto map[string]any) {
			t.Helper()
			ids := dto["management"].(map[string]any)["sourceSpaceIds"].([]any)
			if len(ids) != 2 || ids[0] != space || ids[1] != sourceSpace || dto["spaceId"] != space {
				t.Fatalf("source range or owner changed: %+v", dto)
			}
		}
		check(multi)
		check(call(QueryViewManagementHandler(service, "copy-view"), "POST", "/api/query/views/"+multiID+"/copy", multiID, actor, true, nil, 200))
		config := multi["management"].(map[string]any)
		check(call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+multiID+"/save-as", multiID, actor, true, map[string]any{"name": "多空间另存", "scope": "space", "visibility": "all", "management": config}, 201))
		delete(config, "sourceSpaceIds")
		preserved := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+multiID, multiID, actor, true, map[string]any{"management": config}, 200)
		check(preserved)
		config = preserved["management"].(map[string]any)
		config["sourceSpaceIds"] = []string{}
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+multiID, multiID, actor, true, map[string]any{"management": config}, 400)
		service.Config.Auth.DisableMiddleware = false
		authorizedSpaces = []string{space}
		call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", member, false, map[string]any{"name": "越权多空间", "entity": "requirement", "scope": "space", "visibility": "all", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "sourceSpaceIds": []string{space, sourceSpace}}}, 403)
		service.Config.Auth.DisableMiddleware = true
	})
	t.Run("expanded_filter_save_lifecycle", func(t *testing.T) {
		testExpandedFilterSaveLifecycle(t, service, call, actor, space, folder, sourceSpace)
	})
	// View collaborators keep their own edit permission inside space folders.
	must(db.Exec(`UPDATE query_views SET visibility='custom' WHERE id=?`, view).Error)
	must(db.Exec(`INSERT INTO query_view_members(id,view_id,group_id,permission,created_at,created_by) VALUES(?,?,?,'write',now(),?)`, uuid.NewString(), view, group, actor).Error)
	collaborative := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+view, view, member, false, nil, 200)
	spaceList := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space+"&keyword=%E6%9B%B4%E6%96%B0%E8%A7%86%E5%9B%BE", "", member, false, nil, 200)
	foundInherited := false
	for _, item := range spaceList["list"].([]any) {
		if item.(map[string]any)["id"] == view {
			foundInherited = true
		}
	}
	if !foundInherited {
		t.Fatal("space member cannot discover inherited view")
	}
	permissions := collaborative["permissions"].(map[string]any)
	if permissions["canEdit"] != true || permissions["canEditInfo"] != false || permissions["canDelete"] != false || permissions["canChangeVisibility"] != false {
		t.Fatal("view collaborator ACL was overwritten by folder")
	}
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, member, false, map[string]any{"columns": []string{"summary"}, "management": collaborative["management"]}, 200)
	call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+view, view, member, false, map[string]any{"name": "越权改名"}, 403)
	call(DeleteQueryViewHandler(service), "DELETE", "/api/query/views/"+view, view, member, false, nil, 403)
	call(DeleteQueryViewHandler(service), "DELETE", "/api/query/views/"+view, view, actor, true, nil, 200)
	call(GetQueryViewHandler(service), "GET", "/api/query/views/"+view, view, actor, true, nil, 404)
	t.Run("creation_role_boundaries", func(t *testing.T) {
		create := func(user string, admin bool, scope, target string, want int) map[string]any {
			return call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", user, admin, map[string]any{"name": "创建权限边界", "entity": "requirement", "scope": scope, "visibility": "all", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": target, "sourceSpaceId": space}}, want)
		}
		create(member, false, "space", folder, 403)
		owned := create(member, false, "personal", folder, 201)
		ownedID := owned["id"].(string)
		// Seed a pre-existing space view owned by an ordinary user.
		must(db.Exec(`UPDATE query_views SET scope='space' WHERE id=?`, ownedID).Error)
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+ownedID, ownedID, member, false, map[string]any{"name": "历史视图仍可维护", "columns": []string{"summary"}}, 200)
		personal := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "scope": "personal", "name": "创建权限私人目录"}, 200)["id"].(string)
		create(actor, true, "space", personal, 403)
		role, assignment := uuid.NewString(), uuid.NewString()
		must(db.Exec(`INSERT INTO roles(id,role_key,name,status) VALUES(?,'PMO','PMO','ACTIVE')`, role).Error)
		must(db.Exec(`INSERT INTO user_roles(id,role_id,user_id) VALUES(?,?,?)`, assignment, role, member).Error)
		defer db.Exec(`DELETE FROM user_roles WHERE id=?`, assignment)
		defer db.Exec(`DELETE FROM roles WHERE id=?`, role)
		catalog := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", member, false, nil, 200)
		if catalog["canCreateRoot"] != false || catalog["canCreateSpaceView"] != true {
			t.Fatalf("wrong PMO capabilities: %+v", catalog)
		}
		call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "scope": "space", "name": "PMO越权一级"}, 403)
		child := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "parentId": folder, "name": "PMO允许二级"}, 200)["id"].(string)
		create(member, false, "space", child, 201)
		create(actor, true, "space", child, 201)
		spaceRole := uuid.NewString()
		must(db.Exec(`INSERT INTO role_assignments(id,user_group_id,resource_id,role_type) VALUES(?,?,?,'SPACE_ADMIN')`, spaceRole, group, space).Error)
		defer db.Exec(`DELETE FROM role_assignments WHERE id=?`, spaceRole)
		adminCatalog := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", member, false, nil, 200)
		if adminCatalog["canCreateRoot"] != true || adminCatalog["canCreateSpaceView"] != true {
			t.Fatalf("space admin blocked: %+v", adminCatalog)
		}
		call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "scope": "space", "name": "空间管理员一级"}, 200)
		create(member, false, "space", child, 201)

	})
	t.Run("visible_view_exposes_only_its_folder_path", func(t *testing.T) {
		root := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "scope": "personal", "name": "路径根目录"}, 200)
		rootID := root["id"].(string)
		child := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "parentId": rootID, "name": "路径子目录"}, 200)
		childID := child["id"].(string)
		sibling := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "parentId": rootID, "name": "隐藏兄弟目录"}, 200)
		create := func(name string, readers []string) string {
			v := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", member, false, map[string]any{"name": name, "entity": "requirement", "scope": "personal", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "readUserIds": readers, "management": map[string]any{"folderId": childID, "sourceSpaceId": space}}, 201)
			return v["id"].(string)
		}
		sharedID := create("路径共享视图", []string{actor})
		hiddenID := create("路径私密视图", nil)
		check := func(wantPath, admin bool) {
			t.Helper()
			out := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", actor, admin, nil, 200)
			found := map[string]bool{}
			for _, raw := range out["folders"].([]any) {
				f := raw.(map[string]any)
				id := f["id"].(string)
				found[id] = true
				if id == rootID || id == childID {
					if f["canMaintain"] != false || f["canCreateChild"] != false || f["displayOnly"] != true || f["ownerId"] != "" || len(f["readUserIds"].([]any)) != 0 || len(f["writeUserIds"].([]any)) != 0 {
						t.Fatalf("path expanded folder permissions: %+v", f)
					}
				}
			}
			if found[rootID] != wantPath || found[childID] != wantPath || found[sibling["id"].(string)] {
				t.Fatalf("unexpected folder paths: %+v", found)
			}
		}
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+sharedID, sharedID, actor, true, nil, 200)
		check(true, true)
		check(true, false)
		listed := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space+"&keyword=路径", "", actor, true, nil, 200)
		if listed["total"].(float64) != 1 || listed["list"].([]any)[0].(map[string]any)["id"] != sharedID {
			t.Fatalf("path leaked other views: %+v", listed)
		}
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+hiddenID, hiddenID, actor, true, nil, 403)
		call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+childID, childID, actor, true, map[string]any{"name": "越权改名"}, 403)
		call(QueryViewManagementHandler(service, "favorite"), "POST", "/api/query/view-favorites", "", actor, true, map[string]any{"kind": "folder", "id": childID, "favorite": true}, 403)
		call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "越权归档", "entity": "requirement", "scope": "personal", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": childID, "sourceSpaceId": space}}, 403)
		clone := call(QueryViewManagementHandler(service, "copy-view"), "POST", "/api/query/views/"+sharedID+"/copy", sharedID, actor, false, nil, 200)
		if clone["management"].(map[string]any)["folderId"] != "" {
			t.Fatal("copy wrote a new view into a display-only folder")
		}
		// Knowing the folder ID and forging UI permission flags must not grant operations.
		call(QueryViewManagementHandler(service, "delete-folder"), "DELETE", "/api/query/view-folders/"+childID, childID, actor, true, nil, 403)
		call(QueryViewManagementHandler(service, "copy-folder"), "POST", "/api/query/view-folders/"+childID+"/copy", childID, actor, true, nil, 403)
		call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "parentId": rootID, "name": "越权子目录", "displayOnly": false, "canMaintain": true, "ownerId": actor}, 403)
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+clone["id"].(string), clone["id"].(string), actor, false, map[string]any{"management": map[string]any{"folderId": childID, "sourceSpaceId": space, "revision": clone["management"].(map[string]any)["revision"]}}, 403)
		must(db.Exec(`UPDATE query_view_members SET deleted_at=now() WHERE view_id=?`, sharedID).Error)
		check(false, true)
		check(false, false)
	})
	t.Run("view_acl_independent_of_folder", func(t *testing.T) {
		personal := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "scope": "personal", "name": "个人目录"}, 200)
		rootID := personal["id"].(string)
		directory := call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", actor, true, map[string]any{"spaceId": space, "parentId": folder, "name": "独立权限目录"}, 200)
		directoryID := directory["id"].(string)
		private := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", member, false, map[string]any{"name": "空间目录里的个人视图", "entity": "requirement", "scope": "personal", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": directoryID, "sourceSpaceId": space}}, 201)
		privateID := private["id"].(string)
		if private["scope"] != "personal" || private["visibility"] != "custom" || private["management"].(map[string]any)["ownership"] != "personal" {
			t.Fatal("space folder published personal view")
		}
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+privateID, privateID, actor, true, nil, 403)
		listed := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space, "", actor, true, nil, 200)
		for _, item := range listed["list"].([]any) {
			if item.(map[string]any)["id"] == privateID {
				t.Fatal("private view leaked to directory administrator")
			}
		}
		// Moving a whole directory only changes organization, not its views' ACL or revision.
		call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+directoryID, directoryID, actor, true, map[string]any{"name": "独立权限目录", "parentId": destination["id"]}, 200)
		afterDirectoryMove := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+privateID, privateID, member, false, nil, 200)
		if afterDirectoryMove["scope"] != "personal" || afterDirectoryMove["management"].(map[string]any)["revision"] != private["management"].(map[string]any)["revision"] {
			t.Fatal("directory move changed view permissions or revision")
		}
		// Move the view without sending any permission fields.
		settings := private["management"].(map[string]any)
		settings["folderId"] = rootID
		moved := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+privateID, privateID, member, false, map[string]any{"management": settings}, 200)
		if moved["scope"] != "personal" || moved["visibility"] != "custom" {
			t.Fatal("move changed view ACL")
		}
		// Directory grants do not grant access to its views.
		call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+rootID, rootID, member, false, map[string]any{"name": "个人目录", "readUserIds": []string{actor}, "writeUserIds": []string{actor}}, 200)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+privateID, privateID, actor, false, nil, 403)
		// Sharing is controlled exclusively by the view's own ACL.
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+privateID, privateID, member, false, map[string]any{"scope": "space", "visibility": "custom", "readUserIds": []string{actor}, "writeUserIds": []string{actor}}, 403)
		shared := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+privateID, privateID, member, false, map[string]any{"visibility": "custom", "readUserIds": []string{actor}, "writeUserIds": []string{actor}}, 200)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+privateID, privateID, actor, false, nil, 200)
		call(QueryViewManagementHandler(service, "rename-folder"), "PATCH", "/api/query/view-folders/"+rootID, rootID, member, false, map[string]any{"name": "个人目录", "readUserIds": []string{}, "writeUserIds": []string{}}, 200)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+privateID, privateID, actor, false, nil, 200)
		// An explicitly authorized view editor can still save after losing directory access.
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+privateID, privateID, actor, false, map[string]any{"columns": []string{"summary"}, "management": shared["management"]}, 200)
		shared = call(GetQueryViewHandler(service), "GET", "/api/query/views/"+privateID, privateID, member, false, nil, 200)
		settings = shared["management"].(map[string]any)
		settings["folderId"] = folder
		moved = call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+privateID, privateID, member, false, map[string]any{"management": settings}, 200)
		var grants int64
		must(db.Raw(`SELECT count(*) FROM query_view_members WHERE view_id=? AND user_id=? AND permission='write' AND deleted_at IS NULL`, privateID, actor).Scan(&grants).Error)
		if moved["visibility"] != "custom" || grants != 1 {
			t.Fatal("moving shared view changed explicit members")
		}
	})
	t.Run("dynamic_business_visibility", func(t *testing.T) {
		outsider := uuid.NewString()
		must(db.Exec(`INSERT INTO users VALUES(?)`, outsider).Error)
		created := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "business-visibility", "entity": "requirement", "scope": "space", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "readBusinessIds": []string{nestedBusiness}}}, 201)
		id := created["id"].(string)
		metadata := call(QueryViewManagementHandler(service, "catalog"), "GET", "/api/query/view-management?spaceId="+space, "", member, false, nil, 200)
		foundMember := false
		for _, raw := range metadata["businesses"].([]any) {
			b := raw.(map[string]any)
			if b["id"] == nestedBusiness {
				for _, userID := range b["memberIds"].([]any) {
					if userID == member {
						foundMember = true
					}
				}
			}
		}
		if !foundMember {
			t.Fatal("parent grant missing from child business members")
		}
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, member, false, nil, 200)
		listedBeforeGrant := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space+"&keyword=business-visibility", "", member, false, nil, 200)
		if len(listedBeforeGrant["list"].([]any)) != 1 {
			t.Fatal("parent grant cannot discover a child-scoped view")
		}
		call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "invalid-business", "entity": "requirement", "scope": "space", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "readBusinessIds": []string{uuid.NewString()}}}, 400)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 403)
		call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+id+"/save-as", id, outsider, false, map[string]any{"name": "business-space-copy", "scope": "space", "visibility": "custom"}, 403)
		call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+id+"/save-as", id, outsider, false, map[string]any{"name": "business-copy", "scope": "personal", "visibility": "custom"}, 403)
		membership := uuid.NewString()
		must(db.Exec(`INSERT INTO user_group_members(id,user_group_id,user_id) VALUES(?,?,?)`, membership, group, outsider).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 200)
		must(db.Exec(`UPDATE user_group_members SET deleted_at=now() WHERE id=?`, membership).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 403)
		sibling, childGroup := uuid.NewString(), uuid.NewString()
		must(db.Exec(`INSERT INTO business(id,name,status,parent_id) VALUES(?,'兄弟业务线','ACTIVE',?)`, sibling, business).Error)
		must(db.Exec(`INSERT INTO user_groups(id,space_id,name) VALUES(?,?,'子业务线人员')`, childGroup, space).Error)
		must(db.Exec(`INSERT INTO user_group_members(id,user_group_id,user_id) VALUES(?,?,?)`, uuid.NewString(), childGroup, outsider).Error)
		grantID := uuid.NewString()
		must(db.Exec(`INSERT INTO business_user_group_permissions(id,user_group_id,business_id) VALUES(?,?,?)`, grantID, childGroup, nestedBusiness).Error)
		read := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 200)
		if read["permissions"].(map[string]any)["canEdit"] != false {
			t.Fatal("business readers gained edit permission")
		}
		copied := call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+id+"/save-as", id, outsider, false, map[string]any{"name": "business-copy", "scope": "personal", "visibility": "custom"}, 201)
		if len(copied["management"].(map[string]any)["readBusinessIds"].([]any)) != 1 {
			t.Fatal("save-as dropped business grants")
		}
		must(db.Exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, nestedBusiness).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 403)
		must(db.Exec(`UPDATE business SET status='ACTIVE' WHERE id=?`, nestedBusiness).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 200)
		listed := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space+"&keyword=business-visibility", "", outsider, false, nil, 200)
		if len(listed["list"].([]any)) != 1 {
			t.Fatal("exact child grant cannot discover view")
		}
		must(db.Exec(`UPDATE business_user_group_permissions SET business_id=? WHERE id=?`, sibling, grantID).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 403)
		parentView := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "parent-business-visibility", "entity": "requirement", "scope": "space", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "management": map[string]any{"folderId": folder, "readBusinessIds": []string{business}}}, 201)
		parentID := parentView["id"].(string)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+parentID, parentID, outsider, false, nil, 403)
		laterChild := uuid.NewString()
		must(db.Exec(`INSERT INTO business(id,name,status,parent_id) VALUES(?,'后续新增二级','ACTIVE',?)`, laterChild, business).Error)
		must(db.Exec(`UPDATE business_user_group_permissions SET business_id=? WHERE id=?`, laterChild, grantID).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+parentID, parentID, outsider, false, nil, 403)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, false, nil, 403)
		must(db.Exec(`UPDATE business_user_group_permissions SET deleted_at=now() WHERE id=?`, grantID).Error)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+parentID, parentID, outsider, false, nil, 403)
		// View configuration editors cannot modify business ACLs via the settings field.
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, true, map[string]any{"writeUserIds": []string{member}}, 200)
		editable := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, member, false, nil, 200)
		settings := editable["management"].(map[string]any)
		settings["readBusinessIds"] = []string{sibling}
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, member, false, map[string]any{"management": settings}, 403)
		call(QueryViewManagementHandler(service, "settings"), "PATCH", "/api/query/views/"+id+"/settings", id, member, false, settings, 403)
		// Existing sources and ACLs survive old clients omitting the new field.
		fresh := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, actor, true, nil, 200)
		oldSettings := fresh["management"].(map[string]any)
		delete(oldSettings, "readBusinessIds")
		saved := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, true, map[string]any{"management": oldSettings}, 200)
		if len(saved["management"].(map[string]any)["readBusinessIds"].([]any)) != 1 {
			t.Fatal("old client dropped business ACL")
		}

	})

	t.Run("collaborator_source_permissions", func(t *testing.T) {
		service.Config.Auth.DisableMiddleware = false
		authorizedSpaces = []string{space, sourceSpace}
		for _, placement := range []string{"filed", "unfiled"} {
			t.Run(placement, func(t *testing.T) {
				for _, endpoint := range []string{"main", "settings"} {
					t.Run(endpoint, func(t *testing.T) {
						for _, format := range []string{"array", "legacy"} {
							t.Run(format, func(t *testing.T) {
								created := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{"name": "source-permission-" + endpoint + "-" + format, "entity": "requirement", "scope": "space", "visibility": "all", "spaceId": space, "spaceIds": []string{space}, "writeUserIds": []string{member}, "management": map[string]any{"folderId": folder, "sourceSpaceId": space, "sourceSpaceIds": []string{space}}}, 201)
								id := created["id"].(string)
								if placement == "unfiled" {
									must(db.Exec(`UPDATE query_view_settings SET folder_id=NULL,settings=jsonb_set(settings,'{folderId}','""') WHERE view_id=?`, id).Error)
								}
								before := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, member, false, nil, 200)
								if before["permissions"].(map[string]any)["canEditInfo"] != false {
									t.Fatal("test requires config-only collaborator")
								}
								call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, member, false, map[string]any{"name": "forbidden"}, 403)
								call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, member, false, map[string]any{"writeUserIds": []string{}}, 403)
								call(DeleteQueryViewHandler(service), "DELETE", "/api/query/views/"+id, id, member, false, nil, 403)
								cfg := before["management"].(map[string]any)
								revision := cfg["revision"]
								beforeColumns, _ := json.Marshal(before["columns"])
								cfg["color"] = "priority"
								cfg["sourceSpaceId"] = sourceSpace
								if format == "legacy" {
									delete(cfg, "sourceSpaceIds")
								} else if format == "array" {
									cfg["sourceSpaceIds"] = []string{sourceSpace}
								}
								if endpoint == "main" {
									call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, member, false, map[string]any{"columns": []string{"summary"}, "management": cfg}, 403)
								} else {
									call(QueryViewManagementHandler(service, "settings"), "PATCH", "/api/query/views/"+id+"/settings", id, member, false, cfg, 403)
								}
								after := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, member, false, nil, 200)
								unchanged := after["management"].(map[string]any)
								if unchanged["revision"] != revision || unchanged["sourceSpaceId"] != space || unchanged["color"] != "none" {
									t.Fatalf("rejected source change mutated settings: %+v", unchanged)
								}
								if raw, _ := json.Marshal(after["columns"]); string(raw) != string(beforeColumns) {
									t.Fatalf("rejected source change mutated query columns: %s", raw)
								}
								if raw, _ := json.Marshal(unchanged["sourceSpaceIds"]); string(raw) != `["`+space+`"]` {
									t.Fatalf("rejected source change mutated source array: %s", raw)
								}
								// Old clients may omit both source fields when only editing configuration.
								delete(unchanged, "sourceSpaceId")
								delete(unchanged, "sourceSpaceIds")
								unchanged["color"] = "status"
								var saved map[string]any
								if endpoint == "main" {
									saved = call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, member, false, map[string]any{"columns": []string{"summary"}, "management": unchanged}, 200)["management"].(map[string]any)
								} else {
									saved = call(QueryViewManagementHandler(service, "settings"), "PATCH", "/api/query/views/"+id+"/settings", id, member, false, unchanged, 200)
								}
								if saved["sourceSpaceId"] != space || saved["color"] != "status" {
									t.Fatal("ordinary collaborator edits lost sources")
								}
								// The view owner may still change authorized sources through either endpoint.
								saved["sourceSpaceId"] = sourceSpace
								saved["sourceSpaceIds"] = []string{sourceSpace}
								if endpoint == "main" {
									saved = call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, true, map[string]any{"management": saved}, 200)["management"].(map[string]any)
								} else {
									saved = call(QueryViewManagementHandler(service, "settings"), "PATCH", "/api/query/views/"+id+"/settings", id, actor, true, saved, 200)
								}
								if saved["sourceSpaceId"] != sourceSpace {
									t.Fatal("owner source change did not persist")
								}
							})
						}
					})
				}
			})
		}
	})
	t.Run("personal_view_collaborators", func(t *testing.T) {
		outsider := uuid.NewString()
		must(db.Exec(`INSERT INTO users VALUES(?)`, outsider).Error)
		personal := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", member, false, map[string]any{"name": "personal-collaboration", "entity": "requirement", "scope": "personal", "visibility": "custom", "spaceId": space, "spaceIds": []string{space}, "readUserIds": []string{actor}, "writeUserIds": []string{actor}, "management": map[string]any{"folderId": folder, "sourceSpaceId": space}}, 201)
		id := personal["id"].(string)
		if personal["scope"] != "personal" {
			t.Fatal("adding a collaborator changed view ownership")
		}
		editable := call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, actor, false, nil, 200)
		p := editable["permissions"].(map[string]any)
		if p["canEdit"] != true || p["canEditInfo"] != false || p["canDelete"] != false || p["canChangeVisibility"] != false {
			t.Fatal("collaborator permissions are incorrect")
		}
		for _, admin := range []bool{false, true} {
			listed := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space+"&keyword=personal-collaboration", "", actor, admin, nil, 200)
			if len(listed["list"].([]any)) != 1 {
				t.Fatal("personal collaborator cannot discover view")
			}
		}
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, outsider, true, nil, 403)
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, false, map[string]any{"columns": []string{"summary"}, "management": editable["management"]}, 200)
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, false, map[string]any{"name": "forbidden-rename"}, 403)
		call(DeleteQueryViewHandler(service), "DELETE", "/api/query/views/"+id, id, actor, false, nil, 403)
		call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, member, false, map[string]any{"readUserIds": []string{}, "writeUserIds": []string{}}, 200)
		call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, actor, false, nil, 403)
		listed := call(ListQueryViewsHandler(service), "GET", "/api/query/views?spaceId="+space+"&keyword=personal-collaboration", "", actor, true, nil, 200)
		if len(listed["list"].([]any)) != 0 {
			t.Fatal("revoked personal collaborator can discover view")
		}
	})
	t.Run("space_role_folder_creation", func(t *testing.T) {
		service.RoleAssignmentsModel = model.NewRoleAssignmentsModel(conn)
		must(db.Exec(`INSERT INTO role_assignments(id,user_group_id,resource_id,role_type) VALUES(?,?,?,'SPACE_ADMIN')`, uuid.NewString(), group, space).Error)
		call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "name": "空间管理员目录"}, 200)
		must(db.Exec(`DELETE FROM role_assignments WHERE user_group_id=?`, group).Error)
		roleID := uuid.NewString()
		must(db.Exec(`INSERT INTO roles(id,role_key,name,status) VALUES(?,'PMO','PMO','ACTIVE')`, roleID).Error)
		must(db.Exec(`INSERT INTO user_roles(id,role_id,user_id) VALUES(?,?,?)`, uuid.NewString(), roleID, member).Error)
		call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "name": "空间PMO目录"}, 403)
		call(QueryViewManagementHandler(service, "create-folder"), "POST", "/api/query/view-folders", "", member, false, map[string]any{"spaceId": space, "parentId": folder, "name": "空间PMO二级目录"}, 200)
	})
}
