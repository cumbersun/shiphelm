package review

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type MongoStore struct {
	db        *mongo.Database
	instances *mongo.Collection
	rounds    *mongo.Collection
}

func NewMongoStore(db *mongo.Database) *MongoStore {
	if db == nil {
		return nil
	}
	return &MongoStore{
		db:        db,
		instances: db.Collection(InstancesCollection),
		rounds:    db.Collection(RoundsCollection),
	}
}

func EnsureIndexes(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return nil
	}
	unique := func(keys bson.D) mongo.IndexModel {
		return mongo.IndexModel{Keys: keys, Options: options.Index().SetUnique(true)}
	}
	if _, err := db.Collection(InstancesCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		unique(bson.D{{Key: "instanceId", Value: 1}}),
		unique(bson.D{{Key: "workItemId", Value: 1}}),
		unique(bson.D{{Key: "requirementId", Value: 1}, {Key: "reviewType", Value: 1}}),
	}); err != nil {
		return fmt.Errorf("ensure review instance indexes: %w", err)
	}
	if _, err := db.Collection(RoundsCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		unique(bson.D{{Key: "roundId", Value: 1}}),
		unique(bson.D{{Key: "instanceId", Value: 1}, {Key: "roundNo", Value: 1}}),
		unique(bson.D{{Key: "trigger.idempotencyKey", Value: 1}}),
		{Keys: bson.D{{Key: "instanceId", Value: 1}, {Key: "status", Value: 1}}},
		{Keys: bson.D{{Key: "workItemId", Value: 1}, {Key: "roundNo", Value: -1}}},
	}); err != nil {
		return fmt.Errorf("ensure review round indexes: %w", err)
	}
	return nil
}

func (s *MongoStore) GetInstanceByWorkItem(ctx context.Context, workItemID string) (*AIReviewInstance, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var value AIReviewInstance
	err := s.instances.FindOne(ctx, bson.M{"workItemId": workItemID}).Decode(&value)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &value, err
}

func (s *MongoStore) GetInstanceByRequirement(ctx context.Context, requirementID, reviewType string) (*AIReviewInstance, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var value AIReviewInstance
	err := s.instances.FindOne(ctx, bson.M{"requirementId": requirementID, "reviewType": reviewType}).Decode(&value)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &value, err
}

func (s *MongoStore) GetRound(ctx context.Context, roundID string) (*AIReviewRound, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var value AIReviewRound
	err := s.rounds.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&value)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &value, err
}

// EnsureRound creates manual information reviews. Idempotent calls reuse existing
// rounds unchanged, including their historical AI attempts.
func (s *MongoStore) EnsureRound(ctx context.Context, input TriggerInput, snapshot ReviewSourceSnapshot) (*AIReviewInstance, *AIReviewRound, error) {
	if s == nil {
		return nil, nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	idempotencyKey := TypeRequirementInfo + ":" + input.RequirementNodeID + ":" + input.CompletionVersion
	var existing AIReviewRound
	if err := s.rounds.FindOne(ctx, bson.M{"trigger.idempotencyKey": idempotencyKey}).Decode(&existing); err == nil {
		instance, loadErr := s.GetInstanceByWorkItem(ctx, input.WorkItemID)
		if loadErr != nil {
			return nil, nil, loadErr
		}
		if instance == nil {
			instance, loadErr = s.ensureInstance(ctx, input)
			if loadErr != nil {
				return nil, nil, loadErr
			}
		}
		attached, attachErr := s.attachRound(ctx, instance, &existing)
		if attachErr != nil {
			return nil, nil, attachErr
		}
		if !attached {
			return instance, nil, nil
		}
		instance, loadErr = s.GetInstanceByWorkItem(ctx, input.WorkItemID)
		return instance, &existing, loadErr
	} else if !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil, err
	}

	now := time.Now().UTC()
	instance, err := s.ensureInstance(ctx, input)
	if err != nil {
		return nil, nil, err
	}
	if instance.CurrentTriggerAt != nil && !input.CompletedAt.After(*instance.CurrentTriggerAt) {
		return instance, nil, nil
	}

	for retry := 0; retry < 4; retry++ {
		roundNo := instance.CurrentRoundNo + 1
		roundID := NewID()
		round := &AIReviewRound{
			RoundID:       roundID,
			InstanceID:    instance.InstanceID,
			RequirementID: input.RequirementID,
			WorkItemID:    input.WorkItemID,
			RoundNo:       roundNo,
			ReviewType:    TypeRequirementInfo,
			Status:        RoundPendingConfirm,
			ManualReview:  true,
			Trigger: ReviewTrigger{
				Type:              "NODE_COMPLETED",
				NodeID:            input.RequirementNodeID,
				NodeCode:          input.NodeCode,
				NodeCompletedAt:   input.CompletedAt,
				CompletionVersion: input.CompletionVersion,
				IdempotencyKey:    idempotencyKey,
			},
			SourceSnapshot: snapshot,
			Attempts:       []ReviewAttempt{},
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if _, err := s.rounds.InsertOne(ctx, round); err != nil {
			if !mongo.IsDuplicateKeyError(err) {
				return nil, nil, err
			}
			if findErr := s.rounds.FindOne(ctx, bson.M{"trigger.idempotencyKey": idempotencyKey}).Decode(&existing); findErr == nil {
				attached, attachErr := s.attachRound(ctx, instance, &existing)
				if attachErr != nil || !attached {
					return instance, nil, attachErr
				}
				return s.GetInstanceAndRound(ctx, input.WorkItemID, existing.RoundID)
			}
			var collision AIReviewRound
			if findErr := s.rounds.FindOne(ctx, bson.M{"instanceId": instance.InstanceID, "roundNo": roundNo}).Decode(&collision); findErr == nil {
				if !input.CompletedAt.After(collision.Trigger.NodeCompletedAt) {
					return instance, nil, nil
				}
				_, _ = s.attachRound(ctx, instance, &collision)
			}
			instance, err = s.GetInstanceByWorkItem(ctx, input.WorkItemID)
			if err != nil {
				return nil, nil, err
			}
			continue
		}
		attached, err := s.attachRound(ctx, instance, round)
		if err != nil {
			return nil, nil, err
		}
		if !attached {
			_, _ = s.rounds.UpdateOne(ctx, bson.M{"roundId": roundID, "status": round.Status}, bson.M{"$set": bson.M{"status": RoundSuperseded, "updatedAt": time.Now().UTC()}})
			return instance, nil, nil
		}
		instance, err = s.GetInstanceByWorkItem(ctx, input.WorkItemID)
		return instance, round, err
	}
	return nil, nil, NewError(409, "REVIEW_ROUND_CONFLICT", "review round changed concurrently", true)
}

func (s *MongoStore) ensureInstance(ctx context.Context, input TriggerInput) (*AIReviewInstance, error) {
	instance, err := s.GetInstanceByWorkItem(ctx, input.WorkItemID)
	if err != nil || instance != nil {
		return instance, err
	}
	now := time.Now().UTC()
	instance = &AIReviewInstance{
		InstanceID: NewID(), RequirementID: input.RequirementID, WorkItemID: input.WorkItemID,
		RequirementNodeID: input.RequirementNodeID, ReviewType: TypeRequirementInfo,
		Status: InstancePending, CurrentValues: map[string]any{}, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.instances.InsertOne(ctx, instance); err != nil && !mongo.IsDuplicateKeyError(err) {
		return nil, err
	}
	return s.GetInstanceByWorkItem(ctx, input.WorkItemID)
}

func (s *MongoStore) attachRound(ctx context.Context, instance *AIReviewInstance, round *AIReviewRound) (bool, error) {
	if instance == nil || round == nil || round.Status == RoundSuperseded {
		return false, nil
	}
	if instance.CurrentRoundID != nil && *instance.CurrentRoundID == round.RoundID {
		return true, nil
	}
	result, err := s.instances.UpdateOne(ctx, bson.M{
		"instanceId": instance.InstanceID,
		"$and": bson.A{
			bson.M{"$or": bson.A{bson.M{"currentRoundId": nil}, bson.M{"currentRoundNo": bson.M{"$lt": round.RoundNo}}}},
			bson.M{"$or": bson.A{bson.M{"currentTriggerAt": bson.M{"$exists": false}}, bson.M{"currentTriggerAt": nil}, bson.M{"currentTriggerAt": bson.M{"$lte": round.Trigger.NodeCompletedAt}}}},
		},
	}, bson.M{"$set": bson.M{
		"status": round.Status, "currentRoundId": round.RoundID, "currentRoundNo": round.RoundNo,
		"currentTriggerAt": round.Trigger.NodeCompletedAt, "updatedAt": time.Now().UTC(),
	}})
	attached := result != nil && result.ModifiedCount == 1
	if err != nil || !attached || instance.CurrentRoundID == nil || *instance.CurrentRoundID == round.RoundID {
		return attached, err
	}
	// A newer node-completion round replaces the previous current round. Keep
	// completed history intact, but make any still-active predecessor terminal
	// so a late AI response cannot be presented as another confirmable result.
	_, _ = s.rounds.UpdateOne(ctx, bson.M{
		"roundId": *instance.CurrentRoundID,
		"status":  bson.M{"$nin": bson.A{RoundCompleted, RoundSuperseded}},
	}, bson.M{"$set": bson.M{"status": RoundSuperseded, "updatedAt": time.Now().UTC()}})
	return true, nil
}

func (s *MongoStore) GetInstanceAndRound(ctx context.Context, workItemID, roundID string) (*AIReviewInstance, *AIReviewRound, error) {
	instance, err := s.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil {
		return nil, nil, err
	}
	round, err := s.GetRound(ctx, roundID)
	return instance, round, err
}

func (s *MongoStore) AppendRetryAttempt(ctx context.Context, roundID string, attempt ReviewAttempt) (*AIReviewRound, error) {
	now := time.Now().UTC()
	filter := bson.M{
		"roundId":  roundID,
		"status":   RoundWaitingAI,
		"attempts": bson.M{"$elemMatch": bson.M{"attemptNo": bson.M{"$exists": true}}},
	}
	// Only a failed current attempt may transition back to queued. The current
	// attempt number is checked in the update expression to make double-clicks safe.
	var current AIReviewRound
	if err := s.rounds.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&current); err != nil {
		return nil, err
	}
	if len(current.Attempts) == 0 || current.Attempts[len(current.Attempts)-1].Status != AttemptFailed {
		return nil, NewError(409, "AI_EXECUTION_IN_PROGRESS", "current AI execution is not retryable", false)
	}
	attempt.AttemptNo = current.CurrentAttemptNo + 1
	filter["currentAttemptNo"] = current.CurrentAttemptNo
	update := bson.M{"$push": bson.M{"attempts": attempt}, "$set": bson.M{
		"currentAttemptNo": attempt.AttemptNo, "status": RoundWaitingAI, "updatedAt": now,
	}}
	result, err := s.rounds.UpdateOne(ctx, filter, update)
	if err != nil {
		return nil, err
	}
	if result.ModifiedCount != 1 {
		return nil, NewError(409, "AI_EXECUTION_IN_PROGRESS", "review attempt changed concurrently", false)
	}
	_, _ = s.instances.UpdateOne(ctx, bson.M{"instanceId": current.InstanceID, "currentRoundId": roundID}, bson.M{"$set": bson.M{"status": InstanceWaitingAI, "updatedAt": now}})
	return s.GetRound(ctx, roundID)
}

func (s *MongoStore) MarkAttemptRunning(ctx context.Context, roundID string, attemptNo int, startedAt time.Time) error {
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"roundId": roundID, "currentAttemptNo": attemptNo, "status": RoundWaitingAI,
		"attempts": bson.M{"$elemMatch": bson.M{"attemptNo": attemptNo, "status": AttemptQueued}},
	}, bson.M{"$set": bson.M{
		"attempts.$[attempt].status":    AttemptRunning,
		"attempts.$[attempt].startedAt": startedAt,
		"updatedAt":                     startedAt,
	}}, options.Update().SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{"attempt.attemptNo": attemptNo, "attempt.status": AttemptQueued}}}))
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return NewError(409, "REVIEW_ROUND_STALE", "review attempt is no longer queued", false)
	}
	return nil
}

func (s *MongoStore) SetAttemptProviderIDs(ctx context.Context, roundID string, attemptNo int, threadID, repairMessageID string, runCount, repairCount int) error {
	now := time.Now().UTC()
	set := bson.M{
		"attempts.$[attempt].threadId":          threadID,
		"attempts.$[attempt].runCount":          runCount,
		"attempts.$[attempt].formatRepairCount": repairCount,
		"updatedAt":                             now,
	}
	if repairMessageID != "" {
		set["attempts.$[attempt].formatRepairMessageId"] = repairMessageID
	}
	return s.updateAttempt(ctx, roundID, attemptNo, set)
}

func (s *MongoStore) MarkAttemptSucceeded(ctx context.Context, roundID string, attemptNo int, suggestion AISuggestion) error {
	now := time.Now().UTC()
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"roundId": roundID, "currentAttemptNo": attemptNo, "status": RoundWaitingAI,
		"attempts": bson.M{"$elemMatch": bson.M{"attemptNo": attemptNo, "status": bson.M{"$in": bson.A{AttemptQueued, AttemptRunning}}}},
	}, bson.M{"$set": bson.M{
		"attempts.$[attempt].status":      AttemptSucceeded,
		"attempts.$[attempt].completedAt": now,
		"attempts.$[attempt].error":       nil,
		"aiSuggestion":                    suggestion,
		"status":                          RoundPendingConfirm,
		"updatedAt":                       now,
	}}, options.Update().SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{"attempt.attemptNo": attemptNo, "attempt.status": bson.M{"$in": bson.A{AttemptQueued, AttemptRunning}}}}}))
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return NewError(409, "REVIEW_ROUND_STALE", "review round is no longer current", false)
	}
	var round AIReviewRound
	if err := s.rounds.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&round); err == nil {
		_, _ = s.instances.UpdateOne(ctx, bson.M{"instanceId": round.InstanceID, "currentRoundId": roundID}, bson.M{"$set": bson.M{"status": InstancePendingConfirm, "updatedAt": now}})
	}
	return nil
}

func (s *MongoStore) MarkAttemptFailed(ctx context.Context, roundID string, attemptNo int, failure ReviewAttemptError) error {
	return s.markAttemptFailed(ctx, roundID, attemptNo, failure, false)
}

func (s *MongoStore) MarkAttemptFailedForManualConfirmation(ctx context.Context, roundID string, attemptNo int, failure ReviewAttemptError) error {
	failure.Retryable = false
	return s.markAttemptFailed(ctx, roundID, attemptNo, failure, true)
}

func (s *MongoStore) PromoteLegacyFailureForManualConfirmation(ctx context.Context, roundID, instanceID string, attemptNo int, failure *ReviewAttemptError) (bool, error) {
	if s == nil {
		return false, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	now := time.Now().UTC()
	set := bson.M{
		"status":         RoundPendingConfirm,
		"manualFallback": true,
		"updatedAt":      now,
	}
	if failure != nil {
		normalizedFailure := *failure
		normalizedFailure.Retryable = false
		set["attempts.$[attempt].error"] = normalizedFailure
	}
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"roundId":          roundID,
		"status":           RoundWaitingAI,
		"manualFallback":   bson.M{"$ne": true},
		"currentAttemptNo": attemptNo,
		"attempts": bson.M{"$elemMatch": bson.M{
			"attemptNo": attemptNo,
			"status":    AttemptFailed,
		}},
	}, bson.M{"$set": set}, options.Update().SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{
		"attempt.attemptNo": attemptNo,
		"attempt.status":    AttemptFailed,
	}}}))
	if err != nil || result.ModifiedCount == 0 {
		return false, err
	}
	_, err = s.instances.UpdateOne(ctx, bson.M{
		"instanceId": instanceID, "currentRoundId": roundID,
	}, bson.M{"$set": bson.M{"status": InstancePendingConfirm, "updatedAt": now}})
	return err == nil, err
}

func (s *MongoStore) markAttemptFailed(ctx context.Context, roundID string, attemptNo int, failure ReviewAttemptError, manualFallback bool) error {
	failure.Message = UserFacingMessage(failure.Code, failure.Message)
	now := time.Now().UTC()
	set := bson.M{
		"attempts.$[attempt].status":      AttemptFailed,
		"attempts.$[attempt].completedAt": now,
		"attempts.$[attempt].error":       failure,
		"updatedAt":                       now,
	}
	if manualFallback {
		set["status"] = RoundPendingConfirm
		set["manualFallback"] = true
	}
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"roundId": roundID, "currentAttemptNo": attemptNo, "status": RoundWaitingAI,
		"attempts": bson.M{"$elemMatch": bson.M{"attemptNo": attemptNo, "status": bson.M{"$in": bson.A{AttemptQueued, AttemptRunning}}}},
	}, bson.M{"$set": set}, options.Update().SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{"attempt.attemptNo": attemptNo, "attempt.status": bson.M{"$in": bson.A{AttemptQueued, AttemptRunning}}}}}))
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return NewError(409, "REVIEW_ROUND_STALE", "review attempt is no longer active", false)
	}
	if manualFallback {
		var round AIReviewRound
		if err := s.rounds.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&round); err != nil {
			return err
		}
		_, err = s.instances.UpdateOne(ctx, bson.M{"instanceId": round.InstanceID, "currentRoundId": roundID}, bson.M{"$set": bson.M{
			"status": InstancePendingConfirm, "updatedAt": now,
		}})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *MongoStore) ExpireCurrentAttempt(ctx context.Context, round *AIReviewRound, now time.Time) (bool, error) {
	if round == nil || len(round.Attempts) == 0 {
		return false, nil
	}
	attempt := round.Attempts[len(round.Attempts)-1]
	if (attempt.Status != AttemptQueued && attempt.Status != AttemptRunning) || now.Before(attempt.ExpiresAt) {
		return false, nil
	}
	failure := ReviewAttemptError{Code: "AI_EXECUTION_TIMEOUT", Message: UserFacingMessage("AI_EXECUTION_TIMEOUT", ""), Retryable: false}
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"roundId": round.RoundID, "currentAttemptNo": attempt.AttemptNo, "status": RoundWaitingAI,
		"attempts": bson.M{"$elemMatch": bson.M{"attemptNo": attempt.AttemptNo, "status": bson.M{"$in": bson.A{AttemptQueued, AttemptRunning}}, "expiresAt": bson.M{"$lte": now}}},
	}, bson.M{"$set": bson.M{
		"attempts.$[attempt].status":      AttemptFailed,
		"attempts.$[attempt].completedAt": now,
		"attempts.$[attempt].error":       failure,
		"status":                          RoundPendingConfirm,
		"manualFallback":                  true,
		"updatedAt":                       now,
	}}, options.Update().SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{"attempt.attemptNo": attempt.AttemptNo}}}))
	if err != nil || result == nil || result.ModifiedCount != 1 {
		return false, err
	}
	_, err = s.instances.UpdateOne(ctx, bson.M{"instanceId": round.InstanceID, "currentRoundId": round.RoundID}, bson.M{"$set": bson.M{
		"status": InstancePendingConfirm, "updatedAt": now,
	}})
	return true, err
}

func (s *MongoStore) MarkConfirming(ctx context.Context, roundID string, confirmation ReviewConfirmation) (*AIReviewRound, error) {
	now := time.Now().UTC()
	var updated AIReviewRound
	err := s.rounds.FindOneAndUpdate(ctx, bson.M{"roundId": roundID, "status": RoundPendingConfirm}, bson.M{"$set": bson.M{
		"status": RoundConfirming, "confirmRequest": confirmation, "updatedAt": now,
	}}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&updated)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, NewError(409, "REVIEW_ROUND_STALE", "review round cannot be confirmed", false)
	}
	if err != nil {
		return nil, err
	}
	_, _ = s.instances.UpdateOne(ctx, bson.M{"instanceId": updated.InstanceID, "currentRoundId": roundID}, bson.M{"$set": bson.M{"status": InstanceConfirming, "updatedAt": now}})
	return &updated, nil
}

func (s *MongoStore) MarkCompleted(ctx context.Context, roundID string, confirmation ReviewConfirmation) error {
	now := time.Now().UTC()
	round, err := s.GetRound(ctx, roundID)
	if err != nil {
		return err
	}
	if round == nil {
		return NewError(404, "REVIEW_ROUND_NOT_FOUND", "review round not found", false)
	}
	_, err = s.rounds.UpdateOne(ctx, bson.M{"roundId": roundID, "status": bson.M{"$in": bson.A{RoundConfirming, RoundCompleted}}}, bson.M{"$set": bson.M{
		"status": RoundCompleted, "confirmation": confirmation, "confirmRequest": nil, "updatedAt": now,
	}})
	if err != nil {
		return err
	}
	_, err = s.instances.UpdateOne(ctx, bson.M{"instanceId": round.InstanceID, "currentRoundId": roundID}, bson.M{"$set": bson.M{
		"status": InstanceCompleted,
		"currentValues": bson.M{
			"complexity":                      confirmation.ConfirmedValues.Complexity,
			"requirementType":                 confirmation.ConfirmedValues.RequirementType,
			"clientTypes":                     confirmation.ConfirmedValues.ClientTypes,
			"sites":                           confirmation.ConfirmedValues.Sites,
			"relatedVersionsText":             confirmation.ConfirmedValues.RelatedVersionsText,
			"feedbackTicketsText":             confirmation.ConfirmedValues.FeedbackTicketsText,
			"internalRelatedRequirementsText": confirmation.ConfirmedValues.InternalRequirementsText,
			"externalRelatedRequirementsText": confirmation.ConfirmedValues.ExternalRequirementsText,
			"testCaseSetsText":                confirmation.ConfirmedValues.TestCaseSetsText,
			"testPlansText":                   confirmation.ConfirmedValues.TestPlansText,
		},
		"updatedAt": now,
	}})
	return err
}

func (s *MongoStore) RevertConfirming(ctx context.Context, roundID string, confirmation ReviewConfirmation) error {
	now := time.Now().UTC()
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"roundId":                    roundID,
		"status":                     RoundConfirming,
		"confirmRequest.confirmedAt": confirmation.ConfirmedAt,
	}, bson.M{"$set": bson.M{
		"status": RoundPendingConfirm, "confirmRequest": nil, "updatedAt": now,
	}})
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return NewError(409, "REVIEW_ROUND_STALE", "review confirmation changed concurrently", false)
	}
	var round AIReviewRound
	if err := s.rounds.FindOne(ctx, bson.M{"roundId": roundID}).Decode(&round); err != nil {
		return err
	}
	_, err = s.instances.UpdateOne(ctx, bson.M{"instanceId": round.InstanceID, "currentRoundId": roundID}, bson.M{"$set": bson.M{
		"status": InstancePendingConfirm, "updatedAt": now,
	}})
	return err
}

func (s *MongoStore) SupersedeByWorkItem(ctx context.Context, workItemID string) error {
	now := time.Now().UTC()
	instance, err := s.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil || instance == nil || instance.CurrentRoundID == nil {
		return err
	}
	round, err := s.GetRound(ctx, *instance.CurrentRoundID)
	if err != nil {
		return err
	}
	// Terminating a requirement must not detach an already confirmed review.
	if round != nil && round.Status == RoundCompleted {
		return nil
	}
	_, err = s.rounds.UpdateOne(ctx, bson.M{"roundId": *instance.CurrentRoundID, "status": bson.M{"$nin": bson.A{RoundCompleted, RoundSuperseded}}}, bson.M{"$set": bson.M{"status": RoundSuperseded, "updatedAt": now}})
	if err != nil {
		return err
	}
	_, err = s.instances.UpdateOne(ctx, bson.M{"instanceId": instance.InstanceID}, bson.M{"$set": bson.M{"status": InstancePending, "currentRoundId": nil, "updatedAt": now}})
	return err
}

// SupersedeByWorkItemBefore compensates a node rollback without racing a
// subsequent node completion. Only a round triggered before the rollback may
// be detached; a newly attached round is left untouched.
func (s *MongoStore) SupersedeByWorkItemBefore(ctx context.Context, workItemID string, cutoff time.Time) error {
	now := time.Now().UTC()
	instance, err := s.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil || instance == nil || instance.CurrentRoundID == nil {
		return err
	}
	round, err := s.GetRound(ctx, *instance.CurrentRoundID)
	if err != nil || round == nil {
		return err
	}
	if !round.Trigger.NodeCompletedAt.Before(cutoff) {
		return nil
	}
	_, err = s.rounds.UpdateOne(ctx, bson.M{
		"roundId": round.RoundID,
		"status":  bson.M{"$nin": bson.A{RoundCompleted, RoundSuperseded}},
	}, bson.M{"$set": bson.M{"status": RoundSuperseded, "updatedAt": now}})
	if err != nil {
		return err
	}
	_, err = s.instances.UpdateOne(ctx, bson.M{
		"instanceId":       instance.InstanceID,
		"currentRoundId":   round.RoundID,
		"currentTriggerAt": bson.M{"$lt": cutoff},
	}, bson.M{"$set": bson.M{"status": InstancePending, "currentRoundId": nil, "updatedAt": now}})
	return err
}

func (s *MongoStore) ListRounds(ctx context.Context, workItemID string, offset, limit int) (*RoundList, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	filter := bson.M{"workItemId": workItemID}
	total, err := s.rounds.CountDocuments(ctx, filter)
	if err != nil {
		return nil, err
	}
	cursor, err := s.rounds.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "roundNo", Value: -1}}).SetSkip(int64(offset)).SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	items := make([]ReviewRoundSummary, 0, limit)
	for cursor.Next(ctx) {
		var round AIReviewRound
		if err := cursor.Decode(&round); err != nil {
			return nil, err
		}
		summary := ReviewRoundSummary{
			RoundID: round.RoundID, RoundNo: round.RoundNo, Status: round.Status,
			Trigger: round.Trigger, CurrentAttemptNo: round.CurrentAttemptNo,
			CreatedAt: round.CreatedAt, UpdatedAt: round.UpdatedAt,
		}
		if len(round.Attempts) > 0 {
			last := round.Attempts[len(round.Attempts)-1]
			summary.AIStatus = last.Status
			summary.Error = last.Error
		}
		if round.Confirmation != nil {
			summary.ConfirmedBy = round.Confirmation.ConfirmedBy
			confirmedAt := round.Confirmation.ConfirmedAt
			summary.ConfirmedAt = &confirmedAt
		}
		items = append(items, summary)
	}
	return &RoundList{Items: items, Total: total, Offset: offset, Limit: limit}, cursor.Err()
}

// ListExecutionRounds returns complete rounds so internal callers can inspect
// every attempt instead of only the paginated round summaries.
func (s *MongoStore) ListExecutionRounds(ctx context.Context, workItemID string) ([]AIReviewRound, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	cursor, err := s.rounds.Find(ctx, bson.M{"workItemId": workItemID}, options.Find().SetSort(bson.D{{Key: "roundNo", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var rounds []AIReviewRound
	if err := cursor.All(ctx, &rounds); err != nil {
		return nil, err
	}
	return rounds, nil
}

func (s *MongoStore) updateAttempt(ctx context.Context, roundID string, attemptNo int, set bson.M) error {
	result, err := s.rounds.UpdateOne(ctx, bson.M{"roundId": roundID, "currentAttemptNo": attemptNo, "status": RoundWaitingAI}, bson.M{"$set": set}, options.Update().SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{"attempt.attemptNo": attemptNo}}}))
	if err != nil {
		return err
	}
	if result.ModifiedCount == 0 {
		return NewError(409, "REVIEW_ROUND_STALE", "review attempt is no longer current", false)
	}
	return nil
}
