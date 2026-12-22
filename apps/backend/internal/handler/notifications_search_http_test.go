package handler

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"testing"
)

func notificationSearchServer(t *testing.T, f *notificationTargetFixture) {
	t.Helper()
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
		ListNotificationsHandler(f.s)(w, r.WithContext(ctx))
	}))
	t.Cleanup(f.server.Close)
}

func TestNotificationSearchHTTPSkipsHeaderMatches(t *testing.T) {
	f := newNotificationTargetFixture(t, 3)
	notificationSearchServer(t, f)
	for _, r := range f.rows.rows {
		r.Title = "需求 needle"
	}
	f.expectListSQL()
	status, response, _ := f.request(t, "GET", "/api/notifications?q=needle", nil)
	if status != 200 || response["data"].(map[string]any)["total"] != float64(3) {
		t.Fatal(status, response)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counts["find:activity_comments"] != 0 || f.counts["aggregate:activity_comments"] != 1 {
		t.Fatal("header matches still searched bodies", f.counts)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// Runs through HTTP, real local Mongo and fake PostgreSQL/model boundaries.
// The expected membership/count/page contract is independent of query builders.
func TestNotificationSearchHTTPResultsCountsAndPages(t *testing.T) {
	f := newNotificationTargetFixture(t, 120)
	notificationSearchServer(t, f)
	ctx := context.Background()
	coll := f.db.Collection("activity_comments")
	expected := map[string]bool{}
	for i := 0; i < 100; i++ {
		id := fmt.Sprintf("message-%d", i)
		obj := fmt.Sprintf("requirement-%d", i)
		if i < 40 {
			f.rows.rows[obj].Title = "needle title"
		} else if i < 80 {
			_, err := coll.InsertOne(ctx, bson.M{"id": "history-" + id, "object_type": "requirement", "object_id": obj, "item_type": "reply", "parent_item_id": id, "parent_item_type": "comment", "author": bson.M{"id": "ordinary", "type": "user"}, "reply_to_author": bson.M{"id": "someone-else"}, "reply_to_item_id": "not-me", "content": bson.M{"raw": "old needle reply"}, "occurred_at": notificationFixtureTime(101, 0), "sequence": 1})
			if err != nil {
				t.Fatal(err)
			}
		} else {
			if _, err := coll.UpdateOne(ctx, bson.M{"id": id}, bson.M{"$set": bson.M{"content.raw": "needle preview"}}); err != nil {
				t.Fatal(err)
			}
		}
		if i != 0 && i != 99 {
			expected[fixtureTarget(i).ID] = true
		}
	}
	// A current permission revocation excludes an otherwise matching conversation.
	delete(f.rows.rows, "requirement-99")
	state := notifications.State{ID: notifications.Key("me", fixtureTarget(0).ID), UserID: "me", GroupID: fixtureTarget(0).ID, Value: notifications.Value{ArchiveThrough: fixtureTarget(0).Version}, Revision: 1}
	if _, err := f.db.Collection(notifications.StatesCollection).InsertOne(ctx, state); err != nil {
		t.Fatal(err)
	}
	_, err := coll.InsertOne(ctx, bson.M{"id": "abee-report", "object_type": "requirement", "object_id": "requirement-119", "item_type": "comment", "author": bson.M{"id": "abee", "type": "system"}, "origin": bson.M{"type": "task_progress_comment"}, "mentions": bson.A{bson.M{"user_id": "me"}}, "content": bson.M{"raw": "needle report"}, "occurred_at": notificationFixtureTime(200, 0), "sequence": 200})
	if err != nil {
		t.Fatal(err)
	}
	expected[notifications.Key("abee", "requirement", "requirement-119", "")] = true
	expected[notifications.Key("collaboration", "requirement", "requirement-118", "legacy")] = true
	expectSQL := func() {
		f.mock.ExpectQuery(`SELECT c.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id", "root_id", "requirement_id", "author", "author_id", "preview", "at", "read", "matches"}).AddRow("legacy", "legacy", "requirement-118", "Old", "old", "neutral preview", notificationFixtureTime(50, 0), false, true))
		f.mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		f.mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		f.mock.ExpectQuery(`SELECT u.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
	path := "/api/notifications?q=needle&scope=inbox&category=all"
	expectSQL()
	status, response, _ := f.request(t, "GET", path, nil)
	if status != 200 {
		t.Fatal(status, response)
	}
	data := response["data"].(map[string]any)
	if data["total"] != float64(100) || !reflect.DeepEqual(data["counts"], map[string]any{"all": float64(100), "collaboration": float64(99), "abee": float64(1), "system": float64(0)}) {
		t.Fatal(data)
	}
	ids := map[string]bool{}
	lastVersion := "~"
	for {
		for _, item := range data["items"].([]any) {
			g := item.(map[string]any)
			id := g["id"].(string)
			version := g["version"].(string)
			if ids[id] || version > lastVersion {
				t.Fatal("duplicate or reordered item", id)
			}
			ids[id] = true
			lastVersion = version
		}
		cursor := data["nextCursor"].(string)
		if cursor == "" {
			break
		}
		expectSQL()
		status, response, _ = f.request(t, "GET", path+"&cursor="+cursor+"&snapshotToken="+url.QueryEscape(data["snapshotToken"].(string)), nil)
		if status != 200 {
			t.Fatal(status, response)
		}
		data = response["data"].(map[string]any)
	}
	if !reflect.DeepEqual(ids, expected) {
		t.Fatalf("membership changed got=%d expected=%d", len(ids), len(expected))
	}
	expectSQL()
	status, response, _ = f.request(t, "GET", "/api/notifications?q=needle&category=abee", nil)
	if status != 200 {
		t.Fatal(status, response)
	}
	data = response["data"].(map[string]any)
	if data["total"] != float64(1) || data["counts"].(map[string]any)["all"] != float64(100) {
		t.Fatal("category count semantics changed", data)
	}
	expectSQL()
	status, response, _ = f.request(t, "GET", "/api/notifications?q=needle&scope=archived", nil)
	if status != 200 {
		t.Fatal(status, response)
	}
	if response["data"].(map[string]any)["total"] != float64(1) {
		t.Fatal(response)
	}
	for _, tc := range []struct {
		suffix string
		total  float64
	}{
		{"&includeArchived=true", 101},
		{"&unread=true", 100},
		{"&authorIds=old", 1},
		{"&objectTypes=task", 0},
		{"&projectIds=unrelated", 0},
		{"&startAt=" + strconv.FormatInt(notificationFixtureTime(150, 0).UnixMilli(), 10), 1},
		{"&endAt=" + strconv.FormatInt(notificationFixtureTime(100, 0).UnixMilli(), 10), 1},
	} {
		expectSQL()
		status, response, _ = f.request(t, "GET", path+tc.suffix, nil)
		if status != 200 || response["data"].(map[string]any)["total"] != tc.total {
			t.Fatal(tc.suffix, status, response)
		}
	}

	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationUnreadCountsHTTPPreservesListAndFilters(t *testing.T) {
	f := newNotificationTargetFixture(t, 60)
	notificationSearchServer(t, f)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		target := fixtureTarget(i)
		state := notifications.State{ID: notifications.Key("me", target.ID), UserID: "me", GroupID: target.ID, Revision: 1}
		if i == 0 {
			state.ReadThrough = target.Version
		} else {
			state.ArchiveThrough = target.Version
		}
		if _, err := f.db.Collection(notifications.StatesCollection).InsertOne(ctx, state); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.Collection("activity_comments").UpdateOne(ctx, bson.M{"id": "message-2"}, bson.M{"$set": bson.M{"author": bson.M{"id": "abee", "type": "system"}, "origin": bson.M{"type": "task_progress_comment"}}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query               string
		total, unread, page int
	}{
		{"", 59, 58, 50}, {"category=abee", 1, 58, 1}, {"unread=true", 58, 58, 50},
		{"scope=archived", 1, 1, 1}, {"includeArchived=true", 60, 59, 50}, {"q=requirement-0", 1, 0, 1},
	} {
		f.expectListSQL()
		status, response, _ := f.request(t, "GET", "/api/notifications?"+tc.query, nil)
		if status != 200 {
			t.Fatal(status, response)
		}
		data := response["data"].(map[string]any)
		abee := 0
		if tc.unread > 1 {
			abee = 1
		}
		if data["total"] != float64(tc.total) || len(data["items"].([]any)) != tc.page || !reflect.DeepEqual(data["unreadCounts"], map[string]any{"all": float64(tc.unread), "collaboration": float64(tc.unread - abee), "abee": float64(abee), "system": float64(0)}) {
			t.Fatal(tc.query, data)
		}
	}
}
