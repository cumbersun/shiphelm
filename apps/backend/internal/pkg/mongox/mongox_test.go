package mongox

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

func TestEnsureIndexesRejectsNilDatabase(t *testing.T) {
	t.Parallel()

	if err := EnsureIndexes(context.Background(), nil); err == nil {
		t.Fatal("expected an error for a nil Mongo database")
	}
}

func TestEnsureShardingRejectsNilDatabase(t *testing.T) {
	t.Parallel()

	if err := EnsureSharding(context.Background(), nil); err == nil {
		t.Fatal("expected an error for a nil Mongo database")
	}
}

func TestShardSpecsIncludeActivityCollections(t *testing.T) {
	t.Parallel()

	specs := shardSpecs()
	assertShardKey(t, specs, "activity_events", bson.D{{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1}})
	assertShardKey(t, specs, "activity_comments", bson.D{{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1}})
	assertShardKey(t, specs, "audit_logs", bson.D{{Key: "resource_type", Value: 1}, {Key: "resource_id", Value: 1}})
}

func assertShardKey(t *testing.T, specs []shardSpec, collection string, wanted bson.D) {
	t.Helper()
	for _, spec := range specs {
		if spec.Collection == collection && bsonEqual(spec.Key, wanted) {
			return
		}
	}
	t.Fatalf("shard key %v not found for %q", wanted, collection)
}

func TestIndexSpecsIncludeActivityCollections(t *testing.T) {
	t.Parallel()

	specs := indexSpecs()

	assertIndexKeys(t, specs["activity_events"], bson.D{
		{Key: "object_type", Value: 1},
		{Key: "object_id", Value: 1},
		{Key: "occurred_at", Value: -1},
		{Key: "sequence", Value: -1},
	})
	assertIndexOptions(t, specs["activity_events"], "dedupe_key", true, false)
	assertIndexKeys(t, specs["activity_events"], bson.D{{Key: "operation_id", Value: 1}})

	assertIndexKeys(t, specs["activity_comments"], bson.D{
		{Key: "object_type", Value: 1},
		{Key: "object_id", Value: 1},
		{Key: "occurred_at", Value: -1},
		{Key: "sequence", Value: -1},
	})
	assertIndexKeys(t, specs["activity_comments"], bson.D{
		{Key: "parent_item_type", Value: 1},
		{Key: "parent_item_id", Value: 1},
		{Key: "occurred_at", Value: 1},
	})
	assertIndexKeys(t, specs["activity_comments"], bson.D{{Key: "mentions.user_id", Value: 1}})
	assertIndexKeys(t, specs["activity_comments"], bson.D{{Key: "mentions.user_id", Value: 1}, {Key: "occurred_at", Value: -1}})

	assertIndexKeys(t, specs["audit_logs"], bson.D{
		{Key: "resource_type", Value: 1},
		{Key: "resource_id", Value: 1},
		{Key: "occurred_at", Value: -1},
	})
	assertIndexKeys(t, specs["audit_logs"], bson.D{{Key: "operation_id", Value: 1}})
	assertIndexOptions(t, specs["audit_logs"], "dedupe_key", true, true)
}

func assertIndexKeys(t *testing.T, specs []mongo.IndexModel, wanted bson.D) {
	t.Helper()
	for _, spec := range specs {
		if got, ok := spec.Keys.(bson.D); ok && bsonEqual(got, wanted) {
			return
		}
	}
	t.Fatalf("index keys %v not found", wanted)
}

func assertIndexOptions(t *testing.T, specs []mongo.IndexModel, key string, unique, sparse bool) {
	t.Helper()
	for _, spec := range specs {
		keys, ok := spec.Keys.(bson.D)
		if !ok || !bsonEqual(keys, bson.D{{Key: key, Value: 1}}) {
			continue
		}
		gotUnique := spec.Options != nil && spec.Options.Unique != nil && *spec.Options.Unique
		gotSparse := spec.Options != nil && spec.Options.Sparse != nil && *spec.Options.Sparse
		if gotUnique == unique && gotSparse == sparse {
			return
		}
	}
	t.Fatalf("index %q with unique=%t sparse=%t not found", key, unique, sparse)
}

func bsonEqual(left, right bson.D) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func TestAgentTopicPagingIndexes(t *testing.T) {
	specs := indexSpecs()
	for _, s := range []struct {
		coll string
		keys bson.D
	}{
		{"topic_rooms", bson.D{{Key: "ownerId", Value: 1}, {Key: "roomId", Value: 1}}},
		{"topic_rooms", bson.D{{Key: "collaborators.userId", Value: 1}, {Key: "roomId", Value: 1}}},
		{"topic_threads", bson.D{{Key: "roomId", Value: 1}, {Key: "topicId", Value: 1}}},
		{"topic_messages", bson.D{{Key: "topicId", Value: 1}, {Key: "parentMessageId", Value: 1}, {Key: "messageId", Value: 1}}},
		{"topic_documents", bson.D{{Key: "topicId", Value: 1}, {Key: "docId", Value: 1}}},
		{"topic_artifacts", bson.D{{Key: "topicId", Value: 1}, {Key: "artifactId", Value: 1}}},
	} {
		assertIndexKeys(t, specs[s.coll], s.keys)
	}
}

// Business message IDs differ from Mongo _id; target lookup must not scan history.
func TestNotificationBusinessIDIndex(t *testing.T) {
	assertIndexOptions(t, indexSpecs()["activity_comments"], "id", false, false)
}
