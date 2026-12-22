package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

type expandedFilterCase struct {
	Entity string `json:"entity"`
	Filter any    `json:"filter"`
}

func expandedFilterCases(t *testing.T) []expandedFilterCase {
	t.Helper()
	raw, err := os.ReadFile("../queryviews/testdata/filter_roundtrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []expandedFilterCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

// The shared frontend fixture must use actual server fields/operators, including child scopes.
func TestQueryViewExpandedFilterFixtureSchema(t *testing.T) {
	schemas := map[string]json.RawMessage{}
	for _, entry := range expandedFilterCases(t) {
		response := httptest.NewRecorder()
		GetQuerySchemaHandler(nil)(response, httptest.NewRequest("GET", "/api/query/schema?entity="+entry.Entity, nil))
		if response.Code != http.StatusOK {
			t.Fatal(response.Body.String())
		}
		var schema map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &schema); err != nil {
			t.Fatal(err)
		}
		fields := []any{}
		for _, group := range schema["fieldGroups"].([]any) {
			fields = append(fields, group.(map[string]any)["fields"].([]any)...)
		}
		var check func(any, []any)
		check = func(raw any, fields []any) {
			node := raw.(map[string]any)
			if children, ok := node["children"].([]any); ok {
				for _, child := range children {
					check(child, fields)
				}
				return
			}
			for _, rawField := range fields {
				field := rawField.(map[string]any)
				if field["key"] != node["field"] {
					continue
				}
				capability := field["capability"].(map[string]any)
				if capability["filterable"] != true {
					t.Fatalf("not filterable: %v", node)
				}
				supported := false
				for _, op := range capability["operators"].([]any) {
					if op.(map[string]any)["operator"] == node["operator"] {
						supported = true
					}
				}
				if !supported {
					t.Fatalf("unsupported operator %s: %v", entry.Entity, node)
				}
				if related, ok := field["related"].(map[string]any); ok && node["value"] != nil {
					check(node["value"], related["fields"].([]any))
				}
				return
			}
			t.Fatalf("unknown fixture field %s: %v", entry.Entity, node)
		}
		check(entry.Filter, fields)
		schemas[entry.Entity] = append(json.RawMessage(nil), response.Body.Bytes()...)
	}
	// Optional evidence export lets frontend tests consume the current real Schema.
	if destination := os.Getenv("QUERY_VIEWS_SCHEMA_EVIDENCE"); destination != "" {
		raw, err := json.Marshal(schemas)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(destination, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// Runs inside the isolated HTTP/PostgreSQL fixture; no real business view is modified.
func testExpandedFilterSaveLifecycle(t *testing.T, service *svc.ServiceContext, call func(http.HandlerFunc, string, string, string, string, bool, any, int) map[string]any, actor, space, folder, sourceSpace string) {
	for _, entry := range expandedFilterCases(t) {
		t.Run(entry.Entity, func(t *testing.T) {
			assertFilter := func(response map[string]any, want any) {
				t.Helper()
				if !reflect.DeepEqual(response["filter"], want) {
					t.Fatalf("filter changed: got %#v want %#v", response["filter"], want)
				}
			}
			created := call(CreateQueryViewHandler(service), "POST", "/api/query/views", "", actor, true, map[string]any{
				"name": "保存回归-" + entry.Entity, "entity": entry.Entity, "scope": "space", "visibility": "all", "spaceId": space, "spaceIds": []string{space}, "filter": entry.Filter,
				"management": map[string]any{"folderId": folder, "sourceSpaceId": sourceSpace, "viewType": "condition"},
			}, 201)
			id := created["id"].(string)
			assertFilter(created, entry.Filter)
			assertFilter(call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, actor, true, nil, 200), entry.Filter)
			// Unsaved snapshot differs from the source; save-as must not overwrite it.
			titleKey := "title"
			if entry.Entity == "project" {
				titleKey = "name"
			}
			snapshot := map[string]any{"logic": "and", "children": []any{entry.Filter, map[string]any{"field": titleKey, "operator": "is_not_empty"}}}
			savedAs := call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+id+"/save-as", id, actor, true, map[string]any{"name": "草稿快照", "scope": "space", "visibility": "all", "filter": snapshot, "management": created["management"]}, 201)
			assertFilter(savedAs, snapshot)
			assertFilter(call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, actor, true, nil, 200), entry.Filter)
			patched := call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, true, map[string]any{"filter": snapshot}, 200)
			assertFilter(patched, snapshot)
			clone := call(QueryViewManagementHandler(service, "copy-view"), "POST", "/api/query/views/"+id+"/copy", id, actor, true, nil, 200)
			assertFilter(clone, snapshot)
			assertFilter(call(GetQueryViewHandler(service), "GET", "/api/query/views/"+clone["id"].(string), clone["id"].(string), actor, true, nil, 200), snapshot)
			quick := call(CreateQueryViewQuickFilterHandler(service), "POST", "/api/query/views/"+id+"/quick-filters", id, actor, true, map[string]any{"name": "条件组合", "filter": entry.Filter, "combineLogic": "OR"}, 201)
			assertFilter(quick, entry.Filter)
			// A view copy and a save-as both clone quick filters with new identities.
			copies := []map[string]any{
				call(QueryViewManagementHandler(service, "copy-view"), "POST", "/api/query/views/"+id+"/copy", id, actor, true, nil, 200),
				call(SaveAsQueryViewHandler(service), "POST", "/api/query/views/"+id+"/save-as", id, actor, true, map[string]any{"name": "复制快捷条件", "scope": "space", "visibility": "all"}, 201),
			}
			for _, copied := range copies {
				copiedID := copied["id"].(string)
				rows, err := service.QueryViewQuickFilterModel.ListByViewID(context.Background(), copiedID)
				if err != nil || len(rows) != 1 {
					t.Fatalf("quick filter copy: %v, %v", rows, err)
				}
				var filter any
				if err := json.Unmarshal([]byte(rows[0].Filter), &filter); err != nil {
					t.Fatal(err)
				}
				if rows[0].Id == quick["id"] || rows[0].ViewId != copiedID || rows[0].CombineLogic != "OR" || !reflect.DeepEqual(filter, entry.Filter) {
					t.Fatalf("quick filter copy changed: %+v", rows[0])
				}
				assertFilter(copied, snapshot)
			}
			// Clear is explicit and must persist after reopen.
			empty := map[string]any{}
			assertFilter(call(PatchQueryViewHandler(service), "PATCH", "/api/query/views/"+id, id, actor, true, map[string]any{"filter": empty}, 200), empty)
			assertFilter(call(GetQueryViewHandler(service), "GET", "/api/query/views/"+id, id, actor, true, nil, 200), empty)
		})
	}
}
