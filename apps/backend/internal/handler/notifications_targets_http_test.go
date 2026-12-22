package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/event"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type notificationTargetFixture struct {
	s                *svc.ServiceContext
	db               *mongo.Database
	rows             *targetRequirements
	mock             sqlmock.Sqlmock
	server           *httptest.Server
	counts           map[string]int
	captureAggregate bool
	lastAggregate    bson.Raw
	mu               sync.Mutex
}
type targetRequirements struct {
	*batchRequirementsModel
	requested []string
}

func (m *targetRequirements) FindByIDs(ctx context.Context, ids []string) ([]*model.Requirements, error) {
	m.requested = append(m.requested, ids...)
	return m.batchRequirementsModel.FindByIDs(ctx, ids)
}
func newNotificationTargetFixture(t *testing.T, n int) *notificationTargetFixture {
	t.Helper()
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("isolated Mongo required")
	}
	f := &notificationTargetFixture{counts: map[string]int{}}
	client, err := mongo.Connect(context.Background(), options.Client().ApplyURI(uri).SetMonitor(&event.CommandMonitor{Started: func(_ context.Context, e *event.CommandStartedEvent) {
		f.mu.Lock()
		defer f.mu.Unlock()
		collection, _ := e.Command.Lookup(e.CommandName).StringValueOK()
		f.counts[e.CommandName+":"+collection]++
		if f.captureAggregate && e.CommandName == "aggregate" && collection == "activity_comments" {
			f.lastAggregate = append(f.lastAggregate[:0], e.Command...)
		}
	}}))
	if err != nil {
		t.Fatal(err)
	}
	f.db = client.Database("notification_test_" + uuid.NewString())
	t.Cleanup(func() { f.db.Drop(context.Background()); client.Disconnect(context.Background()) })
	raw, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	f.mock = mock
	mock.MatchExpectationsInOrder(false)
	pg, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	f.rows = &targetRequirements{batchRequirementsModel: &batchRequirementsModel{rows: map[string]*model.Requirements{}}}
	f.s = &svc.ServiceContext{MongoDB: f.db, DefaultDB: pg, ModelStores: svc.ModelStores{RequirementsModel: f.rows}}
	docs := []any{}
	now := notificationFixtureTime(100, 0)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("message-%d", i)
		obj := fmt.Sprintf("requirement-%d", i)
		f.rows.rows[obj] = &model.Requirements{Id: obj, Title: obj, BusinessId: sql.NullString{String: "biz", Valid: true}}
		docs = append(docs, bson.M{"id": id, "item_type": "comment", "object_type": "requirement", "object_id": obj, "author": bson.M{"id": "sender", "type": "user", "name": "Sender"}, "mentions": bson.A{bson.M{"user_id": "me"}}, "content": bson.M{"raw": strings.Repeat("message content ", 30), "format": "markdown"}, "occurred_at": now, "created_at": now, "sequence": int64(i + 1)})
	}
	if _, err := f.db.Collection("activity_comments").InsertMany(context.Background(), docs); err != nil {
		t.Fatal(err)
	}
	_, err = f.db.Collection("activity_comments").Indexes().CreateMany(context.Background(), []mongo.IndexModel{{Keys: bson.D{{Key: "id", Value: 1}}, Options: options.Index().SetUnique(true)}, {Keys: bson.D{{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1}}}, {Keys: bson.D{{Key: "mentions.user_id", Value: 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
		r = r.WithContext(ctx)
		if r.URL.Path == "/api/notifications/actions" {
			NotificationActionsHandler(f.s)(w, r)
		} else {
			r = pathvar.WithVars(r, map[string]string{"id": strings.TrimPrefix(r.URL.Path, "/api/notifications/")})
			GetNotificationHandler(f.s)(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}
func (f *notificationTargetFixture) expectSQL(full bool) {
	f.mock.ExpectQuery(`SELECT c.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if full {
		f.mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		f.mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
}
func (f *notificationTargetFixture) expectListSQL() {
	f.expectSQL(true)
	f.mock.ExpectQuery(`SELECT u.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
}
func fixtureTarget(i int) notifications.Target {
	return notifications.Target{ID: notifications.Key("collaboration", "requirement", fmt.Sprintf("requirement-%d", i), fmt.Sprintf("message-%d", i)), Version: notifications.Version(notificationFixtureTime(100, 0), int64(i+1), fmt.Sprintf("message-%d", i))}
}
func (f *notificationTargetFixture) request(t *testing.T, method, path string, payload any) (int, map[string]any, time.Duration) {
	t.Helper()
	var b io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		b = bytes.NewReader(raw)
	}
	r, _ := http.NewRequest(method, f.server.URL+path, b)
	r.Header.Set("Content-Type", "application/json")
	start := time.Now()
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var envelope map[string]any
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, envelope, time.Since(start)
}
func actionResult(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	return response["data"].(map[string]any)["results"].([]any)[0].(map[string]any)
}

func TestNotificationTargetHTTPCompatibilityAndActions(t *testing.T) {
	f := newNotificationTargetFixture(t, 8)
	target := fixtureTarget(0)
	path := "/api/notifications/" + target.ID
	f.expectSQL(true)
	status, old, _ := f.request(t, "GET", path, nil)
	if status != 200 {
		t.Fatal(status, old)
	}
	f.rows.requested = nil
	f.expectSQL(false)
	status, fast, _ := f.request(t, "GET", path+"?sourceVersion="+url.QueryEscape(target.Version), nil)
	if status != 200 || !reflect.DeepEqual(old, fast) {
		t.Fatal(status, old, fast)
	}
	if !reflect.DeepEqual(f.rows.requested, []string{"requirement-0"}) {
		t.Fatal("read unrelated objects", f.rows.requested)
	}
	f.mu.Lock()
	f.counts = map[string]int{}
	f.mu.Unlock()
	f.expectSQL(false)
	req := notificationActionRequest{Action: "read", OperationID: "read-operation", Targets: []notifications.Target{target}}
	status, result, _ := f.request(t, "POST", "/api/notifications/actions", req)
	if status != 200 || actionResult(t, result)["status"] != "ok" {
		t.Fatal(status, result)
	}
	f.mu.Lock()
	stateReads := f.counts["find:notification_states"]
	f.mu.Unlock()
	if stateReads != 1 {
		t.Fatal("duplicate state reads", stateReads)
	}
	group := actionResult(t, result)["group"].(map[string]any)
	if group["unread"] != false || group["revision"] != float64(1) {
		t.Fatal(group)
	}
	// Same operation is idempotent; a stale different operation conflicts.
	f.expectSQL(false)
	_, again, _ := f.request(t, "POST", "/api/notifications/actions", req)
	if !reflect.DeepEqual(result, again) {
		t.Fatal(result, again)
	}
	req.OperationID = "new-operation"
	f.expectSQL(false)
	_, conflict, _ := f.request(t, "POST", "/api/notifications/actions", req)
	if actionResult(t, conflict)["status"] != "conflict" {
		t.Fatal(conflict)
	}
	// Changes after rendering: read only through the observed version; archive must conflict.
	_, err := f.db.Collection("activity_comments").InsertOne(context.Background(), bson.M{"id": "new-reply", "item_type": "reply", "parent_item_id": "message-0", "parent_item_type": "comment", "object_type": "requirement", "object_id": "requirement-0", "author": bson.M{"id": "other", "type": "user"}, "mentions": bson.A{bson.M{"user_id": "me"}}, "occurred_at": notificationFixtureTime(200, 0), "sequence": int64(20)})
	if err != nil {
		t.Fatal(err)
	}
	target.Revision = 1
	req.Targets = []notifications.Target{target}
	req.OperationID = "old-version-read"
	f.expectSQL(false)
	_, r, _ := f.request(t, "POST", "/api/notifications/actions", req)
	if actionResult(t, r)["group"].(map[string]any)["unread"] != true {
		t.Fatal("new message incorrectly read", r)
	}
	target.Revision = 2
	req.Targets = []notifications.Target{target}
	req.Action = "archive"
	req.OperationID = "stale-archive"
	f.expectSQL(false)
	_, r, _ = f.request(t, "POST", "/api/notifications/actions", req)
	if actionResult(t, r)["status"] != "conflict" {
		t.Fatal(r)
	}
	// Deletion/permission loss is checked again, despite a valid source locator.
	delete(f.rows.rows, "requirement-0")
	f.expectSQL(false)
	status, r, _ = f.request(t, "GET", path+"?sourceVersion="+url.QueryEscape(target.Version), nil)
	if status == 200 {
		t.Fatal("deleted object exposed", r)
	}
	f.expectSQL(false)
	_, r, _ = f.request(t, "POST", "/api/notifications/actions", req)
	if actionResult(t, r)["status"] != "unavailable" {
		t.Fatal(r)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// Opt-in full HTTP benchmark: real Mongo source/state IO, isolated fixtures,
// PostgreSQL/model boundaries faked equally for both versions. Never uses business data.
func TestNotificationTargetHTTPPerformance(t *testing.T) {
	if os.Getenv("NOTIFICATIONS_TARGET_PERF") == "" {
		t.Skip("opt-in isolated HTTP benchmark")
	}
	f := newNotificationTargetFixture(t, 1200)
	baseline := os.Getenv("NOTIFICATIONS_TARGET_BASELINE") != ""
	target := fixtureTarget(0)
	for i := 0; i < 6; i++ {
		f.expectSQL(baseline)
		status, body, d := f.request(t, "GET", "/api/notifications/"+target.ID+"?sourceVersion="+url.QueryEscape(target.Version), nil)
		if status != 200 {
			t.Fatal(status, body)
		}
		t.Logf("PERF detail sample=%d ms=%.3f", i, float64(d.Microseconds())/1000)
		payload, _ := json.Marshal(body)
		t.Logf("PAYLOAD detail sample=%d sha=%x", i, sha256.Sum256(payload))
		_, err := f.db.Collection(notifications.StatesCollection).DeleteMany(context.Background(), bson.M{})
		if err != nil {
			t.Fatal(err)
		}
		f.expectSQL(baseline)
		status, body, d = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "read", OperationID: "isolated-benchmark", Targets: []notifications.Target{target}})
		if status != 200 || actionResult(t, body)["status"] != "ok" {
			t.Fatal(status, body)
		}
		t.Logf("PERF actions sample=%d ms=%.3f", i, float64(d.Microseconds())/1000)
		payload, _ = json.Marshal(body)
		t.Logf("PAYLOAD actions sample=%d sha=%x", i, sha256.Sum256(payload))
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationTargetSnapshotUndoAndLegacy(t *testing.T) {
	f := newNotificationTargetFixture(t, 3)
	ctx := context.Background()
	target := fixtureTarget(0)
	// A forged hint must not redirect a valid conversation ID to another object.
	f.expectSQL(true)
	status, body, _ := f.request(t, "GET", "/api/notifications/"+target.ID+"?sourceVersion="+url.QueryEscape(fixtureTarget(1).Version), nil)
	if status != 200 || body["data"].(map[string]any)["group"].(map[string]any)["objectId"] != "requirement-0" {
		t.Fatal(status, body)
	}
	snap, err := (notifications.Store{DB: f.db}).Snapshot(ctx, "me", []notifications.Group{{ID: target.ID, Version: target.Version}})
	if err != nil {
		t.Fatal(err)
	}
	f.expectSQL(false)
	status, body, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "read", OperationID: "snapshot-read", SnapshotToken: snap.ID})
	if status != 200 || actionResult(t, body)["status"] != "ok" {
		t.Fatal(status, body)
	}
	if actionResult(t, body)["previousUnread"] != true || actionResult(t, body)["previousArchived"] != false {
		t.Fatal("missing prior state", body)
	}
	target.Revision = 1
	f.expectSQL(false)
	_, body, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "archive", OperationID: "archive-operation", Targets: []notifications.Target{target}})
	if actionResult(t, body)["group"].(map[string]any)["archived"] != true {
		t.Fatal(body)
	}
	target.Revision = 2
	f.expectSQL(false)
	_, body, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "undo", OperationID: "undo-operation", UndoOperationID: "archive-operation", Targets: []notifications.Target{target}})
	if actionResult(t, body)["group"].(map[string]any)["archived"] != false {
		t.Fatal(body)
	}
	target.Revision = 3
	f.expectSQL(false)
	_, body, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "unread", OperationID: "batch-unread", Targets: []notifications.Target{target, fixtureTarget(1), target}})
	results := body["data"].(map[string]any)["results"].([]any)
	if len(results) != 2 {
		t.Fatal(body)
	}
	for _, r := range results {
		if r.(map[string]any)["status"] != "ok" || r.(map[string]any)["group"].(map[string]any)["unread"] != true {
			t.Fatal(body)
		}
	}
	// Unmigrated PostgreSQL source has no Mongo hint: original merge/read semantics remain.
	legacy := notifications.Target{ID: notifications.Key("collaboration", "requirement", "requirement-0", "legacy-only"), Version: notifications.Version(notificationFixtureTime(100, 0), 0, "legacy-only")}
	f.mock.ExpectQuery(`SELECT c.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id", "root_id", "requirement_id", "author_id", "at", "read", "matches"}).AddRow("legacy-only", "legacy-only", "requirement-0", "sender", notificationFixtureTime(100, 0), false, false))
	f.mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	f.mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	status, body, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "read", OperationID: "legacy-read", Targets: []notifications.Target{legacy}})
	if status != 200 || actionResult(t, body)["status"] != "ok" || actionResult(t, body)["group"].(map[string]any)["unread"] != false {
		t.Fatal(status, body)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
