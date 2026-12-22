package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Expand the migration suite's minimal dependency fixtures to exercise the
// original sqlx Bug/work-item path. Only a named disposable database is allowed.
func feedbackCreationModelFixture(t *testing.T, db *sql.DB, table string, value any) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS user_groups(id UUID PRIMARY KEY,space_id UUID,deleted_at TIMESTAMPTZ);
 CREATE TABLE IF NOT EXISTS user_group_members(id UUID PRIMARY KEY,user_id UUID,user_group_id UUID,deleted_at TIMESTAMPTZ);`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS ` + table + ` (id UUID PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	typ := reflect.TypeOf(value)
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := field.Tag.Get("db")
		if name == "" || name == "id" {
			continue
		}
		column := "TEXT"
		switch field.Type {
		case reflect.TypeOf(time.Time{}):
			column = "TIMESTAMPTZ NOT NULL DEFAULT now()"
		case reflect.TypeOf(sql.NullTime{}):
			column = "TIMESTAMPTZ"
		case reflect.TypeOf(sql.NullInt64{}):
			column = "BIGINT"
		case reflect.TypeOf(sql.NullFloat64{}):
			column = "DOUBLE PRECISION"
		default:
			switch field.Type.Kind() {
			case reflect.String:
				column = "TEXT NOT NULL DEFAULT ''"
			case reflect.Int, reflect.Int64:
				column = "BIGINT NOT NULL DEFAULT 0"
			case reflect.Bool:
				column = "BOOLEAN NOT NULL DEFAULT false"
			}
		}
		if _, err := db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN IF NOT EXISTS "%s" %s`, table, name, column)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFeedbackBugCreatePostgresOriginalCoreAndAtomicAssociation(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	feedbackCreationModelFixture(t, db, "bugs", model.Bugs{})
	feedbackCreationModelFixture(t, db, "work_items", model.WorkItems{})
	feedbackCreationModelFixture(t, db, "users", model.Users{})
	feedbackCreationModelFixture(t, db, "attachments", model.Attachments{})
	if _, err := db.Exec(`ALTER TABLE business ADD COLUMN IF NOT EXISTS space_id UUID, ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'ACTIVE', ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ,
 ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS parent_id UUID, ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS iteration_mode TEXT NOT NULL DEFAULT 'none',
 ADD COLUMN IF NOT EXISTS created_by UUID, ADD COLUMN IF NOT EXISTS updated_by UUID, ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ DEFAULT now(), ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT now();
 CREATE TABLE IF NOT EXISTS space_business(space_id UUID,business_id UUID,deleted_at TIMESTAMPTZ);`); err != nil {
		t.Fatal(err)
	}
	// Shared migration fixtures may use UUID references; the original work-item
	// model permits empty requirement/node strings for a standalone Bug.
	if _, err := db.Exec(`ALTER TABLE work_items ALTER COLUMN requirement_id TYPE TEXT USING requirement_id::text, ALTER COLUMN requirement_node_id TYPE TEXT USING requirement_node_id::text`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE spaces ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '隔离测试空间', ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS created_by TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now(), ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now()`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE SEQUENCE IF NOT EXISTS bug_seq; CREATE TABLE IF NOT EXISTS bug_work_items(bug_id UUID NOT NULL REFERENCES bugs(id),work_item_id UUID NOT NULL REFERENCES work_items(id),PRIMARY KEY(bug_id,work_item_id)); CREATE TABLE IF NOT EXISTS bug_business(bug_id UUID NOT NULL REFERENCES bugs(id),business_id UUID NOT NULL,PRIMARY KEY(bug_id,business_id))`); err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	if _, err := db.Exec(`ALTER TABLE spaces ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT 'test space', ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO users(id,username,status) VALUES($1,'测试用户','active') ON CONFLICT(id) DO UPDATE SET status='active'`, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO spaces(id) VALUES($1) ON CONFLICT DO NOTHING`, space); err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, ModelStores: svc.NewModelStores(sqladapter.ModelConnFromDB(db), gdb), FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	service.UserGroupMembersModel = nil
	newTicket := func(kind string) string {
		id := uuid.NewString()
		if err := gdb.Transaction(func(tx *gorm.DB) error {
			return repo.NewFeedbackRepository(tx).Create(context.Background(), &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: kind, Title: "原 Bug 创建", CreatedBy: actor, UpdatedBy: actor})
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := newTicket("issue")
	call := func(ticket, body, key, scope string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/feedbacks/"+ticket+"/bugs", strings.NewReader(body))
		r = pathvar.WithVars(r, map[string]string{"id": ticket})
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		CreateFeedbackBugHandler(service)(w, r.WithContext(ctx))
		return w
	}
	title := "original-create-" + uuid.NewString()
	body := fmt.Sprintf(`{"expectedVersion":1,"bug":{"title":%q,"description":"原表单描述","severity":"major","bugType":"functional","clientType":["web"],"discoveryMethod":"qc_test","discoveryPhase":"test","spaceId":%q,"assigneeUserIds":[%q]}}`, title, space, actor)
	key := uuid.NewString()
	w := call(id, body, key, space)
	if w.Code != 201 {
		t.Fatal("original Bug create", w.Code, w.Body.String())
	}
	var result struct {
		Data struct {
			Bug struct {
				ID, Title, SpaceID           string
				AssigneeUserIDs, WorkItemIDs []string
			}
			LinkID, OperationID string
			Detail              struct {
				ID, Stage string
				Version   int64
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data.Bug.ID == "" || result.Data.Bug.Title != title || len(result.Data.Bug.AssigneeUserIDs) != 1 || result.Data.LinkID == "" || result.Data.OperationID == "" || result.Data.Detail.Version != 2 || result.Data.Detail.Stage != "pending_acceptance" {
		t.Fatal(w.Body.String())
	}
	var savedSpace string
	if err := gdb.Table("bugs").Select("space_id").Where("id=?", result.Data.Bug.ID).Scan(&savedSpace).Error; err != nil || savedSpace != space {
		t.Fatal("persisted Bug space", savedSpace, err)
	}
	for table, condition := range map[string]string{"bugs": "title", "work_items": "title"} {
		var count int64
		if err := gdb.Table(table).Where(condition+"=?", title).Count(&count).Error; err != nil || count != 1 {
			t.Fatal(table, count, err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := call(id, body, key, space)
			if w.Code != 201 {
				t.Errorf("replay %d %s", w.Code, w.Body.String())
			}
		}()
	}
	wg.Wait()
	if w := call(id, body, key, uuid.NewString()); w.Code != 403 {
		t.Fatal("replay space", w.Code)
	}
	if w := call(id, strings.Replace(body, title, "different", 1), key, space); w.Code != 409 {
		t.Fatal("key reuse", w.Code)
	}
	if w := call(id, body, uuid.NewString(), space); w.Code != 409 {
		t.Fatal("stale version", w.Code)
	}
	if w := call(newTicket("suggestion"), body, uuid.NewString(), space); w.Code != 400 {
		t.Fatal("wrong type", w.Code)
	}
	if w := call(newTicket("issue"), strings.Replace(body, space, uuid.NewString(), 1), uuid.NewString(), space); w.Code != 400 {
		t.Fatal("foreign Bug space", w.Code)
	}
	foreignSpace, foreignBusiness, sameSpaceBusiness := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, query := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO spaces(id,name) VALUES(?, '外部空间')", []any{foreignSpace}},
		{"INSERT INTO business(id,space_id,name,status) VALUES(?,?, '外部业务线','ACTIVE'),(?,?, '同空间其他业务线','ACTIVE')", []any{foreignBusiness, foreignSpace, sameSpaceBusiness, space}},
		{"INSERT INTO space_business(space_id,business_id) VALUES(?,?),(?,?)", []any{foreignSpace, foreignBusiness, space, sameSpaceBusiness}},
	} {
		if err := gdb.Exec(query.sql, query.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, field := range []string{"primaryBusinessId", "collaborationBusinessIds"} {
		t.Run("rejects foreign "+field+" with a Chinese field error", func(t *testing.T) {
			var input map[string]any
			if err := json.Unmarshal([]byte(body), &input); err != nil {
				t.Fatal(err)
			}
			bug := input["bug"].(map[string]any)
			if field == "primaryBusinessId" {
				bug[field] = foreignBusiness
			} else {
				bug[field] = []string{foreignBusiness}
			}
			encoded, _ := json.Marshal(input)
			ticket := newTicket("issue")
			w := call(ticket, string(encoded), uuid.NewString(), space)
			var failure struct {
				ErrorCode string `json:"errorCode"`
				Data      struct {
					FieldErrors map[string]string `json:"fieldErrors"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil {
				t.Fatal(err)
			}
			if w.Code != 400 || failure.ErrorCode != "FIELD_VALIDATION_ERROR" || failure.Data.FieldErrors[field] != "请选择当前空间内的有效业务线" {
				t.Fatal(w.Code, w.Body.String())
			}
			var count int64
			if err := gdb.Table("feedback_links").Where("feedback_id=?", ticket).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("invalid request created a link", count, err)
			}
		})
	}
	var sameInput map[string]any
	if err := json.Unmarshal([]byte(body), &sameInput); err != nil {
		t.Fatal(err)
	}
	sameInput["bug"].(map[string]any)["primaryBusinessId"] = sameSpaceBusiness
	sameBody, _ := json.Marshal(sameInput)
	if w := call(newTicket("issue"), string(sameBody), uuid.NewString(), space); w.Code != 201 {
		t.Fatal("same space business must remain selectable", w.Code, w.Body.String())
	}
	rollbackID := newTicket("issue")
	rollbackTitle := "rollback-bug-" + uuid.NewString()
	if err := gdb.Exec(`CREATE OR REPLACE FUNCTION fail_feedback_bug_create_test() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.resource_type='FEEDBACK' AND NEW.action_type='create_bug' THEN RAISE EXCEPTION 'test unavailable'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_feedback_bug_create BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION fail_feedback_bug_create_test()`).Error; err != nil {
		t.Fatal(err)
	}
	defer gdb.Exec(`DROP TRIGGER IF EXISTS fail_feedback_bug_create ON audit_logs; DROP FUNCTION IF EXISTS fail_feedback_bug_create_test()`)
	if w := call(rollbackID, strings.Replace(body, title, rollbackTitle, 1), uuid.NewString(), space); w.Code != 500 {
		t.Fatal("audit rollback", w.Code, w.Body.String())
	}
	for _, check := range []struct{ table, field, value string }{{"bugs", "title", rollbackTitle}, {"work_items", "title", rollbackTitle}, {"feedback_links", "feedback_id", rollbackID}} {
		var count int64
		if err := gdb.Table(check.table).Where(check.field+"=?", check.value).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("rollback left rows", check.table, count, err)
		}
	}
	var version int64
	if err := gdb.Table("feedback_tickets").Select("version").Where("id=?", rollbackID).Scan(&version).Error; err != nil || version != 1 {
		t.Fatal("rollback changed feedback", version, err)
	}
}
