package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.mongodb.org/mongo-driver/mongo/options"
	"os"
	"reflect"
	"testing"
)

func TestNotificationTargetResolutionAndAggregation(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("local Mongo required")
	}
	ctx := context.Background()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_test_" + uuid.NewString())
	defer db.Drop(ctx)
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db})
	now := notificationFixtureTime(100, 0)
	makeDoc := func(id, obj string, seq int64) activityCommentDocument {
		return activityCommentDocument{ID: id, ObjectType: "task", ObjectID: obj, ItemType: "comment", Author: activityEventActor{ID: "abee", Type: "system"}, Origin: &types.ActivityOrigin{Type: "task_progress_daily"}, OccurredAt: now, CreatedAt: now, Sequence: seq}
	}
	old := makeDoc("old", "assigned", 1)
	latest := makeDoc("latest", "assigned", 2)
	hidden := makeDoc("hidden", "hidden", 3)
	human := makeDoc("human", "assigned", 4)
	human.Author = activityEventActor{ID: "me", Type: "user"}
	human.Origin = nil
	human.Mentions = []activityMentionDocument{{UserID: "me"}}
	reply := human
	reply.ID = "reply"
	reply.ItemType = "reply"
	reply.ParentItemID = human.ID
	reply.ParentItemType = "comment"
	reply.Sequence = 5
	_, err = db.Collection(activityCommentsCollection).InsertMany(ctx, []any{old, latest, hidden, human, reply})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []activityCommentDocument{old, human, reply, hidden} {
		g := notificationGroupFromDocument(doc)
		scopes, ok, err := l.ResolveNotificationTargets([]notifications.Target{g.Target()})
		if err != nil || !ok || len(scopes) != 1 || scopes[0].ID != g.ID {
			t.Fatalf("resolve %s: %v %v %v", doc.ID, scopes, ok, err)
		}
		got, err := l.aggregateNotificationGroups(notificationTargetPipeline("me", nil, []string{"human"}, []string{"assigned"}, nil, scopes))
		if err != nil {
			t.Fatal(err)
		}
		all, err := l.aggregateNotificationGroups(notificationAggregationPipeline("me", nil, []string{"human"}, []string{"assigned"}, nil, false))
		if err != nil {
			t.Fatal(err)
		}
		expected := []notifications.Group{}
		for _, row := range all {
			if row.ID == g.ID {
				expected = append(expected, row)
			}
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatalf("target %s differs: got %+v expected %+v", doc.ID, got, expected)
		}
	}
	for _, target := range []notifications.Target{{ID: "forged", Version: notificationGroupFromDocument(old).Version}, {ID: "unknown"}, {ID: notificationGroupFromDocument(old).ID, Version: notifications.Version(now, 1, "deleted")}} {
		_, ok, err := l.ResolveNotificationTargets([]notifications.Target{target})
		if err != nil || ok {
			t.Fatalf("unresolved hint must fall back: %v %v", ok, err)
		}
	}
	// A missing hint must not discard valid locators from the same request.
	partial, complete, err := l.ResolveNotificationTargets([]notifications.Target{{ID: "unknown"}, notificationGroupFromDocument(old).Target(), notificationGroupFromDocument(human).Target()})
	if err != nil || complete || len(partial) != 2 {
		t.Fatalf("partial resolution lost valid targets: %+v complete=%v err=%v", partial, complete, err)
	}
	_, err = db.Collection(activityCommentsCollection).UpdateOne(ctx, bson.M{"id": "old"}, bson.M{"$set": bson.M{"deleted_at": now}})
	if err != nil {
		t.Fatal(err)
	}
	scopes, ok, err := l.ResolveNotificationTargets([]notifications.Target{notificationGroupFromDocument(old).Target()})
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	got, err := l.aggregateNotificationGroups(notificationTargetPipeline("me", nil, nil, []string{"assigned"}, nil, scopes))
	if err != nil || len(got) != 1 || got[0].LatestID != "latest" || got[0].Count != 1 {
		t.Fatalf("deleted hint %+v %v", got, err)
	}
	// An Abee reply can notify the author of a human root without explicit @ or assignment.
	own := makeDoc("implicit-root", "implicit", 10)
	own.Author = activityEventActor{ID: "me", Type: "user"}
	own.Origin = nil
	implicit := makeDoc("implicit-abee", "implicit", 11)
	implicit.ItemType = "reply"
	implicit.ParentItemID = own.ID
	implicit.ParentItemType = "comment"
	if _, err := db.Collection(activityCommentsCollection).InsertMany(ctx, []any{own, implicit}); err != nil {
		t.Fatal(err)
	}
	hints, ok, err := l.ResolveNotificationTargets([]notifications.Target{notificationGroupFromDocument(implicit).Target()})
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	got, err = l.NotificationTargetGroups("me", nil, hints)
	if err != nil || len(got) != 1 || got[0].LatestID != implicit.ID {
		t.Fatalf("implicit Abee eligibility lost: %+v %v", got, err)
	}

}

func TestNotificationTargetAssignmentQueries(t *testing.T) {
	db, mock := inboxTestDB(t)
	l := NewActivityLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	mock.ExpectQuery(`SELECT id::text FROM "work_items".*id::text IN`).WithArgs("me", "target-task").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("target-task"))
	ids, err := l.workbenchInboxAssignedTaskIDs("me", []string{"target-task"})
	if err != nil || !reflect.DeepEqual(ids, []string{"target-task"}) {
		t.Fatal(ids, err)
	}
	mock.ExpectQuery(`(?s)SELECT id::text FROM "bugs".*EXISTS.*id::text IN`).WithArgs("me", "target-bug").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	ids, err = l.workbenchInboxAssignedBugIDs("me", []string{"target-bug"})
	if err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	// No candidate means no assignment query, not all assigned objects.
	if ids, err = l.workbenchInboxAssignedTaskIDs("me", []string{}); err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
	mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WillReturnError(errors.New("offline"))
	if _, err = l.workbenchInboxAssignedTaskIDs("me", []string{"target-task"}); err == nil {
		t.Fatal("assignment storage failure suppressed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationTargetResolutionDoesNotHideStorageFailure(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("lookup error", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 2, Message: "source offline"}))
		l := NewActivityLogic(context.Background(), &svc.ServiceContext{MongoDB: mt.DB})
		_, resolved, err := l.ResolveNotificationTargets([]notifications.Target{{ID: "group", Version: notifications.Version(notificationFixtureTime(100, 0), 1, "source")}})
		if err == nil || resolved {
			mt.Fatal("failed lookup must fail request, not fall back or authorize", resolved, err)
		}
	})
}
