package contextrepo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/data-platform/internal/service/context/backfilljob"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/mongo/readpref"
)

var (
	ErrNoBackfillJobAvailable = errors.New("no queued backfill job is available")
	ErrBackfillJobLeaseLost   = errors.New("backfill job lease was lost")
)

type BackfillJobRepository struct {
	collection *mongo.Collection
}

func NewBackfillJobRepository(database *mongo.Database, collectionName string) (*BackfillJobRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("MongoDB database is required")
	}
	collectionName = strings.TrimSpace(collectionName)
	if collectionName == "" {
		return nil, fmt.Errorf("backfill job collection is required")
	}
	// Job creation, leasing, heartbeats, and progress reads are one coordination
	// protocol. Force this collection to primary even when the application URI
	// uses secondaryPreferred for historical business-data scans; otherwise an
	// immediate GET or idempotency lookup can observe replica lag.
	collection := database.Collection(collectionName, options.Collection().SetReadPreference(readpref.Primary()))
	return &BackfillJobRepository{collection: collection}, nil
}

func (r *BackfillJobRepository) EnsureIndexes(ctx context.Context) error {
	if r == nil || r.collection == nil {
		return fmt.Errorf("backfill job repository is not initialized")
	}
	_, err := r.collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "idempotencyKey", Value: 1}},
			Options: options.Index().SetName("uq_backfill_job_idempotency_key").SetUnique(true).SetSparse(true),
		},
		{
			Keys:    bson.D{{Key: "status", Value: 1}, {Key: "createdAt", Value: 1}},
			Options: options.Index().SetName("idx_backfill_job_claim"),
		},
		{
			Keys:    bson.D{{Key: "status", Value: 1}, {Key: "leaseUntil", Value: 1}},
			Options: options.Index().SetName("idx_backfill_job_expired_lease"),
		},
	})
	if err != nil {
		return fmt.Errorf("ensure backfill job indexes: %w", err)
	}
	return nil
}

func (r *BackfillJobRepository) Create(ctx context.Context, job backfilljob.Job) (backfilljob.Job, error) {
	_, err := r.collection.InsertOne(ctx, job)
	if err == nil {
		return job, nil
	}
	if mongo.IsDuplicateKeyError(err) && strings.TrimSpace(job.IdempotencyKey) != "" {
		var existing backfilljob.Job
		findErr := r.collection.FindOne(ctx, bson.M{"idempotencyKey": job.IdempotencyKey}).Decode(&existing)
		if findErr == nil {
			if existing.Type != job.Type || existing.Options != job.Options {
				return backfilljob.Job{}, backfilljob.ErrIdempotencyConflict
			}
			return existing, nil
		}
	}
	return backfilljob.Job{}, fmt.Errorf("create backfill job: %w", err)
}

func (r *BackfillJobRepository) Get(ctx context.Context, id string) (backfilljob.Job, error) {
	var job backfilljob.Job
	err := r.collection.FindOne(ctx, bson.M{"_id": strings.TrimSpace(id)}).Decode(&job)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return backfilljob.Job{}, backfilljob.ErrNotFound
	}
	if err != nil {
		return backfilljob.Job{}, fmt.Errorf("get backfill job: %w", err)
	}
	return job, nil
}

func (r *BackfillJobRepository) List(ctx context.Context, limit int) ([]backfilljob.Job, error) {
	cursor, err := r.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("list backfill jobs: %w", err)
	}
	defer cursor.Close(ctx)
	jobs := make([]backfilljob.Job, 0, limit)
	for cursor.Next(ctx) {
		var job backfilljob.Job
		if err := cursor.Decode(&job); err != nil {
			return nil, fmt.Errorf("decode backfill job: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate backfill jobs: %w", err)
	}
	return jobs, nil
}

func (r *BackfillJobRepository) Claim(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration) (backfilljob.Job, error) {
	now = now.UTC()
	leaseUntil := now.Add(leaseDuration)
	filter := bson.M{"$or": bson.A{
		bson.M{"status": backfilljob.StatusQueued},
		bson.M{"status": backfilljob.StatusRunning, "leaseUntil": bson.M{"$lt": now}},
	}}
	update := mongo.Pipeline{bson.D{{Key: "$set", Value: bson.M{
		"status":         backfilljob.StatusRunning,
		"workerId":       strings.TrimSpace(workerID),
		"updatedAt":      now,
		"heartbeatAt":    now,
		"leaseUntil":     leaseUntil,
		"startedAt":      bson.M{"$ifNull": bson.A{"$startedAt", now}},
		"attempts":       bson.M{"$add": bson.A{bson.M{"$ifNull": bson.A{"$attempts", 0}}, 1}},
		"progress.phase": "running",
	}}}}
	var job backfilljob.Job
	err := r.collection.FindOneAndUpdate(ctx, filter, update, options.FindOneAndUpdate().
		SetSort(bson.D{{Key: "createdAt", Value: 1}}).
		SetReturnDocument(options.After)).Decode(&job)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return backfilljob.Job{}, ErrNoBackfillJobAvailable
	}
	if err != nil {
		return backfilljob.Job{}, fmt.Errorf("claim backfill job: %w", err)
	}
	return job, nil
}

func (r *BackfillJobRepository) Heartbeat(ctx context.Context, id, workerID string, now time.Time, leaseDuration time.Duration, progress backfilljob.Progress) error {
	now = now.UTC()
	progress.Phase = "running"
	result, err := r.collection.UpdateOne(ctx, runningLeaseFilter(id, workerID), bson.M{"$set": bson.M{
		"progress": progress, "heartbeatAt": now, "leaseUntil": now.Add(leaseDuration), "updatedAt": now,
	}})
	if err != nil {
		return fmt.Errorf("heartbeat backfill job: %w", err)
	}
	if result.MatchedCount != 1 {
		return ErrBackfillJobLeaseLost
	}
	return nil
}

func (r *BackfillJobRepository) Complete(ctx context.Context, id, workerID string, now time.Time, progress backfilljob.Progress) error {
	now = now.UTC()
	progress.Phase = "succeeded"
	result, err := r.collection.UpdateOne(ctx, runningLeaseFilter(id, workerID), bson.M{
		"$set": bson.M{
			"status": backfilljob.StatusSucceeded, "progress": progress, "updatedAt": now, "finishedAt": now,
		},
		"$unset": bson.M{"leaseUntil": ""},
	})
	if err != nil {
		return fmt.Errorf("complete backfill job: %w", err)
	}
	if result.MatchedCount != 1 {
		return ErrBackfillJobLeaseLost
	}
	return nil
}

func (r *BackfillJobRepository) Fail(ctx context.Context, id, workerID string, now time.Time, progress backfilljob.Progress, cause string) error {
	now = now.UTC()
	progress.Phase = "failed"
	result, err := r.collection.UpdateOne(ctx, runningLeaseFilter(id, workerID), bson.M{
		"$set": bson.M{
			"status": backfilljob.StatusFailed, "progress": progress, "error": strings.TrimSpace(cause),
			"updatedAt": now, "finishedAt": now,
		},
		"$unset": bson.M{"leaseUntil": ""},
	})
	if err != nil {
		return fmt.Errorf("fail backfill job: %w", err)
	}
	if result.MatchedCount != 1 {
		return ErrBackfillJobLeaseLost
	}
	return nil
}

func (r *BackfillJobRepository) Release(ctx context.Context, id, workerID string, now time.Time, progress backfilljob.Progress) error {
	now = now.UTC()
	progress.Phase = "queued"
	result, err := r.collection.UpdateOne(ctx, runningLeaseFilter(id, workerID), bson.M{
		"$set": bson.M{
			"status": backfilljob.StatusQueued, "progress": progress, "updatedAt": now,
		},
		"$unset": bson.M{"leaseUntil": "", "workerId": "", "heartbeatAt": ""},
	})
	if err != nil {
		return fmt.Errorf("release backfill job: %w", err)
	}
	if result.MatchedCount != 1 {
		return ErrBackfillJobLeaseLost
	}
	return nil
}

func runningLeaseFilter(id, workerID string) bson.M {
	return bson.M{
		"_id": strings.TrimSpace(id), "status": backfilljob.StatusRunning, "workerId": strings.TrimSpace(workerID),
	}
}
