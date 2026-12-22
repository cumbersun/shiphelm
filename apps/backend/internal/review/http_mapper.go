package review

import (
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func ToCurrentReviewResponse(value *CurrentReview) *CurrentReviewResponse {
	if value == nil {
		return nil
	}
	response := &CurrentReviewResponse{
		LatestInfoFields: cloneRequirementInfoFields(value.LatestInfoFields),

		LatestSites:   normalizeStringSlice(value.LatestSites),
		LatestContent: value.LatestContent,
		WorkItemID:    value.WorkItemID,
		ReviewType:    value.ReviewType,
		TaskStatus:    value.TaskStatus,
		ReviewStatus:  value.ReviewStatus,
		AIStatus:      value.AIStatus,
		CurrentRound:  ToReviewRoundResponse(value.CurrentRound),
		AISuggestion:  toAISuggestionResponse(value.AISuggestion),
		Confirmation:  ToReviewConfirmationResponse(value.Confirmation),
		Error:         LocalizeReviewAttemptError(value.Error),
		Permissions: ReviewPermissions{
			CanRetry:   value.Permissions["canRetry"],
			CanConfirm: value.Permissions["canConfirm"],
		},
	}
	if value.CurrentRound != nil || !value.SourceSnapshot.CapturedAt.IsZero() {
		snapshot := normalizeReviewSourceSnapshot(value.SourceSnapshot)
		response.SourceSnapshot = &snapshot
	}
	return response
}

func ToReviewRoundResponse(value *AIReviewRound) *ReviewRoundResponse {
	if value == nil {
		return nil
	}
	attempts := append([]ReviewAttempt(nil), value.Attempts...)
	if attempts == nil {
		attempts = []ReviewAttempt{}
	}
	for index := range attempts {
		attempts[index].Error = LocalizeReviewAttemptError(attempts[index].Error)
	}
	return &ReviewRoundResponse{
		RoundID:          value.RoundID,
		InstanceID:       value.InstanceID,
		RequirementID:    value.RequirementID,
		WorkItemID:       value.WorkItemID,
		RoundNo:          value.RoundNo,
		ReviewType:       value.ReviewType,
		Status:           value.Status,
		ManualFallback:   value.ManualFallback,
		ManualReview:     value.ManualReview,
		Trigger:          value.Trigger,
		SourceSnapshot:   normalizeReviewSourceSnapshot(value.SourceSnapshot),
		Attempts:         attempts,
		CurrentAttemptNo: value.CurrentAttemptNo,
		AISuggestion:     toAISuggestionResponse(value.AISuggestion),
		Confirmation:     ToReviewConfirmationResponse(value.Confirmation),
		CreatedAt:        value.CreatedAt,
		UpdatedAt:        value.UpdatedAt,
	}
}

func ToReviewConfirmationResponse(value *ReviewConfirmation) *ReviewConfirmationResponse {
	if value == nil {
		return nil
	}
	confirmedValues := NormalizeRequirementInfoValues(value.ConfirmedValues)
	confirmedValues.Sites = normalizeStringSlice(confirmedValues.Sites)
	return &ReviewConfirmationResponse{
		ConfirmedValues: confirmedValues,
		FieldChanges:    toReviewFieldChangesResponse(value.FieldChanges),
		ConfirmedBy: ReviewActorResponse{
			UserID:   value.ConfirmedBy["userId"],
			UserName: value.ConfirmedBy["userName"],
		},
		ConfirmedAt: value.ConfirmedAt,
	}
}

func ToReviewRoundListResponse(value *RoundList) *ReviewRoundListResponse {
	if value == nil {
		return nil
	}
	items := make([]ReviewRoundSummaryResponse, 0, len(value.Items))
	for _, item := range value.Items {
		response := ReviewRoundSummaryResponse{
			RoundID:          item.RoundID,
			RoundNo:          item.RoundNo,
			Status:           item.Status,
			Trigger:          item.Trigger,
			CurrentAttemptNo: item.CurrentAttemptNo,
			AIStatus:         item.AIStatus,
			Error:            LocalizeReviewAttemptError(item.Error),
			ConfirmedAt:      item.ConfirmedAt,
			CreatedAt:        item.CreatedAt,
			UpdatedAt:        item.UpdatedAt,
		}
		if len(item.ConfirmedBy) > 0 {
			response.ConfirmedBy = &ReviewActorResponse{
				UserID:   item.ConfirmedBy["userId"],
				UserName: item.ConfirmedBy["userName"],
			}
		}
		items = append(items, response)
	}
	return &ReviewRoundListResponse{Items: items, Total: value.Total, Offset: value.Offset, Limit: value.Limit}
}

func ToQualityReviewViewResponse(value *QualityReviewView) *QualityReviewViewResponse {
	if value == nil {
		return nil
	}
	var currentReview *QualityAIResult
	var currentResolutions []QualityResolution
	if value.CurrentRound != nil {
		currentReview = &value.CurrentRound.AIResult
		currentResolutions = value.CurrentRound.Resolutions
	}
	resolutions := append([]QualityResolution(nil), currentResolutions...)
	if resolutions == nil {
		resolutions = []QualityResolution{}
	}
	summaries := append([]QualityRoundSummary(nil), value.RoundSummaries...)
	if summaries == nil {
		summaries = []QualityRoundSummary{}
	}
	workingLocationOverrides := make([]QualityWorkingLocationOverride, 0, len(value.Unit.WorkingLocationOverrides))
	for _, override := range value.Unit.WorkingLocationOverrides {
		if value.Unit.WorkingArtifact == nil || override.RoundID != value.Unit.CurrentRoundID ||
			override.ArtifactID != value.Unit.WorkingArtifact.ArtifactID || override.Checksum != value.Unit.WorkingArtifact.Checksum {
			continue
		}
		workingLocationOverrides = append(workingLocationOverrides, override)
	}
	if workingLocationOverrides == nil {
		workingLocationOverrides = []QualityWorkingLocationOverride{}
	}
	candidates := append([]QualityReviewCandidateResponse(nil), value.Candidates...)
	if candidates == nil {
		candidates = []QualityReviewCandidateResponse{}
	}
	var currentAttemptStartedAt *time.Time
	currentAttemptNo := 0
	for index := range value.Unit.Attempts {
		attempt := &value.Unit.Attempts[index]
		if attempt.CycleID != value.Unit.CycleID || attempt.AttemptNo <= currentAttemptNo || attempt.StartedAt.IsZero() {
			continue
		}
		startedAt := attempt.StartedAt
		currentAttemptStartedAt = &startedAt
		currentAttemptNo = attempt.AttemptNo
	}
	return &QualityReviewViewResponse{
		WorkItemID: value.WorkItemID,
		ReviewType: TypeRequirementQuality,
		TaskStatus: value.TaskStatus,
		SourceWorkItem: QualityReviewSourceResponse{
			WorkItemID: value.SourceWorkItem.WorkItemID, Title: value.SourceWorkItem.Title,
			AssigneeUserID: value.SourceWorkItem.AssigneeUserID, Status: value.SourceWorkItem.Status,
			CompletionVersion: value.SourceWorkItem.CompletionVersion,
		},
		UnitID: value.Unit.UnitID, Status: value.Unit.Status, AutoPassReason: value.Unit.AutoPassReason,
		CycleID: value.Unit.CycleID, CycleNo: value.Unit.CycleNo, CurrentRoundID: value.Unit.CurrentRoundID,
		CurrentRoundNo: value.Unit.CurrentRoundNo, CurrentAttemptStartedAt: currentAttemptStartedAt, SourceArtifact: value.Unit.SourceArtifact,
		WorkingArtifact: value.Unit.WorkingArtifact, Review: currentReview, Resolutions: resolutions,
		CollaborationWorkItemID:  value.CollaborationWorkItemID,
		WorkingLocationOverrides: workingLocationOverrides,
		RoundSummaries:           summaries, Error: LocalizeQualityReviewError(value.Unit.Error),
		ManualPass:       value.Unit.ManualPass,
		ManualPassReason: value.Unit.ManualPassReason,
		ManualPassedBy:   value.Unit.ManualPassedBy,
		ManualPassedAt:   value.Unit.ManualPassedAt,
		Permissions: QualityReviewPermissions{
			CanApplyStructured:        value.Unit.Permissions["canApplyStructured"],
			CanEditManual:             value.Unit.Permissions["canEditManual"],
			CanMarkNotApplicable:      value.Unit.Permissions["canMarkNotApplicable"],
			CanConfirmAll:             value.Unit.Permissions["canConfirmAll"],
			CanRetry:                  value.Unit.Permissions["canRetry"],
			CanConfirmFailure:         value.Unit.Permissions["canConfirmFailure"],
			CanConfirmExternalEdit:    value.Unit.Permissions["canConfirmExternalEdit"],
			CanStartArtifactSelection: value.Unit.Permissions["canStartArtifactSelection"],
			LarkWriteAuthorized:       value.Unit.Permissions["larkWriteAuthorized"],
			CanReselect:               value.Unit.Permissions["canReselect"],
		},
		NeedsArtifactSelection: value.NeedsArtifactSelection,
		Candidates:             candidates,
		Lark:                   value.Lark,
		CreatedAt:              value.Unit.CreatedAt, UpdatedAt: value.Unit.UpdatedAt,
	}
}

func toAISuggestionResponse(value *AISuggestion) *AISuggestionResponse {
	if value == nil {
		return nil
	}
	values := value.Values
	values.ClientTypes = normalizeStringSlice(values.ClientTypes)
	signals := normalizeStringSlice(value.Signals)
	return &AISuggestionResponse{
		Values: values,
		Reasons: ReviewSuggestionReasons{
			Title:           value.Reasons["title"],
			Description:     value.Reasons["description"],
			Priority:        value.Reasons["priority"],
			Complexity:      value.Reasons["complexity"],
			RequirementType: value.Reasons["requirementType"],
			ClientTypes:     value.Reasons["clientTypes"],
		},
		Signals: signals,
	}
}

func toReviewFieldChangesResponse(values []FieldChange) ReviewFieldChangesResponse {
	byField := make(map[string]FieldChange, len(values))
	for _, value := range values {
		byField[value.Field] = value
	}
	return ReviewFieldChangesResponse{
		Title:           scalarFieldChange(byField["title"]),
		Description:     scalarFieldChange(byField["description"]),
		Priority:        scalarFieldChange(byField["priority"]),
		Complexity:      scalarFieldChange(byField["complexity"]),
		RequirementType: scalarFieldChange(byField["requirementType"]),
		ClientTypes:     stringListFieldChange(byField["clientTypes"]),
	}
}

func scalarFieldChange(value FieldChange) ReviewScalarFieldChangeResponse {
	return ReviewScalarFieldChangeResponse{
		SourceValue:           stringValue(value.SourceValue),
		AISuggestedValue:      stringValue(value.AISuggestedValue),
		ConfirmedValue:        stringValue(value.ConfirmedValue),
		ChangedFromSource:     value.ChangedFromSource,
		ChangedFromSuggestion: value.ChangedFromSuggestion,
	}
}

func stringListFieldChange(value FieldChange) ReviewStringListFieldChangeResponse {
	return ReviewStringListFieldChangeResponse{
		SourceValue:           stringSliceValue(value.SourceValue),
		AISuggestedValue:      stringSliceValue(value.AISuggestedValue),
		ConfirmedValue:        stringSliceValue(value.ConfirmedValue),
		ChangedFromSource:     value.ChangedFromSource,
		ChangedFromSuggestion: value.ChangedFromSuggestion,
	}
}

func normalizeReviewSourceSnapshot(value ReviewSourceSnapshot) ReviewSourceSnapshot {
	value.EditableFields.ClientTypes = normalizeStringSlice(value.EditableFields.ClientTypes)
	value.EditableFields.Sites = normalizeStringSlice(value.EditableFields.Sites)
	value.EditableFields.CollaborationBusinessIDs = normalizeStringSlice(value.EditableFields.CollaborationBusinessIDs)
	value.EditableFields.FollowerUserIDs = normalizeStringSlice(value.EditableFields.FollowerUserIDs)
	value.ContextFields.BusinessLines = normalizeNamedValues(value.ContextFields.BusinessLines)
	value.ContextFields.Followers = normalizeNamedValues(value.ContextFields.Followers)
	value.ContextFields.Versions = normalizeNamedValues(value.ContextFields.Versions)
	value.ContextFields.RelatedRequirements = normalizeNamedValues(value.ContextFields.RelatedRequirements)
	value.ContextFields.FeedbackTickets = normalizeNamedValues(value.ContextFields.FeedbackTickets)
	value.ContextFields.TestCaseSets = normalizeNamedValues(value.ContextFields.TestCaseSets)
	value.ContextFields.TestPlans = normalizeNamedValues(value.ContextFields.TestPlans)
	return value
}

func normalizeNamedValues(values []ReviewNamedValue) []ReviewNamedValue {
	if values == nil {
		return []ReviewNamedValue{}
	}
	return values
}

func normalizeStringSlice(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func stringSliceValue(value any) []string {
	switch values := value.(type) {
	case nil:
		return []string{}
	case []string:
		return normalizeStringSlice(values)
	case bson.A:
		return interfaceSliceToStrings(values)
	case []any:
		return interfaceSliceToStrings(values)
	default:
		return []string{}
	}
}

func interfaceSliceToStrings(values []any) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			continue
		}
		result = append(result, strings.TrimSpace(text))
	}
	return result
}
