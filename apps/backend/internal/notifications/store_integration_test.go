package notifications

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNotificationMongoStateAndSnapshotContract(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set NOTIFICATIONS_TEST_MONGO_URI to an isolated local MongoDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_test_" + uuid.NewString())
	defer db.Drop(ctx)
	store := Store{DB: db}
	if err = EnsureIndexes(ctx, db); err != nil {
		t.Fatal(err)
	}
	group := Group{ID: "g", Version: "002", UnreadVersion: "001"}
	next, err := Apply(State{}, group, group.Target(), "archive", "operation-1")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Save(ctx, "u", "g", State{}, next); err != nil {
		t.Fatal(err)
	}
	if err = store.Save(ctx, "u", "g", State{}, next); !errors.Is(err, ErrConflict) {
		t.Fatalf("CAS: %v", err)
	}
	states, err := store.States(ctx, "u", []Group{group})
	if err != nil || !group.WithState(states["g"]).Archived {
		t.Fatal(states, err)
	}
	other, err := store.States(ctx, "other", []Group{group})
	if err != nil || len(other) != 0 {
		t.Fatal(other, err)
	}
	snap, err := store.Snapshot(ctx, "u", []Group{group.WithState(next)})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.LoadSnapshot(ctx, "u", snap.ID)
	if err != nil || saved.Items[0].UnreadVersion != "001" || saved.Items[0].Revision != 1 {
		t.Fatal(saved, err)
	}
	if _, err = store.LoadSnapshot(ctx, "other", snap.ID); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	locator := Group{ID: Key("collaboration", "requirement", "req", "root"), Category: "collaboration", ObjectType: "requirement", ObjectID: "req", RootID: "root", RootType: "comment", Version: "002"}
	locatorSnap, err := store.Snapshot(ctx, "u", []Group{locator})
	if err != nil {
		t.Fatal(err)
	}
	locators, err := store.SnapshotScopes(ctx, "u", []string{locator.ID, "missing"})
	if err != nil || len(locators) != 1 || locators[0].ObjectID != "req" {
		t.Fatal(locators, err)
	}
	if other, err := store.SnapshotScopes(ctx, "other", []string{locator.ID}); err != nil || len(other) != 0 {
		t.Fatal("foreign scope", other, err)
	}
	// A failed publication can leave chunks behind; they must never become locators.
	if _, err = store.DB.Collection(SnapshotManifestsCollection).DeleteOne(ctx, bson.M{"_id": locatorSnap.ID}); err != nil {
		t.Fatal(err)
	}
	if orphan, err := store.SnapshotScopes(ctx, "u", []string{locator.ID}); err != nil || len(orphan) != 0 {
		t.Fatal("orphan scope", orphan, err)
	}
	// A large inbox must not hit MongoDB's single-document limit. Keep ordering
	// and full scopes intact so subsequent pages still recheck current access.
	large := make([]Group, 5101)
	for i := range large {
		large[i] = Group{ID: fmt.Sprint(i), Version: "v", Preview: strings.Repeat("x", 4000)}
	}
	largeSnap, err := store.Snapshot(ctx, "u", large)
	if err != nil {
		t.Fatal("large snapshot", err)
	}
	chunk, err := db.Collection(SnapshotChunksCollection).FindOne(ctx, bson.M{"snapshotId": largeSnap.ID, "offset": 0}).Raw()
	if err != nil || len(chunk) > 100000 {
		t.Fatalf("snapshot unnecessarily duplicates display payload: %d %v", len(chunk), err)
	}
	loaded, err := store.LoadSnapshot(ctx, "u", largeSnap.ID)
	if err != nil || len(loaded.Items) != len(large) || loaded.Items[5100].ID != "5100" {
		t.Fatalf("large snapshot lost items: %d %v", len(loaded.Items), err)
	}
	for _, offset := range []int{0, 49, 50, 5000, 5100, 5101} {
		page, err := store.LoadSnapshotRange(ctx, "u", largeSnap.ID, offset, 50)
		if err != nil || page.Total != len(large) || len(page.Items) != min(50, len(large)-offset) {
			t.Fatalf("range %d: %d %v", offset, len(page.Items), err)
		}
		for i, g := range page.Items {
			if g.ID != fmt.Sprint(offset+i) {
				t.Fatal("page order changed", offset, i, g.ID)
			}
		}
	}
	for _, offset := range []int{-1, 5102} {
		if _, err := store.LoadSnapshotRange(ctx, "u", largeSnap.ID, offset, 50); !errors.Is(err, ErrInvalidPage) {
			t.Fatal("invalid page", err)
		}
	}
	if _, err := store.LoadSnapshotRange(ctx, "other", largeSnap.ID, 0, 50); !errors.Is(err, ErrExpired) {
		t.Fatal("cross-user page", err)
	}
	// Pre-upgrade snapshots remain readable, including arbitrary cursor offsets.
	legacy := Snapshot{ID: "legacy", UserID: "u", ExpiresAt: time.Now().Add(time.Minute), Items: large[:100]}
	if _, err := db.Collection(SnapshotsCollection).InsertOne(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	page, err := store.LoadSnapshotRange(ctx, "u", legacy.ID, 49, 50)
	if err != nil || page.Total != 100 || len(page.Items) != 50 || page.Items[49].ID != "98" {
		t.Fatal("legacy page", err)
	}
	if _, err := db.Collection(SnapshotChunksCollection).DeleteOne(ctx, bson.M{"snapshotId": largeSnap.ID, "offset": 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadSnapshotRange(ctx, "u", largeSnap.ID, 49, 50); !errors.Is(err, ErrExpired) {
		t.Fatal("partial snapshot accepted", err)
	}
}
