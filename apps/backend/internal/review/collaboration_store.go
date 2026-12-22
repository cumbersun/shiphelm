package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type CollaborationMongoStore struct{ units, rounds *mongo.Collection }

func NewCollaborationMongoStore(db *mongo.Database) *CollaborationMongoStore {
	if db == nil {
		return nil
	}
	return &CollaborationMongoStore{
		units:  db.Collection(CollaborationUnitsCollection),
		rounds: db.Collection(CollaborationRoundsCollection),
	}
}

type mongoIndexView struct {
	Keys   bson.D
	Unique bool
	Sparse bool
}

func collaborationUnitIndexModels() []mongoIndexView {
	return []mongoIndexView{
		{Keys: bson.D{{Key: "reviewWorkItemId", Value: 1}}, Unique: true},
		{Keys: bson.D{{Key: "sourceWorkItemId", Value: 1}, {Key: "sourceCompletionVersion", Value: 1}}, Unique: true},
		{Keys: bson.D{{Key: "requirementId", Value: 1}, {Key: "status", Value: 1}}},
	}
}

func collaborationRoundIndexModels() []mongoIndexView {
	return []mongoIndexView{
		{Keys: bson.D{{Key: "roundId", Value: 1}}, Unique: true},
		{Keys: bson.D{{Key: "unitId", Value: 1}, {Key: "roundNo", Value: 1}}, Unique: true},
		{Keys: bson.D{{Key: "attemptMessageId", Value: 1}}, Unique: true, Sparse: true},
		{Keys: bson.D{{Key: "unitId", Value: 1}, {Key: "cycleId", Value: 1}, {Key: "createdAt", Value: -1}}},
	}
}

func EnsureCollaborationIndexes(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return nil
	}
	if _, err := db.Collection(CollaborationUnitsCollection).Indexes().CreateMany(ctx, toMongoIndexModels(collaborationUnitIndexModels())); err != nil {
		return fmt.Errorf("ensure collaboration assessment unit indexes: %w", err)
	}
	if _, err := db.Collection(CollaborationRoundsCollection).Indexes().CreateMany(ctx, toMongoIndexModels(collaborationRoundIndexModels())); err != nil {
		return fmt.Errorf("ensure collaboration assessment round indexes: %w", err)
	}
	return nil
}

func toMongoIndexModels(views []mongoIndexView) []mongo.IndexModel {
	models := make([]mongo.IndexModel, 0, len(views))
	for _, view := range views {
		model := mongo.IndexModel{Keys: view.Keys}
		if view.Unique || view.Sparse {
			opts := options.Index()
			if view.Unique {
				opts.SetUnique(true)
			}
			if view.Sparse {
				opts.SetSparse(true)
			}
			model.Options = opts
		}
		models = append(models, model)
	}
	return models
}

func (s *CollaborationMongoStore) EnsureUnit(ctx context.Context, unit CollaborationAssessmentUnit) (*CollaborationAssessmentUnit, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	now := time.Now().UTC()
	if unit.UnitID == "" {
		unit.UnitID = NewID()
	}
	if unit.Status == "" {
		unit.Status = CollaborationWaitingAI
	}
	if unit.Attempts == nil {
		unit.Attempts = []CollaborationAttempt{}
	}
	unit.CreatedAt, unit.UpdatedAt = now, now
	_, err := s.units.UpdateOne(ctx, bson.M{"reviewWorkItemId": unit.ReviewWorkItemID}, bson.M{
		"$setOnInsert": unit,
	}, options.Update().SetUpsert(true))
	if err != nil {
		return nil, err
	}
	return s.GetUnitByReviewWorkItem(ctx, unit.ReviewWorkItemID)
}

func (s *CollaborationMongoStore) StartCycle(ctx context.Context, unitID, completionVersion string, snapshot CollaborationSourceSnapshot) (*CollaborationAssessmentUnit, error) {
	unit, err := s.GetUnit(ctx, unitID)
	if err != nil || unit == nil {
		return unit, err
	}
	if unit.SourceCompletionVersion == completionVersion && unit.Status != CollaborationInvalidated && unit.Status != CollaborationWaitingQualityReview {
		markCollaborationRetry(unit)
		return unit, nil
	}
	now := time.Now().UTC()
	_, err = s.units.UpdateOne(ctx, bson.M{"unitId": unitID}, bson.M{"$set": bson.M{
		"sourceCompletionVersion": completionVersion,
		"sourceArtifact":          snapshot,
		"cycleId":                 NewID(),
		"status":                  CollaborationWaitingAI,
		"currentRoundId":          "",
		"error":                   nil,
		"updatedAt":               now,
	}})
	if err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, unitID)
}

func (s *CollaborationMongoStore) GetUnit(ctx context.Context, unitID string) (*CollaborationAssessmentUnit, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	var unit CollaborationAssessmentUnit
	err := s.units.FindOne(ctx, bson.M{"unitId": unitID}).Decode(&unit)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	markCollaborationRetry(&unit)
	return &unit, nil
}

func (s *CollaborationMongoStore) GetUnitByReviewWorkItem(ctx context.Context, reviewWorkItemID string) (*CollaborationAssessmentUnit, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	var unit CollaborationAssessmentUnit
	err := s.units.FindOne(ctx, bson.M{"reviewWorkItemId": reviewWorkItemID}).Decode(&unit)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	markCollaborationRetry(&unit)
	return &unit, nil
}

func (s *CollaborationMongoStore) GetRoundByAttemptMessageID(ctx context.Context, messageID string) (*CollaborationAssessmentRound, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return nil, nil
	}
	var round CollaborationAssessmentRound
	err := s.rounds.FindOne(ctx, bson.M{"attemptMessageId": messageID}).Decode(&round)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &round, nil
}

func (s *CollaborationMongoStore) AppendAttempt(ctx context.Context, unitID, cycleID string, attempt CollaborationAttempt) error {
	if s == nil {
		return NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	if attempt.Status == "" {
		attempt.Status = AttemptRunning
	}
	result, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "cycleId": cycleID}, bson.M{
		"$push": bson.M{"attempts": attempt},
		"$set":  bson.M{"status": CollaborationWaitingAI, "currentAttemptNo": attempt.AttemptNo, "updatedAt": time.Now().UTC()},
	})
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "collaboration cycle changed", true)
	}
	return nil
}

func (s *CollaborationMongoStore) CompleteAttempt(ctx context.Context, unitID, cycleID, messageID, threadID string, result *CollaborationAIResult, failure *CollaborationAttemptError) (*CollaborationAssessmentUnit, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	now := time.Now().UTC()
	filter := bson.M{"unitId": unitID, "cycleId": cycleID, "attempts": bson.M{"$elemMatch": bson.M{"messageId": messageID}}}
	set := bson.M{"attempts.$.completedAt": now, "attempts.$.threadId": threadID, "updatedAt": now}
	if failure != nil {
		set["attempts.$.status"] = AttemptFailed
		set["attempts.$.error"] = failure
		set["status"] = CollaborationFailed
		set["error"] = failure
		update, err := s.units.UpdateOne(ctx, filter, bson.M{"$set": set})
		if err != nil {
			return nil, err
		}
		if update.MatchedCount == 0 {
			return s.GetUnit(ctx, unitID)
		}
		return s.GetUnit(ctx, unitID)
	}
	if result == nil {
		return nil, NewError(409, "COLLABORATION_DECISIONS_INVALID", "collaboration result is missing", false)
	}
	if existing, err := s.GetRoundByAttemptMessageID(ctx, messageID); err != nil {
		return nil, err
	} else if existing != nil {
		set["attempts.$.status"] = AttemptSucceeded
		set["status"] = CollaborationPendingConfirmation
		set["currentRoundId"] = existing.RoundID
		set["currentRoundNo"] = existing.RoundNo
		set["error"] = nil
		if _, err := s.units.UpdateOne(ctx, filter, bson.M{"$set": set}); err != nil {
			return nil, err
		}
		return s.GetUnit(ctx, unitID)
	}
	unit, err := s.GetUnit(ctx, unitID)
	if err != nil || unit == nil {
		return unit, err
	}
	round := CollaborationAssessmentRound{
		RoundID: NewID(), UnitID: unitID, CycleID: cycleID, RoundNo: unit.CurrentRoundNo + 1,
		SchemaVersion: CollaborationSchemaVersion, AttemptMessageID: messageID, ThreadID: threadID,
		Source: unit.SourceArtifact, AIResult: *result, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.rounds.InsertOne(ctx, round); err != nil {
		if existing, lookupErr := s.GetRoundByAttemptMessageID(ctx, messageID); lookupErr == nil && existing != nil {
			round = *existing
		} else {
			return nil, err
		}
	}
	set["attempts.$.status"] = AttemptSucceeded
	set["status"] = CollaborationPendingConfirmation
	set["currentRoundId"] = round.RoundID
	set["currentRoundNo"] = round.RoundNo
	set["error"] = nil
	if _, err := s.units.UpdateOne(ctx, filter, bson.M{"$set": set}); err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, unitID)
}

func (s *CollaborationMongoStore) GetRound(ctx context.Context, roundID string) (*CollaborationAssessmentRound, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	roundID = strings.TrimSpace(roundID)
	if roundID == "" {
		return nil, nil
	}
	var round CollaborationAssessmentRound
	err := s.rounds.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&round)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &round, nil
}

func (s *CollaborationMongoStore) ListRoundsByCycle(ctx context.Context, unitID, cycleID string) ([]CollaborationAssessmentRound, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	cursor, err := s.rounds.Find(ctx, bson.M{"unitId": unitID, "cycleId": cycleID}, options.Find().SetSort(bson.D{{Key: "roundNo", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var rounds []CollaborationAssessmentRound
	if err := cursor.All(ctx, &rounds); err != nil {
		return nil, err
	}
	if rounds == nil {
		rounds = []CollaborationAssessmentRound{}
	}
	return rounds, nil
}

func (s *CollaborationMongoStore) Confirm(ctx context.Context, unitID, cycleID, roundID string, expectedConfirmedAt *time.Time, confirmation CollaborationConfirmation) (*CollaborationAssessmentUnit, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	now := time.Now().UTC()
	confirmation.ConfirmedAt = &now
	roundFilter := bson.M{"roundId": roundID, "unitId": unitID, "cycleId": cycleID}
	if expectedConfirmedAt == nil {
		roundFilter["confirmation"] = bson.M{"$exists": false}
	} else {
		roundFilter["confirmation.confirmedAt"] = *expectedConfirmedAt
	}
	roundResult, err := s.rounds.UpdateOne(ctx, roundFilter, bson.M{"$set": bson.M{"confirmation": confirmation, "updatedAt": now}})
	if err != nil {
		return nil, err
	}
	if roundResult.MatchedCount == 0 {
		return nil, NewError(409, "COLLABORATION_CONFIRMATION_STALE", "确认结果已被其他人修改", true)
	}
	unitResult, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "currentRoundId": roundID,
		"status": bson.M{"$in": bson.A{CollaborationPendingConfirmation, CollaborationConfirmed}},
	}, bson.M{"$set": bson.M{"status": CollaborationConfirmed, "error": nil, "updatedAt": now}})
	if err != nil {
		return nil, err
	}
	if unitResult.MatchedCount == 0 {
		return nil, NewError(409, "COLLABORATION_CYCLE_STALE", "当前协同确认周期已变化", true)
	}
	return s.GetUnit(ctx, unitID)
}

// ConfirmFailedManually records a human decision after AI failure as a distinct
// round. The failed AI attempt remains in the unit history for audit.
func (s *CollaborationMongoStore) ConfirmFailedManually(ctx context.Context, unit *CollaborationAssessmentUnit, confirmation CollaborationConfirmation) (*CollaborationAssessmentUnit, error) {
	if s == nil || unit == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	now := time.Now().UTC()
	confirmation.ConfirmedAt = &now
	round := CollaborationAssessmentRound{
		RoundID: NewID(), Origin: "manual", UnitID: unit.UnitID, CycleID: unit.CycleID,
		RoundNo: unit.CurrentRoundNo + 1, SchemaVersion: CollaborationSchemaVersion,
		Source: unit.SourceArtifact, Confirmation: &confirmation, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.rounds.InsertOne(ctx, round); err != nil {
		return nil, err
	}
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unit.UnitID, "cycleId": unit.CycleID, "status": CollaborationFailed,
		"currentRoundId": unit.CurrentRoundID, "currentRoundNo": unit.CurrentRoundNo,
	}, bson.M{"$set": bson.M{
		"status": CollaborationConfirmed, "currentRoundId": round.RoundID,
		"currentRoundNo": round.RoundNo, "error": nil, "updatedAt": now,
	}})
	if err != nil || result.MatchedCount == 0 {
		_, _ = s.rounds.DeleteOne(ctx, bson.M{"roundId": round.RoundID})
		if err != nil {
			return nil, err
		}
		return nil, NewError(409, "COLLABORATION_CYCLE_STALE", "当前协同确认周期已变化", true)
	}
	return s.GetUnit(ctx, unit.UnitID)
}

func (s *CollaborationMongoStore) Invalidate(ctx context.Context, unitID string) (*CollaborationAssessmentUnit, error) {
	if s == nil {
		return nil, NewError(503, "COLLABORATION_STORAGE_UNAVAILABLE", "collaboration storage is unavailable", true)
	}
	_, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "status": bson.M{"$nin": bson.A{CollaborationDeleted}}}, bson.M{"$set": bson.M{
		"status": CollaborationInvalidated, "currentRoundId": "", "error": nil, "updatedAt": time.Now().UTC(),
	}})
	if err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, unitID)
}
