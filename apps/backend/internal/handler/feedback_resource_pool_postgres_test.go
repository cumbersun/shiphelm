package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackResourcePoolPostgresCreatePermissionsReplayAndRollback(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_RESOURCE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated resource-pool fixture database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database, schema string
	if err := db.QueryRow("SELECT current_database(),current_schema()").Scan(&database, &schema); err != nil || (database != "req4364_tests" && !strings.HasPrefix(schema, "req4364_resource_")) {
		t.Fatal("refusing non-test schema")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	actor, space, foreignSpace, lead, collab, emptyBusiness, tag := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := gdb.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO users(id,username,status) VALUES(?,'创建人','active')", actor)
	exec("INSERT INTO spaces(id,name) VALUES(?,'反馈空间'),(?,'外部空间')", space, foreignSpace)
	for _, id := range []string{lead, collab, emptyBusiness} {
		exec("INSERT INTO business(id,space_id,name,status) VALUES(?,?,'业务线','ACTIVE')", id, space)
		exec("INSERT INTO space_business(space_id,business_id) VALUES(?,?)", space, id)
	}
	exec("INSERT INTO tags(id,kind,name) VALUES(?,'SYSTEM','测试标签')", tag)
	module, collabModule, disabledModule, emptyModule := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO business_modules(id,space_id,business_id,name,status) VALUES(?,?,?,'没有人员的业务模块','ACTIVE')", emptyModule, space, emptyBusiness)
	exec("INSERT INTO business_modules(id,space_id,business_id,name,status) VALUES(?,?,?,'资源池模块','ACTIVE'),(?,?,?,'协作模块','ACTIVE'),(?,?,?,'停用模块','INACTIVE')", module, space, lead, collabModule, space, collab, disabledModule, space, lead)
	setRole := func(user, role string) {
		exec("DELETE FROM user_roles WHERE user_id=?", user)
		if role != "" {
			roleID := uuid.NewString()
			exec("INSERT INTO roles(id,role_key,status) VALUES(?,?,'ACTIVE')", roleID, role)
			exec("INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES(?,?,?,now())", uuid.NewString(), user, roleID)
		}
	}
	setModule := func(user, moduleID string) {
		exec("DELETE FROM resource_pool_profile_modules WHERE user_id=?", user)
		if moduleID != "" {
			exec("INSERT INTO resource_pool_profile_modules(user_id,module_id,position) VALUES(?,?,0)", user, moduleID)
		}
	}
	person := func(role, synced, override, status string, inScope bool, bindSpace, business string) string {
		t.Helper()
		id := uuid.NewString()
		exec("INSERT INTO users(id,username,status) VALUES(?,?,'active')", id, role+id)
		exec("INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES(?,?,?)", id, inScope, status)
		currentRole := synced
		if role == "override" || role == "cleared" {
			currentRole = override
		}
		setRole(id, currentRole)
		moduleID := module
		if business == collab {
			moduleID = collabModule
		}
		setModule(id, moduleID)
		exec("INSERT INTO resource_pool_businesses(user_id,space_id,business_id) VALUES(?,?,?)", id, bindSpace, business)
		return id
	}
	pd := person("pd", "PD", "", "ACTIVE", true, space, lead)
	qc := person("qc", "QC", "", "ACTIVE", true, space, lead)
	watchPD := person("watchPD", "PD", "", "ACTIVE", true, space, collab)
	watchQC := person("watchQC", "QC", "", "ACTIVE", true, space, collab)
	person("watchFE", "FE", "", "ACTIVE", true, space, collab)
	person("watchPMO", "PMO", "", "ACTIVE", true, space, collab)
	ts := person("ts", "TS", "", "ACTIVE", true, space, lead)
	person("tsCheck", "TSCheck", "", "ACTIVE", true, space, lead)
	pmo := person("pmo", "PMO", "", "ACTIVE", true, space, lead)
	setModule(pmo, "")
	exec("INSERT INTO resource_pool_profile_modules(user_id,module_id,position) VALUES(?,?,-1)", pd, collabModule)
	wrongModule := person("wrongModule", "PD", "", "ACTIVE", true, space, lead)
	setModule(wrongModule, collabModule)
	missingModule := person("missingModule", "QC", "", "ACTIVE", true, space, lead)
	setModule(missingModule, "")
	overridden := person("override", "QC", "PD", "ACTIVE", true, space, lead)
	person("cleared", "PD", "", "ACTIVE", true, space, lead)
	person("inactive", "PD", "", "INACTIVE", true, space, lead)
	person("outScope", "PD", "", "ACTIVE", false, space, lead)
	person("foreign", "PD", "", "ACTIVE", true, foreignSpace, lead)
	inactiveUser := person("inactiveUser", "PD", "", "ACTIVE", true, space, lead)
	exec("UPDATE users SET status='inactive' WHERE id=?", inactiveUser)
	call := func(handler http.HandlerFunc, method, body, key, user, id string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/feedbacks", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		if id != "" {
			r = pathvar.WithVars(r, map[string]string{"id": id})
		}
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		return w
	}
	type detail struct {
		ID, Stage                      string
		Version                        int64
		Attributes                     types.FeedbackAttributes
		Participants, CurrentAssignees []types.FeedbackParticipant
		AllowedActions                 []types.FeedbackAllowedAction
		Permissions                    struct{ EditBasics, ManageParticipants bool }
	}
	decode := func(w *httptest.ResponseRecorder, status int) detail {
		t.Helper()
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		var result struct{ Data struct{ Detail detail } }
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data.Detail
	}
	bodyFor := func(kind, business, moduleID, title string) string {
		b, _ := json.Marshal(map[string]any{"spaceId": space, "feedbackType": kind, "title": title, "description": "<p>集成测试</p>", "businessId": business, "attributes": types.FeedbackAttributes{Site: types.FeedbackSites{"主站"}, BusinessModuleID: moduleID, BusinessModule: "伪造名称", CollaborationBusinessIDs: []string{collab}, ClientTypes: []string{"FE"}, TagIDs: []string{"其他"}}, "userInfo": map[string]string{}})
		return string(b)
	}
	for kind, role := range map[string]string{"suggestion": "PD", "issue": "QC"} {
		t.Run(kind, func(t *testing.T) {
			key := uuid.NewString()
			body := bodyFor(kind, lead, module, "资源池创建"+uuid.NewString())
			result := decode(call(CreateFeedbackHandler(service), "POST", body, key, actor, ""), 201)
			if result.Attributes.BusinessModuleID != module || result.Attributes.BusinessModule != "资源池模块" || result.Stage != "pending_acceptance" {
				t.Fatal(result)
			}
			expected := map[string]bool{"WATCHER:" + actor: true, "TS:" + ts: true, "TSCheck:" + ts: true, "PMO:" + pmo: true}
			acceptor, watcher := pd, watchPD
			if kind == "issue" {
				acceptor, watcher = qc, watchQC
			} else {
				expected["PD:"+overridden] = true
			}
			expected[role+":"+acceptor] = true
			expected["WATCHER:"+watcher] = true
			if len(result.Participants) != len(expected) {
				t.Fatal(result.Participants, expected)
			}
			for _, p := range result.Participants {
				if !expected[p.RoleCode+":"+p.UserID] {
					t.Fatal(p, expected)
				}
			}
			acceptorCount := 1
			if kind == "suggestion" {
				acceptorCount++
			}
			if len(result.CurrentAssignees) != acceptorCount {
				t.Fatal("wrong current assignees", result.CurrentAssignees)
			}
			// Resource edits and feedback business edits do not rematch saved roles.
			setRole(acceptor, "OTHER")
			replay := decode(call(CreateFeedbackHandler(service), "POST", body, key, actor, ""), 201)
			if replay.ID != result.ID || len(replay.Participants) != len(result.Participants) {
				t.Fatal("replay rematched or duplicated", replay)
			}
			var count int64
			gdb.Table("feedback_participants").Where("feedback_id=? AND deleted_at IS NULL", result.ID).Count(&count)
			if count != int64(len(expected)) {
				t.Fatal("duplicate people", count)
			}
			action := `{"action":"accept","expectedVersion":1}`
			for _, denied := range []string{actor, watcher} {
				w := call(ExecuteFeedbackActionHandler(service), "POST", action, uuid.NewString(), denied, result.ID)
				if w.Code != 403 {
					t.Fatal("non-role accepted", w.Code, w.Body.String())
				}
			}
			w := call(SaveFeedbackDraftHandler(service), "PATCH", `{"expectedVersion":1,"title":"关注人不能修改"}`, uuid.NewString(), watcher, result.ID)
			if w.Code != 403 {
				t.Fatal("watcher edited", w.Code, w.Body.String())
			}
			patch := fmt.Sprintf(`{"expectedVersion":1,"businessId":%q,"attributes":{"site":["主站"],"businessModuleId":%q,"clientTypes":["FE"],"tagIds":["其他"]}}`, emptyBusiness, emptyModule)
			edited := decode(call(SaveFeedbackDraftHandler(service), "PATCH", patch, uuid.NewString(), actor, result.ID), 200)
			if len(edited.Participants) != len(expected) {
				t.Fatal("business edit rematched people", edited)
			}
			accepted := decode(call(ExecuteFeedbackActionHandler(service), "POST", `{"action":"accept","expectedVersion":2}`, uuid.NewString(), acceptor, result.ID), 200)
			if accepted.Stage != "processing" {
				t.Fatal(accepted)
			}
		})
	}
	empty := decode(call(CreateFeedbackHandler(service), "POST", bodyFor("suggestion", emptyBusiness, emptyModule, "没有匹配人员"), uuid.NewString(), actor, ""), 201)
	if len(empty.Participants) != 2 || len(empty.CurrentAssignees) != 0 {
		t.Fatal("missing match should allow manual assignment", empty)
	}
	for _, moduleID := range []string{collabModule, disabledModule, uuid.NewString()} {
		w := call(CreateFeedbackHandler(service), "POST", bodyFor("suggestion", lead, moduleID, "非法模块"), uuid.NewString(), actor, "")
		if w.Code != 400 {
			t.Fatal("foreign or inactive module accepted", w.Code, w.Body.String())
		}
	}
	foreignBusiness := uuid.NewString()
	exec("INSERT INTO business(id,space_id,name,status) VALUES(?,?,'外部业务线','ACTIVE')", foreignBusiness, foreignSpace)
	exec("INSERT INTO space_business(space_id,business_id) VALUES(?,?)", foreignSpace, foreignBusiness)
	for _, field := range []string{"businessId", "attributes.collaborationBusinessIds"} {
		var input map[string]any
		json.Unmarshal([]byte(bodyFor("issue", lead, module, "跨空间拦截")), &input)
		if field == "businessId" {
			input["businessId"] = foreignBusiness
		} else {
			input["attributes"].(map[string]any)["collaborationBusinessIds"] = []string{foreignBusiness}
		}
		body, _ := json.Marshal(input)
		w := call(CreateFeedbackHandler(service), "POST", string(body), uuid.NewString(), actor, "")
		var response struct {
			Data struct{ FieldErrors map[string]string }
		}
		json.Unmarshal(w.Body.Bytes(), &response)
		if w.Code != 400 || !strings.Contains(response.Data.FieldErrors[field], "当前空间") {
			t.Fatalf("cross-space validation must identify the field in Chinese: %d %s", w.Code, w.Body.String())
		}
	}
	exec(`CREATE FUNCTION fail_resource_feedback_receipt() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.resource_type='FEEDBACK' AND NEW.action_type='create' THEN RAISE EXCEPTION 'test receipt failure'; END IF; RETURN NEW; END $$;CREATE TRIGGER fail_resource_feedback_receipt BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION fail_resource_feedback_receipt()`)
	defer gdb.Exec(`DROP TRIGGER IF EXISTS fail_resource_feedback_receipt ON audit_logs; DROP FUNCTION IF EXISTS fail_resource_feedback_receipt()`)
	before := map[string]int64{}
	for _, table := range []string{"feedback_tickets", "feedback_participants", "activity_outbox"} {
		var beforeCount int64
		gdb.Table(table).Count(&beforeCount)
		before[table] = beforeCount
	}
	w := call(CreateFeedbackHandler(service), "POST", bodyFor("suggestion", lead, module, "事务回滚"), uuid.NewString(), actor, "")
	if w.Code != 500 {
		t.Fatal("receipt failure", w.Code, w.Body.String())
	}
	for table, n := range before {
		var after int64
		gdb.Table(table).Count(&after)
		if after != n {
			t.Fatal("non-atomic creation", table, n, after)
		}
	}
}
