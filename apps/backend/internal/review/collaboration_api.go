package review

import (
	"strings"
	"time"
)

type CollaborationConfirmRequest struct {
	CycleID                string                      `json:"cycleId"`
	RoundID                string                      `json:"roundId"`
	SourceArtifactID       string                      `json:"sourceArtifactId"`
	SourceArtifactChecksum string                      `json:"sourceArtifactChecksum"`
	SourceContentHash      string                      `json:"sourceContentHash"`
	Decisions              CollaborationDecisionValues `json:"decisions"`
}

type CollaborationRetryRequest struct {
	CycleID                string `json:"cycleId"`
	SourceArtifactID       string `json:"sourceArtifactId"`
	SourceArtifactChecksum string `json:"sourceArtifactChecksum"`
}

type CollaborationRetryResponse struct {
	UnitID    string `json:"unitId"`
	CycleID   string `json:"cycleId"`
	AttemptNo int    `json:"attemptNo"`
	Status    string `json:"status"`
}

type CollaborationPermissions struct {
	CanConfirm       bool `json:"canConfirm"`
	CanEdit          bool `json:"canEdit"`
	CanRetry         bool `json:"canRetry"`
	CanManualConfirm bool `json:"canManualConfirm"`
}

type CollaborationCurrentCycle struct {
	CycleID  string `json:"cycleId"`
	RoundID  string `json:"roundId"`
	RoundNo  int    `json:"roundNo"`
	Status   string `json:"status"`
	AIStatus string `json:"aiStatus"`
}

type CollaborationQualityRef struct {
	Status     string `json:"status"`
	WorkItemID string `json:"workItemId"`
}

type CollaborationSourceRef struct {
	ArtifactID        string `json:"artifactId"`
	ArtifactChecksum  string `json:"artifactChecksum"`
	ContentHash       string `json:"contentHash"`
	CompletionVersion string `json:"completionVersion"`
}

type CollaborationConfirmationView struct {
	ConfirmedValues CollaborationAIDecisions `json:"confirmedValues"`
	ConfirmedBy     map[string]string        `json:"confirmedBy"`
	ConfirmedAt     *time.Time               `json:"confirmedAt"`
}

type CollaborationAIPredictionView struct {
	Decisions CollaborationAIDecisions `json:"decisions"`
}

type RequirementInteractionPolicyView struct {
	IsControlledBusinessLine bool     `json:"isControlledBusinessLine"`
	DisabledTagCodes         []string `json:"disabledTagCodes"`
	HiddenDecisionCodes      []string `json:"hiddenDecisionCodes"`
}

type CollaborationAssessmentViewResponse struct {
	WorkItemID        string                           `json:"workItemId"`
	RequirementID     string                           `json:"requirementId"`
	Status            string                           `json:"status"`
	QualityReview     CollaborationQualityRef          `json:"qualityReview"`
	Source            CollaborationSourceRef           `json:"source"`
	CurrentCycle      *CollaborationCurrentCycle       `json:"currentCycle"`
	Decisions         *CollaborationAIDecisions        `json:"decisions"`
	AIPrediction      *CollaborationAIPredictionView   `json:"aiPrediction"`
	Confirmation      *CollaborationConfirmationView   `json:"confirmation"`
	Permissions       CollaborationPermissions         `json:"permissions"`
	Error             *CollaborationAttemptError       `json:"error"`
	InteractionPolicy RequirementInteractionPolicyView `json:"interactionPolicy"`
}

type CollaborationCycleDetailResponse struct {
	CycleID  string                         `json:"cycleId"`
	Attempts []CollaborationAttempt         `json:"attempts"`
	Rounds   []CollaborationAssessmentRound `json:"rounds"`
}

func ValidateCollaborationConfirm(unit *CollaborationAssessmentUnit, round *CollaborationAssessmentRound, current CollaborationCurrentView, sourceCompleted, isOwner bool, req CollaborationConfirmRequest) error {
	if err := validateCollaborationOwner(isOwner); err != nil {
		return err
	}
	if !sourceCompleted {
		return NewError(409, "COLLABORATION_SOURCE_NOT_COMPLETED", "来源任务完成后才能确认", false)
	}
	if !current.QualityPassed {
		return NewError(409, "COLLABORATION_QUALITY_NOT_PASSED", "PRD 质量审查未通过", false)
	}
	if unit == nil || round == nil {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "当前协同确认周期已变化", true)
	}
	if unit.Status != CollaborationPendingConfirmation && unit.Status != CollaborationConfirmed {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "当前状态不可确认", false)
	}
	if ShouldInvalidateCollaborationUnit(unit, current.Snapshot) {
		return NewError(409, "COLLABORATION_VERSION_STALE", "当前 PRD 已发生变化，请刷新后重新确认", true)
	}
	if strings.TrimSpace(req.CycleID) != unit.CycleID || strings.TrimSpace(req.RoundID) != unit.CurrentRoundID || strings.TrimSpace(req.RoundID) != round.RoundID {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "当前协同确认周期已变化", true)
	}
	if err := validateCollaborationArtifactGuard(current.Snapshot, req.SourceArtifactID, req.SourceArtifactChecksum, req.SourceContentHash); err != nil {
		return err
	}
	if err := ValidateCollaborationConfirmValues(req.Decisions); err != nil {
		return NewError(409, "COLLABORATION_DECISIONS_INVALID", err.Error(), false)
	}
	return nil
}

func ValidateCollaborationRetry(unit *CollaborationAssessmentUnit, current CollaborationCurrentView, sourceCompleted, isOwner bool, req CollaborationRetryRequest) error {
	if err := validateCollaborationOwner(isOwner); err != nil {
		return err
	}
	if !sourceCompleted {
		return NewError(409, "COLLABORATION_SOURCE_NOT_COMPLETED", "来源任务完成后才能重试", false)
	}
	if !current.QualityPassed {
		return NewError(409, "COLLABORATION_QUALITY_NOT_PASSED", "PRD 质量审查未通过", false)
	}
	if unit == nil || unit.Status != CollaborationFailed {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "当前状态不可重试", false)
	}
	if ShouldInvalidateCollaborationUnit(unit, current.Snapshot) {
		return NewError(409, "COLLABORATION_VERSION_STALE", "当前 PRD 已发生变化，请刷新后重新确认", true)
	}
	if strings.TrimSpace(req.CycleID) != unit.CycleID {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "当前协同确认周期已变化", true)
	}
	if HasRunningCollaborationAttempt(unit, unit.CycleID) {
		return NewError(409, "COLLABORATION_ATTEMPT_RUNNING", "已有生成任务正在执行", true)
	}
	if err := validateCollaborationArtifactGuard(current.Snapshot, req.SourceArtifactID, req.SourceArtifactChecksum, current.Snapshot.ContentHash); err != nil {
		return err
	}
	return nil
}

func ValidateCollaborationManualConfirm(unit *CollaborationAssessmentUnit, current CollaborationCurrentView, sourceCompleted, isOwner bool, req CollaborationConfirmRequest) error {
	if err := validateCollaborationOwner(isOwner); err != nil {
		return err
	}
	if !sourceCompleted {
		return NewError(409, "COLLABORATION_SOURCE_NOT_COMPLETED", "来源任务完成后才能确认", false)
	}
	if !current.QualityPassed {
		return NewError(409, "COLLABORATION_QUALITY_NOT_PASSED", "PRD 质量审查未通过", false)
	}
	if unit == nil || unit.Status != CollaborationFailed || req.CycleID != unit.CycleID || req.RoundID != unit.CurrentRoundID || HasRunningCollaborationAttempt(unit, unit.CycleID) {
		return NewError(409, "COLLABORATION_CYCLE_STALE", "当前协同确认周期已变化", true)
	}
	if ShouldInvalidateCollaborationUnit(unit, current.Snapshot) {
		return NewError(409, "COLLABORATION_VERSION_STALE", "当前 PRD 已发生变化，请刷新后重新确认", true)
	}
	if err := validateCollaborationArtifactGuard(current.Snapshot, req.SourceArtifactID, req.SourceArtifactChecksum, req.SourceContentHash); err != nil {
		return err
	}
	if err := ValidateCollaborationConfirmValues(req.Decisions); err != nil {
		return NewError(409, "COLLABORATION_DECISIONS_INVALID", err.Error(), false)
	}
	return nil
}

func ShouldInvalidateCollaborationUnit(unit *CollaborationAssessmentUnit, current CollaborationSourceSnapshot) bool {
	if unit == nil {
		return false
	}
	if unit.Status == CollaborationInvalidated || unit.Status == CollaborationDeleted || unit.Status == CollaborationWaitingQualityReview {
		return false
	}
	if strings.TrimSpace(unit.SourceArtifact.ArtifactID) == "" && strings.TrimSpace(unit.SourceArtifact.Checksum) == "" {
		return false
	}
	return !collaborationSnapshotsMatch(unit.SourceArtifact, current)
}

func HasRunningCollaborationAttempt(unit *CollaborationAssessmentUnit, cycleID string) bool {
	if unit == nil {
		return false
	}
	for _, attempt := range unit.Attempts {
		if attempt.CycleID == cycleID && (attempt.Status == AttemptRunning || attempt.Status == AttemptQueued) {
			return true
		}
	}
	return false
}

func ProjectConfirmDecisions(values CollaborationDecisionValues) CollaborationAIDecisions {
	return CollaborationAIDecisions{
		Promotion:             CollaborationDecisionItem{Value: values.Promotion, TagCode: TagCodeFor(CollaborationFieldPromotion, values.Promotion)},
		TsNotificationForms:   CollaborationTSDecision{Values: values.TsNotificationForms, TagCodes: TagCodesForTS(values.TsNotificationForms)},
		SeoAcceptance:         CollaborationDecisionItem{Value: values.SeoAcceptance, TagCode: TagCodeFor(CollaborationFieldSEO, values.SeoAcceptance)},
		RiskAcceptance:        CollaborationDecisionItem{Value: values.RiskAcceptance, TagCode: TagCodeFor(CollaborationFieldRisk, values.RiskAcceptance)},
		SecurityAcceptance:    CollaborationDecisionItem{Value: values.SecurityAcceptance, TagCode: TagCodeFor(CollaborationFieldSecurity, values.SecurityAcceptance)},
		GatepayContractChange: CollaborationDecisionItem{Value: values.GatepayContractChange, TagCode: TagCodeFor(CollaborationFieldGatepay, values.GatepayContractChange)},
	}
}

func BuildCollaborationCurrentView(workItemID, requirementID, qualityWorkItemID, qualityStatus string, unit *CollaborationAssessmentUnit, round *CollaborationAssessmentRound, isOwner *bool) CollaborationAssessmentViewResponse {
	view := CollaborationAssessmentViewResponse{
		WorkItemID:    workItemID,
		RequirementID: requirementID,
		QualityReview: CollaborationQualityRef{Status: qualityStatus, WorkItemID: qualityWorkItemID},
	}
	if unit == nil {
		view.Status = CollaborationWaitingQualityReview
		return view
	}
	view.Status = unit.Status
	view.Source = CollaborationSourceRef{
		ArtifactID: unit.SourceArtifact.ArtifactID, ArtifactChecksum: unit.SourceArtifact.Checksum,
		ContentHash: unit.SourceArtifact.ContentHash, CompletionVersion: unit.SourceCompletionVersion,
	}
	view.Error = unit.Error
	hide := unit.Status == CollaborationInvalidated || unit.Status == CollaborationDeleted
	if !hide {
		if round != nil {
			view.CurrentCycle = &CollaborationCurrentCycle{
				CycleID: unit.CycleID, RoundID: round.RoundID, RoundNo: round.RoundNo,
				Status: cycleStatusFor(unit), AIStatus: aiStatusFor(unit),
			}
			if round.Origin != "manual" {
				copied := round.AIResult.Decisions
				view.AIPrediction = &CollaborationAIPredictionView{Decisions: copied}
			}
			if round.Confirmation != nil {
				projected := ProjectConfirmDecisions(round.Confirmation.ConfirmedValues)
				view.Decisions = &projected
				view.Confirmation = &CollaborationConfirmationView{
					ConfirmedValues: projected,
					ConfirmedBy:     round.Confirmation.ConfirmedBy,
					ConfirmedAt:     round.Confirmation.ConfirmedAt,
				}
			}
		} else if unit.CycleID != "" {
			view.CurrentCycle = &CollaborationCurrentCycle{
				CycleID: unit.CycleID, RoundID: unit.CurrentRoundID, RoundNo: unit.CurrentRoundNo,
				Status: cycleStatusFor(unit), AIStatus: aiStatusFor(unit),
			}
		}
	}
	owner := isOwner != nil && *isOwner
	qualityPassed := qualityStatus == QualityPassed
	view.Permissions = CollaborationPermissions{
		CanConfirm:       owner && qualityPassed && (unit.Status == CollaborationPendingConfirmation || unit.Status == CollaborationConfirmed),
		CanEdit:          owner && qualityPassed && unit.Status == CollaborationConfirmed,
		CanRetry:         owner && unit.Status == CollaborationFailed && !HasRunningCollaborationAttempt(unit, unit.CycleID),
		CanManualConfirm: owner && qualityPassed && unit.Status == CollaborationFailed && !HasRunningCollaborationAttempt(unit, unit.CycleID),
	}
	return view
}

func validateCollaborationOwner(isOwner bool) error {
	if !isOwner {
		return NewError(403, "COLLABORATION_FORBIDDEN", "只有来源普通任务负责人可以操作", false)
	}
	return nil
}

func validateCollaborationArtifactGuard(current CollaborationSourceSnapshot, artifactID, checksum, contentHash string) error {
	if strings.TrimSpace(artifactID) != strings.TrimSpace(current.ArtifactID) ||
		strings.TrimSpace(checksum) != strings.TrimSpace(current.Checksum) ||
		strings.TrimSpace(contentHash) != strings.TrimSpace(current.ContentHash) {
		return NewError(409, "COLLABORATION_VERSION_STALE", "当前 PRD 已发生变化，请刷新后重新确认", true)
	}
	return nil
}

func cycleStatusFor(unit *CollaborationAssessmentUnit) string {
	if unit == nil {
		return ""
	}
	switch unit.Status {
	case CollaborationWaitingAI:
		return "running"
	case CollaborationFailed:
		return "failed"
	case CollaborationPendingConfirmation, CollaborationConfirmed:
		return "completed"
	default:
		return unit.Status
	}
}

func aiStatusFor(unit *CollaborationAssessmentUnit) string {
	if unit == nil {
		return ""
	}
	switch unit.Status {
	case CollaborationWaitingAI:
		return AttemptRunning
	case CollaborationFailed:
		return AttemptFailed
	case CollaborationPendingConfirmation, CollaborationConfirmed:
		return AttemptSucceeded
	default:
		return unit.Status
	}
}
