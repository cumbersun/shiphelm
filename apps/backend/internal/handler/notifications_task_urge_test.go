package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
)

const fixtureUrgeID = "11111111-1111-4111-8111-111111111111"

var fixtureUrgeAt = time.Now().UTC().Truncate(time.Millisecond)

func expectUrges(f *notificationTargetFixture, n int, read bool, status string, target bool) {
	rows := sqlmock.NewRows([]string{"id", "work_item_id", "requirement_id", "requirement_no", "requirement_title", "task_title", "task_no", "task_status", "node_code", "author", "author_id", "created_at", "read"})
	for i := 0; i < n; i++ {
		id := fixtureUrgeID
		if i > 0 {
			id = fmt.Sprintf("11111111-1111-4111-8111-%012d", i)
		}
		rows.AddRow(id, "task", "requirement-0", "REQ-1", "需求", "开发任务", "WI-1", status, "development", "Sender", "sender", fixtureUrgeAt.Add(-time.Duration(i)*time.Second), read)
	}
	query := f.mock.ExpectQuery(`SELECT u.id::text.*FROM task_urges u`)
	if target {
		query.WithArgs("me", sqlmock.AnyArg(), fixtureUrgeID)
	} else {
		query.WithArgs("me", sqlmock.AnyArg())
	}
	query.WillReturnRows(rows)
}
func urgeGroup(t *testing.T, body map[string]any) notifications.Group {
	t.Helper()
	var detail struct{ Group notifications.Group }
	b, _ := json.Marshal(body["data"])
	if err := json.Unmarshal(b, &detail); err != nil {
		t.Fatal(err)
	}
	return detail.Group
}
func TestTaskUrgeNotificationDetail(t *testing.T) {
	f := newNotificationTargetFixture(t, 1)
	expectUrges(f, 1, true, "completed", true)
	status, body, _ := f.request(t, "GET", "/api/notifications/task_urge:"+fixtureUrgeID, nil)
	if status != 200 {
		t.Fatalf("task urge must be available in message center: %d %v", status, body)
	}
	g := urgeGroup(t, body)
	if g.ID != fixtureUrgeID || g.Unread || g.Kind != "task_urge" || g.Reason != "task_urge" || !g.TaskCompleted || g.ObjectID != "task" || g.Category != "collaboration" {
		t.Fatal(g)
	}
	data := body["data"].(map[string]any)
	if data["canReply"] != false || len(data["items"].([]any)) != 0 {
		t.Fatal(data)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counts["aggregate:activity_comments"] != 0 {
		t.Fatal("urge detail aggregated activities", f.counts)
	}
}
func TestTaskUrgeNotificationReadArchiveUndoAndLegacyLink(t *testing.T) {
	f := newNotificationTargetFixture(t, 1)
	path := "/api/notifications/task_urge:" + fixtureUrgeID
	expectUrges(f, 1, true, "pending", true)
	_, body, _ := f.request(t, "GET", path, nil)
	g := urgeGroup(t, body)
	for i, action := range []string{"unread", "archive", "undo", "read"} {
		expectUrges(f, 1, true, "pending", true)
		payload := map[string]any{"action": action, "operationId": fmt.Sprintf("operation-%d", i), "targets": []notifications.Target{g.Target()}}
		if action == "undo" {
			payload["undoOperationId"] = "operation-1"
		}
		code, body, _ := f.request(t, "POST", "/api/notifications/actions", payload)
		if code != 200 {
			t.Fatal(code, body)
		}
		result := actionResult(t, body)
		if result["status"] != "ok" {
			t.Fatal(result)
		}
		bytes, _ := json.Marshal(result["group"])
		json.Unmarshal(bytes, &g)
		if g.Unread != (action != "read") || g.Archived != (action == "archive") {
			t.Fatal(action, g)
		}
	}
	// Manual unread overrides old PG read_at; an old link subsequently reads it.
	expectUrges(f, 1, true, "pending", true)
	_, body, _ = f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "unread", "operationId": "make-unread", "targets": []notifications.Target{g.Target()}})
	if actionResult(t, body)["status"] != "ok" {
		t.Fatal(body)
	}
	f.mock.ExpectExec(`UPDATE task_urges SET read_at`).WillReturnResult(sqlmock.NewResult(0, 1))
	f.mock.ExpectQuery(`SELECT created_at FROM task_urges`).WithArgs(fixtureUrgeID, "me").WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(fixtureUrgeAt))
	found, err := markTaskUrgeRead(context.Background(), f.s, "me", fixtureUrgeID)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	expectUrges(f, 1, true, "pending", true)
	_, body, _ = f.request(t, "GET", path, nil)
	if urgeGroup(t, body).Unread {
		t.Fatal("legacy link did not mark center read", body)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestTaskUrgeNotificationPagingSummarySearchAndRevocation(t *testing.T) {
	f := newNotificationTargetFixture(t, 1)
	f.mock.MatchExpectationsInOrder(false)
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
		r = r.WithContext(ctx)
		if r.URL.Path == "/api/notifications/actions" {
			NotificationActionsHandler(f.s)(w, r)
		} else if r.URL.Path == "/api/notifications" || strings.HasSuffix(r.URL.Path, "/summary") {
			ListNotificationsHandler(f.s)(w, r)
		} else {
			GetNotificationHandler(f.s)(w, pathvar.WithVars(r, map[string]string{"id": strings.TrimPrefix(r.URL.Path, "/api/notifications/")}))
		}
	}))
	t.Cleanup(f.server.Close)
	list := func(path string) map[string]any {
		f.expectSQL(true)
		expectUrges(f, 53, false, "pending", false)
		code, body, _ := f.request(t, "GET", path, nil)
		if code != 200 {
			t.Fatal(code, body)
		}
		return body["data"].(map[string]any)
	}
	first := list("/api/notifications?category=collaboration&q=" + url.QueryEscape("催了"))
	if first["total"] != float64(53) || len(first["items"].([]any)) != 50 {
		t.Fatal(first)
	}
	if first["unreadCounts"].(map[string]any)["collaboration"] != float64(53) {
		t.Fatal(first)
	}
	for _, item := range first["items"].([]any) {
		g := item.(map[string]any)
		if strings.Contains(g["id"].(string), ":") || g["kind"] != "task_urge" {
			t.Fatal(g)
		}
	}
	second := list("/api/notifications?category=collaboration&q=" + url.QueryEscape("催了") + "&snapshotToken=" + first["snapshotToken"].(string) + "&cursor=50")
	if len(second["items"].([]any)) != 3 {
		t.Fatal(second)
	}
	// The incremental endpoint rechecks only the three urge IDs in this page.
	pageRows := sqlmock.NewRows([]string{"id", "work_item_id", "requirement_id", "task_title", "created_at"})
	for i := 50; i < 53; i++ {
		pageRows.AddRow(fmt.Sprintf("11111111-1111-4111-8111-%012d", i), "task", "requirement-0", "开发任务", fixtureUrgeAt.Add(-time.Duration(i)*time.Second))
	}
	f.mock.ExpectQuery(`SELECT u.id::text.*AND u.id IN`).WithArgs("me", sqlmock.AnyArg(), "11111111-1111-4111-8111-000000000050", "11111111-1111-4111-8111-000000000051", "11111111-1111-4111-8111-000000000052").WillReturnRows(pageRows)
	code, pageBody, _ := f.request(t, "GET", "/api/notifications?pageOnly=true&snapshotToken="+first["snapshotToken"].(string)+"&cursor=50", nil)
	if code != 200 || len(pageBody["data"].(map[string]any)["items"].([]any)) != 3 {
		t.Fatal(code, pageBody)
	}
	for _, item := range pageBody["data"].(map[string]any)["items"].([]any) {
		g := item.(map[string]any)
		if strings.Contains(g["id"].(string), ":") || g["kind"] != "task_urge" {
			t.Fatal(g)
		}
	}
	summary := list("/api/notifications/summary")
	if summary["unreadCount"] != float64(54) {
		t.Fatal(summary)
	}
	var firstGroup notifications.Group
	bytes, _ := json.Marshal(first["items"].([]any)[0])
	json.Unmarshal(bytes, &firstGroup)
	expectUrges(f, 1, false, "pending", true)
	status, actionBody, _ := f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "archive", "operationId": "archive-before-count", "targets": []notifications.Target{firstGroup.Target()}})
	if status != 200 || actionResult(t, actionBody)["status"] != "ok" {
		t.Fatal(status, actionBody)
	}
	summary = list("/api/notifications/summary")
	if summary["unreadCount"] != float64(53) {
		t.Fatal("archive must remove urge from unread total", summary)
	}
	delete(f.rows.rows, "requirement-0")
	expectUrges(f, 1, false, "pending", true)
	code, body, _ := f.request(t, "GET", "/api/notifications/task_urge:"+fixtureUrgeID, nil)
	if code != 404 {
		t.Fatal("revoked permission was visible", code, body)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// The HTTP contract uses a public identity, while existing Mongo state stays
// under the old key. SQL source reads are isolated; Mongo persistence is real.
func TestTaskUrgePublicIdentityAndHistoricalState(t *testing.T) {
	f := newNotificationTargetFixture(t, 1)
	oldID := taskUrgeNotificationPrefix + fixtureUrgeID
	version := notifications.Version(fixtureUrgeAt, 0, fixtureUrgeID)
	store := notifications.Store{DB: f.db}
	historical := notifications.State{Value: notifications.Value{ReadThrough: version, ArchiveThrough: version}, Revision: 2, Operation: "historical-archive", Action: "archive", OperationVersion: version}
	if err := store.Save(context.Background(), "me", oldID, notifications.State{}, historical); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fixtureUrgeID + "?kind=task_urge", oldID, "task_urge%3A" + fixtureUrgeID} {
		expectUrges(f, 1, false, "pending", true)
		code, body, _ := f.request(t, "GET", "/api/notifications/"+path, nil)
		if code != 200 {
			t.Fatalf("%s: %d %v", path, code, body)
		}
		g := urgeGroup(t, body)
		if g.ID != fixtureUrgeID || g.Kind != "task_urge" || g.Unread || !g.Archived || g.Revision != 2 {
			t.Fatal(g)
		}
	}
	revision := int64(2)
	for i, action := range []string{"restore", "unread", "read", "archive", "undo"} {
		expectUrges(f, 1, false, "pending", true)
		target := map[string]any{"id": fixtureUrgeID, "kind": "task_urge", "version": version, "revision": revision}
		if action == "read" {
			target["id"] = oldID
			delete(target, "kind")
		}
		payload := map[string]any{"action": action, "operationId": fmt.Sprintf("public-action-%d", i), "targets": []any{target}}
		if action == "undo" {
			payload["undoOperationId"] = "public-action-3"
		}
		code, body, _ := f.request(t, "POST", "/api/notifications/actions", payload)
		result := actionResult(t, body)
		if code != 200 || result["status"] != "ok" || result["id"] != fixtureUrgeID || result["kind"] != "task_urge" {
			t.Fatal(code, body)
		}
		raw, _ := json.Marshal(result["group"])
		var g notifications.Group
		if err := json.Unmarshal(raw, &g); err != nil {
			t.Fatal(err)
		}
		revision++
		if g.ID != fixtureUrgeID || g.Revision != revision || g.Unread != (action == "unread") || g.Archived != (action == "archive") {
			t.Fatal(action, g)
		}
	}
	// A pre-upgrade snapshot still contains the old internal ID.
	snap, err := store.Snapshot(context.Background(), "me", []notifications.Group{{ID: oldID, Kind: "task_urge", Version: version, Revision: revision}})
	if err != nil {
		t.Fatal(err)
	}
	expectUrges(f, 1, false, "pending", true)
	code, body, _ := f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "read", "operationId": "old-snapshot-read", "snapshotToken": snap.ID})
	if code != 200 || actionResult(t, body)["status"] != "ok" || actionResult(t, body)["id"] != fixtureUrgeID {
		t.Fatal(code, body)
	}
	revision++
	states, err := store.States(context.Background(), "me", []notifications.Group{{ID: oldID}})
	if err != nil || states[oldID].Revision != revision || states[oldID].ArchiveThrough != "" || states[oldID].ManualUnread {
		t.Fatal(states, err)
	}
	count, err := f.db.Collection(notifications.StatesCollection).CountDocuments(context.Background(), bson.M{})
	if err != nil || count != 1 {
		t.Fatalf("historical state forked: count=%d err=%v", count, err)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTaskUrgePublicIdentityValidationAndPermission(t *testing.T) {
	f := newNotificationTargetFixture(t, 1)
	for _, path := range []string{"bad?kind=task_urge", fixtureUrgeID + "?kind=unknown", "task_urge:bad", "task_urge:" + fixtureUrgeID + "?kind=unknown"} {
		code, body, _ := f.request(t, "GET", "/api/notifications/"+path, nil)
		if code != 400 {
			t.Fatal(path, code, body)
		}
	}
	for _, target := range []map[string]any{{"id": "bad", "kind": "task_urge"}, {"id": fixtureUrgeID, "kind": "unknown"}} {
		code, body, _ := f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "read", "operationId": "invalid-identity", "targets": []any{target}})
		if code != 400 {
			t.Fatal(code, body)
		}
	}
	delete(f.rows.rows, "requirement-0")
	expectUrges(f, 1, false, "pending", true)
	code, body, _ := f.request(t, "GET", "/api/notifications/"+fixtureUrgeID+"?kind=task_urge", nil)
	if code != 404 {
		t.Fatal("kind must not grant access", code, body)
	}
	expectUrges(f, 1, false, "pending", true)
	code, body, _ = f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "read", "operationId": "revoked-identity", "targets": []any{map[string]any{"id": fixtureUrgeID, "kind": "task_urge", "version": "v"}}})
	result := actionResult(t, body)
	if code != 200 || result["status"] != "unavailable" || result["id"] != fixtureUrgeID || result["kind"] != "task_urge" {
		t.Fatal(code, body)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTaskUrgePublicIdentityRejectsUnsupportedOperations(t *testing.T) {
	for _, endpoint := range []string{"reports", "attachments/file", "replies"} {
		t.Run(endpoint, func(t *testing.T) {
			f := newNotificationTargetFixture(t, 1)
			relatedTargetServer(t, f)
			expectUrges(f, 1, false, "pending", true)
			method := "GET"
			var payload any
			if endpoint == "replies" {
				method = "POST"
				payload = map[string]any{"content": "reply", "contentFormat": "markdown", "targetId": fixtureUrgeID, "targetType": "comment"}
			}
			code, body, _ := f.request(t, method, "/api/notifications/"+fixtureUrgeID+"/"+endpoint+"?kind=task_urge", payload)
			if code != 400 || body["message"] != "催办消息不支持此操作，请前往任务处理" {
				t.Fatal(code, body)
			}
			if err := f.mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
