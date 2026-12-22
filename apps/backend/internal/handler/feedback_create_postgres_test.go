package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackCreatePostgresHTTPAtomicityConcurrentReplayAndFields(t *testing.T) {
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
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	actor, space := uuid.NewString(), uuid.NewString()
	business, module, object := uuid.NewString(), uuid.NewString(), uuid.NewString()
	fixture := `ALTER TABLE users ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'active';
	ALTER TABLE business ADD COLUMN IF NOT EXISTS name TEXT, ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ, ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'ACTIVE';
	ALTER TABLE spaces ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ, ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'ACTIVE';
	CREATE TABLE IF NOT EXISTS space_business(id UUID PRIMARY KEY DEFAULT gen_random_uuid(),space_id UUID NOT NULL,business_id UUID NOT NULL,deleted_at TIMESTAMPTZ);
	CREATE TABLE IF NOT EXISTS business_modules(id UUID PRIMARY KEY,space_id UUID,business_id UUID,name TEXT,status TEXT,deleted_at TIMESTAMPTZ);
	ALTER TABLE attachments ADD COLUMN IF NOT EXISTS file_url TEXT DEFAULT '';
	ALTER TABLE storage_objects ADD COLUMN IF NOT EXISTS created_by UUID, ADD COLUMN IF NOT EXISTS extra JSONB,
	    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ, ADD COLUMN IF NOT EXISTS updated_by UUID;`
	if _, err := db.Exec(fixture); err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO users(id,username,status) VALUES(?,'创建人','active')`, actor).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO spaces(id,status) VALUES(?,'ACTIVE')`, space).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO business(id,name) VALUES(?,'交易')`, business).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO space_business(space_id,business_id) VALUES(?,?)`, space, business).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO business_modules(id,space_id,business_id,name,status) VALUES(?,?,?,'交易','ACTIVE')`, module, space, business).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO storage_objects(id,provider,bucket,object_key,status,created_by,size_bytes,content_type,extra) VALUES(?,'s3','test',?,'DRAFT',?,42,'text/plain','{"standalone":true,"category":"requirement-attachment","fileName":"反馈.txt"}')`, object, "feedback/"+object+".txt", actor).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO users(id,username,status)
		SELECT ?, 'Kina-TS-RDJ', 'active'
		WHERE NOT EXISTS (SELECT 1 FROM users WHERE username = 'Kina-TS-RDJ' AND deleted_at IS NULL AND LOWER(status) = 'active')`, uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	var reviewerID string
	if err := db.QueryRow(`SELECT id FROM users WHERE username = 'Kina-TS-RDJ' AND deleted_at IS NULL AND LOWER(status) = 'active'`).Scan(&reviewerID); err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	service.Config.LarkNotify.FeedbackChatGroups = map[string]string{"cex": "oc_fixture"}
	call := func(body, key, scope string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/feedbacks", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		CreateFeedbackHandler(service)(w, r.WithContext(ctx))
		return w
	}
	title := "创建测试-" + uuid.NewString()
	body := fmt.Sprintf(`{"spaceId":%q,"feedbackType":"suggestion","feedbackSource":"客户","title":%q,"description":"<p>反馈描述</p>","businessId":%q,"attributes":{"site":["主站"],"businessModuleId":%q,"clientTypes":["FE"],"tagIds":["其他"]},"userInfo":{"uid":"100"},"participants":[{"roleCode":"WATCHER","userId":%q}],"attachmentIds":[%q]}`, space, title, business, module, actor, object)
	key := uuid.NewString()
	w := call(body, key, space)
	if w.Code != 201 {
		t.Fatal("create endpoint", w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			OperationID string
			Detail      struct {
				ID, Stage, CurrentStep string
				Version                int64
				Participants           []struct{ RoleCode, UserID string }
				Attachments            []struct{ FileName string }
				Attributes             struct {
					BusinessModule            string
					Site, ClientTypes, TagIDs []string
				}
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	detail := response.Data.Detail
	if response.Data.OperationID == "" || detail.ID == "" || detail.Version != 1 || detail.Stage != "pending_acceptance" || detail.CurrentStep != "acceptance" || len(detail.Attachments) != 1 || detail.Attachments[0].FileName != "反馈.txt" || len(detail.Attributes.TagIDs) != 1 {
		t.Fatal(w.Body.String())
	}
	wantParticipants := map[string]string{"WATCHER": actor, "TS": actor, "TSCheck": reviewerID}
	if len(detail.Participants) != len(wantParticipants) {
		t.Fatalf("participants = %+v, want %v", detail.Participants, wantParticipants)
	}
	for _, person := range detail.Participants {
		if wantParticipants[person.RoleCode] != person.UserID {
			t.Fatalf("unexpected participant %+v", person)
		}
		delete(wantParticipants, person.RoleCode)
	}
	if w := call(body, key, uuid.NewString()); w.Code != 403 {
		t.Fatal("replay scope", w.Code)
	}
	if w := call(strings.Replace(body, "反馈描述", "另一个内容", 1), key, space); w.Code != 409 {
		t.Fatal("different body", w.Code)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if w := call(body, key, space); w.Code != 201 {
				t.Errorf("concurrent replay %d %s", w.Code, w.Body.String())
			}
		}()
	}
	wg.Wait()
	var count int64
	gdb.Table("feedback_tickets").Where("title=?", title).Count(&count)
	if count != 1 {
		t.Fatal("duplicate creation", count)
	}
	// Race the first creation, not only requests replaying an existing receipt.
	raceTitle, raceKey := "first-race-"+uuid.NewString(), uuid.NewString()
	raceBody := strings.Replace(body, title, raceTitle, 1)
	start := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if w := call(raceBody, raceKey, space); w.Code != 201 {
				t.Errorf("first creation race %d %s", w.Code, w.Body.String())
			}
		}()
	}
	close(start)
	wg.Wait()
	gdb.Table("feedback_tickets").Where("title=?", raceTitle).Count(&count)
	if count != 1 {
		t.Fatal("first race left duplicate tickets", count)
	}
	edit := httptest.NewRequest("PATCH", "/api/feedbacks/"+detail.ID, strings.NewReader(fmt.Sprintf(`{"expectedVersion":1,"attributes":{"site":["主站"],"businessModuleId":%q,"clientTypes":["iOS"],"tagIds":["其他"]}}`, module)))
	edit.Header.Set("Idempotency-Key", uuid.NewString())
	edit = pathvar.WithVars(edit, map[string]string{"id": detail.ID})
	ctx := context.WithValue(edit.Context(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
	w = httptest.NewRecorder()
	SaveFeedbackDraftHandler(service)(w, edit.WithContext(ctx))
	if w.Code != 200 {
		t.Fatal("edit attributes", w.Code, w.Body.String())
	}
	for _, invalid := range []string{strings.Replace(body, `"FE"`, `"unknown-client"`, 1), strings.Replace(body, `"其他"`, `"未知标签"`, 1), strings.Replace(body, business, uuid.NewString(), 1), strings.Replace(body, `"feedbackType":"suggestion"`, `"feedbackType":"other"`, 1), strings.Replace(body, `"<p>反馈描述</p>"`, `"<p><br></p>"`, 1)} {
		if w := call(invalid, uuid.NewString(), space); w.Code != 400 {
			t.Fatal("invalid creation", w.Code, w.Body.String())
		}
	}
	rollbackTitle := "rollback-" + uuid.NewString()
	rollbackObject := uuid.NewString()
	if err := gdb.Exec(`INSERT INTO storage_objects(id,provider,bucket,object_key,status,created_by,size_bytes,content_type,extra) VALUES(?,'s3','test',?,'DRAFT',?,42,'text/plain','{"standalone":true,"category":"requirement-attachment","fileName":"回滚.txt"}')`, rollbackObject, "feedback/"+rollbackObject+".txt", actor).Error; err != nil {
		t.Fatal(err)
	}
	var participantCount, attachmentCount, outboxCount int64
	gdb.Table("feedback_participants").Count(&participantCount)
	gdb.Table("attachments").Count(&attachmentCount)
	gdb.Table("activity_outbox").Count(&outboxCount)
	if err := gdb.Exec(`CREATE OR REPLACE FUNCTION fail_feedback_create_test() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.resource_type='FEEDBACK' AND NEW.action_type='create' THEN RAISE EXCEPTION 'test audit unavailable'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_feedback_create BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION fail_feedback_create_test()`).Error; err != nil {
		t.Fatal(err)
	}
	defer gdb.Exec(`DROP TRIGGER IF EXISTS fail_feedback_create ON audit_logs; DROP FUNCTION IF EXISTS fail_feedback_create_test()`)
	rollbackBody := strings.Replace(strings.Replace(body, title, rollbackTitle, 1), object, rollbackObject, 1)
	if w := call(rollbackBody, uuid.NewString(), space); w.Code != 500 {
		t.Fatal("audit failure", w.Code, w.Body.String())
	}
	gdb.Table("feedback_tickets").Where("title=?", rollbackTitle).Count(&count)
	if count != 0 {
		t.Fatal("failed create left ticket", count)
	}
	var objectStatus string
	if err := gdb.Table("storage_objects").Select("status").Where("id=?", rollbackObject).Scan(&objectStatus).Error; err != nil || objectStatus != "DRAFT" {
		t.Fatal("failed creation activated upload", objectStatus, err)
	}
	for table, before := range map[string]int64{"feedback_participants": participantCount, "attachments": attachmentCount, "activity_outbox": outboxCount} {
		if err := gdb.Table(table).Count(&count).Error; err != nil || count != before {
			t.Fatal("failed creation left related rows", table, count, before, err)
		}
	}
}
