package handler

import (
	"context"
	"net/url"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/notifications"
	"go.mongodb.org/mongo-driver/bson"
)

func TestNotificationTargetSnapshotLocatorFallback(t *testing.T) {
	f := newNotificationTargetFixture(t, 5)
	target := fixtureTarget(0)
	scope := notifications.Group{ID: target.ID, Category: "collaboration", ObjectType: "requirement", ObjectID: "requirement-0", RootID: "message-0", RootType: "comment", Version: target.Version}
	store := notifications.Store{DB: f.db}
	snap, err := store.Snapshot(context.Background(), "me", []notifications.Group{scope})
	if err != nil {
		t.Fatal(err)
	}
	// No source hint: use the owned published snapshot, not a full inbox scan.
	f.expectSQL(false)
	status, body, _ := f.request(t, "GET", "/api/notifications/"+target.ID, nil)
	if status != 200 {
		t.Fatal(status, body)
	}
	// A forged hint also falls back by actual requested ID, never authorizes its object.
	f.expectSQL(false)
	status, body, _ = f.request(t, "GET", "/api/notifications/"+target.ID+"?sourceVersion="+url.QueryEscape(fixtureTarget(1).Version), nil)
	if status != 200 || body["data"].(map[string]any)["group"].(map[string]any)["objectId"] != "requirement-0" {
		t.Fatal(status, body)
	}
	// Snapshot membership never grants current object permission.
	delete(f.rows.rows, "requirement-0")
	f.expectSQL(false)
	status, _, _ = f.request(t, "GET", "/api/notifications/"+target.ID, nil)
	if status == 200 {
		t.Fatal("snapshot bypassed permission loss")
	}
	// Expiration is enforced even before Mongo TTL physically removes records.
	_, err = f.db.Collection(notifications.SnapshotManifestsCollection).UpdateOne(context.Background(), bson.M{"_id": snap.ID}, bson.M{"$set": bson.M{"expiresAt": time.Now().Add(-time.Hour)}})
	if err != nil {
		t.Fatal(err)
	}
	f.expectSQL(true)
	f.request(t, "GET", "/api/notifications/"+target.ID, nil)
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationMixedTargetsKeepPartialResolution(t *testing.T) {
	f := newNotificationTargetFixture(t, 5)
	valid, legacy := fixtureTarget(0), fixtureTarget(1)
	legacy.Version = "" // Old/malformed client must retain the conflict result.
	f.expectSQL(false)  // The valid target keeps its scoped read.
	f.expectSQL(true)   // Only the unresolved target uses compatibility discovery.
	status, body, _ := f.request(t, "POST", "/api/notifications/actions", notificationActionRequest{
		Action: "read", OperationID: "mixed-target-operation", Targets: []notifications.Target{valid, legacy},
	})
	if status != 200 {
		t.Fatal(status, body)
	}
	results := body["data"].(map[string]any)["results"].([]any)
	if len(results) != 2 || results[0].(map[string]any)["status"] != "ok" || results[1].(map[string]any)["status"] != "conflict" {
		t.Fatal("partial resolution changed action results", results)
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
