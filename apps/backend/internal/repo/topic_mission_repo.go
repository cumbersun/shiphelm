package repo

import (
	"context"
	"errors"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// ───────────────────────── MissionRepository ─────────────────────────

type MissionRepository interface {
	Create(ctx context.Context, m mtopic.Mission) (mtopic.Mission, error)
	Get(ctx context.Context, missionID string) (mtopic.Mission, error)
	FindActiveByTopic(ctx context.Context, topicID string) (mtopic.Mission, error)
	ListByTopic(ctx context.Context, topicID string, limit int) ([]mtopic.Mission, error)
	ListByOwner(ctx context.Context, ownerUserID string, limit int) ([]mtopic.Mission, error)
	Start(ctx context.Context, missionID string) error
	SetStatus(ctx context.Context, missionID, status string) error
	UpdateConsumed(ctx context.Context, missionID string, c mtopic.Consumed) error
	SetAcceptance(ctx context.Context, missionID string, criteria []mtopic.Criterion) error
	AddAssumption(ctx context.Context, missionID string, a mtopic.Assumption) error
	Finish(ctx context.Context, missionID, status string, verdict *mtopic.Verdict, deliverables []mtopic.DeliverableRef, savedTo []string) error
}

type mongoMissionRepo struct{ coll *mongo.Collection }

// NewMongoMissionRepository 构造 Mission 仓储。
func NewMongoMissionRepository(db *mongo.Database) MissionRepository {
	return &mongoMissionRepo{coll: db.Collection(mtopic.CollMissions)}
}

func (r *mongoMissionRepo) Create(ctx context.Context, m mtopic.Mission) (mtopic.Mission, error) {
	ts := now()
	m.CreatedAt, m.UpdatedAt = ts, ts
	if m.Status == "" {
		m.Status = mtopic.MissionRunning
	}
	if m.Acceptance == nil {
		m.Acceptance = []mtopic.Criterion{}
	}
	if m.Consumed.UpdatedAt.IsZero() {
		m.Consumed.UpdatedAt = ts
	}
	if _, err := r.coll.InsertOne(ctx, m); err != nil {
		return mtopic.Mission{}, err
	}
	return m, nil
}

func (r *mongoMissionRepo) Get(ctx context.Context, missionID string) (mtopic.Mission, error) {
	var m mtopic.Mission
	err := r.coll.FindOne(ctx, bson.M{"missionId": missionID}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return m, ErrTopicNotFound
	}
	return m, err
}

func (r *mongoMissionRepo) FindActiveByTopic(ctx context.Context, topicID string) (mtopic.Mission, error) {
	var m mtopic.Mission
	filter := bson.M{"topicId": topicID, "status": bson.M{"$in": toAnySlice(mtopic.MissionActiveStatuses)}}
	opts := options.FindOne().SetSort(bson.D{{Key: "createdAt", Value: -1}})
	err := r.coll.FindOne(ctx, filter, opts).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return m, ErrTopicNotFound
	}
	return m, err
}

func (r *mongoMissionRepo) ListByTopic(ctx context.Context, topicID string, limit int) ([]mtopic.Mission, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := r.coll.Find(ctx, bson.M{"topicId": topicID}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []mtopic.Mission{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoMissionRepo) ListByOwner(ctx context.Context, ownerUserID string, limit int) ([]mtopic.Mission, error) {
	opts := options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := r.coll.Find(ctx, bson.M{"ownerUserId": ownerUserID}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []mtopic.Mission{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *mongoMissionRepo) SetStatus(ctx context.Context, missionID, status string) error {
	return r.set(ctx, missionID, bson.M{"status": status})
}

func (r *mongoMissionRepo) Start(ctx context.Context, missionID string) error {
	ts := now()
	return r.set(ctx, missionID, bson.M{"status": mtopic.MissionRunning, "startedAt": ts})
}

func (r *mongoMissionRepo) UpdateConsumed(ctx context.Context, missionID string, c mtopic.Consumed) error {
	c.UpdatedAt = now()
	return r.set(ctx, missionID, bson.M{"consumed": c})
}

func (r *mongoMissionRepo) SetAcceptance(ctx context.Context, missionID string, criteria []mtopic.Criterion) error {
	if criteria == nil {
		criteria = []mtopic.Criterion{}
	}
	return r.set(ctx, missionID, bson.M{"acceptance": criteria})
}

func (r *mongoMissionRepo) AddAssumption(ctx context.Context, missionID string, a mtopic.Assumption) error {
	if a.At.IsZero() {
		a.At = now()
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"missionId": missionID}, bson.M{
		"$push": bson.M{"assumptions": a},
		"$set":  bson.M{"updatedAt": now()},
	})
	return err
}

func (r *mongoMissionRepo) Finish(ctx context.Context, missionID, status string, verdict *mtopic.Verdict, deliverables []mtopic.DeliverableRef, savedTo []string) error {
	ts := now()
	set := bson.M{"status": status, "finishedAt": ts, "updatedAt": ts}
	if verdict != nil {
		set["verdict"] = verdict
	}
	if deliverables != nil {
		set["deliverables"] = deliverables
	}
	if savedTo != nil {
		set["deliverable.savedTo"] = savedTo
	}
	res, err := r.coll.UpdateOne(ctx, bson.M{"missionId": missionID}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrTopicNotFound
	}
	return nil
}

func (r *mongoMissionRepo) set(ctx context.Context, missionID string, set bson.M) error {
	if set == nil {
		set = bson.M{}
	}
	set["updatedAt"] = time.Now().UTC()
	res, err := r.coll.UpdateOne(ctx, bson.M{"missionId": missionID}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrTopicNotFound
	}
	return nil
}

// ───────────────────────── MissionEventRepository ─────────────────────────

type MissionEventRepository interface {
	Append(ctx context.Context, ev mtopic.MissionEvent) error
	AppendMany(ctx context.Context, evs []mtopic.MissionEvent) (int, error)
	List(ctx context.Context, missionID string, sinceSeq int64, limit int) ([]mtopic.MissionEvent, error)
}

type mongoMissionEventRepo struct{ coll *mongo.Collection }

// NewMongoMissionEventRepository 构造 MissionEvent 仓储。
func NewMongoMissionEventRepository(db *mongo.Database) MissionEventRepository {
	return &mongoMissionEventRepo{coll: db.Collection(mtopic.CollMissionEvents)}
}

// Append 幂等写入：以 (missionId, seq) 为键 upsert，重连补传不重复。
func (r *mongoMissionEventRepo) Append(ctx context.Context, ev mtopic.MissionEvent) error {
	if ev.At.IsZero() {
		ev.At = now()
	}
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"missionId": ev.MissionID, "seq": ev.Seq},
		bson.M{"$setOnInsert": ev},
		options.Update().SetUpsert(true),
	)
	return err
}

func (r *mongoMissionEventRepo) AppendMany(ctx context.Context, evs []mtopic.MissionEvent) (int, error) {
	n := 0
	for _, ev := range evs {
		if err := r.Append(ctx, ev); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (r *mongoMissionEventRepo) List(ctx context.Context, missionID string, sinceSeq int64, limit int) ([]mtopic.MissionEvent, error) {
	filter := bson.M{"missionId": missionID}
	if sinceSeq > 0 {
		filter["seq"] = bson.M{"$gt": sinceSeq}
	}
	opts := options.Find().SetSort(bson.D{{Key: "seq", Value: 1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []mtopic.MissionEvent{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func toAnySlice(ss []string) bson.A {
	a := make(bson.A, 0, len(ss))
	for _, s := range ss {
		a = append(a, s)
	}
	return a
}
