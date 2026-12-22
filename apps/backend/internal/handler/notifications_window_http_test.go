package handler

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNotificationWindowHTTPLargeInbox(t *testing.T) {
	f := newNotificationTargetFixture(t, 5105)
	f.mock.MatchExpectationsInOrder(false)
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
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
	ctx := context.Background()
	// Expired notifications include unread items; neither list nor summary may count them.
	_, err := f.db.Collection("activity_comments").UpdateMany(ctx, bson.M{"id": bson.M{"$in": []string{"message-0", "message-1"}}}, bson.M{"$set": bson.M{"occurred_at": time.Now().Add(-61 * 24 * time.Hour)}})
	if err != nil {
		t.Fatal(err)
	}
	f.expectListSQL()
	status, response, _ := f.request(t, "GET", "/api/notifications", nil)
	if status != 200 {
		t.Fatal(status, response)
	}
	first := response["data"].(map[string]any)
	if first["total"] != float64(5103) || first["unreadCount"] != float64(5103) {
		t.Fatal("window counts", first["total"], first["unreadCount"])
	}
	token := first["snapshotToken"].(string)
	seen := map[string]bool{}
	page := first
	for {
		for _, raw := range page["items"].([]any) {
			id := raw.(map[string]any)["id"].(string)
			if seen[id] {
				t.Fatal("duplicate across pages", id)
			}
			seen[id] = true
		}
		cursor, _ := page["nextCursor"].(string)
		if cursor == "" {
			break
		}
		f.expectSQL(false)
		status, response, _ = f.request(t, "GET", "/api/notifications?pageOnly=true&snapshotToken="+url.QueryEscape(token)+"&cursor="+cursor, nil)
		if status != 200 {
			t.Fatal(status, response)
		}
		page = response["data"].(map[string]any)
	}
	if len(seen) != 5103 {
		t.Fatal("missing pages", len(seen))
	}
	f.expectListSQL()
	status, response, _ = f.request(t, "GET", "/api/notifications/summary", nil)
	if status != 200 || response["data"].(map[string]any)["unreadCount"] != float64(5103) {
		t.Fatal(status, response)
	}
	// Archive remains separate from read and affects the whole-scope counter.
	target := fixtureTarget(3)
	f.expectSQL(false)
	status, response, _ = f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "archive", "operationId": "window-archive", "targets": []notifications.Target{target}})
	if status != 200 || actionResult(t, response)["status"] != "ok" {
		t.Fatal(status, response)
	}
	f.expectListSQL()
	status, response, _ = f.request(t, "GET", "/api/notifications?scope=archived", nil)
	if status != 200 || response["data"].(map[string]any)["total"] != float64(1) {
		t.Fatal(status, response)
	}
	// Expired direct targets cannot be used to bypass the window.
	f.expectSQL(false)
	expired := fixtureTarget(0)
	status, response, _ = f.request(t, "GET", fmt.Sprintf("/api/notifications/%s?sourceVersion=%s", expired.ID, url.QueryEscape(expired.Version)), nil)
	if status != 404 {
		t.Fatal("expired detail", status, response)
	}
	// All-read still includes unloaded pages beyond 5,000. The separately
	// archived item's newer revision must conflict rather than be overwritten.
	f.expectSQL(false)
	status, response, _ = f.request(t, "POST", "/api/notifications/actions", map[string]any{"action": "read", "operationId": "window-all-read", "snapshotToken": token})
	if status != 200 {
		t.Fatal(status, response)
	}
	results := response["data"].(map[string]any)["results"].([]any)
	ok, conflicts := 0, 0
	for _, raw := range results {
		switch raw.(map[string]any)["status"] {
		case "ok":
			ok++
		case "conflict":
			conflicts++
		default:
			t.Fatal("unexpected all-read result", raw)
		}
	}
	if ok != 5102 || conflicts != 1 {
		t.Fatal("incomplete all-read", ok, conflicts)
	}
	f.expectListSQL()
	status, response, _ = f.request(t, "GET", "/api/notifications/summary", nil)
	if status != 200 || response["data"].(map[string]any)["unreadCount"] != float64(0) {
		t.Fatal(status, response)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
