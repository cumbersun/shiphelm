package review

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// The caller holds the PG requirement/work-item locks and has validated the
// detached, superseded, unconfirmed source. Never write the legacy document.
func (s *MongoStore) replaceLegacyInformation(ctx context.Context, instance *AIReviewInstance, old *AIReviewRound, snapshot func(map[string]any) (ReviewSourceSnapshot, error)) (*AIReviewRound, bool, error) {
	key := "INFORMATION_RECOVERY:" + instance.InstanceID + ":" + old.RoundID
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
	load := func() (*AIReviewRound, error) {
		var r AIReviewRound
		err := s.rounds.FindOne(ctx, bson.M{"_id": id}).Decode(&r)
		return &r, err
	}
	candidate, err := load()
	if errors.Is(err, mongo.ErrNoDocuments) {
		source, buildErr := snapshot(instance.CurrentValues)
		if buildErr != nil {
			return nil, false, buildErr
		}
		now := time.Now().UTC()
		trigger := old.Trigger
		trigger.Type = "LEGACY_INFORMATION_RECOVERY"
		trigger.IdempotencyKey = key
		candidate = &AIReviewRound{ID: id, RoundID: id, InstanceID: instance.InstanceID, RequirementID: old.RequirementID, WorkItemID: old.WorkItemID, RoundNo: old.RoundNo + 1, ReviewType: TypeRequirementInfo, Status: RoundPendingConfirm, ManualReview: true, RecoveredFromRoundID: old.RoundID, Trigger: trigger, SourceSnapshot: source, Attempts: []ReviewAttempt{}, CreatedAt: now, UpdatedAt: now}
		// Deterministic _id plus existing roundNo/idempotency indexes prevent duplicate
		// creation even when the insert reply is lost. Never replace an existing row.
		_, err = s.rounds.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$setOnInsert": candidate}, options.Update().SetUpsert(true))
		if mongo.IsDuplicateKeyError(err) {
			return nil, false, recoveryConflict()
		}
		if err != nil {
			return nil, false, err
		}
		candidate, err = load()
	}
	if err != nil {
		return nil, false, err
	}
	if candidate.RoundID != id || candidate.InstanceID != instance.InstanceID || candidate.RequirementID != old.RequirementID || candidate.WorkItemID != old.WorkItemID || candidate.ReviewType != TypeRequirementInfo || candidate.RoundNo != old.RoundNo+1 || candidate.RecoveredFromRoundID != old.RoundID || candidate.Trigger.IdempotencyKey != key || candidate.Trigger.NodeID != old.Trigger.NodeID || !candidate.Trigger.NodeCompletedAt.Equal(old.Trigger.NodeCompletedAt) || candidate.Trigger.CompletionVersion != old.Trigger.CompletionVersion || !candidate.ManualReview || candidate.Status != RoundPendingConfirm || len(candidate.Attempts) != 0 || candidate.Confirmation != nil || candidate.ConfirmRequest != nil || candidate.AISuggestion != nil || candidate.CurrentAttemptNo != 0 || candidate.ManualFallback {
		return nil, false, recoveryConflict()
	}
	// Only publish over the exact detached instance read above. Failed publication
	// leaves the immutable candidate available for the next maintenance request.
	result, err := s.instances.UpdateOne(ctx, bson.M{"instanceId": instance.InstanceID, "requirementId": old.RequirementID, "workItemId": old.WorkItemID, "requirementNodeId": old.Trigger.NodeID, "reviewType": TypeRequirementInfo, "status": InstancePending, "currentRoundId": nil, "currentRoundNo": old.RoundNo, "currentTriggerAt": *instance.CurrentTriggerAt}, bson.M{"$set": bson.M{"currentRoundId": candidate.RoundID, "currentRoundNo": candidate.RoundNo, "status": InstancePendingConfirm, "updatedAt": time.Now().UTC()}})
	if err != nil {
		return nil, false, err
	}
	if result.MatchedCount != 1 {
		return nil, false, recoveryConflict()
	}
	return candidate, true, nil
}
