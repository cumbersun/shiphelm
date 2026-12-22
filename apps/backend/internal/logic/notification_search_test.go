package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.mongodb.org/mongo-driver/mongo/options"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Frozen implementation: compare the complete search semantics against the old query.
func (l *ActivityLogic) legacySearchNotificationGroups(groups []notifications.Group, q string) (map[string]bool, error) {
	found := map[string]bool{}
	if len(groups) == 0 {
		return found, nil
	}
	branches := bson.A{}
	roots := map[string]string{}
	abee := map[string]string{}
	for _, g := range groups {
		if g.Category == "abee" {
			branches = append(branches, bson.M{"object_type": g.ObjectType, "object_id": g.ObjectID, "author.type": "system", "author.id": "abee", "origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily", "bug_progress"}}})
			abee[g.ObjectType+":"+g.ObjectID] = g.ID
		} else {
			roots[g.RootID] = g.ID
		}
	}
	rootIDs := make([]string, 0, len(roots))
	for id := range roots {
		rootIDs = append(rootIDs, id)
	}
	if len(rootIDs) > 0 {
		branches = append(branches, bson.M{"id": bson.M{"$in": rootIDs}}, bson.M{"parent_item_id": bson.M{"$in": rootIDs}})
	}
	regex := bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}
	filter := bson.M{"deleted_at": bson.M{"$exists": false}, "$and": bson.A{bson.M{"$or": branches}, bson.M{"$or": bson.A{bson.M{"content.raw": regex}, bson.M{"title": regex}, bson.M{"task_progress.reasonText": regex}, bson.M{"task_progress.actionText": regex}}}}}
	cur, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, filter, options.Find().SetProjection(bson.M{"id": 1, "parent_item_id": 1, "object_type": 1, "object_id": 1, "author": 1, "origin": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(l.ctx)
	for cur.Next(l.ctx) {
		var doc activityCommentDocument
		if err = cur.Decode(&doc); err != nil {
			return nil, err
		}
		if id := roots[doc.ID]; id != "" {
			found[id] = true
		}
		if id := roots[doc.ParentItemID]; id != "" {
			found[id] = true
		}
		if notificationIsAbee(doc) {
			if id := abee[doc.ObjectType+":"+doc.ObjectID]; id != "" {
				found[id] = true
			}
		}
	}
	return found, cur.Err()
}

func TestNotificationSearchUsesGroupedBranches(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("bounded union and distinct conversation keys", func(mt *mtest.T) {
		groups := []notifications.Group{{ID: "a", Category: "abee", ObjectType: "task", ObjectID: "t1"}, {ID: "b", Category: "abee", ObjectType: "task", ObjectID: "t2"}, {ID: "r", Category: "collaboration", ObjectType: "requirement", ObjectID: "req", RootID: "root"}}
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch, bson.D{{Key: "_id", Value: bson.M{"kind": "abee:task", "id": "t1"}}}, bson.D{{Key: "_id", Value: bson.M{"kind": "root", "id": "root"}}}))
		got, err := NewActivityLogic(context.Background(), &svc.ServiceContext{MongoDB: mt.DB}).SearchNotificationGroups(groups, "需求[a]")
		if err != nil {
			mt.Fatal(err)
		}
		events := mt.GetAllStartedEvents()
		if len(events) != 1 || events[0].CommandName != "aggregate" {
			mt.Fatalf("search must aggregate bounded branches, got %v", events)
		}
		if !reflect.DeepEqual(got, map[string]bool{"a": true, "r": true}) {
			mt.Fatal(got)
		}
		pipeline := events[0].Command.Lookup("pipeline").Array()
		values, _ := pipeline.Values()
		unions := 0
		for _, v := range values {
			if v.Document().Lookup("$unionWith").Type != 0 {
				unions++
			}
		}
		if unions != 2 {
			mt.Fatalf("want task/root/reply branches, unions=%d", unions)
		}
		raw := events[0].Command.String()
		if !strings.Contains(raw, `需求\\[a\\]`) {
			mt.Fatal("search keyword must remain literal", raw)
		}

	})
	mt.Run("storage errors propagate", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 2, Message: "unavailable"}))
		got, err := NewActivityLogic(context.Background(), &svc.ServiceContext{MongoDB: mt.DB}).SearchNotificationGroups([]notifications.Group{{ID: "a", Category: "abee", ObjectType: "task", ObjectID: "t"}}, "needle")
		if err == nil || got != nil {
			mt.Fatal("search failure must not become partial success", got, err)
		}
	})
}

func TestNotificationSearchMongoMatchesLegacy(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("isolated Mongo required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("notification_test_" + uuid.NewString())
	defer client.Disconnect(context.Background())
	defer db.Drop(context.Background())
	groups := []notifications.Group{}
	docs := []any{}
	add := func(id, typ, obj, root, category, field, value string, deleted bool) {
		d := bson.M{"occurred_at": notificationFixtureTime(100, 0), "id": id, "object_type": typ, "object_id": obj, "item_type": "comment", "content": bson.M{"raw": "no match"}, "author": bson.M{"type": "user", "id": "other"}}
		if root != "" {
			d["parent_item_id"] = root
			d["item_type"] = "reply"
		}
		if category == "abee" {
			d["author"] = bson.M{"type": "system", "id": "abee"}
			d["origin"] = bson.M{"type": "task_progress_daily"}
		}
		switch field {
		case "raw":
			d["content"] = bson.M{"raw": value}
		case "title":
			d["title"] = value
		case "reasonText", "actionText":
			d["task_progress"] = bson.M{field: value}
		}
		if deleted {
			d["deleted_at"] = time.Now()
		}
		docs = append(docs, d)
	}
	for _, typ := range []string{"requirement", "task", "bug", "project", "mission", "feedback"} {
		groups = append(groups, notifications.Group{ID: "c-" + typ, Category: "collaboration", ObjectType: typ, ObjectID: typ, RootID: "root-" + typ})
		add("root-"+typ, typ, typ, "", "", "title", "标题 需求[a]", false)
		add("reply-"+typ, typ, typ, "root-"+typ, "", "raw", "普通未提醒回复 MixedCASE 历史关键词", false)
		add("deleted-"+typ, typ, typ, "root-"+typ, "", "raw", "deleted-only", true)
		groups = append(groups, notifications.Group{ID: "a-" + typ, Category: "abee", ObjectType: typ, ObjectID: typ})
		add("abee-"+typ, typ, typ, "", "abee", "reasonText", "判断依据 历史关键词", false)
		add("abee-action-"+typ, typ, typ, "", "abee", "actionText", "操作 需求[a]", false)
		add("abee-ordinary-"+typ, typ, typ, "abee-"+typ, "", "raw", "must-not-match-abee", false)
	}
	groups = append(groups, notifications.Group{ID: "c-abee-root", Category: "collaboration", ObjectType: "task", ObjectID: "task", RootID: "abee-task"})
	// Repeated historical matches must return one conversation. No root ID index is required.
	for i := 0; i < 150; i++ {
		add(uuid.NewString(), "task", "task", "", "abee", "raw", "重复内容", false)
	}
	add("foreign", "task", "private", "", "abee", "raw", "private-only", false)
	add("human", "task", "task", "", "", "raw", "human-only", false)
	if _, err := db.Collection(activityCommentsCollection).InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db})
	for _, q := range []string{"需求[a]", "需求.", "mixedcase", "历史关键词", "重复内容", "deleted-only", "private-only", "human-only", "must-not-match-abee", "absent"} {
		t.Run(q, func(t *testing.T) {
			old, err := l.legacySearchNotificationGroups(groups, q)
			if err != nil {
				t.Fatal(err)
			}
			got, err := l.SearchNotificationGroups(groups, q)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(old, got) {
				t.Fatalf("q=%q old=%v new=%v", q, old, got)
			}
		})
	}
}
