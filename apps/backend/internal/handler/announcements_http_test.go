// @description Real PostgreSQL + MongoDB HTTP acceptance of mixed-source pagination and personal state.
package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/announcements"
	"gateai_aicp/apps/backend/internal/console"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAnnouncementMixedHTTP(t *testing.T) {
	dsn, uri := os.Getenv("ANNOUNCEMENTS_TEST_DSN"), os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if dsn == "" || uri == "" {
		t.Skip("isolated PostgreSQL and Mongo required")
	}
	ctx := context.Background()
	root, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	schema := "ann_http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if e = root.Exec("CREATE SCHEMA " + schema).Error; e != nil {
		t.Fatal(e)
	}
	cfg, _ := pgx.ParseConfig(dsn)
	cfg.RuntimeParams["search_path"] = schema
	pool := stdlib.OpenDB(*cfg)
	db, e := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { pool.Close(); root.Exec("DROP SCHEMA " + schema + " CASCADE"); p, _ := root.DB(); p.Close() })
	ddl := `CREATE TABLE users(id uuid PRIMARY KEY,username text,user_key text,avatar_url text,status text,deleted_at timestamptz);
 CREATE TABLE requirement_comments(id uuid,parent_id uuid,entity_id uuid,entity_type text,content text,created_by uuid,created_at timestamptz,mentioned_user_ids uuid[],deleted_at timestamptz);
 CREATE TABLE workbench_message_reads(comment_id uuid,user_id uuid);
 CREATE TABLE work_items(id uuid,assignee_user_id uuid,deleted_at timestamptz,title text,work_item_no text,status text,requirement_node_id uuid);
 CREATE TABLE task_urges(id uuid,work_item_id uuid,requirement_id uuid,operator_user_id uuid,recipient_user_id uuid,created_at timestamptz,read_at timestamptz);
 CREATE TABLE requirements(id uuid,requirement_no text,title text,project_id uuid,deleted_at timestamptz);
 CREATE TABLE requirement_nodes(id uuid,node_code text);
 CREATE TABLE projects(id uuid,name text,space_id uuid);
 CREATE TABLE bugs(id uuid,deleted_at timestamptz);CREATE TABLE bug_work_items(bug_id uuid,work_item_id uuid);`
	if e = db.Exec(ddl).Error; e != nil {
		t.Fatal(e)
	}
	for _, f := range []string{"20261112_console.sql", "20261116_console_announcements.sql"} {
		b, e := os.ReadFile("../../sql/migrations/" + f)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(e)
		}
	}
	user := uuid.NewString()
	db.Exec("INSERT INTO users VALUES(?,'Reader','reader','','ACTIVE',NULL)", user)
	if _, e = (&console.Store{DB: db}).Bootstrap(ctx, user, false, ""); e != nil {
		t.Fatal(e)
	}
	client, e := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if e != nil {
		t.Fatal(e)
	}
	mdb := client.Database(schema)
	t.Cleanup(func() { mdb.Drop(ctx); client.Disconnect(ctx) })
	requirements := &targetRequirements{batchRequirementsModel: &batchRequirementsModel{rows: map[string]*model.Requirements{}}}
	sc := &svc.ServiceContext{DefaultDB: db, MongoDB: mdb, ModelStores: svc.ModelStores{RequirementsModel: requirements}}
	for i := 0; i < 3; i++ {
		id := uuid.NewString()
		requirements.rows[id] = &model.Requirements{Id: id, Title: "业务讨论", BusinessId: sql.NullString{String: "biz", Valid: true}}
		_, e = mdb.Collection("activity_comments").InsertOne(ctx, bson.M{"id": uuid.NewString(), "item_type": "comment", "object_type": "requirement", "object_id": id, "author": bson.M{"id": "sender", "type": "user", "name": "Sender"}, "mentions": bson.A{bson.M{"user_id": user}}, "content": bson.M{"raw": "讨论内容", "format": "markdown"}, "occurred_at": time.Now(), "created_at": time.Now(), "sequence": int64(i + 1)})
		if e != nil {
			t.Fatal(e)
		}
	}
	store := &announcements.Store{DB: db}
	first, e := store.Mutate(ctx, user, "", "create", announcements.Mutation{OperationID: uuid.NewString(), Content: announcements.Content{Title: "版本 0", Type: "release", Body: "不可泄露的正文", AudienceMode: "all"}}, "")
	if e != nil {
		t.Fatal(e)
	}
	preview, e := store.Preview(ctx, user, first.ID, first.Version)
	if e != nil {
		t.Fatal(e)
	}
	first, e = store.Mutate(ctx, user, first.ID, "publish", announcements.Mutation{ExpectedVersion: first.Version, OperationID: uuid.NewString(), PreviewToken: preview.Token}, "")
	if e != nil {
		t.Fatal(e)
	}
	// One real publication exercises the setup path. Clone only the extra page
	// members so the HTTP contract test does not repeat 59 publication workflows.
	if e = db.Exec(`INSERT INTO console_announcements
	 (id,title,type,body,audience_mode,status,version,source_version,content_revision,recipient_count,created_by,updated_by,created_at,updated_at,published_at)
	 SELECT gen_random_uuid(),'分页公告 '||n,'release','不可泄露的正文','all','published',2,1,1,1,?,?,now(),now(),now()
	 FROM generate_series(1,59) n`, user, user).Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(`INSERT INTO console_announcement_recipients(announcement_id,user_id,published_at)
	 SELECT id,?,published_at FROM console_announcements WHERE id<>?`, user, first.ID).Error; e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reader := r.Header.Get("X-Test-Reader")
		if reader == "" {
			reader = user
		}
		c := context.WithValue(r.Context(), ctxkey.UserIDKey, reader)
		c = context.WithValue(c, ctxkey.PermissionDataKey, map[string]any{"authorized_business_ids": []string{"biz"}})
		r = r.WithContext(c)
		if r.URL.Path == "/api/notifications/actions" {
			NotificationActionsHandler(sc)(w, r)
		} else if r.URL.Path == "/api/notifications" || strings.HasSuffix(r.URL.Path, "/summary") {
			ListNotificationsHandler(sc)(w, r)
		} else {
			r = pathvar.WithVars(r, map[string]string{"id": strings.TrimPrefix(r.URL.Path, "/api/notifications/")})
			GetNotificationHandler(sc)(w, r)
		}
	}))
	defer server.Close()
	request := func(method, path string, input any) map[string]any {
		raw, _ := json.Marshal(input)
		r, _ := http.NewRequest(method, server.URL+path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		resp, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		var b map[string]any
		json.NewDecoder(resp.Body).Decode(&b)
		if resp.StatusCode != 200 {
			t.Fatalf("%s %d %+v", path, resp.StatusCode, b)
		}
		return b["data"].(map[string]any)
	}
	old := request("GET", "/api/notifications", nil)
	if old["total"].(float64) != 3 {
		t.Fatal(old)
	}
	all := request("GET", "/api/notifications?includeAnnouncements=true", nil)
	if all["total"].(float64) != 63 || len(all["items"].([]any)) != 50 {
		t.Fatal(all)
	}

	// HTTP identities are public UUIDs; source and personal-state keys stay legacy.
	for _, item := range all["items"].([]any) {
		g := item.(map[string]any)
		if g["kind"] == "announcement" && strings.Contains(g["id"].(string), ":") {
			t.Fatal("list leaked internal announcement identity", g)
		}
	}
	legacyPath := "/api/notifications/announcement:" + first.ID
	publicPath := "/api/notifications/" + first.ID + "?kind=announcement"
	current := request("GET", legacyPath, nil)["group"].(map[string]any)
	if current["id"] != first.ID || current["kind"] != "announcement" {
		t.Fatal("legacy link did not return public identity", current)
	}
	for i, action := range []string{"read", "archive", "undo", "unread"} {
		target := notifications.Target{ID: first.ID, Kind: "announcement", Version: current["version"].(string), Revision: int64(current["revision"].(float64))}
		if i == 0 {
			target.ID = "announcement:" + first.ID
		} // An old client writes the same state.
		input := notificationActionRequest{Action: action, OperationID: fmt.Sprintf("identity-%d", i), Targets: []notifications.Target{target}}
		if action == "undo" {
			input.UndoOperationID = "identity-1"
		}
		result := request("POST", "/api/notifications/actions", input)["results"].([]any)[0].(map[string]any)
		if result["status"] != "ok" || result["id"] != first.ID || result["kind"] != "announcement" {
			t.Fatal(result)
		}
		current = request("GET", publicPath, nil)["group"].(map[string]any)
		if current["unread"] != (action == "unread") || current["archived"] != (action == "archive") {
			t.Fatal(action, current)
		}
		oldState := request("GET", "/api/notifications/announcement%3A"+first.ID, nil)["group"].(map[string]any)
		if oldState["revision"] != current["revision"] || oldState["unread"] != current["unread"] || oldState["archived"] != current["archived"] {
			t.Fatal("old link diverged", oldState, current)
		}
	}
	if n, err := mdb.Collection(notifications.StatesCollection).CountDocuments(ctx, bson.M{"userId": user}); err != nil || n != 1 {
		t.Fatal("duplicate personal state", n, err)
	}
	if n, err := mdb.Collection(notifications.StatesCollection).CountDocuments(ctx, bson.M{"_id": notifications.Key(user, "announcement:"+first.ID)}); err != nil || n != 1 {
		t.Fatal("legacy state key changed", n, err)
	}
	// Kind selects a source but does not grant recipient access.
	unauthorized, _ := http.NewRequest("GET", server.URL+publicPath, nil)
	unauthorized.Header.Set("X-Test-Reader", uuid.NewString())
	resp, err := http.DefaultClient.Do(unauthorized)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatal("non-recipient access", resp.StatusCode)
	}
	token := all["snapshotToken"].(string)
	rev := all["revision"]
	withdrawn, e := store.Mutate(ctx, user, first.ID, "withdraw", announcements.Mutation{ExpectedVersion: first.Version, OperationID: uuid.NewString()}, "")
	if e != nil {
		t.Fatal(e)
	}
	page := request("GET", "/api/notifications?pageOnly=true&snapshotToken="+token+"&cursor=50", nil)
	if len(page["items"].([]any)) != 13 {
		t.Fatal(page)
	}
	found := false
	for _, v := range page["items"].([]any) {
		g := v.(map[string]any)
		if g["id"] == first.ID {
			found = true
			if g["preview"] != "公告已撤回" || g["unread"] != false {
				t.Fatal(g)
			}
		}
	}
	if !found {
		t.Fatal("withdrawn snapshot item missing")
	}
	summary := request("GET", "/api/notifications/summary?includeAnnouncements=true", nil)
	if summary["revision"] == rev || summary["unreadCount"].(float64) != 62 {
		t.Fatal(summary)
	}
	detail := request("GET", publicPath, nil)
	raw, _ := json.Marshal(detail)
	if strings.Contains(string(raw), "不可泄露") {
		t.Fatal(string(raw))
	}
	g := detail["group"].(map[string]any)
	target := notifications.Target{ID: g["id"].(string), Kind: "announcement", Version: g["version"].(string), Revision: int64(g["revision"].(float64))}
	out := request("POST", "/api/notifications/actions", notificationActionRequest{Action: "unread", OperationID: uuid.NewString(), Targets: []notifications.Target{target}})
	if out["results"].([]any)[0].(map[string]any)["status"] != "conflict" {
		t.Fatal(out)
	}
	out = request("POST", "/api/notifications/actions", notificationActionRequest{Action: "archive", OperationID: uuid.NewString(), Targets: []notifications.Target{target}})
	if out["results"].([]any)[0].(map[string]any)["status"] != "ok" {
		t.Fatal(out)
	}
	out = request("POST", "/api/notifications/actions", notificationActionRequest{Action: "read", OperationID: uuid.NewString(), SnapshotToken: token})
	if len(out["results"].([]any)) != 63 {
		t.Fatal("mixed snapshot lost members", out)
	}
	if unread := request("GET", "/api/notifications/summary?includeAnnouncements=true", nil)["unreadCount"]; unread != float64(0) {
		t.Fatal("all-read did not use the existing snapshot", unread)
	}
	if withdrawn.SourceVersion != first.SourceVersion {
		t.Fatal("source event changed")
	}
}
