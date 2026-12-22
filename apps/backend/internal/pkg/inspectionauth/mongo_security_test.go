package inspectionauth

import (
	"context"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"testing"
)

func TestMongoCredentialUpdateNeverPersistsPlaintext(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("rotate", func(mt *mtest.T) {
		mt.AddMockResponses(bson.D{{Key: "ok", Value: 1}, {Key: "value", Value: bson.D{{Key: "_id", Value: "id"}, {Key: "key", Value: "probe"}, {Key: "userId", Value: "user"}, {Key: "tokenHash", Value: "hash"}}}})
		repo := &MongoRepository{collection: mt.Coll}
		if _, err := repo.Put(context.Background(), Credential{ID: "id", Key: "probe", UserID: "user", Token: "sensitive", TokenHash: "hash"}); err != nil {
			t.Fatal(err)
		}
		event := mt.GetStartedEvent()
		update := event.Command.Lookup("update").Document()
		fields := update.Lookup("$set").Document()
		if fields.Lookup("token").Type != 0 || fields.Lookup("tokenHash").StringValue() != "hash" {
			t.Fatal("invalid credential storage update")
		}
		if update.Lookup("$unset").Document().Lookup("token").Type == 0 {
			t.Fatal("legacy plaintext is not cleared on update")
		}
	})
}
