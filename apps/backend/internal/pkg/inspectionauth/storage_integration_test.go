package inspectionauth

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestCredentialMongoRedisIntegration(t *testing.T) {
	uri, addr := os.Getenv("INSPECTION_TEST_MONGO_URI"), os.Getenv("INSPECTION_TEST_REDIS_ADDR")
	if uri == "" || addr == "" {
		t.Skip("set dedicated INSPECTION_TEST_MONGO_URI and INSPECTION_TEST_REDIS_ADDR")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	name := "inspection_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	db := client.Database(name)
	defer db.Drop(context.Background())
	repo := NewMongoRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatal(err)
	}
	rds := redis.MustNewRedis(redis.RedisConf{Host: addr, Type: "node"})
	cache := NewRedisCache(redis.RedisConf{Host: addr, Type: "node"}, name)
	defer cache.Close()
	service := NewService(repo, cache)
	token, hash, _ := GenerateToken()
	credential := Credential{ID: uuid.NewString(), Key: "probe", UserID: uuid.NewString(), Token: token, TokenHash: hash, Enabled: true, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if _, err := service.Put(ctx, credential); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Put(ctx, Credential{ID: uuid.NewString(), Key: "other", TokenHash: hash}); err == nil {
		t.Fatal("duplicate hash accepted")
	}
	got, err := service.Authenticate(ctx, token)
	if err != nil || got.ID != credential.ID {
		t.Fatal("Mongo-backed credential failed to authenticate", err)
	}
	// Persistence and cache must contain only hashes, never the original token.
	raw, err := db.Collection("inspection_credentials").FindOne(ctx, bson.M{"_id": credential.ID}).Raw()
	if err != nil {
		t.Fatal(err)
	}
	if raw.Lookup("token").Type != 0 {
		t.Fatal("MongoDB persisted plaintext")
	}
	snapshot, err := rds.GetCtx(ctx, cache.snapshotKey)
	if err != nil || strings.Contains(snapshot, token) {
		t.Fatal("Redis cached plaintext")
	}
	if _, err := service.SetEnabled(ctx, credential.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := cache.WithLock(ctx, cache.Invalidate); err != nil {
		t.Fatal(err)
	}
	// Concurrent cold reads must not revive a disabled credential.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := service.Authenticate(ctx, token); err != ErrUnauthorized {
				t.Errorf("disabled auth=%v", err)
			}
		}()
	}
	wg.Wait()
	off := false
	rows, err := service.List(ctx, &off)
	if err != nil || len(rows) != 1 || rows[0].Token != "" {
		t.Fatalf("disabled list len=%d err=%v", len(rows), err)
	}
	if _, err := service.SetEnabled(ctx, credential.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}
	stale, err := service.List(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = cache.WithLock(ctx, func(staleCtx context.Context) error {
		// Simulate lease loss while an old cache refill is in flight.
		if _, err := rds.DelCtx(staleCtx, cache.lockKey); err != nil {
			return err
		}
		if _, err := service.SetEnabled(ctx, credential.ID, false); err != nil {
			return err
		}
		if err := cache.Write(staleCtx, stale); err != ErrUnavailable {
			t.Errorf("lost lease published stale enabled cache: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, token); err != ErrUnauthorized {
		t.Fatal("stale writer revived a disabled credential")
	}

}

func TestCredentialMongoRepairsLegacyDuplicateKeys(t *testing.T) {
	uri := os.Getenv("INSPECTION_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("dedicated test MongoDB required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	db := client.Database("inspection_migration_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	defer db.Drop(context.Background())
	uid := uuid.NewString()
	now := time.Now().UTC()
	oldToken, oldHash, _ := GenerateToken()
	newToken, newHash, _ := GenerateToken()
	old := Credential{ID: uuid.NewString(), Key: "same-key", UserID: uid, Token: oldToken, TokenHash: oldHash, Enabled: true, CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour)}
	current := Credential{ID: uuid.NewString(), Key: "same-key", UserID: uid, Token: newToken, TokenHash: newHash, Enabled: true, CreatedAt: now, UpdatedAt: now}
	if _, err := db.Collection("inspection_credentials").InsertMany(ctx, []any{old, current}); err != nil {
		t.Fatal(err)
	}
	repo := NewMongoRepository(db)
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("legacy duplicate key repair failed: %v", err)
	}
	rows, err := repo.List(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != current.ID {
		t.Fatal("repair must retain the latest credential")
	}
	var archived Credential
	if err := db.Collection("inspection_credentials_archive").FindOne(ctx, bson.M{"_id": old.ID}).Decode(&archived); err != nil {
		t.Fatal(err)
	}
	if archived.Token != old.Token {
		t.Fatal("legacy record was not preserved in archive")
	}
	if _, err := repo.SetEnabled(ctx, old.ID, true); err != ErrNotFound {
		t.Fatal("archived credential can be reactivated")
	}
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatal("repair is not repeatable")
	}
	anotherToken, anotherHash, _ := GenerateToken()
	rotated := current
	rotated.ID = uuid.NewString()
	rotated.Token = anotherToken
	rotated.TokenHash = anotherHash
	got, err := repo.Put(ctx, rotated)
	if err != nil || got.ID != current.ID || got.Token != anotherToken {
		t.Fatal("repaired record did not rotate in place")
	}
	renamed, err := repo.Put(ctx, Credential{Key: got.Key, UserID: got.UserID, DisplayName: "renamed"}, false)
	if err != nil || renamed.Token != got.Token || renamed.TokenHash != got.TokenHash || renamed.ID != got.ID || renamed.Enabled != got.Enabled || !renamed.CreatedAt.Equal(got.CreatedAt) || renamed.DisplayName != "renamed" {
		t.Fatal("Mongo metadata update changed immutable fields")
	}
	if _, err := repo.Put(ctx, Credential{Key: "missing", UserID: got.UserID, DisplayName: "missing"}, false); err != ErrNotFound {
		t.Fatal("metadata update must not upsert")
	}
	rotated.ID = uuid.NewString()
	rotated.TokenHash = oldHash
	if _, err := db.Collection("inspection_credentials").InsertOne(ctx, rotated); !mongo.IsDuplicateKeyError(err) {
		t.Fatal("key unique index missing")
	}
}
