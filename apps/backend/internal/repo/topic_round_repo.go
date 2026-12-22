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

var ErrTopicRoundActive = errors.New("topic round already active")

type TopicRoundRepository interface {
	Create(ctx context.Context, r mtopic.TopicRound) (mtopic.TopicRound, error)
	Get(ctx context.Context, roundID string) (mtopic.TopicRound, error)
	FindActiveByTopic(ctx context.Context, topicID string) (mtopic.TopicRound, error)
	SetPlan(ctx context.Context, roundID string, plan any, parallel bool) error
	SetRunning(ctx context.Context, roundID string) error
	SetWaiting(ctx context.Context, roundID, messageID, agentID string, choices map[string]any, remaining []any) error
	AddChoiceAnswer(ctx context.Context, roundID string, answer mtopic.ChoiceAnswer) error
	UpdateDiscussion(ctx context.Context, roundID string, st mtopic.DiscussionState) error
	Complete(ctx context.Context, roundID string) error
	AbortActiveByTopic(ctx context.Context, topicID string) error
	Fail(ctx context.Context, roundID string, warning string) error
	DeleteByTopic(ctx context.Context, topicID string) error
	DeleteByRoom(ctx context.Context, roomID string) error
}

type mongoRoundRepo struct{ coll *mongo.Collection }

func NewMongoTopicRoundRepository(db *mongo.Database) TopicRoundRepository {
	return &mongoRoundRepo{coll: db.Collection(mtopic.CollRounds)}
}

func (r *mongoRoundRepo) Create(ctx context.Context, round mtopic.TopicRound) (mtopic.TopicRound, error) {
	ts := now()
	round.CreatedAt, round.UpdatedAt = ts, ts
	if round.Status == "" {
		round.Status = mtopic.RoundPlanning
	}
	if round.ChoiceAnswers == nil {
		round.ChoiceAnswers = []mtopic.ChoiceAnswer{}
	}
	_, err := r.coll.InsertOne(ctx, round)
	if mongo.IsDuplicateKeyError(err) {
		return mtopic.TopicRound{}, ErrTopicRoundActive
	}
	if err != nil {
		return mtopic.TopicRound{}, err
	}
	return round, nil
}

func (r *mongoRoundRepo) Get(ctx context.Context, roundID string) (mtopic.TopicRound, error) {
	var round mtopic.TopicRound
	err := r.coll.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&round)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return round, ErrTopicNotFound
	}
	return round, err
}

func (r *mongoRoundRepo) FindActiveByTopic(ctx context.Context, topicID string) (mtopic.TopicRound, error) {
	var round mtopic.TopicRound
	filter := bson.M{"topicId": topicID, "status": bson.M{"$in": bson.A{
		mtopic.RoundPlanning,
		mtopic.RoundRunning,
		mtopic.RoundWaiting,
	}}}
	opts := options.FindOne().SetSort(bson.D{{Key: "updatedAt", Value: -1}})
	err := r.coll.FindOne(ctx, filter, opts).Decode(&round)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return round, ErrTopicNotFound
	}
	return round, err
}

func (r *mongoRoundRepo) SetPlan(ctx context.Context, roundID string, plan any, parallel bool) error {
	return r.set(ctx, roundID, bson.M{
		"status":   mtopic.RoundRunning,
		"plan":     plan,
		"parallel": parallel,
	})
}

func (r *mongoRoundRepo) SetRunning(ctx context.Context, roundID string) error {
	return r.set(ctx, roundID, bson.M{
		"status":           mtopic.RoundRunning,
		"waitingMessageId": "",
		"waitingAgentId":   "",
		"waitingChoices":   nil,
		"remainingTurns":   nil,
	})
}

func (r *mongoRoundRepo) SetWaiting(ctx context.Context, roundID, messageID, agentID string, choices map[string]any, remaining []any) error {
	return r.set(ctx, roundID, bson.M{
		"status":           mtopic.RoundWaiting,
		"waitingMessageId": messageID,
		"waitingAgentId":   agentID,
		"waitingChoices":   choices,
		"remainingTurns":   remaining,
	})
}

func (r *mongoRoundRepo) AddChoiceAnswer(ctx context.Context, roundID string, answer mtopic.ChoiceAnswer) error {
	_, _ = r.coll.UpdateOne(ctx, bson.M{"roundId": roundID}, bson.M{
		"$pull": bson.M{"choiceAnswers": bson.M{"messageId": answer.MessageID, "blockIndex": answer.BlockIndex}},
	})
	_, err := r.coll.UpdateOne(ctx, bson.M{"roundId": roundID}, bson.M{
		"$push": bson.M{"choiceAnswers": answer},
		"$set":  bson.M{"updatedAt": now()},
	})
	return err
}

func (r *mongoRoundRepo) UpdateDiscussion(ctx context.Context, roundID string, st mtopic.DiscussionState) error {
	return r.set(ctx, roundID, bson.M{"discussion": st})
}

func (r *mongoRoundRepo) Complete(ctx context.Context, roundID string) error {
	return r.set(ctx, roundID, bson.M{"status": mtopic.RoundComplete})
}

func (r *mongoRoundRepo) AbortActiveByTopic(ctx context.Context, topicID string) error {
	ts := now()
	_, err := r.coll.UpdateMany(ctx, bson.M{"topicId": topicID, "status": bson.M{"$in": bson.A{
		mtopic.RoundPlanning,
		mtopic.RoundRunning,
		mtopic.RoundWaiting,
	}}}, bson.M{"$set": bson.M{"status": mtopic.RoundAborted, "updatedAt": ts}})
	return err
}

func (r *mongoRoundRepo) Fail(ctx context.Context, roundID string, warning string) error {
	return r.set(ctx, roundID, bson.M{"status": mtopic.RoundFailed, "warning": warning})
}

func (r *mongoRoundRepo) DeleteByTopic(ctx context.Context, topicID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"topicId": topicID})
	return err
}

func (r *mongoRoundRepo) DeleteByRoom(ctx context.Context, roomID string) error {
	_, err := r.coll.DeleteMany(ctx, bson.M{"roomId": roomID})
	return err
}

func (r *mongoRoundRepo) set(ctx context.Context, roundID string, set bson.M) error {
	if set == nil {
		set = bson.M{}
	}
	set["updatedAt"] = time.Now().UTC()
	res, err := r.coll.UpdateOne(ctx, bson.M{"roundId": roundID}, bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrTopicNotFound
	}
	return nil
}
