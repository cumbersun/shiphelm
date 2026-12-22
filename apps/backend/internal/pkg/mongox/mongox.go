// Package mongox provides the MongoDB connection + index bootstrap for backend
// modules that store document-shaped data, including Topic and workbench views.
package mongox

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const ProjectStakeholderRunsCollection = "project_stakeholder_runs"

// Connect dials MongoDB and verifies it with a ping. It returns the client and
// the resolved database handle.
func Connect(ctx context.Context, c config.MongoConf) (*mongo.Client, *mongo.Database, error) {
	timeout := time.Duration(orDefaultInt(c.TimeoutSeconds, 10)) * time.Second

	opts := options.Client().
		ApplyURI(c.URI).
		SetMaxPoolSize(orDefaultUint(c.MaxPoolSize, 50)).
		SetMinPoolSize(c.MinPoolSize).
		SetServerSelectionTimeout(timeout)

	connectCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client, err := mongo.Connect(connectCtx, opts)
	if err != nil {
		return nil, nil, fmt.Errorf("mongo connect: %w", err)
	}

	pingCtx, cancelPing := context.WithTimeout(ctx, timeout)
	defer cancelPing()
	if err := client.Ping(pingCtx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, nil, fmt.Errorf("mongo ping: %w", err)
	}

	dbName := c.Database
	if dbName == "" {
		dbName = "ai_product"
	}
	return client, client.Database(dbName), nil
}

// EnsureIndexes creates the indexes declared by Mongo-backed backend modules.
// Re-running it is idempotent once an index already exists.
func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return fmt.Errorf("mongo database is not configured")
	}
	for coll, models := range indexSpecs() {
		if _, err := db.Collection(coll).Indexes().CreateMany(ctx, models); err != nil {
			return fmt.Errorf("ensure indexes for %s: %w", coll, err)
		}
	}
	return nil
}

// EnsureSharding enables sharding for the database and applies shard keys for
// activity collections. It must only be used against a mongos endpoint.
func EnsureSharding(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return fmt.Errorf("mongo database is not configured")
	}

	if err := db.Client().Database("admin").RunCommand(ctx, bson.D{
		{Key: "enableSharding", Value: db.Name()},
	}).Err(); err != nil {
		return fmt.Errorf("enable sharding for %s: %w", db.Name(), err)
	}

	configCollections := db.Client().Database("config").Collection("collections")
	for _, spec := range shardSpecs() {
		namespace := db.Name() + "." + spec.Collection
		var existing bson.M
		err := configCollections.FindOne(ctx, bson.D{{Key: "_id", Value: namespace}}).Decode(&existing)
		if err == nil {
			continue
		}
		if err != mongo.ErrNoDocuments {
			return fmt.Errorf("check sharding for %s: %w", namespace, err)
		}

		if err := db.Client().Database("admin").RunCommand(ctx, bson.D{
			{Key: "shardCollection", Value: namespace},
			{Key: "key", Value: spec.Key},
		}).Err(); err != nil {
			return fmt.Errorf("shard collection %s: %w", namespace, err)
		}
	}
	return nil
}

type shardSpec struct {
	Collection string
	Key        bson.D
}

func shardSpecs() []shardSpec {
	return []shardSpec{
		{Collection: "activity_events", Key: bson.D{{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1}}},
		{Collection: "activity_comments", Key: bson.D{{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1}}},
		{Collection: "audit_logs", Key: bson.D{{Key: "resource_type", Value: 1}, {Key: "resource_id", Value: 1}}},
	}
}

func indexSpecs() map[string][]mongo.IndexModel {
	uniqueKey := func(field string) mongo.IndexModel {
		return mongo.IndexModel{
			Keys:    bson.D{{Key: field, Value: 1}},
			Options: options.Index().SetUnique(true),
		}
	}
	plain := func(keys bson.D) mongo.IndexModel {
		return mongo.IndexModel{Keys: keys}
	}
	sparseUniqueKey := func(field string) mongo.IndexModel {
		return mongo.IndexModel{
			Keys: bson.D{{Key: field, Value: 1}},
			Options: options.Index().
				SetUnique(true).
				SetSparse(true),
		}
	}
	activityTimelineIndex := plain(bson.D{
		{Key: "object_type", Value: 1},
		{Key: "object_id", Value: 1},
		{Key: "occurred_at", Value: -1},
		{Key: "sequence", Value: -1},
	})
	activityReplyIndex := plain(bson.D{
		{Key: "parent_item_type", Value: 1},
		{Key: "parent_item_id", Value: 1},
		{Key: "occurred_at", Value: 1},
	})
	auditTimelineIndex := plain(bson.D{
		{Key: "resource_type", Value: 1},
		{Key: "resource_id", Value: 1},
		{Key: "occurred_at", Value: -1},
	})
	activeRoundKey := mongo.IndexModel{
		Keys: bson.D{{Key: "topicId", Value: 1}},
		Options: options.Index().
			SetUnique(true).
			SetPartialFilterExpression(bson.M{"status": bson.M{"$in": bson.A{
				mtopic.RoundPlanning,
				mtopic.RoundRunning,
				mtopic.RoundWaiting,
			}}}),
	}

	return map[string][]mongo.IndexModel{
		ProjectStakeholderRunsCollection: {{
			Keys:    bson.D{{Key: "retireAt", Value: 1}},
			Options: options.Index().SetExpireAfterSeconds(0).SetName("project_stakeholder_run_retirement"),
		}},
		mtopic.CollRooms: {
			plain(bson.D{{Key: "ownerId", Value: 1}, {Key: "roomId", Value: 1}}),
			plain(bson.D{{Key: "collaborators.userId", Value: 1}, {Key: "roomId", Value: 1}}),
			uniqueKey("roomId"),
			plain(bson.D{{Key: "ownerId", Value: 1}}),
			plain(bson.D{{Key: "collaborators.userId", Value: 1}}),
			plain(bson.D{{Key: "lastActivityAt", Value: -1}}),
		},
		mtopic.CollThreads: {
			plain(bson.D{{Key: "roomId", Value: 1}, {Key: "topicId", Value: 1}}),
			sparseUniqueKey("_agentOperation"),
			uniqueKey("topicId"),
			plain(bson.D{{Key: "roomId", Value: 1}}),
		},
		mtopic.CollMessages: {
			plain(bson.D{{Key: "topicId", Value: 1}, {Key: "parentMessageId", Value: 1}, {Key: "messageId", Value: 1}}),
			sparseUniqueKey("_agentOperation"),
			uniqueKey("messageId"),
			plain(bson.D{{Key: "topicId", Value: 1}, {Key: "parentMessageId", Value: 1}, {Key: "createdAt", Value: 1}}),
			plain(bson.D{{Key: "parentMessageId", Value: 1}, {Key: "createdAt", Value: 1}}),
		},
		mtopic.CollRoleDefs: {
			uniqueKey("roleDefId"),
			plain(bson.D{{Key: "source", Value: 1}}),
			plain(bson.D{{Key: "ownerId", Value: 1}}),
		},
		mtopic.CollDocuments: {
			plain(bson.D{{Key: "topicId", Value: 1}, {Key: "docId", Value: 1}}),
			sparseUniqueKey("_agentOperation"),
			uniqueKey("docId"),
			plain(bson.D{{Key: "topicId", Value: 1}}),
			plain(bson.D{{Key: "roomId", Value: 1}}),
		},
		mtopic.CollArtifacts: {
			plain(bson.D{{Key: "topicId", Value: 1}, {Key: "artifactId", Value: 1}}),
			uniqueKey("artifactId"),
			plain(bson.D{{Key: "topicId", Value: 1}}),
			plain(bson.D{{Key: "roomId", Value: 1}}),
			plain(bson.D{{Key: "versionGroupId", Value: 1}}),
		},
		mtopic.CollDevSessions: {
			uniqueKey("devSessionId"),
			uniqueKey("topicId"),
			plain(bson.D{{Key: "roomId", Value: 1}}),
		},
		mtopic.CollRounds: {
			uniqueKey("roundId"),
			activeRoundKey,
			plain(bson.D{{Key: "topicId", Value: 1}, {Key: "createdAt", Value: -1}}),
			plain(bson.D{{Key: "waitingMessageId", Value: 1}}),
		},
		mtopic.CollMissions: {
			uniqueKey("missionId"),
			plain(bson.D{{Key: "topicId", Value: 1}, {Key: "createdAt", Value: -1}}),
			plain(bson.D{{Key: "ownerUserId", Value: 1}, {Key: "createdAt", Value: -1}}),
		},
		mtopic.CollMissionEvents: {
			{
				Keys:    bson.D{{Key: "missionId", Value: 1}, {Key: "seq", Value: 1}},
				Options: options.Index().SetUnique(true),
			},
		},
		"user_work_views": {
			uniqueKey("id"),
			plain(bson.D{{Key: "userId", Value: 1}, {Key: "surface", Value: 1}, {Key: "deletedAt", Value: 1}}),
			{
				Keys: bson.D{{Key: "userId", Value: 1}, {Key: "surface", Value: 1}, {Key: "builtinKey", Value: 1}},
				Options: options.Index().
					SetUnique(true).
					SetPartialFilterExpression(bson.M{
						"builtinKey": bson.M{"$exists": true},
						"deletedAt":  nil,
					}),
			},
		},
		"activity_events": {
			activityTimelineIndex,
			uniqueKey("dedupe_key"),
			plain(bson.D{{Key: "operation_id", Value: 1}}),
		},
		"activity_comments": {
			// Business IDs are separate from Mongo _id; target lookups must not scan the collection.
			plain(bson.D{{Key: "id", Value: 1}}),
			plain(bson.D{{Key: "author.id", Value: 1}, {Key: "item_type", Value: 1}, {Key: "id", Value: 1}}),
			plain(bson.D{{Key: "reply_to_author.id", Value: 1}, {Key: "occurred_at", Value: -1}}),
			plain(bson.D{{Key: "parent_item_id", Value: 1}, {Key: "occurred_at", Value: -1}}),
			activityTimelineIndex,
			activityReplyIndex,
			plain(bson.D{{Key: "mentions.user_id", Value: 1}}),
			plain(bson.D{{Key: "mentions.user_id", Value: 1}, {Key: "occurred_at", Value: -1}}),
			{
				Keys:    bson.D{{Key: "contextSearch.terms", Value: "text"}},
				Options: options.Index().SetName("activity_comment_context_terms_v1").SetDefaultLanguage("none"),
			},
			{
				Keys: bson.D{
					{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1},
					{Key: "item_type", Value: 1}, {Key: "contextSearch.exactTerms", Value: 1},
				},
				Options: options.Index().SetName("activity_comment_context_exact_v1"),
			},
		},
		"audit_logs": {
			auditTimelineIndex,
			plain(bson.D{{Key: "operation_id", Value: 1}}),
			sparseUniqueKey("dedupe_key"),
		},
	}
}

func orDefaultInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func orDefaultUint(v, def uint64) uint64 {
	if v == 0 {
		return def
	}
	return v
}
