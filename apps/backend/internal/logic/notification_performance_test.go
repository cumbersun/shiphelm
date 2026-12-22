package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"
)

// Opt-in, read-only comparison against an existing database. Never creates,
// updates or drops data/indexes. Use a read-only PostgreSQL DSN and test account.
func TestNotificationReadOnlyPerformance(t *testing.T) {
	uri, dsn, user := os.Getenv("NOTIFICATIONS_PERF_MONGO_URI"), os.Getenv("NOTIFICATIONS_PERF_POSTGRES_DSN"), os.Getenv("NOTIFICATIONS_PERF_USER")
	if uri == "" || dsn == "" || user == "" {
		t.Skip("set NOTIFICATIONS_PERF_MONGO_URI, NOTIFICATIONS_PERF_POSTGRES_DSN, NOTIFICATIONS_PERF_DATABASE and NOTIFICATIONS_PERF_USER")
	}
	name := os.Getenv("NOTIFICATIONS_PERF_DATABASE")
	if name == "" {
		t.Fatal("database must be explicit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal("mongo connect failed")
	}
	defer client.Disconnect(ctx)
	pg, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("postgres connect failed")
	}
	raw, _ := pg.DB()
	defer raw.Close()
	db := client.Database(name)
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db, DefaultDB: pg})
	tasks, err := l.workbenchInboxAssignedTaskIDs(user)
	if err != nil {
		t.Fatal(err)
	}
	bugs, err := l.workbenchInboxAssignedBugIDs(user)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := db.Collection(activityCommentsCollection).Distinct(ctx, "id", bson.M{"author.id": user, "item_type": bson.M{"$in": bson.A{"comment", "topic"}}, "deleted_at": bson.M{"$exists": false}})
	if err != nil {
		t.Fatal(err)
	}
	roots := []string{}
	for _, id := range ids {
		if id, ok := id.(string); ok {
			roots = append(roots, id)
		}
	}
	reads := []string{}
	if err := pg.WithContext(ctx).Table("workbench_message_reads").Where("user_id::text = ?", user).Pluck("comment_id::text", &reads).Error; err != nil {
		t.Fatal(err)
	}
	plans := []struct {
		name     string
		pipeline mongo.Pipeline
	}{{"baseline", legacyNotificationPipeline(user, reads, roots, tasks, bugs)}, {"split", notificationAggregationPipeline(user, reads, roots, tasks, bugs, false)}, {"summary", notificationAggregationPipeline(user, reads, roots, tasks, bugs, true)}}
	var baseline []notifications.Group
	for i := 0; i < 3; i++ {
		for _, plan := range plans {
			start := time.Now()
			groups, err := l.aggregateNotificationGroups(plan.pipeline)
			if err != nil {
				t.Fatal(err)
			}
			duration := time.Since(start)
			sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
			if plan.name == "baseline" {
				baseline = groups
			} else if plan.name == "split" {
				if !reflect.DeepEqual(groups, baseline) {
					t.Fatal("messages changed during comparison; repeat against stable data")
				}
			} else {
				if len(groups) != len(baseline) {
					t.Fatal("summary group count changed")
				}
				for j, g := range groups {
					old := baseline[j]
					if g.ID != old.ID || g.Version != old.Version || g.UnreadVersion != old.UnreadVersion || g.Count != old.Count {
						t.Fatal("summary state changed")
					}
				}
			}
			t.Logf("sample=%d query=%s elapsed_ms=%d groups=%d", i+1, plan.name, duration.Milliseconds(), len(groups))
		}
	}
	for _, plan := range plans {
		var result bson.M
		err := db.RunCommand(ctx, bson.D{{Key: "explain", Value: bson.D{{Key: "aggregate", Value: activityCommentsCollection}, {Key: "pipeline", Value: plan.pipeline}, {Key: "cursor", Value: bson.M{}}, {Key: "allowDiskUse", Value: true}}}, {Key: "verbosity", Value: "executionStats"}}).Decode(&result)
		if err != nil {
			t.Fatal(err)
		}
		// Report only numeric execution statistics, never predicates or source content.
		var walk func(any)
		walk = func(v any) {
			switch v := v.(type) {
			case bson.M:
				if stats, ok := v["executionStats"].(bson.M); ok {
					t.Logf("query=%s execution_ms=%v docs_examined=%v keys_examined=%v returned=%v", plan.name, stats["executionTimeMillis"], stats["totalDocsExamined"], stats["totalKeysExamined"], stats["nReturned"])
				}
				for k, x := range v {
					if k != "executionStats" && k != "queryPlanner" {
						walk(x)
					}
				}
			case bson.A:
				for _, x := range v {
					walk(x)
				}
			}
		}
		walk(result)
	}
}
