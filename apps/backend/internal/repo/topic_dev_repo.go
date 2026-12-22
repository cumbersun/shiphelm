package repo

import (
	"context"
	"errors"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ───────────────────────── DevSession ─────────────────────────

// TopicDevSessionRepository 开发会话仓储（单集合，按 topicId / devSessionId 检索）。
type TopicDevSessionRepository interface {
	GetByTopic(ctx context.Context, topicID string) (mtopic.DevSession, error)
	Get(ctx context.Context, devSessionID string) (mtopic.DevSession, error)
	Create(ctx context.Context, ds mtopic.DevSession) (mtopic.DevSession, error)
	Update(ctx context.Context, devSessionID string, set bson.M) (mtopic.DevSession, error)
	UpsertUnit(ctx context.Context, devSessionID string, unit mtopic.DevWorkUnit) (mtopic.DevSession, error)
	RemoveUnit(ctx context.Context, devSessionID, unitID string) (mtopic.DevSession, error)
	Delete(ctx context.Context, devSessionID string) error
}

type mongoDevSessionRepo struct{ coll *mongo.Collection }

// NewMongoTopicDevSessionRepository 构造开发会话仓储。
func NewMongoTopicDevSessionRepository(db *mongo.Database) TopicDevSessionRepository {
	return &mongoDevSessionRepo{coll: db.Collection(mtopic.CollDevSessions)}
}

func (r *mongoDevSessionRepo) GetByTopic(ctx context.Context, topicID string) (mtopic.DevSession, error) {
	var ds mtopic.DevSession
	err := r.coll.FindOne(ctx, bson.M{"topicId": topicID}).Decode(&ds)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ds, ErrTopicNotFound
	}
	return ds, err
}

func (r *mongoDevSessionRepo) Get(ctx context.Context, devSessionID string) (mtopic.DevSession, error) {
	var ds mtopic.DevSession
	err := r.coll.FindOne(ctx, bson.M{"devSessionId": devSessionID}).Decode(&ds)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ds, ErrTopicNotFound
	}
	return ds, err
}

func (r *mongoDevSessionRepo) Create(ctx context.Context, ds mtopic.DevSession) (mtopic.DevSession, error) {
	ts := now()
	ds.CreatedAt, ds.UpdatedAt = ts, ts
	if ds.Status == "" {
		ds.Status = "idle"
	}
	if ds.Units == nil {
		ds.Units = []mtopic.DevWorkUnit{}
	}
	if _, err := r.coll.InsertOne(ctx, ds); err != nil {
		return mtopic.DevSession{}, err
	}
	return ds, nil
}

func (r *mongoDevSessionRepo) Update(ctx context.Context, devSessionID string, set bson.M) (mtopic.DevSession, error) {
	if set == nil {
		set = bson.M{}
	}
	set["updatedAt"] = now()
	var ds mtopic.DevSession
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"devSessionId": devSessionID}, bson.M{"$set": set}, opts).Decode(&ds)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ds, ErrTopicNotFound
	}
	return ds, err
}

// UpsertUnit 单元存在则定位更新、不存在则 $push（对齐 RoomRepo.UpdateMember/AddMember 两段式）。
func (r *mongoDevSessionRepo) UpsertUnit(ctx context.Context, devSessionID string, unit mtopic.DevWorkUnit) (mtopic.DevSession, error) {
	ts := now()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	// 先尝试定位已存在单元更新。
	var ds mtopic.DevSession
	err := r.coll.FindOneAndUpdate(
		ctx,
		bson.M{"devSessionId": devSessionID, "units.unitId": unit.UnitID},
		bson.M{"$set": bson.M{"units.$": unit, "updatedAt": ts, "lastActivityAt": ts}},
		opts,
	).Decode(&ds)
	if err == nil {
		return ds, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return ds, err
	}
	// 不存在则追加。
	err = r.coll.FindOneAndUpdate(
		ctx,
		bson.M{"devSessionId": devSessionID},
		bson.M{"$push": bson.M{"units": unit}, "$set": bson.M{"updatedAt": ts, "lastActivityAt": ts}},
		opts,
	).Decode(&ds)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ds, ErrTopicNotFound
	}
	return ds, err
}

func (r *mongoDevSessionRepo) RemoveUnit(ctx context.Context, devSessionID, unitID string) (mtopic.DevSession, error) {
	ts := now()
	opts := options.FindOneAndUpdate().SetReturnDocument(options.After)
	var ds mtopic.DevSession
	err := r.coll.FindOneAndUpdate(
		ctx,
		bson.M{"devSessionId": devSessionID},
		bson.M{"$pull": bson.M{"units": bson.M{"unitId": unitID}}, "$set": bson.M{"updatedAt": ts}},
		opts,
	).Decode(&ds)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return ds, ErrTopicNotFound
	}
	return ds, err
}

func (r *mongoDevSessionRepo) Delete(ctx context.Context, devSessionID string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"devSessionId": devSessionID})
	return err
}
