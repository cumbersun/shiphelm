package inspectionauth

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type MongoRepository struct{ collection *mongo.Collection }

func NewMongoRepository(db *mongo.Database) *MongoRepository {
	return &MongoRepository{collection: db.Collection("inspection_credentials")}
}
func (m *MongoRepository) EnsureIndexes(ctx context.Context) error {
	if err := m.archiveDuplicateKeys(ctx); err != nil {
		return err
	}
	_, err := m.collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "key", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "tokenHash", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: 1}}},
	})
	return err
}
func (m *MongoRepository) Put(ctx context.Context, c Credential, updateToken ...bool) (Credential, error) {
	var result Credential
	rotate := len(updateToken) == 0 || updateToken[0]
	fields := bson.M{"displayName": c.DisplayName, "updatedAt": c.UpdatedAt}
	update := bson.M{"$set": fields, "$unset": bson.M{"token": ""}}
	if rotate {
		fields["tokenHash"] = c.TokenHash
		update["$setOnInsert"] = bson.M{"_id": c.ID, "key": c.Key, "userId": c.UserID, "enabled": c.Enabled, "createdAt": c.CreatedAt}
	}
	err := m.collection.FindOneAndUpdate(ctx, bson.M{"key": c.Key, "userId": c.UserID}, update,
		options.FindOneAndUpdate().SetUpsert(rotate).SetReturnDocument(options.After)).Decode(&result)
	if err == mongo.ErrNoDocuments {
		return result, ErrNotFound
	}
	if mongo.IsDuplicateKeyError(err) {
		return result, ErrConflict
	}
	return result, err
}
func (m *MongoRepository) SetEnabled(ctx context.Context, id string, enabled bool) (Credential, error) {
	var result Credential
	err := m.collection.FindOneAndUpdate(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"enabled": enabled, "updatedAt": time.Now().UTC()}}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&result)
	if err == mongo.ErrNoDocuments {
		return result, ErrNotFound
	}
	return result, err
}
func (m *MongoRepository) List(ctx context.Context) ([]Credential, error) {
	cursor, err := m.collection.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	result := []Credential{}
	if err := cursor.All(ctx, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// Called under the shared Redis lock during startup, before this instance serves
// credentials. Archive first so a failed/retried migration cannot discard data.
func (m *MongoRepository) archiveDuplicateKeys(ctx context.Context) error {
	cursor, err := m.collection.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return err
	}
	defer cursor.Close(ctx)
	var docs []bson.M
	if err := cursor.All(ctx, &docs); err != nil {
		return err
	}
	seen := map[string]string{}
	var duplicates []bson.M
	for _, doc := range docs {
		key, _ := doc["key"].(string)
		userID, _ := doc["userId"].(string)
		if strings.TrimSpace(key) == "" || userID == "" {
			return ErrConflict
		}
		if owner, ok := seen[key]; ok {
			if owner != userID {
				return ErrConflict
			}
			duplicates = append(duplicates, doc)
		} else {
			seen[key] = userID
		}
	}
	archive := m.collection.Database().Collection("inspection_credentials_archive")
	for _, doc := range duplicates {
		if _, err := archive.ReplaceOne(ctx, bson.M{"_id": doc["_id"]}, doc, options.Replace().SetUpsert(true)); err != nil {
			return err
		}
		result, err := m.collection.DeleteOne(ctx, bson.M{"_id": doc["_id"], "tokenHash": doc["tokenHash"], "updatedAt": doc["updatedAt"]})
		if err != nil {
			return err
		}
		if result.DeletedCount != 1 {
			return fmt.Errorf("inspection credential changed during key migration")
		}
	}
	return nil
}
