package handler

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"net/url"
	"os"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/notifications"
	"go.mongodb.org/mongo-driver/bson"
)

func notificationPagePayload(data map[string]any) map[string]any {
	return map[string]any{"items": data["items"], "nextCursor": data["nextCursor"]}
}
func TestNotificationPageHTTPMatchesLivePage(t *testing.T) {
	f := newNotificationTargetFixture(t, 120)
	notificationSearchServer(t, f)
	f.expectListSQL()
	status, response, _ := f.request(t, "GET", "/api/notifications?scope=inbox", nil)
	if status != 200 {
		t.Fatal(status, response)
	}
	first := response["data"].(map[string]any)
	path := "/api/notifications?scope=inbox&snapshotToken=" + url.QueryEscape(first["snapshotToken"].(string)) + "&cursor=50"
	f.expectListSQL()
	status, old, _ := f.request(t, "GET", path, nil)
	if status != 200 {
		t.Fatal(status, old)
	}
	rows := old["data"].(map[string]any)["items"].([]any)
	if len(rows) != 50 {
		t.Fatal(len(rows))
	}
	for _, row := range rows {
		if row.(map[string]any)["reason"] != "mention" {
			t.Fatal("list/snapshot lost notification reason", row)
		}
	}
	ctx := context.Background()
	coll := f.db.Collection("activity_comments")
	mutate := func(i int, update bson.M) {
		g := rows[i].(map[string]any)
		if _, err := coll.UpdateOne(ctx, bson.M{"id": g["latestId"]}, update); err != nil {
			t.Fatal(err)
		}
	}
	// Same version edits must be fresh; deletion, recipient revocation and newer
	// events must disappear without filling their original snapshot slots.
	mutate(0, bson.M{"$set": bson.M{"content.raw": "edited after snapshot"}})
	delete(f.rows.rows, rows[1].(map[string]any)["objectId"].(string))
	mutate(2, bson.M{"$set": bson.M{"occurred_at": notificationFixtureTime(200, 0)}})
	mutate(3, bson.M{"$set": bson.M{"mentions": bson.A{}}})
	mutate(4, bson.M{"$set": bson.M{"deleted_at": time.Now()}})
	g := rows[5].(map[string]any)
	_, err := f.db.Collection(notifications.StatesCollection).InsertOne(ctx, notifications.State{ID: notifications.Key("me", g["id"].(string)), UserID: "me", GroupID: g["id"].(string), Revision: 1, Value: notifications.Value{ReadThrough: g["version"].(string), ArchiveThrough: g["version"].(string)}})
	if err != nil {
		t.Fatal(err)
	}
	f.expectListSQL()
	status, old, _ = f.request(t, "GET", path, nil)
	if status != 200 {
		t.Fatal(status, old)
	}
	f.rows.requested = nil
	f.mu.Lock()
	f.counts = map[string]int{}
	f.mu.Unlock()
	f.expectSQL(false)
	status, fast, _ := f.request(t, "GET", path+"&pageOnly=true", nil)
	if status != 200 || !reflect.DeepEqual(notificationPagePayload(old["data"].(map[string]any)), fast["data"]) {
		t.Fatal("page differs", status, old, fast)
	}
	for _, id := range f.rows.requested {
		allowed := false
		for _, row := range rows {
			if row.(map[string]any)["objectId"] == id {
				allowed = true
			}
		}
		if !allowed {
			t.Fatal("unrelated permission query", id)
		}
	}
	if len(f.rows.requested) > 50 {
		t.Fatal("loaded unrelated objects", len(f.rows.requested))
	}
	items := fast["data"].(map[string]any)["items"].([]any)
	if len(items) != 46 || items[0].(map[string]any)["preview"] != "edited after snapshot" || items[1].(map[string]any)["archived"] != true {
		t.Fatal("mutation semantics changed", items)
	}
	f.mu.Lock()
	aggregates := f.counts["aggregate:activity_comments"]
	f.mu.Unlock()
	if aggregates != 1 {
		t.Fatal("duplicate source aggregation", aggregates)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationPageHTTPRejectsInvalidSnapshotBeforeLoading(t *testing.T) {
	f := newNotificationTargetFixture(t, 2)
	notificationSearchServer(t, f)
	snap, err := (notifications.Store{DB: f.db}).Snapshot(context.Background(), "someone-else", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/notifications?pageOnly=true", "/api/notifications?pageOnly=true&snapshotToken=" + snap.ID, "/api/notifications?pageOnly=true&snapshotToken=missing", "/api/notifications?pageOnly=true&snapshotToken=missing&cursor=bad"} {
		status, body, _ := f.request(t, "GET", path, nil)
		if status != 400 && status != 409 {
			t.Fatal(status, body)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counts["aggregate:activity_comments"] != 0 {
		t.Fatal("invalid page aggregated sources")
	}
	if len(f.rows.requested) != 0 {
		t.Fatal("invalid page queried permissions")
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationPageHTTPLegacyAndBoundaries(t *testing.T) {
	f := newNotificationTargetFixture(t, 2)
	notificationSearchServer(t, f)
	ctx := context.Background()
	g := notifications.Group{ID: notifications.Key("collaboration", "requirement", "requirement-0", "legacy"), Category: "collaboration", ObjectType: "requirement", ObjectID: "requirement-0", RootID: "legacy", RootType: "comment", LatestID: "legacy", LatestType: "comment", Version: notifications.Version(notificationFixtureTime(10, 0), 0, "legacy"), Legacy: true}
	snap, err := (notifications.Store{DB: f.db}).Snapshot(ctx, "me", []notifications.Group{g})
	if err != nil {
		t.Fatal(err)
	}
	legacy := func(full bool) {
		f.mock.ExpectQuery(`SELECT c.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id", "root_id", "requirement_id", "author", "author_id", "preview", "at", "read", "matches"}).AddRow("legacy", "legacy", "requirement-0", "sender", "sender", "legacy needle", notificationFixtureTime(10, 0), false, true))
		if full {
			f.mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			f.mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			f.mock.ExpectQuery(`SELECT u.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		}
	}
	path := "/api/notifications?cursor=0&q=needle&snapshotToken=" + snap.ID
	legacy(true)
	status, old, _ := f.request(t, "GET", path, nil)
	if status != 200 {
		t.Fatal(status, old)
	}
	legacy(false)
	status, fast, _ := f.request(t, "GET", path+"&pageOnly=true", nil)
	if status != 200 || !reflect.DeepEqual(notificationPagePayload(old["data"].(map[string]any)), fast["data"]) {
		t.Fatal(status, old, fast)
	}
	base := "/api/notifications?pageOnly=true&snapshotToken=" + snap.ID
	status, last, _ := f.request(t, "GET", base+"&cursor=1", nil)
	if status != 200 || len(last["data"].(map[string]any)["items"].([]any)) != 0 || last["data"].(map[string]any)["nextCursor"] != "" {
		t.Fatal(status, last)
	}
	for _, cursor := range []string{"-1", "2", "bad", "9223372036854775807"} {
		status, body, _ := f.request(t, "GET", base+"&cursor="+cursor, nil)
		if status != 400 {
			t.Fatal(status, body)
		}
	}
	f.mock.ExpectQuery(`SELECT c.id::text`).WillReturnError(errors.New("offline"))
	status, body, _ := f.request(t, "GET", base, nil)
	if status != 500 {
		t.Fatal("dependency failure hidden", status, body)
	}
	_, err = f.db.Collection(notifications.SnapshotManifestsCollection).UpdateOne(ctx, bson.M{"_id": snap.ID}, bson.M{"$set": bson.M{"expiresAt": time.Now().Add(-time.Minute)}})
	if err != nil {
		t.Fatal(err)
	}
	status, body, _ = f.request(t, "GET", base, nil)
	if status != 409 {
		t.Fatal("expired snapshot", status, body)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationPageHTTPPerformance(t *testing.T) {
	if os.Getenv("NOTIFICATIONS_PAGE_PERF") == "" {
		t.Skip("opt-in isolated HTTP benchmark")
	}
	f := newNotificationTargetFixture(t, 1200)
	notificationSearchServer(t, f)
	// Many notifications may belong to one object; permission reads remain batched.
	f.expectListSQL()
	status, response, _ := f.request(t, "GET", "/api/notifications", nil)
	if status != 200 {
		t.Fatal(status, response)
	}
	first := response["data"].(map[string]any)
	path := "/api/notifications?snapshotToken=" + first["snapshotToken"].(string) + "&cursor=50&pageOnly=true"
	for i := 0; i < 6; i++ {
		f.expectSQL(os.Getenv("NOTIFICATIONS_PAGE_BASELINE") != "")
		f.rows.requested = nil
		status, response, d := f.request(t, "GET", path, nil)
		if status != 200 {
			t.Fatal(status, response)
		}
		if len(response["data"].(map[string]any)["items"].([]any)) != 50 {
			t.Fatal(response)
		}
		t.Logf("PERF page sample=%d ms=%.3f permission_objects=%d", i, float64(d.Microseconds())/1000, len(f.rows.requested))
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
