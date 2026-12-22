package contextrepo

import (
	"context"
	"fmt"
	contextsearch "gateai_aicp/packages/context-search"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type BackfillRepository struct {
	documents        *mongo.Collection
	artifacts        *mongo.Collection
	activityComments *mongo.Collection
	fileChunks       *mongo.Collection
}

func NewBackfillRepository(database *mongo.Database) (*BackfillRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("MongoDB database is required")
	}
	return &BackfillRepository{
		documents:        database.Collection(CollectionTopicDocuments),
		artifacts:        database.Collection(CollectionTopicArtifacts),
		activityComments: database.Collection(CollectionActivityComments),
		fileChunks:       database.Collection(CollectionFileChunks),
	}, nil
}

func (r *BackfillRepository) ListOutdated(ctx context.Context, source SourceKind, afterID string, version, limit int) ([]BackfillItem, error) {
	if !source.Valid() {
		return nil, fmt.Errorf("unsupported MongoDB backfill source %q", source)
	}
	if version <= 0 || limit <= 0 {
		return nil, fmt.Errorf("version and limit must be positive")
	}
	if source == SourceActivityComment {
		return r.listOutdatedActivityComments(ctx, afterID, version, limit)
	}
	if source == SourceFileChunk {
		return r.listOutdatedFileChunks(ctx, afterID, version, limit)
	}
	collection, idField, updatedField, eligibility := r.source(source)
	filter := bson.M{
		"$and": bson.A{
			eligibility,
			outdatedFilter(version, updatedField),
		},
	}
	if afterID = strings.TrimSpace(afterID); afterID != "" {
		filter["$and"] = append(filter["$and"].(bson.A), bson.M{idField: bson.M{"$gt": afterID}})
	}

	opts := options.Find().
		SetSort(bson.D{{Key: idField, Value: 1}}).
		SetLimit(int64(limit)).
		SetProjection(bson.M{"_id": 0, idField: 1, "title": 1, "content": 1, updatedField: 1})
	cursor, err := collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("list %s for Context backfill: %w", source, err)
	}
	defer cursor.Close(ctx)

	type row struct {
		DocID      string    `bson:"docId"`
		ArtifactID string    `bson:"artifactId"`
		Title      string    `bson:"title"`
		Content    string    `bson:"content"`
		UpdatedAt  time.Time `bson:"updatedAt"`
	}
	items := make([]BackfillItem, 0, limit)
	for cursor.Next(ctx) {
		var value row
		if err := cursor.Decode(&value); err != nil {
			return nil, fmt.Errorf("decode %s backfill row: %w", source, err)
		}
		id := value.DocID
		if source == SourceTopicArtifact {
			id = value.ArtifactID
		}
		items = append(items, BackfillItem{
			Source: source, ID: id, Title: value.Title, Content: value.Content, UpdatedAt: value.UpdatedAt,
		})
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate %s backfill rows: %w", source, err)
	}
	return items, nil
}

type activityCommentBackfillRow struct {
	ID        string    `bson:"id"`
	UpdatedAt time.Time `bson:"updated_at"`
	Content   struct {
		Raw    string `bson:"raw"`
		Format string `bson:"format"`
	} `bson:"content"`
}

func (row activityCommentBackfillRow) backfillItem() BackfillItem {
	return BackfillItem{
		Source: SourceActivityComment, ID: row.ID, Content: row.Content.Raw,
		ContentFormat: row.Content.Format, UpdatedAt: row.UpdatedAt,
	}
}

func (r *BackfillRepository) listOutdatedActivityComments(ctx context.Context, afterID string, version, limit int) ([]BackfillItem, error) {
	filter := bson.M{"$and": bson.A{
		bson.M{"item_type": bson.M{"$in": bson.A{"comment", "reply"}}, "deleted_at": bson.M{"$exists": false}},
		outdatedFilter(version, "updated_at"),
	}}
	if afterID = strings.TrimSpace(afterID); afterID != "" {
		filter["id"] = bson.M{"$gt": afterID}
	}
	cursor, err := r.activityComments.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "id", Value: 1}}).
		SetLimit(int64(limit)).
		SetProjection(bson.M{"_id": 0, "id": 1, "content.raw": 1, "content.format": 1, "updated_at": 1}))
	if err != nil {
		return nil, fmt.Errorf("list activity comments for Context derivative backfill: %w", err)
	}
	defer cursor.Close(ctx)
	rows := make([]activityCommentBackfillRow, 0, limit)
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	items := make([]BackfillItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.backfillItem())
	}
	return items, nil
}

func (r *BackfillRepository) listOutdatedFileChunks(ctx context.Context, afterID string, version, limit int) ([]BackfillItem, error) {
	filter := bson.M{
		"text": bson.M{"$ne": ""},
		"$or": bson.A{
			bson.M{"contextSearch.version": bson.M{"$ne": version}},
			bson.M{"contextSearch.exactVersion": bson.M{"$ne": contextsearch.ExactExtractorVersion}},
		},
	}
	if afterID = strings.TrimSpace(afterID); afterID != "" {
		filter["_id"] = bson.M{"$gt": afterID}
	}
	cursor, err := r.fileChunks.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(int64(limit)).SetProjection(bson.M{
		"_id": 1, "title": 1, "pathText": 1, "text": 1, "sourceFingerprint": 1,
	}))
	if err != nil {
		return nil, fmt.Errorf("list file chunks for Context derivative backfill: %w", err)
	}
	defer cursor.Close(ctx)
	var rows []struct {
		ID                string `bson:"_id"`
		Title             string `bson:"title"`
		PathText          string `bson:"pathText"`
		Text              string `bson:"text"`
		SourceFingerprint string `bson:"sourceFingerprint"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	items := make([]BackfillItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, BackfillItem{
			Source: SourceFileChunk, ID: row.ID, Title: row.Title, PathText: row.PathText,
			Content: row.Text, Revision: row.SourceFingerprint,
		})
	}
	return items, nil
}

func (r *BackfillRepository) UpdateContextSearch(ctx context.Context, item BackfillItem, value ContextSearch) (bool, error) {
	if !item.Source.Valid() || strings.TrimSpace(item.ID) == "" || (item.Source != SourceFileChunk && item.UpdatedAt.IsZero()) {
		return false, fmt.Errorf("valid backfill item is required")
	}
	if item.Source == SourceFileChunk {
		result, err := r.fileChunks.UpdateOne(ctx, bson.M{"_id": item.ID, "sourceFingerprint": item.Revision}, bson.M{"$set": bson.M{
			"contextSearch.terms": value.Terms, "contextSearch.exactTerms": value.ExactTerms,
			"contextSearch.version": value.Version, "contextSearch.exactVersion": value.ExactVersion,
		}})
		if err != nil {
			return false, fmt.Errorf("update file chunk %s Context search: %w", item.ID, err)
		}
		return result.MatchedCount == 1, nil
	}
	collection, idField, updatedField, eligibility := r.source(item.Source)
	filter := bson.M{
		"$and": bson.A{
			eligibility,
			bson.M{idField: item.ID, updatedField: item.UpdatedAt},
		},
	}
	result, err := collection.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"contextSearch": value}})
	if err != nil {
		return false, fmt.Errorf("update %s %s Context search: %w", item.Source, item.ID, err)
	}
	return result.MatchedCount == 1, nil
}

func (r *BackfillRepository) source(source SourceKind) (*mongo.Collection, string, string, bson.M) {
	if source == SourceTopicArtifact {
		return r.artifacts, "artifactId", "updatedAt", bson.M{"visibility": "shared", "status": "ready"}
	}
	if source == SourceActivityComment {
		return r.activityComments, "id", "updated_at", bson.M{
			"item_type": bson.M{"$in": bson.A{"comment", "reply"}}, "deleted_at": bson.M{"$exists": false},
		}
	}
	if source == SourceFileChunk {
		return r.fileChunks, "_id", "", bson.M{"text": bson.M{"$ne": ""}}
	}
	return r.documents, "docId", "updatedAt", bson.M{"visibility": "shared"}
}

func outdatedFilter(version int, updatedField string) bson.M {
	return bson.M{"$or": bson.A{
		bson.M{"contextSearch.version": bson.M{"$exists": false}},
		bson.M{"contextSearch.version": bson.M{"$lt": version}},
		bson.M{"contextSearch.exactVersion": bson.M{"$ne": contextsearch.ExactExtractorVersion}},
		bson.M{
			"contextSearch.version": version,
			"$expr":                 bson.M{"$ne": bson.A{"$contextSearch.sourceUpdatedAt", "$" + updatedField}},
		},
	}}
}
