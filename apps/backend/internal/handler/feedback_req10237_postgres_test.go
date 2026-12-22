package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func req10237FeedbackDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("REQ10237_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated req10237_feedback_test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err = db.Raw("SELECT current_database()").Scan(&name).Error; err != nil || name != "req10237_feedback_test" {
		t.Fatal("refusing non-test database", name, err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	fixture := `DROP SCHEMA public CASCADE; CREATE SCHEMA public;
CREATE TABLE users(id UUID PRIMARY KEY,username TEXT,user_key TEXT,status TEXT DEFAULT 'ACTIVE',avatar_url TEXT,deleted_at TIMESTAMPTZ);
CREATE TABLE spaces(id UUID PRIMARY KEY,status TEXT DEFAULT 'ACTIVE',deleted_at TIMESTAMPTZ);
CREATE TABLE business(id UUID PRIMARY KEY,name TEXT,parent_id UUID,status TEXT DEFAULT 'ACTIVE',deleted_at TIMESTAMPTZ);
CREATE TABLE space_business(id UUID PRIMARY KEY DEFAULT gen_random_uuid(),space_id UUID,business_id UUID,deleted_at TIMESTAMPTZ);
CREATE TABLE projects(id UUID PRIMARY KEY,space_id UUID,deleted_at TIMESTAMPTZ);
CREATE TABLE requirements(id UUID PRIMARY KEY,requirement_no TEXT,title TEXT,status TEXT,project_id UUID,updated_at TIMESTAMPTZ DEFAULT now(),deleted_at TIMESTAMPTZ);
CREATE TABLE bugs(id UUID PRIMARY KEY,bug_no TEXT,title TEXT,status TEXT,space_id UUID,requirement_id UUID,updated_at TIMESTAMPTZ DEFAULT now(),deleted_at TIMESTAMPTZ);
CREATE TABLE storage_objects(id UUID PRIMARY KEY,provider TEXT NOT NULL DEFAULT 's3',bucket TEXT NOT NULL DEFAULT 'test',object_key TEXT NOT NULL DEFAULT '',region TEXT,content_type TEXT,size_bytes BIGINT,checksum TEXT,status TEXT NOT NULL DEFAULT 'DRAFT',created_at TIMESTAMPTZ NOT NULL DEFAULT now(),updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),created_by TEXT,updated_by TEXT,deleted_at TIMESTAMPTZ,extra JSONB NOT NULL DEFAULT '{}');
CREATE TABLE attachments(id UUID PRIMARY KEY,entity_type TEXT NOT NULL,entity_id UUID NOT NULL,file_url TEXT NOT NULL,file_name TEXT NOT NULL,created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE audit_logs(id UUID PRIMARY KEY DEFAULT gen_random_uuid(),resource_type TEXT,resource_id UUID,actor_id UUID,actor_name TEXT,action_type TEXT,prev_state JSONB NOT NULL DEFAULT '{}',context JSONB NOT NULL DEFAULT '{}',created_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE business_modules(id UUID PRIMARY KEY,space_id UUID,business_id UUID,name TEXT,status TEXT,deleted_at TIMESTAMPTZ);
CREATE TABLE resource_pool_profiles(user_id UUID PRIMARY KEY,in_sync_scope BOOLEAN,employment_status TEXT);
CREATE TABLE resource_pool_businesses(user_id UUID,space_id UUID,business_id UUID);
CREATE TABLE resource_pool_profile_modules(user_id UUID,module_id UUID,position INT);
CREATE TABLE resource_pool_business_owners(user_id UUID,business_id UUID);
CREATE TABLE roles(id UUID PRIMARY KEY,role_key TEXT,status TEXT,deleted_at TIMESTAMPTZ);
CREATE TABLE user_roles(id UUID PRIMARY KEY,user_id UUID,role_id UUID,created_at TIMESTAMPTZ,deleted_at TIMESTAMPTZ);`
	if err = db.Exec(fixture).Error; err != nil {
		t.Fatal(err)
	}
	feedbackCreationModelFixture(t, sqlDB, "bugs", model.Bugs{})
	for _, file := range []string{"add_feedback_center.sql", "add_feedback_progression.sql", "add_activity_outbox.sql", "20261109_feedback_optimizations.sql", "20261109_feedback_optimizations.sql"} {
		raw, e := os.ReadFile("../../sql/migrations/" + file)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(raw)).Error; e != nil {
			t.Fatal(file, e)
		}
	}
	return db
}

type req10237FeedbackFixture struct {
	db                     *gorm.DB
	service                *svc.ServiceContext
	actor, space, business string
	authorizedBusinesses   []string
}

func req10237Feedback(t *testing.T) req10237FeedbackFixture {
	db := req10237FeedbackDB(t)
	f := req10237FeedbackFixture{db: db, actor: uuid.NewString(), space: uuid.NewString(), business: uuid.NewString()}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO users(id,username,user_key) VALUES(?,'创建人','creator-test'),(?,'Kina-TS-RDJ','check-test')", []any{f.actor, uuid.NewString()}},
		{"INSERT INTO spaces(id) VALUES(?)", []any{f.space}},
		{"INSERT INTO business(id,name) VALUES(?,'交易')", []any{f.business}},
		{"INSERT INTO space_business(space_id,business_id) VALUES(?,?)", []any{f.space, f.business}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.service = &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	chatID := os.Getenv("REQ10237_TEST_CHAT_ID")
	if chatID == "" {
		chatID = "oc_test"
	}
	f.service.Config.LarkNotify.FeedbackChatGroups = map[string]string{"cex": chatID, "web3": chatID, "regional": chatID}
	f.service.Config.LarkNotify.BoardBaseURL = "https://gate-codriver-test.gatexsecurity.com"
	return f
}
func (f req10237FeedbackFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if err := f.db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}
func (f req10237FeedbackFixture) call(t *testing.T, method, id, suffix, body, key string, admin bool) *httptest.ResponseRecorder {
	t.Helper()
	path := "/api/feedbacks"
	if id != "" {
		path += "/" + id
	}
	path += suffix
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Idempotency-Key", key)
	r = pathvar.WithVars(r, map[string]string{"id": id})
	ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, f.actor)
	permissions := map[string]any{"authorized_space_ids": []string{f.space}}
	if f.authorizedBusinesses != nil {
		permissions["authorized_business_ids"] = f.authorizedBusinesses
	}
	if admin {
		permissions["managed_space_ids"] = []string{f.space}
	}
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permissions)
	ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
	w := httptest.NewRecorder()
	switch {
	case method == http.MethodPost && id == "":
		CreateFeedbackHandler(f.service)(w, r.WithContext(ctx))
	case suffix == "/actions":
		ExecuteFeedbackActionHandler(f.service)(w, r.WithContext(ctx))
	case method == http.MethodPost && suffix == "/links":
		ChangeFeedbackLinkHandler(f.service)(w, r.WithContext(ctx))
	case method == http.MethodPatch:
		SaveFeedbackDraftHandler(f.service)(w, r.WithContext(ctx))
	case method == http.MethodDelete:
		DeleteFeedbackHandler(f.service)(w, r.WithContext(ctx))
	default:
		GetFeedbackDetailHandler(f.service)(w, r.WithContext(ctx))
	}
	return w
}
func req10237Data(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP %d want %d: %s", w.Code, status, w.Body.String())
	}
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}
func (f req10237FeedbackFixture) create(t *testing.T, kind string, participants ...logic.FeedbackParticipantInput) map[string]any {
	extraFields := ""
	if kind == "suggestion" {
		extraFields = `,"feedbackSource":"客户"`
	}
	if len(participants) > 0 {
		encoded, err := json.Marshal(participants)
		if err != nil {
			t.Fatal(err)
		}
		extraFields += `,"participants":` + string(encoded)
	}
	body := fmt.Sprintf(`{"spaceId":%q,"feedbackType":%q,"title":"创建时标题","description":"<p>描述</p>","businessId":%q,"attributes":{"site":["主站CEX"],"clientTypes":["FE"],"tagIds":["其他"]},"userInfo":{}%s}`, f.space, kind, f.business, extraFields)
	key := uuid.NewString()
	result := req10237Data(t, f.call(t, "POST", "", "", body, key, false), 201)
	second := req10237Data(t, f.call(t, "POST", "", "", body, key, false), 201)
	if result["operationId"] != second["operationId"] {
		t.Fatal("creation replay changed receipt")
	}
	return result["detail"].(map[string]any)
}

func TestREQ10237PostgresCreationSnapshotAndAtomicity(t *testing.T) {
	f := req10237Feedback(t)
	reviewer, watcher := uuid.NewString(), uuid.NewString()
	f.exec(t, "INSERT INTO users(id,username,user_key) VALUES(?,'评估人','pd-test'),(?,'关注人','watcher-test')", reviewer, watcher)
	detail := f.create(t, "suggestion",
		logic.FeedbackParticipantInput{RoleCode: "PD", UserID: reviewer},
		logic.FeedbackParticipantInput{RoleCode: "WATCHER", UserID: watcher},
	)
	id := detail["id"].(string)
	if detail["feedbackSource"] != "客户" || len(detail["collaborationGroups"].([]any)) != 1 {
		t.Fatal(detail)
	}
	if detail["collaborationGroups"].([]any)[0].(map[string]any)["chatId"] != f.service.Config.LarkNotify.FeedbackChatGroups["cex"] {
		t.Fatal("test configuration was not used", detail)
	}
	var bindings, intents int64
	f.db.Table("feedback_chat_bindings").Where("feedback_id=?", id).Count(&bindings)
	f.db.Table("activity_outbox").Where("event_payload->>'objectId'=? AND event_payload->>'actionType'='create'", id).Count(&intents)
	if bindings != 1 || intents != 1 {
		t.Fatal(bindings, intents)
	}
	patch := `{"expectedVersion":1,"title":"修改后的标题"}`
	updated := req10237Data(t, f.call(t, "PATCH", id, "", patch, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if !strings.Contains(fmt.Sprint(updated["collaborationGroups"]), "RDJ支持") {
		t.Fatal("edit rebound creation snapshot", updated)
	}
	var payload string
	if err := f.db.Raw("SELECT event_payload::text FROM activity_outbox WHERE event_payload->>'objectId'=? AND event_payload->>'actionType'='create'", id).Scan(&payload).Error; err != nil {
		t.Fatal(err)
	}
	var intent logic.CreateActivityEventCommand
	if err := json.Unmarshal([]byte(payload), &intent); err != nil {
		t.Fatal(err)
	}
	if intent.FeedbackNotification == nil || intent.FeedbackNotification.CreationCard == nil {
		t.Fatal("creation card snapshot missing", payload)
	}
	wantCard := larknotify.FeedbackCreationCard{
		Title: "创建时标题", FeedbackNo: detail["feedbackNo"].(string), SiteLabel: "主站CEX",
		StatusLabel: "待受理", TypeLabel: "建议", BusinessName: "交易", ClientTypes: "FE", Tags: "其他",
		TSNames: "创建人", ReviewerNames: "评估人", TSCheckNames: "Kina-TS-RDJ", WatcherNames: "关注人",
		Assignees: map[string][]larknotify.FeedbackCardAssignee{
			"TS":      {{Name: "创建人", LarkUserID: "creator-test"}},
			"PD":      {{Name: "评估人", LarkUserID: "pd-test"}},
			"TSCHECK": {{Name: "Kina-TS-RDJ", LarkUserID: "check-test"}},
			"WATCHER": {{Name: "关注人", LarkUserID: "watcher-test"}},
		},
		DetailURL: f.service.Config.LarkNotify.BoardBaseURL + "/project-space/feedbacks/" + id + "?spaceId=" + f.space,
	}
	if card := *intent.FeedbackNotification.CreationCard; !reflect.DeepEqual(card, wantCard) {
		t.Fatalf("creation snapshot = %+v, want %+v", card, wantCard)
	}
	if err := f.db.Exec(`CREATE FUNCTION reject_feedback_binding() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'binding rejected'; END $$; CREATE TRIGGER reject_feedback_binding BEFORE INSERT ON feedback_chat_bindings FOR EACH ROW EXECUTE FUNCTION reject_feedback_binding();`).Error; err != nil {
		t.Fatal(err)
	}
	var before, after int64
	f.db.Table("feedback_tickets").Count(&before)
	body := fmt.Sprintf(`{"spaceId":%q,"feedbackType":"issue","title":"回滚创建","description":"描述","businessId":%q,"attributes":{"site":["主站CEX"],"clientTypes":["FE"],"tagIds":["其他"]}}`, f.space, f.business)
	if w := f.call(t, "POST", "", "", body, uuid.NewString(), false); w.Code != 500 {
		t.Fatal(w.Code, w.Body.String())
	}
	f.db.Table("feedback_tickets").Count(&after)
	if before != after {
		t.Fatal("failed binding left a ticket")
	}
}

func TestREQ10237PostgresSiteSelectionAndLock(t *testing.T) {
	f := req10237Feedback(t)
	f.service.Config.LarkNotify.FeedbackChatGroups = map[string]string{"cex": "oc_cex", "web3": "oc_web3", "regional": "oc_regional"}
	createBody := func(sites string) string {
		return fmt.Sprintf(`{"spaceId":%q,"feedbackType":"issue","title":"所属站点校验","description":"描述","businessId":%q,"attributes":{"site":%s,"clientTypes":["FE"],"tagIds":["其他"]}}`, f.space, f.business, sites)
	}
	badSite := func(t *testing.T, w *httptest.ResponseRecorder, want string) {
		t.Helper()
		data := req10237Data(t, w, 400)
		fields, _ := data["fieldErrors"].(map[string]any)
		if fields["attributes.site"] != want {
			t.Fatalf("site error = %v, want %q", fields, want)
		}
	}
	for _, sites := range []string{`["主站CEX","主站DEX（Web3）"]`, `["主站DEX（Web3）","日本站"]`, `["主站","全局"]`} {
		t.Run(sites, func(t *testing.T) {
			badSite(t, f.call(t, "POST", "", "", createBody(sites), uuid.NewString(), false), "所属站点只能选择一个一级分类")
		})
	}
	var count int64
	if err := f.db.Table("feedback_tickets").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("invalid creation left a ticket: %d, %v", count, err)
	}
	created := req10237Data(t, f.call(t, "POST", "", "", createBody(`["日本站","欧洲站"]`), uuid.NewString(), false), 201)["detail"].(map[string]any)
	id := created["id"].(string)
	groups := created["collaborationGroups"].([]any)
	if len(groups) != 1 || groups[0].(map[string]any)["chatId"] != "oc_regional" {
		t.Fatal("branch sites did not bind one regional group", groups)
	}
	patch := func(sites string) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"expectedVersion":1,"attributes":{"site":%s,"clientTypes":["iOS"],"tagIds":["其他"]}}`, sites)
		return f.call(t, "PATCH", id, "", body, uuid.NewString(), false)
	}
	badSite(t, patch(`["主站CEX"]`), "反馈单创建后不可修改所属站点")
	badSite(t, patch(`["日本站"]`), "反馈单创建后不可修改所属站点")
	updated := req10237Data(t, patch(`["日本站","欧洲站"]`), 200)["detail"].(map[string]any)
	attrs := updated["attributes"].(map[string]any)
	if updated["version"] != float64(2) || !reflect.DeepEqual(attrs["site"], []any{"日本站", "欧洲站"}) || !reflect.DeepEqual(attrs["clientTypes"], []any{"iOS"}) || !reflect.DeepEqual(updated["collaborationGroups"], groups) {
		t.Fatal("unrelated attribute edit did not preserve site and binding", updated)
	}
	// Mixed categories on old rows are read-only, but are not revalidated when other attributes change.
	legacySites := `["主站","日本站"]`
	f.exec(t, `UPDATE feedback_tickets SET attributes=jsonb_set(attributes,'{site}',?::jsonb) WHERE id=?`, legacySites, id)
	body := fmt.Sprintf(`{"expectedVersion":2,"attributes":{"site":%s,"clientTypes":["FE"],"tagIds":["其他"]}}`, legacySites)
	legacy := req10237Data(t, f.call(t, "PATCH", id, "", body, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if !reflect.DeepEqual(legacy["attributes"].(map[string]any)["site"], []any{"主站", "日本站"}) {
		t.Fatal("existing site values were rewritten", legacy)
	}
}

func TestREQ10237PostgresLifecycleAndDeleteReplay(t *testing.T) {
	creator := req10237Feedback(t)
	f, nonparticipant := creator, creator
	f.actor, nonparticipant.actor = uuid.NewString(), uuid.NewString()
	f.exec(t, `INSERT INTO users(id,username) VALUES(?,'关注人'),(?,'非参与人')`, f.actor, nonparticipant.actor)
	detail := creator.create(t, "issue", logic.FeedbackParticipantInput{RoleCode: "WATCHER", UserID: f.actor})
	id := detail["id"].(string)
	canAct := func(detail map[string]any, action string) bool {
		for _, allowed := range detail["allowedActions"].([]any) {
			if allowed.(map[string]any)["code"] == action {
				return true
			}
		}
		return false
	}
	visible := req10237Data(t, f.call(t, "GET", id, "", "", uuid.NewString(), false), 200)
	if visible["permissions"].(map[string]any)["delete"] != true || !canAct(visible, "terminate") || canAct(visible, "restart") || canAct(visible, "rollback_node") {
		t.Fatal("watcher detail exposes the wrong lifecycle controls", visible)
	}
	f.exec(t, "UPDATE feedback_tickets SET created_at=now()-interval '2 hours' WHERE id=?", id)
	terminated := req10237Data(t, f.call(t, "POST", id, "/actions", `{"action":"terminate","expectedVersion":1}`, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if terminated["isTerminated"] != true || terminated["handlingRunning"] != false || terminated["stage"] != "pending_acceptance" || !canAct(terminated, "restart") || canAct(terminated, "terminate") {
		t.Fatal(terminated)
	}
	if w := creator.call(t, "PATCH", id, "", `{"expectedVersion":2,"title":"不应保存"}`, uuid.NewString(), false); w.Code != 403 {
		t.Fatal("terminated write", w.Code)
	}
	f.exec(t, "UPDATE feedback_tickets SET created_at=now()-interval '7 hours',terminated_at=now()-interval '5 hours' WHERE id=?", id)
	key := uuid.NewString()
	body := `{"action":"restart","expectedVersion":2}`
	restarted := req10237Data(t, f.call(t, "POST", id, "/actions", body, key, false), 200)
	replayed := req10237Data(t, f.call(t, "POST", id, "/actions", body, key, false), 200)
	if restarted["operationId"] != replayed["operationId"] {
		t.Fatal("restart replay changed operation")
	}
	var row repo.FeedbackTicketRecord
	f.db.Where("id=?", id).Take(&row)
	if row.TerminatedAt != nil || row.TerminatedDurationMS < 17999000 || row.TerminatedDurationMS > 18001000 {
		t.Fatal(row)
	}
	if w := f.call(t, "POST", id, "/actions", `{"action":"terminate","expectedVersion":1}`, uuid.NewString(), false); w.Code != 409 {
		t.Fatal("stale version", w.Code)
	}
	if w := nonparticipant.call(t, "DELETE", id, "", `{"expectedVersion":3}`, uuid.NewString(), false); w.Code != 403 {
		t.Fatal("nonparticipant can delete feedback", w.Code)
	}
	delivery := repo.FeedbackNotificationDeliveryRepository{DB: f.db}
	claimed, err := delivery.Claim(context.Background(), 1, time.Now())
	if err != nil || len(claimed) != 1 || claimed[0].Delivery.FirstAttemptAt == 0 {
		t.Fatal("creation notification was not durably claimed", claimed, err)
	}
	key = uuid.NewString()
	body = `{"expectedVersion":3}`
	deleted := req10237Data(t, f.call(t, "DELETE", id, "", body, key, false), 200)
	again := req10237Data(t, f.call(t, "DELETE", id, "", body, key, false), 200)
	if deleted["deleted"] != true || deleted["operationId"] != again["operationId"] {
		t.Fatal(deleted, again)
	}
	if w := f.call(t, "GET", id, "", "", uuid.NewString(), true); w.Code != 403 {
		t.Fatal("deleted feedback remains readable", w.Code)
	}
	f.exec(t, "UPDATE feedback_participants SET deleted_at=now() WHERE feedback_id=? AND user_id=?", id, f.actor)
	if w := f.call(t, "DELETE", id, "", body, key, false); w.Code != 403 {
		t.Fatal("removed participant can replay delete", w.Code)
	}
	var active int64
	f.db.Table("feedback_tickets").Where("id=? AND deleted_at IS NULL", id).Count(&active)
	if active != 0 {
		t.Fatal("soft delete missing")
	}
	if err := delivery.Receipt(context.Background(), claimed[0].ID, claimed[0].Delivery.ClaimID, "chat:test", "late-message"); !errors.Is(err, repo.ErrFeedbackNotificationLeaseLost) {
		t.Fatal("late worker receipt survived deletion", err)
	}
	if err := delivery.Finish(context.Background(), claimed[0], "pending", time.Now(), "late retry"); !errors.Is(err, repo.ErrFeedbackNotificationLeaseLost) {
		t.Fatal("late worker reactivated deleted notification", err)
	}
	remaining, err := delivery.Claim(context.Background(), 10, time.Now())
	if err != nil || len(remaining) != 0 {
		t.Fatal("deleted notifications remained eligible", remaining, err)
	}
}

func TestREQ10237PostgresLifecycleActivityPerOperation(t *testing.T) {
	f := req10237Feedback(t)
	detail := f.create(t, "issue",
		logic.FeedbackParticipantInput{RoleCode: "QC", UserID: f.actor},
		logic.FeedbackParticipantInput{RoleCode: "TSCheck", UserID: f.actor},
	)
	id := detail["id"].(string)
	type transition struct {
		action, before, after string
	}
	want := map[string]transition{}
	act := func(action, fields, nextStage string, assertOutbox bool) {
		t.Helper()
		version := int(detail["version"].(float64))
		before := detail["stage"].(string)
		body := fmt.Sprintf(`{"action":%q,"expectedVersion":%d%s}`, action, version, fields)
		key := uuid.NewString()
		result := req10237Data(t, f.call(t, "POST", id, "/actions", body, key, false), 200)
		detail = result["detail"].(map[string]any)
		if detail["stage"] != nextStage {
			t.Fatalf("%s stage=%v want %s", action, detail["stage"], nextStage)
		}
		if assertOutbox {
			operation := result["operationId"].(string)
			if _, exists := want[operation]; operation == "" || exists {
				t.Fatalf("%s returned a missing or reused operation ID: %q", action, operation)
			}
			want[operation] = transition{action, before, nextStage}
			replay := req10237Data(t, f.call(t, "POST", id, "/actions", body, key, false), 200)
			if replay["operationId"] != operation {
				t.Fatalf("%s replay changed operation ID: %v", action, replay["operationId"])
			}
		}
	}
	for i := 0; i < 2; i++ {
		act("accept", "", "processing", false)
		act("rollback_node", "", "pending_acceptance", true)
	}
	act("accept", "", "processing", false)
	act("submit_issue_evaluation", `,"fields":{"issueEvaluation":{"engineeringConclusion":"非 Bug","comment":"本地验证"}}`, "pending_confirmation", false)
	confirmFields := `,"fields":{"confirmation":{"completed":true,"comment":"本地验证"}}`
	act("confirm_pass", confirmFields, "pending_review", false)
	act("rollback_node", "", "pending_confirmation", true)
	act("confirm_pass", confirmFields, "pending_review", false)
	act("return_confirmation", "", "pending_confirmation", true)
	act("terminate", "", "pending_confirmation", true)

	var rows []string
	if err := f.db.Raw(`SELECT event_payload::text FROM activity_outbox WHERE event_payload->>'objectId'=?
        AND event_payload->>'actionType' IN ('rollback_node','return_confirmation','terminate')`, id).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, row := range rows {
		var event logic.CreateActivityEventCommand
		if err := json.Unmarshal([]byte(row), &event); err != nil {
			t.Fatal(err)
		}
		expected, found := want[event.OperationID]
		if !found || event.EventType != "feedback_"+expected.action || event.Actor.UserID != f.actor || event.Detail == nil || event.Detail.DetailTarget["sourceEventId"] != event.OperationID {
			t.Fatalf("unexpected or duplicate lifecycle activity: %s", row)
		}
		if event.DedupeKey == "" || keys[event.DedupeKey] {
			t.Fatalf("non-unique lifecycle dedupe key: %q", event.DedupeKey)
		}
		keys[event.DedupeKey] = true
		field, oldValue, newValue := "stage", any(expected.before), any(expected.after)
		if expected.action == "terminate" {
			field, oldValue, newValue = "isTerminated", false, true
		}
		matched := false
		for _, change := range event.Detail.Changes {
			matched = matched || change.Field == field && change.OldValue == oldValue && change.NewValue == newValue
		}
		if !matched {
			t.Fatalf("%s has no %s change from %v to %v: %s", expected.action, field, oldValue, newValue, row)
		}
		delete(want, event.OperationID)
	}
	if len(want) != 0 {
		t.Fatalf("missing lifecycle events: %+v", want)
	}
}

func TestREQ10237PostgresTimelineRecoversEveryManualTransitionAcrossPages(t *testing.T) {
	f := req10237Feedback(t)
	detail := f.create(t, "suggestion",
		logic.FeedbackParticipantInput{RoleCode: "PD", UserID: f.actor},
		logic.FeedbackParticipantInput{RoleCode: "TSCheck", UserID: f.actor},
	)
	id := detail["id"].(string)
	// Force a shared cursor millisecond. The stage versions must still distinguish and order the operations.
	f.exec(t, `CREATE FUNCTION fixture_transition_time() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.action_type <> 'create' THEN
			NEW.created_at = '2026-11-13 07:07:14.103+00';
		END IF; RETURN NEW; END $$;
		CREATE TRIGGER fixture_transition_time BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION fixture_transition_time()`)
	type transition struct{ action, fields, before, after, summary string }
	accept := transition{"accept", "", "pending_acceptance", "processing", "将状态从「待受理」调整为「受理中」"}
	rollback := transition{"rollback_node", "", "processing", "pending_acceptance", "从「受理中」回滚到「待受理」"}
	submit := transition{"submit_processing", `,"fields":{"suggestionEvaluation":{"conclusion":"无法判断","reply":"测试回复"}}`, "processing", "pending_confirmation", "将状态从「受理中」调整为「确认中」"}
	confirm := transition{"confirm_pass", `,"fields":{"confirmation":{"completed":true}}`, "pending_confirmation", "pending_review", "将状态从「确认中」调整为「审核中」"}
	committed := []transition{
		accept, rollback, accept, rollback, accept, submit,
		{"return_processing", `,"fields":{"confirmation":{"completed":false,"comment":"测试退回"}}`, "pending_confirmation", "processing", "从「确认中」退回到「受理中」"},
		submit, confirm,
		{"return_confirmation", "", "pending_review", "pending_confirmation", "从「审核中」退回到「确认中」"},
		confirm,
		{"close", `,"fields":{"review":{"timeliness":"检查通过","accuracy":"检查通过","resolutionRate":"检查通过"}}`, "pending_review", "closed", "将状态从「审核中」调整为「已关闭」"},
	}
	operationIDs := make([]string, len(committed))
	for i, expected := range committed {
		body := fmt.Sprintf(`{"action":%q,"expectedVersion":%d%s}`, expected.action, int(detail["version"].(float64)), expected.fields)
		key := uuid.NewString()
		result := req10237Data(t, f.call(t, http.MethodPost, id, "/actions", body, key, false), http.StatusOK)
		replay := req10237Data(t, f.call(t, http.MethodPost, id, "/actions", body, key, false), http.StatusOK)
		detail = result["detail"].(map[string]any)
		operationIDs[i] = result["operationId"].(string)
		if detail["stage"] != expected.after || operationIDs[i] == "" || replay["operationId"] != operationIDs[i] {
			t.Fatalf("wrong committed transition or replay for %s: %+v / %+v", expected.action, result, replay)
		}
	}
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("no_projection", func(mt *mtest.T) {
		f.service.MongoDB = mt.DB
		cursor := ""
		for i := len(committed) - 1; i >= 0; i-- {
			expected := committed[i]
			collection := mt.DB.Name() + ".activity_events"
			mt.AddMockResponses(mtest.CreateCursorResponse(0, collection, mtest.FirstBatch), mtest.CreateCursorResponse(0, collection, mtest.FirstBatch))
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, f.actor)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{f.space}})
			request := httptest.NewRequest(http.MethodGet, "/api/activity/timeline?objectType=feedback&objectId="+id+"&itemTypes=system_event&pageSize=1&cursor="+cursor, nil).WithContext(ctx)
			w := httptest.NewRecorder()
			ListActivityTimelineHandler(f.service)(w, request)
			result := req10237Data(t, w, http.StatusOK)
			items := result["items"].([]any)
			if len(items) != 1 {
				mt.Fatalf("want one transition per page: %s", w.Body.String())
			}
			item := items[0].(map[string]any)
			changes := item["detail"].(map[string]any)["changes"].([]any)
			if len(changes) != 1 {
				mt.Fatalf("expected only the stage change: %s", w.Body.String())
			}
			change := changes[0].(map[string]any)
			if item["eventType"] != "feedback_"+expected.action || item["summary"] != expected.summary ||
				item["detailTarget"].(map[string]any)["sourceEventId"] != operationIDs[i] ||
				item["actor"].(map[string]any)["id"] != f.actor || change["field"] != "stage" || change["oldValue"] != expected.before || change["newValue"] != expected.after {
				mt.Fatalf("wrong transition at page %d; want %+v: %s", len(committed)-i, expected, w.Body.String())
			}
			cursor, _ = result["nextCursor"].(string)
			if (cursor != "") != (i > 0) {
				mt.Fatalf("wrong next cursor on page %d", len(committed)-i)
			}
		}
	})
}

func TestFeedbackLinkPostgresBugSpaceAndVisibility(t *testing.T) {
	f := req10237Feedback(t)
	f.authorizedBusinesses = []string{f.business}
	foreign, otherBusiness, revokedBusiness := uuid.NewString(), uuid.NewString(), uuid.NewString()
	unreadableBusiness := uuid.NewString()
	f.exec(t, "INSERT INTO spaces(id) VALUES(?)", foreign)
	f.exec(t, "INSERT INTO business(id,name) VALUES(?,'其他'),(?,'已解绑')", otherBusiness, revokedBusiness)
	f.exec(t, "INSERT INTO space_business(space_id,business_id) VALUES(?,?),(?,?)", foreign, f.business, foreign, otherBusiness)
	f.exec(t, "INSERT INTO space_business(space_id,business_id,deleted_at) VALUES(?,?,now())", f.space, revokedBusiness)
	f.exec(t, "INSERT INTO business(id,name) VALUES(?,'未授权')", unreadableBusiness)
	f.exec(t, "INSERT INTO space_business(space_id,business_id) VALUES(?,?)", f.space, unreadableBusiness)
	f.exec(t, "CREATE TABLE work_items(id UUID PRIMARY KEY, requirement_id TEXT, assignee_user_id UUID, deleted_at TIMESTAMPTZ)")
	f.exec(t, "CREATE TABLE bug_work_items(bug_id UUID, work_item_id UUID)")
	f.exec(t, "CREATE TABLE bug_business(bug_id UUID, business_id UUID)")
	f.exec(t, "CREATE TABLE requirement_business(requirement_id UUID, business_id UUID)")
	f.exec(t, "ALTER TABLE requirements ADD COLUMN business_id UUID, ADD COLUMN lead_business_id UUID")
	f.exec(t, "CREATE TABLE requirement_participants(requirement_id UUID, user_id UUID, deleted_at TIMESTAMPTZ)")
	f.exec(t, "CREATE TABLE requirement_nodes(id UUID PRIMARY KEY, requirement_id UUID, deleted_at TIMESTAMPTZ)")
	f.exec(t, "CREATE TABLE requirement_node_members(requirement_node_id UUID, user_id UUID, deleted_at TIMESTAMPTZ)")
	f.exec(t, "ALTER TABLE bugs ALTER COLUMN watchers TYPE jsonb USING watchers::jsonb")
	sqlDB, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	feedbackCreationModelFixture(t, sqlDB, "users", model.Users{})
	feedbackCreationModelFixture(t, sqlDB, "parent_business_info", model.ParentBusinessInfo{})
	feedbackCreationModelFixture(t, sqlDB, "requirements", model.Requirements{})
	feedbackCreationModelFixture(t, sqlDB, "projects", model.Projects{})
	feedbackCreationModelFixture(t, sqlDB, "work_items", model.WorkItems{})
	// The ordinary requirement projection loads lifecycle status and schedules.
	f.exec(t, `ALTER TABLE requirements ALTER COLUMN extra DROP DEFAULT, ALTER COLUMN extra TYPE jsonb USING NULLIF(extra,'')::jsonb, ALTER COLUMN extra SET DEFAULT '{}';
		ALTER TABLE work_items ALTER COLUMN extra DROP DEFAULT, ALTER COLUMN extra TYPE jsonb USING COALESCE(NULLIF(extra,''),'{}')::jsonb, ALTER COLUMN extra SET DEFAULT '{}';
		ALTER TABLE requirement_nodes ADD COLUMN requirement_phase_id uuid, ADD COLUMN role_id uuid, ADD COLUMN default_task_rules jsonb;
		ALTER TABLE requirement_participants ADD COLUMN role_id uuid;
		CREATE TABLE requirement_template_phases(id uuid,template_id text,phase_code text,deleted_at timestamptz);
		CREATE TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz)`)
	feedbackCreationModelFixture(t, sqlDB, "requirement_participants", model.RequirementParticipants{})
	feedbackCreationModelFixture(t, sqlDB, "requirement_phases", model.RequirementPhases{})
	feedbackCreationModelFixture(t, sqlDB, "requirement_nodes", model.RequirementNodes{})
	candidateService := &svc.ServiceContext{DefaultDB: f.db, FeedbackRepo: f.service.FeedbackRepo, ProjectRepo: &fakeProjectRepository{}, ModelStores: svc.NewModelStores(sqladapter.ModelConnFromDB(sqlDB), f.db)}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, f.actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{f.space}, "authorized_business_ids": f.authorizedBusinesses})
	search := func(t *testing.T, caller context.Context, payload map[string]any, status int) logic.QuerySearchResponse {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/query/search", strings.NewReader(string(body))).WithContext(caller)
		w := httptest.NewRecorder()
		SearchQueryHandler(candidateService)(w, req)
		if w.Code != status {
			t.Fatalf("candidate search returned %d, want %d: %s", w.Code, status, w.Body.String())
		}
		var result logic.QuerySearchResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	project, requirement := uuid.NewString(), uuid.NewString()
	f.exec(t, "INSERT INTO projects(id,space_id) VALUES(?,?)", project, f.space)
	f.exec(t, "INSERT INTO requirements(id,project_id,requirement_no,title,status,extra) VALUES(?,?,'REQ-PARENT','关联父需求','ACTIVE','{}')", requirement, project)
	verifyClosedBugAdvances := func(t *testing.T, ticket string) {
		t.Helper()
		req10237Data(t, f.call(t, "POST", ticket, "/actions", `{"action":"accept","expectedVersion":2}`, uuid.NewString(), false), 200)
		evaluation := `{"action":"submit_issue_evaluation","expectedVersion":3,"fields":{"issueEvaluation":{"engineeringConclusion":"确认 Bug","issueType":"代码类问题","comment":"已核实"}}}`
		detail := req10237Data(t, f.call(t, "POST", ticket, "/actions", evaluation, uuid.NewString(), false), 200)["detail"].(map[string]any)
		if detail["stage"] != "pending_confirmation" {
			t.Fatalf("closed linked Bug did not advance the ticket: %v", detail["stage"])
		}
	}

	for i, tc := range []struct {
		name, space, business, parent, owner string
		status                               int
	}{
		{"legacy shared business visible by business permission", "", f.business, "", uuid.NewString(), 200},
		{"legacy business only in another space", "", otherBusiness, "", f.actor, 400},
		{"legacy removed mapping", "", revokedBusiness, "", f.actor, 400},
		{"legacy no business", "", "", "", f.actor, 400},
		{"parent alone does not qualify a new link", "", otherBusiness, requirement, f.actor, 400},
		{"explicit space without business", f.space, "", "", f.actor, 200},
		{"explicit foreign space overrides matching business", foreign, f.business, "", f.actor, 400},
		{"read permission required even with a matching business", "", unreadableBusiness, "", uuid.NewString(), 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := f.create(t, "issue", logic.FeedbackParticipantInput{RoleCode: "QC", UserID: f.actor})["id"].(string)
			bug := uuid.NewString()
			number := fmt.Sprintf("BUG-%d", 100+i)
			f.exec(t, "INSERT INTO bugs(id,bug_no,title,status,space_id,primary_business_id,requirement_id,created_by) VALUES(?,?,'历史问题','closed',NULLIF(?,'')::uuid,?,NULLIF(?,'')::uuid,?)", bug, number, tc.space, tc.business, tc.parent, tc.owner)
			page := search(t, ctx, map[string]any{"entity": "bug", "feedbackId": id, "spaceId": f.space, "filter": logic.QueryFilterNode{Field: "bug_no", Operator: "contains", Value: number}}, 200)
			wantCount := 0
			if tc.status == http.StatusOK {
				wantCount = 1
			}
			if len(page.Items) != wantCount || wantCount == 1 && page.Items[0]["id"] != bug {
				t.Fatalf("candidates = %v, want %d matches for %s", page.Items, wantCount, number)
			}
			body := fmt.Sprintf(`{"targetType":"bug","targetId":%q,"expectedVersion":1}`, bug)
			response := f.call(t, "POST", id, "/links", body, uuid.NewString(), false)
			if response.Code != tc.status {
				t.Fatalf("link returned %d, want %d: %s", response.Code, tc.status, response.Body.String())
			}
			links, err := f.service.FeedbackRepo.Links(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.status != http.StatusOK {
				if len(links) != 0 {
					t.Fatalf("rejected request persisted links: %+v", links)
				}
				return
			}
			if len(links) != 1 || links[0].BugID == nil || *links[0].BugID != bug {
				t.Fatalf("missing saved Bug link: %+v", links)
			}
			var storedSpace string
			if err := f.db.Raw("SELECT COALESCE(space_id::text, '') FROM bugs WHERE id=?", bug).Scan(&storedSpace).Error; err != nil || storedSpace != tc.space {
				t.Fatalf("Bug space after linking = %q, want %q, error = %v", storedSpace, tc.space, err)
			}
			var display string
			if err := f.db.Raw("SELECT context #>> '{changes,0,newDisplay,display}' FROM audit_logs WHERE resource_id=? AND action_type='link'", id).Scan(&display).Error; err != nil || display != number+" 历史问题" {
				t.Fatalf("activity display = %q, error = %v", display, err)
			}
			verifyClosedBugAdvances(t, id)
		})
	}
	t.Run("only linkable results count and occupy pages", func(t *testing.T) {
		ticket := f.create(t, "issue")["id"].(string)
		owner := uuid.NewString()
		// Stable IDs put each denied row before an allowed row in search order.
		var bugs []string
		for i := 0; i < 6; i++ {
			bug := fmt.Sprintf("10000000-0000-4000-8000-%012d", i)
			bugs = append(bugs, bug)
			f.exec(t, "INSERT INTO bugs(id,bug_no,title,status,space_id,primary_business_id,created_by) VALUES(?,?, '同名候选','open',?,?,?)", bug, fmt.Sprintf("BUG-PARITY-%d", i), f.space, unreadableBusiness, owner)
		}
		f.exec(t, "UPDATE bugs SET watchers = jsonb_build_array(?::text) WHERE id=?", f.actor, bugs[0])
		f.exec(t, "UPDATE bugs SET discoverer_id=? WHERE id=?", f.actor, bugs[1])
		f.exec(t, "INSERT INTO bug_business(bug_id,business_id) VALUES(?,?)", bugs[2], f.business)
		workItem := uuid.NewString()
		f.exec(t, "INSERT INTO work_items(id,assignee_user_id) VALUES(?,?)", workItem, f.actor)
		f.exec(t, "INSERT INTO bug_work_items(bug_id,work_item_id) VALUES(?,?)", bugs[3], workItem)
		f.exec(t, "UPDATE bugs SET primary_business_id='' WHERE id=?", bugs[4])
		// The parent requirement is readable through its project space.
		f.exec(t, "UPDATE bugs SET requirement_id=? WHERE id=?", requirement, bugs[5])
		query := map[string]any{"entity": "bug", "spaceId": f.space, "pageSize": 1, "filter": logic.QueryFilterNode{Field: "title", Operator: "contains", Value: "同名候选"}}
		ordinary := search(t, ctx, query, 200)
		if ordinary.Items[0]["id"] != bugs[0] {
			t.Fatal("expected the watcher-only Bug in ordinary search", ordinary.Items)
		}
		query["feedbackId"] = ticket
		for pageIndex, want := range []string{bugs[1], bugs[3], bugs[5]} {
			page := search(t, ctx, query, 200)
			if page.Pagination.Total != 3 || len(page.Items) != 1 || page.Items[0]["id"] != want || page.Pagination.HasMore != (pageIndex < 2) {
				t.Fatalf("page %d = %+v, want only %s from 3 accessible Bugs", pageIndex+1, page, want)
			}
			if _, hasDetails := page.Items[0]["description"]; hasDetails {
				t.Fatal("candidate search returned Bug detail fields")
			}
			query["cursor"] = page.Pagination.NextCursor
		}
		delete(query, "cursor")
		for i, bug := range bugs {
			status := http.StatusOK
			if i%2 == 0 {
				status = http.StatusForbidden
			}
			body := fmt.Sprintf(`{"targetType":"bug","targetId":%q,"expectedVersion":%d}`, bug, 1+i/2)
			req10237Data(t, f.call(t, "POST", ticket, "/links", body, uuid.NewString(), false), status)
		}
		if page := search(t, ctx, query, 200); len(page.Items) != 0 || page.Pagination.Total != 0 {
			t.Fatal("already linked rows still occupy candidate pages", page)
		}
		query["filter"] = logic.QueryFilterNode{Field: "bug_no", Operator: "contains", Value: "BUG-PARITY-0"}
		if page := search(t, ctx, query, 200); len(page.Items) != 0 || page.Pagination.Total != 0 {
			t.Fatal("search by exact number revealed the watcher-only Bug", page)
		}
		delete(query, "filter")
		query["spaceId"] = foreign
		search(t, ctx, query, 400)
		query["spaceId"], query["entity"] = f.space, "requirement"
		search(t, ctx, query, 400)
		query["entity"] = "bug"
		f.exec(t, "UPDATE feedback_tickets SET stage='closed',current_step='closed' WHERE id=?", ticket)
		search(t, ctx, query, 403)
	})
	t.Run("revoked access disappears and blocks a previously offered selection", func(t *testing.T) {
		ticket := f.create(t, "issue")["id"].(string)
		bug := uuid.NewString()
		f.exec(t, "INSERT INTO bugs(id,bug_no,title,status,space_id,primary_business_id,assignee_user_id) VALUES(?,'BUG-REVOKED','权限变更','open',?,?,?)", bug, f.space, unreadableBusiness, f.actor)
		query := map[string]any{"entity": "bug", "feedbackId": ticket, "filter": logic.QueryFilterNode{Field: "bug_no", Operator: "contains", Value: "BUG-REVOKED"}}
		if page := search(t, ctx, query, 200); len(page.Items) != 1 || page.Items[0]["id"] != bug {
			t.Fatal("initial candidate missing", page)
		}
		f.exec(t, "UPDATE bugs SET assignee_user_id=NULL WHERE id=?", bug)
		body := fmt.Sprintf(`{"targetType":"bug","targetId":%q,"expectedVersion":1}`, bug)
		req10237Data(t, f.call(t, "POST", ticket, "/links", body, uuid.NewString(), false), 403)
		if page := search(t, ctx, query, 200); len(page.Items) != 0 || page.Pagination.Total != 0 {
			t.Fatal("revoked candidate still visible", page)
		}
		var count int64
		if err := f.db.Table("feedback_links").Where("feedback_id=?", ticket).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("rejected link persisted: count=%d, error=%v", count, err)
		}
		other := context.WithValue(ctx, ctxkey.UserIDKey, uuid.NewString())
		search(t, other, query, 403)
	})
	t.Run("a Bug with a parent follows the parent's grants", func(t *testing.T) {
		foreignProject := uuid.NewString()
		f.exec(t, "INSERT INTO projects(id,space_id) VALUES(?,?)", foreignProject, foreign)
		for i, tc := range []struct {
			lead, extra string
			status      int
		}{
			{otherBusiness, "{}", 403},
			{f.business, "{}", 200},
			{otherBusiness, fmt.Sprintf(`{"lifecycle":{"members":[{"users":[%q]}]}}`, f.actor), 200},
		} {
			ticket := f.create(t, "issue")["id"].(string)
			parent, bug := uuid.NewString(), uuid.NewString()
			number := fmt.Sprintf("BUG-INHERITED-%d", i)
			f.exec(t, "INSERT INTO requirements(id,project_id,requirement_no,title,status,lead_business_id,extra) VALUES(?,?,'REQ-FOREIGN','跨空间父需求','ACTIVE',?,?)", parent, foreignProject, tc.lead, tc.extra)
			f.exec(t, "INSERT INTO bugs(id,bug_no,title,status,space_id,primary_business_id,requirement_id) VALUES(?,?,'验证继承权限','open',?,?,?)", bug, number, f.space, f.business, parent)
			page := search(t, ctx, map[string]any{"entity": "bug", "feedbackId": ticket, "filter": logic.QueryFilterNode{Field: "bug_no", Operator: "contains", Value: number}}, 200)
			offered := len(page.Items) == 1 && page.Items[0]["id"] == bug
			if offered != (tc.status == 200) {
				t.Fatalf("%s candidate=%v, expected link status=%d", number, offered, tc.status)
			}
			body := fmt.Sprintf(`{"targetType":"bug","targetId":%q,"expectedVersion":1}`, bug)
			req10237Data(t, f.call(t, "POST", ticket, "/links", body, uuid.NewString(), false), tc.status)
		}
	})
	t.Run("previously saved link through parent requirement", func(t *testing.T) {
		id := f.create(t, "issue", logic.FeedbackParticipantInput{RoleCode: "QC", UserID: f.actor})["id"].(string)
		bug := uuid.NewString()
		f.exec(t, "INSERT INTO bugs(id,bug_no,title,status,requirement_id,created_by) VALUES(?,'BUG-OLD','已有父需求关联','closed',?,?)", bug, requirement, f.actor)
		f.exec(t, "INSERT INTO feedback_links(feedback_id,bug_id,source,created_by) VALUES(?,?,'existing',?)", id, bug, f.actor)
		body := fmt.Sprintf(`{"targetType":"bug","targetId":%q,"expectedVersion":1}`, bug)
		req10237Data(t, f.call(t, "POST", id, "/links", body, uuid.NewString(), false), 200)
		verifyClosedBugAdvances(t, id)
	})
	t.Run("suggestion requirement candidates match saving", func(t *testing.T) {
		ticket := f.create(t, "suggestion")["id"].(string)
		query := map[string]any{"entity": "requirement", "feedbackId": ticket, "filter": logic.QueryFilterNode{Field: "title", Operator: "contains", Value: "REQ-PARENT"}}
		page := search(t, ctx, query, 200)
		if len(page.Items) != 1 || page.Items[0]["id"] != requirement || page.Items[0]["requirementNo"] != "REQ-PARENT" || page.Pagination.Total != 1 {
			t.Fatal("missing same-space requirement", page)
		}
		body := fmt.Sprintf(`{"targetType":"requirement","targetId":%q,"expectedVersion":1}`, requirement)
		req10237Data(t, f.call(t, "POST", ticket, "/links", body, uuid.NewString(), false), 200)
		if page := search(t, ctx, query, 200); len(page.Items) != 0 {
			t.Fatal("saved requirement still shown as a new candidate", page)
		}
		otherProject, otherReq := uuid.NewString(), uuid.NewString()
		f.exec(t, "INSERT INTO projects(id,space_id) VALUES(?,?)", otherProject, foreign)
		f.exec(t, "INSERT INTO requirements(id,project_id,requirement_no,title,status,created_by) VALUES(?,?,'REQ-OTHER','其他空间需求','ACTIVE',?)", otherReq, otherProject, f.actor)
		query["filter"] = logic.QueryFilterNode{Field: "title", Operator: "contains", Value: "REQ-OTHER"}
		if page := search(t, ctx, query, 200); len(page.Items) != 0 {
			t.Fatal("out-of-space requirement offered", page)
		}
		body = fmt.Sprintf(`{"targetType":"requirement","targetId":%q,"expectedVersion":2}`, otherReq)
		req10237Data(t, f.call(t, "POST", ticket, "/links", body, uuid.NewString(), false), 400)
	})
}

func TestREQ10237PostgresRollbackRestoresDraftWithoutReopeningBug(t *testing.T) {
	f := req10237Feedback(t)
	id := f.create(t, "issue")["id"].(string)
	submissionID, bugID := uuid.NewString(), uuid.NewString()
	snapshot := `{"data":{"engineeringConclusion":"确认 Bug","issueType":"交互问题","comment":"已提交的 QC 意见"},"attachmentIds":[],"links":[],"participants":[],"handlers":[]}`
	if err := f.db.Exec(`INSERT INTO feedback_node_submissions(id,feedback_id,module_key,action,submitted_by,cycle_no,node_attempt,submitted_version,snapshot,operation_id) VALUES(?,?,'issueEvaluation','submit_issue_evaluation',?,1,1,2,?::jsonb,'prior-submit')`, submissionID, id, f.actor, snapshot).Error; err != nil {
		t.Fatal(err)
	}
	validity := fmt.Sprintf(`{"issueEvaluation":{"submissionId":%q,"submittedVersion":2,"cycleNo":1,"nodeAttempt":1,"valid":true}}`, submissionID)
	if err := f.db.Exec(`UPDATE feedback_tickets SET stage='pending_confirmation',current_step='ts_confirmation',node_attempt=2,node_data='{"confirmation":{"comment":"保留确认草稿"}}',node_result_validity=?::jsonb,processing_generation=3,processing_submitted=true WHERE id=?`, validity, id).Error; err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO bugs(id,bug_no,title,status,space_id,created_by) VALUES(?,'BUG-LOCAL','关联问题','CLOSED',?,?)`, bugID, f.space, f.actor)
	f.exec(t, `INSERT INTO feedback_links(feedback_id,bug_id,source,created_by) VALUES(?,?,'existing',?)`, id, bugID, f.actor)
	nonparticipant := f
	nonparticipant.actor = uuid.NewString()
	f.exec(t, `INSERT INTO users(id,username) VALUES(?,'非参与人')`, nonparticipant.actor)
	if w := nonparticipant.call(t, "POST", id, "/actions", `{"action":"rollback_node","expectedVersion":1}`, uuid.NewString(), false); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	result := req10237Data(t, f.call(t, "POST", id, "/actions", `{"action":"rollback_node","expectedVersion":1}`, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if result["stage"] != "processing" || result["currentStep"] != "issue_evaluation" {
		t.Fatal(result)
	}
	data := result["nodeData"].(map[string]any)
	if data["issueEvaluation"].(map[string]any)["comment"] != "已提交的 QC 意见" {
		t.Fatal(data)
	}
	var row repo.FeedbackTicketRecord
	f.db.Where("id=?", id).Take(&row)
	if !strings.Contains(string(row.NodeData), "保留确认草稿") || row.NodeAttempt != 3 || row.ProcessingGeneration != 4 || row.ProcessingSubmitted || strings.Contains(string(row.NodeResultValidity), `"valid": true`) {
		t.Fatal(row)
	}
	var original, status string
	f.db.Raw("SELECT snapshot::text FROM feedback_node_submissions WHERE id=?", submissionID).Scan(&original)
	f.db.Raw("SELECT status FROM bugs WHERE id=?", bugID).Scan(&status)
	if !strings.Contains(original, "已提交的 QC 意见") || status != "CLOSED" {
		t.Fatal(original, status)
	}
}

func TestREQ10237PostgresHistoricalSourceAndSuspensionCompatibility(t *testing.T) {
	f := req10237Feedback(t)
	id := f.create(t, "suggestion")["id"].(string)
	f.exec(t, "UPDATE feedback_tickets SET feedback_source=NULL WHERE id=?", id)
	detail := req10237Data(t, f.call(t, "PATCH", id, "", `{"expectedVersion":1,"title":"历史单补充标题"}`, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if detail["feedbackSource"] != nil {
		t.Fatal("historical source was defaulted", detail)
	}
	id = f.create(t, "issue")["id"].(string)
	f.exec(t, `UPDATE feedback_tickets SET stage='processing',current_step='issue_evaluation' WHERE id=?`, id)
	f.exec(t, `INSERT INTO feedback_participants(feedback_id,role_code,user_id,created_by) VALUES(?,'QC',?,?)`, id, f.actor, f.actor)
	body := `{"action":"suspend","expectedVersion":1,"fields":{"suspendReason":"等待核查","nextFollowUpAt":"2099-11-10T00:00:00Z","issueEvaluation":{"engineeringConclusion":"非 Bug","comment":"草稿可未填写"}}}`
	suspended := req10237Data(t, f.call(t, "POST", id, "/actions", body, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if suspended["isSuspended"] != true || suspended["stage"] != "processing" {
		t.Fatal(suspended)
	}
	req10237Data(t, f.call(t, "POST", id, "/actions", `{"action":"resume","expectedVersion":2}`, uuid.NewString(), false), 200)
	// Legacy TS suspension rows must still satisfy the migrated constraint and resume.
	if err := f.db.Exec(`UPDATE feedback_tickets SET stage='pending_confirmation',current_step='ts_confirmation',is_suspended=true,suspend_reason='历史挂起' WHERE id=?`, id).Error; err != nil {
		t.Fatal(err)
	}
	resumed := req10237Data(t, f.call(t, "POST", id, "/actions", `{"action":"resume","expectedVersion":3}`, uuid.NewString(), false), 200)["detail"].(map[string]any)
	if resumed["stage"] != "pending_confirmation" || resumed["isSuspended"] != false {
		t.Fatal(resumed)
	}
}
