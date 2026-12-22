package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

func TestNotificationUnreadIndicatorHTTPLargeAllRead(t *testing.T) {
	const total, recent = 5105, 2100
	f := newNotificationTargetFixture(t, total)
	ctx := context.Background()
	f.mu.Lock()
	f.captureAggregate = true
	f.mu.Unlock()
	tasks := &summaryTasks{batchWorkItemsModel: &batchWorkItemsModel{rows: map[string]*model.WorkItems{}}}
	f.s.WorkItemsModel = tasks
	activity := f.db.Collection("activity_comments")
	if _, err := activity.UpdateMany(ctx, bson.M{}, bson.M{"$set": bson.M{
		"object_type": "task",
		"author":      bson.M{"id": "abee", "type": "system"},
		"origin":      bson.M{"type": "task_progress_daily"},
		"mentions":    bson.A{},
	}}); err != nil {
		t.Fatal(err)
	}
	indexes := []mongo.IndexModel{
		{Keys: bson.D{{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1}, {Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}}},
		{Keys: bson.D{{Key: "mentions.user_id", Value: 1}, {Key: "occurred_at", Value: -1}}},
		{Keys: bson.D{{Key: "reply_to_author.id", Value: 1}, {Key: "occurred_at", Value: -1}}},
		{Keys: bson.D{{Key: "parent_item_id", Value: 1}, {Key: "occurred_at", Value: -1}}},
	}
	if _, err := activity.Indexes().CreateMany(ctx, indexes); err != nil {
		t.Fatal(err)
	}
	states := make([]any, 0, total)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("message-%d", i)
		objectID := fmt.Sprintf("requirement-%d", i)
		groupID := notifications.Key("abee", "task", objectID, "")
		tasks.rows[objectID] = &model.WorkItems{Id: objectID, RequirementId: objectID, AssigneeUserId: sql.NullString{String: "me", Valid: true}}
		states = append(states, bson.M{"_id": notifications.Key("me", groupID), "userId": "me", "groupId": groupID, "readThrough": notifications.Version(now, 0, id)})
	}
	if _, err := f.db.Collection(notifications.StatesCollection).InsertMany(ctx, states); err != nil {
		t.Fatal(err)
	}
	if _, err := activity.UpdateMany(ctx, bson.M{"sequence": bson.M{"$gt": recent}}, bson.M{"$set": bson.M{"occurred_at": now.Add(-16 * 24 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	check := func(path string, handler http.HandlerFunc) map[string]any {
		t.Helper()
		assigned := sqlmock.NewRows([]string{"id"})
		for i := 0; i < total; i++ {
			assigned.AddRow(fmt.Sprintf("requirement-%d", i))
		}
		f.mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WithArgs("me").WillReturnRows(assigned)
		f.mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WithArgs("me").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		f.mock.ExpectQuery(`SELECT c.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		f.mock.ExpectQuery(`SELECT u.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		f.mu.Lock()
		f.counts = map[string]int{}
		f.lastAggregate = nil
		f.mu.Unlock()
		f.rows.requested = nil
		tasks.projected = 0
		r := httptest.NewRequest(http.MethodGet, path, nil)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
		w := httptest.NewRecorder()
		started := time.Now()
		handler(w, r.WithContext(ctx))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var response struct {
			Data map[string]any
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s duration=%s requirement_permission_ids=%d task_permission_batches=%d mongo_commands=%v", path, time.Since(started), len(f.rows.requested), tasks.projected, f.counts)
		return response.Data
	}

	summary := check("/api/notifications/summary", ListNotificationsHandler(f.s))
	logIndicatorExplain(t, f, total, true)
	if summary["unreadCount"] != float64(0) || summary["hasRecentUnread"] != false || len(f.rows.requested) != total || tasks.projected != 1 {
		t.Fatalf("expected all-read baseline to load all %d permissions, got %v, %d", total, summary, len(f.rows.requested))
	}
	indicator := check("/api/notifications/unread-indicator", NotificationUnreadIndicatorHandler(f.s))
	logIndicatorExplain(t, f, recent, false)
	if indicator["hasUnread"] != false || len(indicator) != 1 || len(f.rows.requested) != 0 || tasks.projected != 0 {
		t.Fatalf("all read: got %v, permission IDs %d", indicator, len(f.rows.requested))
	}
	if f.counts["aggregate:activity_comments"] != 1 || f.counts["find:notification_states"] != 1 {
		t.Fatalf("expected one aggregation and one state lookup, got %v", f.counts)
	}

	for _, i := range []int{total - 1, 0} {
		if _, err := f.db.Collection(notifications.StatesCollection).UpdateOne(ctx, bson.M{"groupId": states[i].(bson.M)["groupId"]}, bson.M{"$set": bson.M{"manualUnread": true}}); err != nil {
			t.Fatal(err)
		}
		indicator = check("/api/notifications/unread-indicator", NotificationUnreadIndicatorHandler(f.s))
		if indicator["hasUnread"] != (i == 0) {
			t.Fatalf("manual unread %d: got %v", i, indicator)
		}
	}
	if len(f.rows.requested) != 1 {
		t.Fatalf("expected permission check for the single unread group, got %v", f.rows.requested)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func logIndicatorExplain(t *testing.T, f *notificationTargetFixture, wantGroups int, wantSort bool) {
	t.Helper()
	f.mu.Lock()
	pipeline := f.lastAggregate.Lookup("pipeline")
	f.mu.Unlock()
	var plan struct {
		Stages []bson.M `bson:"stages"`
	}
	err := f.db.RunCommand(context.Background(), bson.D{
		{Key: "explain", Value: bson.D{
			{Key: "aggregate", Value: "activity_comments"},
			{Key: "pipeline", Value: pipeline},
			{Key: "cursor", Value: bson.M{}},
			{Key: "allowDiskUse", Value: true},
		}},
		{Key: "verbosity", Value: "executionStats"},
	}).Decode(&plan)
	if err != nil {
		t.Fatal(err)
	}
	var groups int64
	sorted := false
	for _, stage := range plan.Stages {
		if stage["$sort"] != nil {
			sorted = true
		}
		if stage["$group"] != nil {
			groups, _ = stage["nReturned"].(int64)
		}
	}
	var examined int64
	var collectDocuments func(any)
	collectDocuments = func(value any) {
		switch value := value.(type) {
		case bson.M:
			if stats, ok := value["executionStats"].(bson.M); ok {
				switch scanned := stats["totalDocsExamined"].(type) {
				case int32:
					examined += int64(scanned)
				case int64:
					examined += scanned
				}
				return
			}
			for _, field := range value {
				collectDocuments(field)
			}
		case bson.A:
			for _, item := range value {
				collectDocuments(item)
			}
		case []bson.M:
			for _, item := range value {
				collectDocuments(item)
			}
		}
	}
	collectDocuments(plan.Stages)
	t.Logf("execution plan: sort=%t, documents examined=%d, grouped conversations=%d", sorted, examined, groups)
	if sorted != wantSort || groups != int64(wantGroups) {
		t.Fatalf("unexpected aggregation shape: sort=%t groups=%d", sorted, groups)
	}
}

func TestNotificationUnreadIndicatorHTTPWindowArchiveAndRevocation(t *testing.T) {
	f := newNotificationTargetFixture(t, 1)
	ctx := context.Background()
	activity := f.db.Collection("activity_comments")
	old := time.Now().Add(-16 * 24 * time.Hour)
	recent := time.Now().Add(-14 * 24 * time.Hour).Truncate(time.Millisecond)
	if _, err := activity.UpdateOne(ctx, bson.M{"id": "message-0"}, bson.M{"$set": bson.M{
		"occurred_at": old,
		"author":      bson.M{"id": "me", "type": "user"},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := activity.InsertOne(ctx, bson.M{
		"id": "reply", "item_type": "reply", "parent_item_type": "comment", "parent_item_id": "message-0",
		"object_type": "requirement", "object_id": "requirement-0", "occurred_at": recent, "sequence": 2,
		"author": bson.M{"id": "other", "type": "user"}, "workbench_read_by": bson.A{"me"},
	}); err != nil {
		t.Fatal(err)
	}
	get := func(path string, handler http.HandlerFunc) map[string]any {
		t.Helper()
		f.expectListSQL()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var response struct {
			Data map[string]any
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.Data
	}
	assertIndicator := func(want bool) {
		t.Helper()
		dot := get("/api/notifications/unread-indicator", NotificationUnreadIndicatorHandler(f.s))
		full := get("/api/notifications/summary", ListNotificationsHandler(f.s))
		if dot["hasUnread"] != want || full["hasRecentUnread"] != want {
			t.Fatalf("want indicator %v, got %v and %v", want, dot, full)
		}
	}
	assertIndicator(false) // The old unread root stays outside the indicator even though its reply is recent.
	if _, err := activity.UpdateOne(ctx, bson.M{"id": "reply"}, bson.M{"$unset": bson.M{"workbench_read_by": ""}}); err != nil {
		t.Fatal(err)
	}
	assertIndicator(true) // A recent implicit reply can notify the author of an old discussion.

	groupID := notifications.Key("collaboration", "requirement", "requirement-0", "message-0")
	if _, err := f.db.Collection(notifications.StatesCollection).InsertOne(ctx, bson.M{
		"_id": notifications.Key("me", groupID), "userId": "me", "groupId": groupID,
		"archiveThrough": notifications.Version(recent, 2, "reply"),
	}); err != nil {
		t.Fatal(err)
	}
	assertIndicator(false)
	// A later reply reopens the archived discussion.
	if _, err := activity.UpdateOne(ctx, bson.M{"id": "reply"}, bson.M{"$set": bson.M{"sequence": 3}}); err != nil {
		t.Fatal(err)
	}
	assertIndicator(true)
	delete(f.rows.rows, "requirement-0")
	assertIndicator(false)
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
