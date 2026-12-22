package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
)

// Real HTTP handlers and an isolated Mongo database; PostgreSQL and model reads
// are dependency fakes. Admin access must never expand the message recipients.
func TestNotificationAdminHTTPPermissions(t *testing.T) {
	f := newNotificationTargetFixture(t, 3)
	delete(f.rows.rows, "requirement-1") // deleted requirement
	_, err := f.db.Collection("activity_comments").UpdateOne(context.Background(), bson.M{"id": "message-2"}, bson.M{"$set": bson.M{"mentions": bson.A{bson.M{"user_id": "someone-else"}}}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		permission := map[string]interface{}{"is_system_admin": true}
		if r.URL.Query().Get("ordinary") == "true" {
			permission = map[string]interface{}{}
		}
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permission)
		r = r.WithContext(ctx)
		switch r.URL.Path {
		case "/api/notifications", "/api/notifications/summary":
			ListNotificationsHandler(f.s)(w, r)
		case "/api/notifications/actions":
			NotificationActionsHandler(f.s)(w, r)
		default:
			GetNotificationHandler(f.s)(w, pathvar.WithVars(r, map[string]string{"id": strings.TrimPrefix(r.URL.Path, "/api/notifications/")}))
		}
	}))
	t.Cleanup(f.server.Close)
	list := func(path string, want float64) {
		t.Helper()
		f.expectListSQL()
		status, response, _ := f.request(t, "GET", path, nil)
		if status != 200 {
			t.Fatal(status, response)
		}
		data := response["data"].(map[string]any)
		if strings.Contains(path, "/summary") {
			if data["unreadCount"] != want {
				t.Fatal(data)
			}
		} else if data["total"] != want || data["unreadCounts"].(map[string]any)["all"] != want {
			t.Fatal(data)
		}
	}
	list("/api/notifications", 1)
	list("/api/notifications/summary", 1)
	target := fixtureTarget(0)
	path := "/api/notifications/" + target.ID + "?sourceVersion=" + url.QueryEscape(target.Version)
	f.expectSQL(false)
	status, response, _ := f.request(t, "GET", path, nil)
	if status != 200 || response["data"].(map[string]any)["group"].(map[string]any)["id"] != target.ID {
		t.Fatal(status, response)
	}
	for _, action := range []string{"read", "unread", "archive", "restore"} {
		f.expectSQL(false)
		status, response, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: action, OperationID: "admin-" + action, Targets: []notifications.Target{target}})
		if status != 200 || actionResult(t, response)["status"] != "ok" {
			t.Fatal(status, response)
		}
		group := actionResult(t, response)["group"].(map[string]any)
		target.Revision = int64(group["revision"].(float64))
		want := float64(1)
		if action == "read" || action == "archive" {
			want = 0
		}
		list("/api/notifications/summary", want)
	}
	// A valid source version cannot authorize a deleted object or another user's message.
	for _, i := range []int{1, 2} {
		denied := fixtureTarget(i)
		f.expectSQL(false)
		status, response, _ = f.request(t, "GET", "/api/notifications/"+denied.ID+"?sourceVersion="+url.QueryEscape(denied.Version), nil)
		if status != 404 {
			t.Fatal(status, response)
		}
		f.expectSQL(false)
		status, response, _ = f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{Action: "read", OperationID: "denied-" + denied.ID, Targets: []notifications.Target{denied}})
		if status != 200 || actionResult(t, response)["status"] != "unavailable" {
			t.Fatal(status, response)
		}
	}
	// The same recipient, without admin or object access, remains denied on every endpoint.
	expectOrdinary := func() {
		f.mock.ExpectQuery(`SELECT DISTINCT requirement_id FROM "work_items"`).WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
		f.mock.ExpectQuery(`SELECT DISTINCT rn.requirement_id FROM requirement_node_members`).WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))
	}
	expectOrdinary()
	list("/api/notifications?ordinary=true", 0)
	expectOrdinary()
	list("/api/notifications/summary?ordinary=true", 0)
	f.expectSQL(false)
	expectOrdinary()
	status, response, _ = f.request(t, "GET", path+"&ordinary=true", nil)
	if status != 404 {
		t.Fatal(status, response)
	}
	f.expectSQL(false)
	expectOrdinary()
	status, response, _ = f.request(t, "POST", "/api/notifications/actions?ordinary=true", notificationActionRequest{Action: "read", OperationID: "ordinary", Targets: []notifications.Target{target}})
	if status != 200 || actionResult(t, response)["status"] != "unavailable" {
		t.Fatal(status, response)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
