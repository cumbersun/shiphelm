package contextrepo

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func EnsureFileIndexes(ctx context.Context, database *mongo.Database) error {
	if database == nil {
		return fmt.Errorf("MongoDB database is required")
	}
	parseModels := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "namespaceId", Value: 1}, {Key: "sourceType", Value: 1}, {Key: "sourceId", Value: 1}},
			Options: options.Index().SetName("ctx_file_source_unique_v1").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "status", Value: 1}, {Key: "updatedAt", Value: 1}},
			Options: options.Index().SetName("ctx_file_status_updated_v1"),
		},
		{
			Keys:    bson.D{{Key: "storageObjectId", Value: 1}},
			Options: options.Index().SetName("ctx_file_storage_object_v1"),
		},
		{
			Keys:    bson.D{{Key: "activeParseId", Value: 1}},
			Options: options.Index().SetName("ctx_file_active_parse_v1"),
		},
		{
			Keys:    bson.D{{Key: "namespaceId", Value: 1}, {Key: "requirementId", Value: 1}, {Key: "sourceType", Value: 1}},
			Options: options.Index().SetName("ctx_file_requirement_scope_v1"),
		},
	}
	if _, err := database.Collection(CollectionFileParses).Indexes().CreateMany(ctx, parseModels); err != nil {
		return fmt.Errorf("ensure indexes for %s: %w", CollectionFileParses, err)
	}
	chunkModels := []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "parseId", Value: 1}, {Key: "chunkNo", Value: 1}},
			Options: options.Index().SetName("ctx_file_chunk_parse_sequence_v1").SetUnique(true),
		},
		{
			Keys:    bson.D{{Key: "namespaceId", Value: 1}, {Key: "sourceType", Value: 1}, {Key: "sourceId", Value: 1}},
			Options: options.Index().SetName("ctx_file_chunk_source_v1"),
		},
		{
			Keys:    bson.D{{Key: "namespaceId", Value: 1}, {Key: "requirementId", Value: 1}, {Key: "sourceType", Value: 1}},
			Options: options.Index().SetName("ctx_file_chunk_requirement_scope_v1"),
		},
		{
			Keys:    bson.D{{Key: "contextSearch.terms", Value: "text"}},
			Options: options.Index().SetName("ctx_file_chunk_terms_text_v1").SetDefaultLanguage("none"),
		},
		{
			Keys: bson.D{
				{Key: "namespaceId", Value: 1}, {Key: "requirementId", Value: 1},
				{Key: "sourceType", Value: 1}, {Key: "contextSearch.exactTerms", Value: 1},
			},
			Options: options.Index().SetName("ctx_file_chunk_exact_terms_v1"),
		},
	}
	if _, err := database.Collection(CollectionFileChunks).Indexes().CreateMany(ctx, chunkModels); err != nil {
		return fmt.Errorf("ensure indexes for %s: %w", CollectionFileChunks, err)
	}
	return nil
}
