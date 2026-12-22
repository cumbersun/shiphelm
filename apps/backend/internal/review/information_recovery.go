package review

import (
	"context"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// ErrLegacyInformationRecovery lets automatic restart preserve old AI history
// without blocking the lifecycle. Maintenance callers explicitly opt into replacement.
var ErrLegacyInformationRecovery = errors.New("legacy AI information review requires separate recovery")

type InformationRecoveryResult struct {
	WorkItemID string `json:"workItemId"`
	RoundID    string `json:"roundId,omitempty"`
	Status     string `json:"status"`
	Recovered  bool   `json:"recovered"`
}

// RecoverInformation never completes work items or advances workflow nodes.
// Callers serialize with lifecycle mutations by holding the requirement PG lock.
func (s *Service) RecoverInformation(ctx context.Context, workItemID string) (*InformationRecoveryResult, error) {
	return s.recoverInformation(ctx, workItemID, false)
}

// RecoverInformationForMaintenance also replaces safely detached legacy AI
// history with a new manual round. Automatic restart keeps its existing policy.
func (s *Service) RecoverInformationForMaintenance(ctx context.Context, workItemID string) (*InformationRecoveryResult, error) {
	return s.recoverInformation(ctx, workItemID, true)
}

func (s *Service) recoverInformation(ctx context.Context, workItemID string, includeLegacy bool) (*InformationRecoveryResult, error) {
	item, err := s.loadWorkItem(ctx, workItemID)
	if err != nil {
		return nil, err
	}
	if item.ReviewType != TypeRequirementInfo {
		return nil, NewError(409, "REVIEW_TYPE_MISMATCH", "only information review can be recovered", false)
	}
	if item.RequirementStatus != "ACTIVE" {
		return nil, NewError(409, "REVIEW_RECOVERY_NOT_ACTIVE", "requirement must be active", false)
	}
	result := &InformationRecoveryResult{WorkItemID: workItemID, Status: item.Status}
	if item.Status == "completed" {
		return result, nil
	}
	if item.Status != "in_progress" || !item.CompletedAt.Valid {
		return nil, NewError(409, "REVIEW_NOT_STARTED", "review has not started", false)
	}
	var snapshot func(map[string]any) (ReviewSourceSnapshot, error)
	if includeLegacy {
		snapshot = func(currentValues map[string]any) (ReviewSourceSnapshot, error) {
			return BuildSourceSnapshot(ctx, s.db, item.RequirementID, currentValues)
		}
	}
	round, changed, err := s.store.restoreInformation(ctx, item.RequirementID, workItemID, item.NodeID, snapshot)
	if err != nil {
		return nil, normalizeRecoveryStoreError(ctx, workItemID, "restore_information", err)
	}
	if round == nil {
		// No historical round: use the normal snapshot builder and initialization.
		input := TriggerInput{RequirementID: item.RequirementID, WorkItemID: workItemID, RequirementNodeID: item.NodeID, NodeCode: item.NodeCode, CompletedAt: item.CompletedAt.Time.UTC(), CompletionVersion: item.CompletedAt.Time.UTC().Format(time.RFC3339Nano)}
		if err := s.TriggerAsync(input); err != nil {
			return nil, err
		}
		instance, err := s.store.GetInstanceByWorkItem(ctx, workItemID)
		if err != nil {
			return nil, normalizeRecoveryStoreError(ctx, workItemID, "get_instance", err)
		}
		if instance == nil || instance.CurrentRoundID == nil {
			return nil, recoveryConflict()
		}
		round, err = s.store.GetRound(ctx, *instance.CurrentRoundID)
		if err != nil {
			return nil, normalizeRecoveryStoreError(ctx, workItemID, "get_round", err)
		}
		if round == nil {
			return nil, recoveryConflict()
		}
		changed = true
	}
	result.RoundID, result.Status, result.Recovered = round.RoundID, round.Status, changed
	return result, nil
}

func recoveryConflict() error {
	return NewError(409, "REVIEW_RECOVERY_CONFLICT", "review history cannot be safely restored", false)
}

// RestoreInformation publishes the instance pointer only after preparing the
// original round. The durable marker permits retry after a partial/unknown write.
// Callers MUST hold the PG requirement lock, shared with terminate and restart.
// Each Mongo write is conditional; no multi-document transaction is required.
func (s *MongoStore) RestoreInformation(ctx context.Context, requirementID, workItemID, nodeID string) (*AIReviewRound, bool, error) {
	return s.restoreInformation(ctx, requirementID, workItemID, nodeID, nil)
}

func (s *MongoStore) restoreInformation(ctx context.Context, requirementID, workItemID, nodeID string, snapshot func(map[string]any) (ReviewSourceSnapshot, error)) (*AIReviewRound, bool, error) {
	if s == nil {
		return nil, false, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	instance, err := s.GetInstanceByWorkItem(ctx, workItemID)
	if err != nil || instance == nil {
		return nil, false, err
	}
	if instance.RequirementID != requirementID || instance.RequirementNodeID != nodeID || instance.ReviewType != TypeRequirementInfo {
		return nil, false, recoveryConflict()
	}
	var round *AIReviewRound
	if instance.CurrentRoundID != nil {
		round, err = s.GetRound(ctx, *instance.CurrentRoundID)
	} else if instance.CurrentRoundNo > 0 {
		var value AIReviewRound
		err = s.rounds.FindOne(ctx, bson.M{"instanceId": instance.InstanceID, "roundNo": instance.CurrentRoundNo}).Decode(&value)
		round = &value
	} else {
		return nil, false, nil
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, false, recoveryConflict()
	}
	if err != nil {
		return nil, false, err
	}
	if round == nil || round.RoundID == "" || round.InstanceID != instance.InstanceID || round.RequirementID != requirementID || round.WorkItemID != workItemID || round.ReviewType != TypeRequirementInfo || round.Trigger.NodeID != nodeID || round.RoundNo != instance.CurrentRoundNo {
		return nil, false, recoveryConflict()
	}
	if instance.CurrentRoundID != nil {
		if round.Status == RoundSuperseded {
			return nil, false, recoveryConflict()
		}
		return round, false, nil
	}
	prepared := round.Status == RoundPendingConfirm && round.InformationRecoveryPrepared
	if instance.Status != InstancePending || (round.Status != RoundSuperseded && !prepared) || round.Confirmation != nil || round.ConfirmRequest != nil || instance.CurrentTriggerAt == nil || !instance.CurrentTriggerAt.Equal(round.Trigger.NodeCompletedAt) {
		return nil, false, recoveryConflict()
	}
	if !round.ManualReview {
		if snapshot != nil {
			return s.replaceLegacyInformation(ctx, instance, round, snapshot)
		}
		return nil, false, errors.Join(recoveryConflict(), ErrLegacyInformationRecovery)
	}
	if len(round.Attempts) != 0 {
		return nil, false, recoveryConflict()
	}
	now := time.Now().UTC()
	if !prepared {
		// Never overwrite a completed/confirming round or a changed trigger. The
		// marker and status are one atomic document write, including on standalone.
		filter := bson.M{
			"roundId": round.RoundID, "instanceId": instance.InstanceID,
			"requirementId": requirementID, "workItemId": workItemID,
			"reviewType": TypeRequirementInfo, "roundNo": instance.CurrentRoundNo,
			"trigger.nodeId": nodeID, "trigger.nodeCompletedAt": *instance.CurrentTriggerAt,
			"status": RoundSuperseded, "manualReview": true,
			"attempts.0": bson.M{"$exists": false}, "confirmation": nil, "confirmRequest": nil,
		}
		update, err := s.rounds.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"status": RoundPendingConfirm, "informationRecoveryPrepared": true, "updatedAt": now}})
		if err != nil {
			return nil, false, err
		}
		if update.MatchedCount != 1 {
			return nil, false, recoveryConflict()
		}
		round.Status, round.InformationRecoveryPrepared, round.UpdatedAt = RoundPendingConfirm, true, now
	}
	// Publishing is last: if it fails, leave the prepared round detached so the
	// next request can safely finish. Do not roll back a potentially applied write.
	update, err := s.instances.UpdateOne(ctx, bson.M{
		"instanceId": instance.InstanceID, "requirementId": requirementID,
		"workItemId": workItemID, "requirementNodeId": nodeID, "reviewType": TypeRequirementInfo,
		"currentRoundId": nil, "currentRoundNo": instance.CurrentRoundNo,
		"currentTriggerAt": *instance.CurrentTriggerAt, "status": InstancePending,
	}, bson.M{"$set": bson.M{"status": InstancePendingConfirm, "currentRoundId": round.RoundID, "updatedAt": now}})
	if err != nil {
		return nil, false, err
	}
	if update.MatchedCount != 1 {
		return nil, false, recoveryConflict()
	}
	return round, true, nil
}

// Log before normalization removes the Mongo driver's diagnostic details.
func normalizeRecoveryStoreError(ctx context.Context, workItemID, operation string, err error) error {
	logx.WithContext(ctx).Errorw("[requirement-review-recovery] storage operation failed",
		logx.Field("work_item_id", workItemID),
		logx.Field("operation", operation),
		logx.Field("error", err.Error()))
	return normalizeStoreError(err)
}
