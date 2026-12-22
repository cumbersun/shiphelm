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

type QualityMongoStore struct{ units, rounds *mongo.Collection }

func NewQualityMongoStore(db *mongo.Database) *QualityMongoStore {
	if db == nil {
		return nil
	}
	return &QualityMongoStore{units: db.Collection(QualityUnitsCollection), rounds: db.Collection(QualityRoundsCollection)}
}

func EnsureQualityIndexes(ctx context.Context, db *mongo.Database) error {
	if db == nil {
		return nil
	}
	unique := func(keys bson.D) mongo.IndexModel {
		return mongo.IndexModel{Keys: keys, Options: options.Index().SetUnique(true)}
	}
	if _, err := db.Collection(QualityUnitsCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		unique(bson.D{{Key: "unitId", Value: 1}}),
		unique(bson.D{{Key: "reviewWorkItemId", Value: 1}, {Key: "sourceWorkItemId", Value: 1}}),
		{Keys: bson.D{{Key: "requirementId", Value: 1}, {Key: "status", Value: 1}}},
	}); err != nil {
		return fmt.Errorf("ensure quality review unit indexes: %w", err)
	}
	if _, err := db.Collection(QualityRoundsCollection).Indexes().CreateMany(ctx, []mongo.IndexModel{
		unique(bson.D{{Key: "roundId", Value: 1}}),
		unique(bson.D{{Key: "unitId", Value: 1}, {Key: "cycleId", Value: 1}, {Key: "roundNo", Value: 1}}),
		{Keys: bson.D{{Key: "attemptMessageId", Value: 1}}, Options: options.Index().SetUnique(true).SetSparse(true)},
		{Keys: bson.D{{Key: "unitId", Value: 1}, {Key: "cycleId", Value: 1}, {Key: "roundNo", Value: -1}}},
	}); err != nil {
		return fmt.Errorf("ensure quality review round indexes: %w", err)
	}
	return nil
}

func (s *QualityMongoStore) EnsureUnit(ctx context.Context, unit QualityReviewUnit) (*QualityReviewUnit, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	now := time.Now().UTC()
	if unit.UnitID == "" {
		unit.UnitID = NewID()
	}
	unit.CreatedAt, unit.UpdatedAt = now, now
	if unit.Status == "" {
		unit.Status = QualityWaitingSource
	}
	unit.InternalArtifactIDs = []string{}
	unit.Attempts = []QualityAttempt{}
	update, err := qualityUnitUpsertUpdate(unit, now)
	if err != nil {
		return nil, err
	}
	_, err = s.units.UpdateOne(
		ctx,
		bson.M{"reviewWorkItemId": unit.ReviewWorkItemID, "sourceWorkItemId": unit.SourceWorkItemID},
		update,
		options.Update().SetUpsert(true),
	)
	if err != nil {
		return nil, err
	}
	return s.GetUnitBySource(ctx, unit.ReviewWorkItemID, unit.SourceWorkItemID)
}

func qualityUnitUpsertUpdate(unit QualityReviewUnit, now time.Time) (bson.M, error) {
	if unit.Attempts == nil {
		unit.Attempts = []QualityAttempt{}
	}
	raw, err := bson.Marshal(unit)
	if err != nil {
		return nil, fmt.Errorf("encode quality review unit insert fields: %w", err)
	}
	insertFields := bson.M{}
	if err := bson.Unmarshal(raw, &insertFields); err != nil {
		return nil, fmt.Errorf("decode quality review unit insert fields: %w", err)
	}
	delete(insertFields, "sourceTitle")
	delete(insertFields, "updatedAt")
	return bson.M{
		"$setOnInsert": insertFields,
		"$set":         bson.M{"sourceTitle": unit.SourceTitle, "updatedAt": now},
	}, nil
}

func (s *QualityMongoStore) GetUnit(ctx context.Context, unitID string) (*QualityReviewUnit, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var unit QualityReviewUnit
	err := s.units.FindOne(ctx, bson.M{"unitId": unitID}).Decode(&unit)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &unit, err
}

func (s *QualityMongoStore) GetUnitByReviewWorkItem(ctx context.Context, reviewWorkItemID string) (*QualityReviewUnit, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var unit QualityReviewUnit
	err := s.units.FindOne(ctx, bson.M{"reviewWorkItemId": reviewWorkItemID}).Decode(&unit)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &unit, err
}

func (s *QualityMongoStore) GetUnitBySource(ctx context.Context, reviewWorkItemID, sourceWorkItemID string) (*QualityReviewUnit, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var unit QualityReviewUnit
	err := s.units.FindOne(ctx, bson.M{"reviewWorkItemId": reviewWorkItemID, "sourceWorkItemId": sourceWorkItemID}).Decode(&unit)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &unit, err
}

func (s *QualityMongoStore) StartCycle(ctx context.Context, unitID, completionVersion string, artifact *QualityArtifactRef) (*QualityReviewUnit, error) {
	unit, err := s.GetUnit(ctx, unitID)
	if err != nil || unit == nil {
		return unit, err
	}
	if unit.SourceCompletionVersion == completionVersion && unit.Status != QualityInvalidated && unit.Status != QualityWaitingSource {
		return unit, nil
	}
	now := time.Now().UTC()
	cycleID := NewID()
	_, err = s.units.UpdateOne(ctx, bson.M{"unitId": unitID}, bson.M{"$set": bson.M{
		"sourceCompletionVersion": completionVersion, "status": QualityWaitingAI, "autoPassReason": "",
		"cycleId": cycleID, "cycleNo": unit.CycleNo + 1, "threadId": "", "currentRoundId": "", "currentRoundNo": 0,
		"sourceArtifact": artifact, "workingArtifact": artifact, "internalArtifactIds": bson.A{},
		"workingLocationOverrides": bson.A{},
		"pendingWriteback":         nil, "error": nil,
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": now,
	}, "$unset": bson.M{"review": "", "resolutions": ""}})
	if err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, unitID)
}

// RestartCycle replaces only the cycle the caller saw. Earlier rounds and
// attempts remain in their audit collections; late AI results cannot complete
// against the new cycle ID.
func (s *QualityMongoStore) RestartCycle(ctx context.Context, unit *QualityReviewUnit, artifact QualityArtifactRef) (*QualityReviewUnit, error) {
	if s == nil || unit == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	if HasRunningQualityAttempt(unit, unit.CycleID) || unit.PendingWriteback != nil {
		return nil, NewError(409, "QUALITY_ATTEMPT_RUNNING", "当前审查或文档写入尚未结束", true)
	}
	now := time.Now().UTC()
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unit.UnitID, "cycleId": unit.CycleID, "currentRoundId": unit.CurrentRoundID,
		"status": unit.Status,
	}, bson.M{"$set": bson.M{
		"status": QualityWaitingAI, "autoPassReason": "", "cycleId": NewID(), "cycleNo": unit.CycleNo + 1,
		"threadId": "", "currentRoundId": "", "currentRoundNo": 0,
		"sourceArtifact": artifact, "workingArtifact": artifact, "internalArtifactIds": bson.A{},
		"workingLocationOverrides": bson.A{}, "pendingWriteback": nil, "error": nil,
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": now,
	}})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return nil, NewError(409, "QUALITY_CYCLE_STALE", "审查状态已变化，请刷新后重试", true)
	}
	return s.GetUnit(ctx, unit.UnitID)
}

func (s *QualityMongoStore) SetAutoPass(ctx context.Context, unitID, cycleID, reason string, artifact *QualityArtifactRef) error {
	result, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "cycleId": cycleID}, bson.M{"$set": bson.M{
		"status": QualityPassed, "autoPassReason": reason, "sourceArtifact": artifact, "workingArtifact": artifact,
		"workingLocationOverrides": bson.A{}, "error": nil,
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": time.Now().UTC(),
	}, "$unset": bson.M{"review": "", "resolutions": ""}})
	if err == nil && result.MatchedCount == 0 {
		return NewError(409, "QUALITY_CYCLE_STALE", "quality review cycle changed", true)
	}
	return err
}

// ConfirmFailure atomically changes only the expected active cycle/round and
// status. The stored AI error and attempts are intentionally preserved.
func (s *QualityMongoStore) ConfirmFailure(ctx context.Context, unitID, cycleID, roundID, expectedStatus string, actor QualityManualPassActor) (*QualityReviewUnit, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	now := time.Now().UTC()
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "currentRoundId": roundID, "status": expectedStatus,
	}, bson.M{"$set": bson.M{
		"status":           QualityPassed,
		"manualPass":       true,
		"manualPassReason": QualityManualPassReasonReviewFailed,
		"manualPassedBy":   actor,
		"manualPassedAt":   now,
		"updatedAt":        now,
	}})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return nil, NewError(409, "QUALITY_SUBMIT_STALE", "审查状态已发生变化，请刷新", true)
	}
	return s.GetUnit(ctx, unitID)
}

func (s *QualityMongoStore) SetCycleFailure(ctx context.Context, unitID, cycleID, code, message string, retryable bool) error {
	failure := QualityReviewError{Code: code, Message: UserFacingMessage(code, message), Retryable: retryable}
	result, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "cycleId": cycleID}, bson.M{"$set": bson.M{"status": QualityFailed, "error": failure, "updatedAt": time.Now().UTC()}})
	if err == nil && result.MatchedCount == 0 {
		return NewError(409, "QUALITY_CYCLE_STALE", "quality review cycle changed", true)
	}
	return err
}

func (s *QualityMongoStore) AppendAttempt(ctx context.Context, unitID, cycleID string, attempt QualityAttempt) error {
	// Early quality-review units encoded an uninitialized slice as null. MongoDB
	// cannot $push into null, so normalize only missing/null histories before the
	// guarded append. Existing audit attempts are never overwritten.
	if _, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "attempts": nil,
	}, bson.M{"$set": bson.M{"attempts": bson.A{}}}); err != nil {
		return err
	}
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID,
		"$nor": bson.A{bson.M{"attempts": bson.M{"$elemMatch": bson.M{"cycleId": cycleID, "status": AttemptRunning}}}},
	}, bson.M{"$push": bson.M{"attempts": attempt}, "$set": bson.M{"status": QualityWaitingAI, "error": nil, "updatedAt": time.Now().UTC()}})
	if err == nil && result.MatchedCount == 0 {
		return NewError(409, "QUALITY_ATTEMPT_RUNNING", "quality review is already running", true)
	}
	return err
}

func (s *QualityMongoStore) SetAttemptThreadID(ctx context.Context, unitID, cycleID, messageID, threadID string) error {
	now := time.Now().UTC()
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID,
		"attempts": bson.M{"$elemMatch": bson.M{"messageId": messageID, "status": AttemptRunning}},
	}, bson.M{"$set": bson.M{
		"attempts.$.threadId": threadID,
		"threadId":            threadID,
		"updatedAt":           now,
	}})
	if err == nil && result.MatchedCount == 0 {
		return NewError(409, "QUALITY_ATTEMPT_STALE", "quality review attempt changed", true)
	}
	return err
}

func HasRunningQualityAttempt(unit *QualityReviewUnit, cycleID string) bool {
	if unit == nil {
		return false
	}
	for _, attempt := range unit.Attempts {
		if attempt.CycleID == cycleID && attempt.Status == AttemptRunning {
			return true
		}
	}
	return false
}

func (s *QualityMongoStore) ExpireRunningAttempt(ctx context.Context, unitID, cycleID string, startedBefore time.Time) (*QualityReviewUnit, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	unit, err := s.GetUnit(ctx, unitID)
	if err != nil || unit == nil {
		return unit, err
	}
	for _, attempt := range unit.Attempts {
		if attempt.CycleID != cycleID || attempt.Status != AttemptRunning {
			continue
		}
		var round QualityReviewRound
		findErr := s.rounds.FindOne(ctx, bson.M{"unitId": unitID, "cycleId": cycleID, "attemptMessageId": attempt.MessageID}).Decode(&round)
		if findErr == nil {
			return s.finalizeStoredRound(ctx, unit, attempt.MessageID, round)
		}
		if !errors.Is(findErr, mongo.ErrNoDocuments) {
			return nil, findErr
		}
		break
	}
	now := time.Now().UTC()
	failure := QualityReviewError{Code: "AI_EXECUTION_TIMEOUT", Message: UserFacingMessage("AI_EXECUTION_TIMEOUT", ""), Retryable: true}
	_, err = s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "status": QualityWaitingAI,
		"attempts": bson.M{"$elemMatch": bson.M{"cycleId": cycleID, "status": AttemptRunning, "startedAt": bson.M{"$lte": startedBefore}}},
	}, bson.M{"$set": bson.M{"attempts.$.status": AttemptFailed, "attempts.$.completedAt": now, "attempts.$.error": failure, "status": QualityFailed, "error": failure, "updatedAt": now}})
	if err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, unitID)
}

func (s *QualityMongoStore) CompleteAttempt(ctx context.Context, unitID, cycleID, messageID, threadID string, result *QualityAIResult, artifact QualityArtifactRef, carriedResolutions []QualityResolution, failure *QualityReviewError) (*QualityReviewUnit, error) {
	failure = LocalizeQualityReviewError(failure)
	now := time.Now().UTC()
	filter := bson.M{"unitId": unitID, "cycleId": cycleID, "attempts": bson.M{"$elemMatch": bson.M{"messageId": messageID, "status": AttemptRunning}}}
	set := bson.M{"attempts.$.completedAt": now, "attempts.$.threadId": threadID, "threadId": threadID, "updatedAt": now}
	var insertedRound *QualityReviewRound
	if failure != nil {
		set["attempts.$.status"], set["attempts.$.error"], set["status"], set["error"] = AttemptFailed, failure, QualityFailed, failure
	} else {
		if carriedResolutions == nil {
			carriedResolutions = []QualityResolution{}
		}
		unit, loadErr := s.GetUnit(ctx, unitID)
		if loadErr != nil {
			return nil, loadErr
		}
		if unit == nil {
			return nil, NewError(404, "QUALITY_EXECUTION_NOT_FOUND", "quality review execution not found", false)
		}
		round := QualityReviewRound{RoundID: NewID(), UnitID: unitID, CycleID: cycleID, RoundNo: unit.CurrentRoundNo + 1, AttemptMessageID: messageID, ThreadID: threadID, Artifact: artifact, AIResult: *result, Resolutions: carriedResolutions, CreatedAt: now}
		if _, err := s.rounds.InsertOne(ctx, round); err != nil {
			return nil, err
		}
		insertedRound = &round
		set["attempts.$.status"], set["error"] = AttemptSucceeded, nil
		set["currentRoundId"], set["currentRoundNo"] = round.RoundID, round.RoundNo
		set["workingLocationOverrides"] = bson.A{}
		if result.ReviewState == "completed" && result.Score != nil && result.Score.Percentage >= QualityPassScore && result.Score.Reviewable {
			set["status"] = QualityPassed
		} else {
			set["status"] = QualityPendingActions
		}
	}
	update, err := s.units.UpdateOne(ctx, filter, bson.M{"$set": set})
	if err != nil {
		if insertedRound != nil {
			_, _ = s.rounds.DeleteOne(ctx, bson.M{"roundId": insertedRound.RoundID})
		}
		return nil, err
	}
	if update.MatchedCount == 0 {
		if insertedRound != nil {
			_, _ = s.rounds.DeleteOne(ctx, bson.M{"roundId": insertedRound.RoundID})
		}
		return nil, NewError(409, "QUALITY_ATTEMPT_STALE", "quality review attempt changed", true)
	}
	return s.GetUnit(ctx, unitID)
}

func (s *QualityMongoStore) finalizeStoredRound(ctx context.Context, unit *QualityReviewUnit, messageID string, round QualityReviewRound) (*QualityReviewUnit, error) {
	if unit == nil {
		return nil, NewError(404, "QUALITY_EXECUTION_NOT_FOUND", "quality review execution not found", false)
	}
	now := time.Now().UTC()
	set := bson.M{
		"attempts.$.status": AttemptSucceeded, "attempts.$.completedAt": now, "attempts.$.error": nil,
		"threadId":       round.ThreadID,
		"currentRoundId": round.RoundID, "currentRoundNo": round.RoundNo,
		"error": nil, "updatedAt": now,
		"workingLocationOverrides": bson.A{},
	}
	if strings.TrimSpace(round.ThreadID) == "" {
		set["threadId"] = unit.ThreadID
	}
	if round.AIResult.ReviewState == "completed" && round.AIResult.Score != nil && round.AIResult.Score.Percentage >= QualityPassScore && round.AIResult.Score.Reviewable {
		set["status"] = QualityPassed
	} else {
		set["status"] = QualityPendingActions
	}
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unit.UnitID, "cycleId": unit.CycleID,
		"attempts": bson.M{"$elemMatch": bson.M{"messageId": messageID, "status": AttemptRunning}},
	}, bson.M{"$set": set})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return s.GetUnit(ctx, unit.UnitID)
	}
	return s.GetUnit(ctx, unit.UnitID)
}

func (s *QualityMongoStore) AppendResolution(ctx context.Context, unitID, cycleID, roundID string, resolution QualityResolution) (*QualityReviewUnit, error) {
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "currentRoundId": roundID, "status": QualityPendingActions,
	}, bson.M{"$set": bson.M{"updatedAt": time.Now().UTC()}})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return nil, NewError(409, "QUALITY_FINDING_STALE", "finding or review round changed", false)
	}
	if err := s.appendRoundResolution(ctx, unitID, cycleID, roundID, resolution, false); err != nil {
		return nil, err
	}
	return s.GetUnit(ctx, unitID)
}

func (s *QualityMongoStore) PrepareWriteback(ctx context.Context, unitID, cycleID, roundID string, operation QualityWritebackOperation) (*QualityReviewUnit, error) {
	round, err := s.GetRound(ctx, unitID, cycleID, roundID)
	if err != nil {
		return nil, err
	}
	if round == nil || !qualityWritebackResolutionAllowed(round.Resolutions, operation.FindingID, operation.Revision) {
		return nil, NewError(409, "QUALITY_FINDING_STALE", "finding was already processed or cannot be revised", false)
	}
	filter := bson.M{
		"unitId": unitID, "cycleId": cycleID, "currentRoundId": roundID, "status": QualityPendingActions,
		"workingArtifact.artifactId": operation.ExpectedArtifact.ArtifactID,
		"workingArtifact.checksum":   operation.ExpectedArtifact.Checksum,
		"pendingWriteback":           bson.M{"$in": bson.A{nil}},
	}
	result, err := s.units.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"pendingWriteback": operation, "updatedAt": time.Now().UTC()}})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return nil, NewError(409, "QUALITY_WRITEBACK_RUNNING", "another writeback is running or the review changed", true)
	}
	return s.GetUnit(ctx, unitID)
}

func (s *QualityMongoStore) RecordWritebackArtifact(ctx context.Context, unitID, cycleID, operationID string, artifact QualityArtifactRef) (*QualityReviewUnit, error) {
	result, err := s.units.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "pendingWriteback.operationId": operationID,
	}, bson.M{"$set": bson.M{
		"pendingWriteback.stage":          QualityWritebackArtifactSaved,
		"pendingWriteback.targetArtifact": artifact,
		"pendingWriteback.updatedAt":      time.Now().UTC(),
		"updatedAt":                       time.Now().UTC(),
	}})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		return nil, NewError(409, "QUALITY_WRITEBACK_STALE", "writeback operation changed", true)
	}
	return s.GetUnit(ctx, unitID)
}

func (s *QualityMongoStore) CompletePreparedWriteback(ctx context.Context, unitID, cycleID, operationID string) (*QualityReviewUnit, error) {
	unit, err := s.GetUnit(ctx, unitID)
	if err != nil || unit == nil {
		return unit, err
	}
	operation := unit.PendingWriteback
	if operation == nil || operation.OperationID != operationID || operation.TargetArtifact == nil {
		return nil, NewError(409, "QUALITY_WRITEBACK_STALE", "writeback operation is incomplete", true)
	}
	if unit.CycleID != cycleID || unit.CurrentRoundID != operation.RoundID || unit.Status != QualityPendingActions || operation.CycleID != cycleID {
		return nil, NewError(409, "QUALITY_WRITEBACK_STALE", "writeback operation belongs to an inactive review round", true)
	}
	resolution := operation.Resolution
	resolution.Artifact = operation.TargetArtifact
	// Persist the audit record first. If advancing the unit fails, the pending
	// operation remains and recovery retries this idempotently by ResolutionID.
	if err := s.appendRoundResolution(ctx, unitID, cycleID, operation.RoundID, resolution, operation.Revision); err != nil {
		return nil, err
	}
	filter := bson.M{
		"unitId": unitID, "cycleId": cycleID, "pendingWriteback.operationId": operationID,
	}
	workingLocationOverrides := make([]QualityWorkingLocationOverride, 0, len(operation.LocationOverrides))
	for _, override := range operation.LocationOverrides {
		workingLocationOverrides = append(workingLocationOverrides, QualityWorkingLocationOverride{
			FindingID: override.FindingID, RoundID: operation.RoundID,
			ArtifactID: operation.TargetArtifact.ArtifactID, Checksum: operation.TargetArtifact.Checksum,
			Locations: override.Locations, UpdatedAt: time.Now().UTC(),
		})
	}
	result, err := s.units.UpdateOne(ctx, filter, bson.M{
		"$set":      bson.M{"workingArtifact": operation.TargetArtifact, "workingLocationOverrides": workingLocationOverrides, "updatedAt": time.Now().UTC()},
		"$addToSet": bson.M{"internalArtifactIds": operation.TargetArtifact.ArtifactID},
		"$unset":    bson.M{"pendingWriteback": ""},
	})
	if err != nil {
		return nil, err
	}
	if result.MatchedCount == 0 {
		current, loadErr := s.GetUnit(ctx, unitID)
		if loadErr != nil {
			return nil, loadErr
		}
		if current != nil && current.PendingWriteback == nil && current.WorkingArtifact != nil &&
			current.WorkingArtifact.ArtifactID == operation.TargetArtifact.ArtifactID && current.WorkingArtifact.Checksum == operation.TargetArtifact.Checksum {
			return current, nil
		}
		return nil, NewError(409, "QUALITY_WRITEBACK_STALE", "writeback operation changed", true)
	}
	return s.GetUnit(ctx, unitID)
}

func qualityWritebackResolutionAllowed(resolutions []QualityResolution, findingID string, revision bool) bool {
	for i := len(resolutions) - 1; i >= 0; i-- {
		if resolutions[i].FindingID != findingID {
			continue
		}
		return revision && resolutions[i].Action == QualityResolutionApplied
	}
	return !revision
}

func (s *QualityMongoStore) appendRoundResolution(ctx context.Context, unitID, cycleID, roundID string, resolution QualityResolution, revision bool) error {
	conditions := bson.A{
		bson.M{"resolutions": bson.M{"$not": bson.M{"$elemMatch": bson.M{"resolutionId": resolution.ResolutionID}}}},
	}
	if revision {
		conditions = append(conditions, bson.M{"resolutions": bson.M{"$elemMatch": bson.M{"findingId": resolution.FindingID, "action": QualityResolutionApplied}}})
	} else {
		conditions = append(conditions, bson.M{"resolutions": bson.M{"$not": bson.M{"$elemMatch": bson.M{"findingId": resolution.FindingID}}}})
	}
	result, err := s.rounds.UpdateOne(ctx, bson.M{
		"unitId": unitID, "cycleId": cycleID, "roundId": roundID,
		"$and": conditions,
	}, bson.M{"$push": bson.M{"resolutions": resolution}})
	if err != nil {
		return err
	}
	if result.MatchedCount > 0 {
		return nil
	}
	round, err := s.GetRound(ctx, unitID, cycleID, roundID)
	if err != nil {
		return err
	}
	if round != nil {
		for _, existing := range round.Resolutions {
			if existing.ResolutionID == resolution.ResolutionID {
				return nil
			}
		}
	}
	return NewError(409, "QUALITY_FINDING_STALE", "finding was already processed or review changed", false)
}

func (s *QualityMongoStore) SetWorkingArtifact(ctx context.Context, unitID, cycleID string, artifact QualityArtifactRef, internalArtifactID string) error {
	update := bson.M{"$set": bson.M{"workingArtifact": artifact, "workingLocationOverrides": bson.A{}, "updatedAt": time.Now().UTC()}}
	if internalArtifactID != "" {
		update["$addToSet"] = bson.M{"internalArtifactIds": internalArtifactID}
	}
	result, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "cycleId": cycleID}, update)
	if err == nil && result.MatchedCount == 0 {
		return NewError(409, "QUALITY_CYCLE_STALE", "quality review cycle changed", true)
	}
	return err
}

func (s *QualityMongoStore) ListRoundSummaries(ctx context.Context, unitID, cycleID string) ([]QualityRoundSummary, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	cursor, err := s.rounds.Find(ctx, bson.M{"unitId": unitID, "cycleId": cycleID}, options.Find().SetSort(bson.D{{Key: "roundNo", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var rounds []QualityReviewRound
	if err := cursor.All(ctx, &rounds); err != nil {
		return nil, err
	}
	items := make([]QualityRoundSummary, 0, len(rounds))
	for _, round := range rounds {
		item := QualityRoundSummary{RoundID: round.RoundID, RoundNo: round.RoundNo, ReviewState: round.AIResult.ReviewState, CreatedAt: round.CreatedAt}
		if round.AIResult.Score != nil {
			value := round.AIResult.Score.Percentage
			item.Percentage = &value
			item.Reviewable = round.AIResult.Score.Reviewable
			item.Passed = value >= QualityPassScore && item.Reviewable
		}
		items = append(items, item)
	}
	return items, nil
}

// ListRoundsByUnit returns all successful rounds across every quality-review
// cycle. Attempts that failed or are still running have no matching round.
func (s *QualityMongoStore) ListRoundsByUnit(ctx context.Context, unitID string) ([]QualityReviewRound, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	cursor, err := s.rounds.Find(ctx, bson.M{"unitId": unitID}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var rounds []QualityReviewRound
	if err := cursor.All(ctx, &rounds); err != nil {
		return nil, err
	}
	return rounds, nil
}

func (s *QualityMongoStore) GetRound(ctx context.Context, unitID, cycleID, roundID string) (*QualityReviewRound, error) {
	if s == nil {
		return nil, NewError(503, "REVIEW_STORAGE_UNAVAILABLE", "review storage is unavailable", false)
	}
	var round QualityReviewRound
	err := s.rounds.FindOne(ctx, bson.M{"unitId": unitID, "cycleId": cycleID, "roundId": roundID}).Decode(&round)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	return &round, err
}

func (s *QualityMongoStore) GetCurrentRound(ctx context.Context, unit *QualityReviewUnit) (*QualityReviewRound, error) {
	if unit == nil || strings.TrimSpace(unit.CurrentRoundID) == "" {
		return nil, nil
	}
	return s.GetRound(ctx, unit.UnitID, unit.CycleID, unit.CurrentRoundID)
}

func (s *QualityMongoStore) Invalidate(ctx context.Context, unitID, reason string) error {
	_, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "status": bson.M{"$ne": QualityDeleted}}, bson.M{"$set": bson.M{
		"status": QualityInvalidated, "error": QualityReviewError{Code: "QUALITY_SOURCE_CHANGED", Message: reason, Retryable: true},
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": time.Now().UTC(),
	}})
	return err
}

func (s *QualityMongoStore) MarkWaitingSource(ctx context.Context, unitID string) error {
	_, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "status": bson.M{"$ne": QualityDeleted}}, bson.M{"$set": bson.M{
		"status": QualityWaitingSource, "sourceCompletionVersion": "", "cycleId": "", "threadId": "", "currentRoundId": "", "currentRoundNo": 0,
		"sourceArtifact": nil, "workingArtifact": nil, "internalArtifactIds": bson.A{}, "pendingWriteback": nil, "error": nil, "autoPassReason": "",
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": time.Now().UTC(),
	}, "$unset": bson.M{"review": "", "resolutions": ""}})
	return err
}

// AcknowledgeSourceReady records that the source work item completed at
// completionVersion but AI must wait for the user to pick a document.
func (s *QualityMongoStore) AcknowledgeSourceReady(ctx context.Context, unitID, completionVersion string) error {
	_, err := s.units.UpdateOne(ctx, bson.M{"unitId": unitID, "status": bson.M{"$ne": QualityDeleted}}, bson.M{"$set": bson.M{
		"status": QualityWaitingSource, "sourceCompletionVersion": completionVersion,
		"cycleId": "", "threadId": "", "currentRoundId": "", "currentRoundNo": 0,
		"sourceArtifact": nil, "workingArtifact": nil, "internalArtifactIds": bson.A{}, "pendingWriteback": nil, "error": nil, "autoPassReason": "",
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": time.Now().UTC(),
	}, "$unset": bson.M{"review": "", "resolutions": ""}})
	return err
}

func (s *QualityMongoStore) MarkReviewDeleted(ctx context.Context, reviewWorkItemID string) error {
	if s == nil {
		return nil
	}
	_, err := s.units.UpdateMany(ctx, bson.M{"reviewWorkItemId": reviewWorkItemID}, bson.M{"$set": bson.M{
		"status": QualityDeleted, "cycleId": "", "threadId": "", "currentRoundId": "", "currentRoundNo": 0, "error": nil,
		"manualPass": false, "manualPassReason": "", "manualPassedBy": nil, "manualPassedAt": nil,
		"updatedAt": time.Now().UTC(),
	}})
	return err
}
