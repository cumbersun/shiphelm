package contextrepo

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func EnsureOriginalCollectionIndexes(ctx context.Context, database *mongo.Database) error {
	if database == nil {
		return fmt.Errorf("MongoDB database is required")
	}
	for _, collection := range []string{CollectionTopicDocuments, CollectionTopicArtifacts, CollectionActivityComments} {
		models := originalCollectionIndexModels(collection)
		if _, err := database.Collection(collection).Indexes().CreateMany(ctx, models); err != nil {
			return fmt.Errorf("ensure Context search indexes for %s: %w", collection, err)
		}
	}
	return nil
}

func originalCollectionIndexModels(collection string) []mongo.IndexModel {
	textName := "ctx_context_search_terms_text_v1"
	exactName := "ctx_context_search_exact_terms_v1"
	exactKeys := bson.D{{Key: "contextSearch.exactTerms", Value: 1}}
	if collection == CollectionActivityComments {
		// Backend owns the Activity business collection and creates these same
		// indexes at service startup. Keep names and specs identical so a
		// backfill worker can safely ensure them in either deployment order.
		textName = "activity_comment_context_terms_v1"
		exactName = "activity_comment_context_exact_v1"
		exactKeys = bson.D{
			{Key: "object_type", Value: 1}, {Key: "object_id", Value: 1},
			{Key: "item_type", Value: 1}, {Key: "contextSearch.exactTerms", Value: 1},
		}
	}
	return []mongo.IndexModel{
		{
			Keys: bson.D{{Key: "contextSearch.terms", Value: "text"}},
			Options: options.Index().
				SetName(textName).
				SetDefaultLanguage("none"),
		},
		{
			Keys:    bson.D{{Key: "contextSearch.version", Value: 1}},
			Options: options.Index().SetName("ctx_context_search_version_v1"),
		},
		{
			Keys:    exactKeys,
			Options: options.Index().SetName(exactName),
		},
	}
}
