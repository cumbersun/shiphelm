package logic

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func validateFeedbackActionShape(request FeedbackActionRequest) error {
	allowed := map[string][]string{
		"terminate": {}, "restart": {}, "rollback_node": {},
		"accept": {"acceptorUserIds"}, "resume": {},
		"return_processing": {"confirmation"}, "confirm_pass": {"confirmation"},
		"submit_issue_evaluation": {"issueEvaluation"},
		"submit_processing":       {"suggestionEvaluation"},
		"close":                   {"review"}, "return_confirmation": {"review"},
		"suspend": {"suspendReason", "nextFollowUpAt", "suggestionEvaluation", "issueEvaluation"},
	}
	keys, ok := allowed[request.Action]
	if !ok {
		return ErrFeedbackActionRequest
	}
	raw, _ := json.Marshal(request.Fields)
	var fields map[string]json.RawMessage
	json.Unmarshal(raw, &fields)
	for key := range fields {
		found := false
		for _, candidate := range keys {
			found = found || candidate == key
		}
		if !found {
			return ErrFeedbackActionRequest
		}
	}
	return nil
}

func authorizeFeedbackNodeAction(ctx context.Context, service *svc.ServiceContext, row *repo.FeedbackTicketRecord, action string) error {
	if row == nil || row.Stage == "closed" || row.TerminatedAt != nil || row.DeletedAt != nil {
		return ErrFeedbackActionDenied
	}
	// Validate authenticated space scope, but never use the demo switch to
	// bypass node duties. Detail actions and mutations share this check.
	if err := authorizeFeedbackDemoAction(ctx, service, row); err != nil && err != ErrFeedbackActionDenied {
		return err
	}
	if IsSystemAdminFromCtx(ctx) {
		return nil
	}
	if action == "accept" && canAcceptFeedback(row) {
		actor, _ := GetUserIDFromCtx(ctx)
		if actor == row.CreatedBy {
			return nil
		}
		return ErrFeedbackActionDenied
	}
	participants, err := service.FeedbackRepo.Participants(ctx, row.ID)
	if err != nil {
		return err
	}
	actor, _ := GetUserIDFromCtx(ctx)
	if action == "resume" {
		var saved struct {
			Suspension *types.FeedbackSuspension `json:"suspension"`
		}
		if err := json.Unmarshal(row.NodeData, &saved); err != nil {
			return err
		}
		if saved.Suspension != nil && len(saved.Suspension.HandlerIDs) > 0 {
			for _, id := range saved.Suspension.HandlerIDs {
				if id == actor {
					return nil
				}
			}
			return ErrFeedbackActionDenied
		}
	}
	role := feedbackNodeRole(row)
	for _, p := range participants {
		if p.UserID != actor {
			continue
		}
		r := strings.ToUpper(p.RoleCode)
		if r == role {
			return nil
		}
	}
	return ErrFeedbackActionDenied
}

func feedbackRequired(value *string) bool { return value != nil && strings.TrimSpace(*value) != "" }

func feedbackReviewChoice(value *string) bool {
	return value != nil && (*value == "检查通过" || *value == "持续提升")
}

func validateFeedbackReviewChoices(value any) error { return validateFeedbackReview(value, false) }

func feedbackWorkflowActionCodes(row *repo.FeedbackTicketRecord) []string {
	if row.TerminatedAt != nil || row.DeletedAt != nil {
		return nil
	}
	if row.IsSuspended {
		if canResumeFeedback(row) {
			return []string{"resume"}
		}
		return nil
	}
	if canAcceptFeedback(row) {
		return []string{"accept"}
	}
	switch row.Stage + "/" + row.CurrentStep {
	case "processing/suggestion_evaluation":
		// The conclusion may change locally before the action. The UI shows
		// suspend for the current draft; applyFeedbackWorkflow validates it.
		return []string{"submit_processing", "suspend"}
	case "processing/issue_evaluation", "processing/issue_processing":
		return []string{"submit_issue_evaluation", "suspend"}
	case "pending_confirmation/ts_confirmation":
		codes := []string{"confirm_pass", "return_processing"}
		return codes
	case "pending_review/ts_review":
		return []string{"close", "return_confirmation"}
	}
	return nil
}
func feedbackConclusion(value *string) string {
	if value == nil {
		return ""
	}
	s := strings.TrimSpace(*value)
	if strings.EqualFold(s, "确认 bug") {
		return "确认 Bug"
	}
	return s
}
func mergeFeedbackModule(row *repo.FeedbackTicketRecord, module string, value any) (json.RawMessage, error) {
	var modules map[string]json.RawMessage
	if err := decodeFeedbackStored(row.NodeData, &modules); err != nil {
		return nil, err
	}
	if modules == nil {
		modules = map[string]json.RawMessage{}
	}
	current := map[string]json.RawMessage{}
	if len(modules[module]) > 0 {
		if err := decodeFeedbackStored(modules[module], &current); err != nil {
			return nil, err
		}
	}
	patchRaw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(patchRaw, &patch); err != nil {
		return nil, ErrFeedbackActionRequest
	}
	for k, v := range patch {
		current[k] = v
	}
	var conclusion string
	if module == "suggestionEvaluation" {
		json.Unmarshal(current["conclusion"], &conclusion)
		if conclusion != "" && conclusion != "有效建议" && conclusion != "无效建议" && conclusion != "无法判断" {
			return nil, feedbackFieldError("suggestionEvaluation.conclusion", "请选择有效建议、无效建议或无法判断")
		}
		if conclusion == "无效建议" || conclusion == "无法判断" {
			for _, key := range []string{"suggestionType", "priority", "complexity"} {
				delete(current, key)
			}
		}
	} else if module == "issueEvaluation" {
		json.Unmarshal(current["engineeringConclusion"], &conclusion)
		if conclusion == "非 Bug" || conclusion == "无法判断" {
			delete(current, "issueType")
		}
	}
	raw, err := json.Marshal(current)
	if err != nil {
		return nil, err
	}
	modules[module] = raw
	encoded, err := json.Marshal(modules)
	if err != nil {
		return nil, err
	}
	row.NodeData = repo.JSONBytes(encoded)
	return raw, nil
}
func invalidateFeedbackResults(row *repo.FeedbackTicketRecord, modules ...string) error {
	var validity map[string]types.FeedbackResultValidity
	if err := decodeFeedbackStored(row.NodeResultValidity, &validity); err != nil {
		return err
	}
	for _, key := range modules {
		v, ok := validity[key]
		if ok {
			v.Valid = false
			validity[key] = v
		}
	}
	encoded, err := json.Marshal(validity)
	if err != nil {
		return err
	}
	row.NodeResultValidity = repo.JSONBytes(encoded)
	return nil
}

// Only this domain function calculates destination nodes; clients cannot supply stage/step.
func applyFeedbackWorkflow(row *repo.FeedbackTicketRecord, request FeedbackActionRequest) (string, json.RawMessage, error) {
	if row == nil || row.IsSuspended || row.Stage == "closed" || row.TerminatedAt != nil || row.DeletedAt != nil {
		return "", nil, ErrFeedbackInvalidAction
	}
	target := row
	copy := *row
	row = &copy
	if err := validateFeedbackActionShape(request); err != nil {
		return "", nil, err
	}
	module := ""
	var data json.RawMessage
	var err error
	nextStage, nextStep := row.Stage, row.CurrentStep
	switch request.Action {
	case "submit_processing":
		if row.Stage != "processing" {
			return "", nil, ErrFeedbackInvalidAction
		}
		if row.FeedbackType == "suggestion" && row.CurrentStep == "suggestion_evaluation" {
			if request.Fields.IssueProcessing != nil || request.Fields.SuggestionEvaluation == nil {
				return "", nil, ErrFeedbackActionRequest
			}
			value := request.Fields.SuggestionEvaluation
			conclusion := feedbackConclusion(value.Conclusion)
			if !request.previouslySubmitted && (conclusion == "无法判断" || conclusion == "无效建议") && (value.Reply == nil || !feedbackDescriptionPresent(*value.Reply)) {
				return "", nil, feedbackFieldError("suggestionEvaluation.reply", "请填写回复内容")
			}
			switch conclusion {
			case "无效建议", "无法判断":
				if value.SuggestionType != nil || value.Priority != nil || value.Complexity != nil {
					return "", nil, ErrFeedbackActionRequest
				}
			case "有效建议":
				for _, field := range []struct {
					path, label string
					value       *string
				}{{"suggestionType", "建议类型", value.SuggestionType}, {"priority", "优先级", value.Priority}, {"complexity", "复杂度", value.Complexity}} {
					if !feedbackRequired(field.value) {
						return "", nil, feedbackFieldError("suggestionEvaluation."+field.path, "请选择"+field.label)
					}
				}
				for _, field := range []struct {
					path, label string
					value       *string
					choices     []string
				}{
					{"suggestionType", "建议类型", value.SuggestionType, []string{"功能优化", "交互优化", "文案优化", "新增功能", "配置修改"}},
					{"priority", "优先级", value.Priority, []string{"P0", "P1", "P2", "P3"}},
					{"complexity", "复杂度", value.Complexity, []string{"L1", "L2", "L3", "L4"}},
				} {
					if !feedbackChoice(field.value, field.choices) {
						return "", nil, feedbackFieldError("suggestionEvaluation."+field.path, "请选择有效的"+field.label)
					}
				}
			default:
				return "", nil, feedbackFieldError("suggestionEvaluation.conclusion", "请选择有效的处理结论")
			}
			module = "suggestionEvaluation"
			data, err = mergeFeedbackModule(row, module, value)
			if conclusion == "无效建议" || conclusion == "无法判断" {
				data, _ = json.Marshal(types.FeedbackSuggestionEvaluation{Conclusion: value.Conclusion, Reply: value.Reply})
			}
		} else {
			return "", nil, ErrFeedbackInvalidAction
		}
		nextStage, nextStep = "pending_confirmation", "ts_confirmation"
	case "submit_issue_evaluation":
		if row.FeedbackType != "issue" || row.Stage != "processing" || (row.CurrentStep != "issue_evaluation" && row.CurrentStep != "issue_processing") {
			return "", nil, ErrFeedbackInvalidAction
		}
		value := request.Fields.IssueEvaluation
		if value == nil {
			return "", nil, feedbackFieldError("issueEvaluation", "请填写 QC 评估")
		}
		if !request.previouslySubmitted && (value.Comment == nil || !feedbackDescriptionPresent(*value.Comment)) {
			return "", nil, feedbackFieldError("issueEvaluation.comment", "请填写补充意见")
		}
		switch feedbackConclusion(value.EngineeringConclusion) {
		case "确认 Bug":
			if !feedbackRequired(value.IssueType) {
				return "", nil, feedbackFieldError("issueEvaluation.issueType", "请选择问题类型")
			}
			if !feedbackChoice(value.IssueType, feedbackIssueTypeChoices) {
				return "", nil, feedbackFieldError("issueEvaluation.issueType", "请选择有效的问题类型")
			}
		case "无法判断":
			if value.Comment == nil || !feedbackDescriptionPresent(*value.Comment) {
				return "", nil, feedbackFieldError("issueEvaluation.comment", "请填写 QC 反馈")
			}
		case "非 Bug":
		default:
			return "", nil, feedbackFieldError("issueEvaluation.engineeringConclusion", "请选择有效的处理结论")
		}
		copy := *value
		conclusion := feedbackConclusion(value.EngineeringConclusion)
		copy.EngineeringConclusion = &conclusion
		value = &copy
		nextStage, nextStep = "pending_confirmation", "ts_confirmation"
		module = "issueEvaluation"
		data, err = mergeFeedbackModule(row, module, value)
	case "confirm_pass", "return_processing":
		if row.Stage != "pending_confirmation" || row.CurrentStep != "ts_confirmation" {
			return "", nil, ErrFeedbackInvalidAction
		}
		if err := validateFeedbackConfirmation(row.FeedbackType, request.Action, request.Fields.Confirmation); err != nil {
			return "", nil, err
		}
		passed := request.Action == "confirm_pass"
		value := request.Fields.Confirmation
		if value == nil {
			value = &types.FeedbackIssueConfirmation{}
		}
		if value.Passed != nil && *value.Passed != passed {
			return "", nil, ErrFeedbackActionRequest
		}
		copy := *value
		copy.Passed = &passed
		if passed {
			nextStage, nextStep = "pending_review", "ts_review"
		} else {
			if row.FeedbackType != "suggestion" {
				return "", nil, ErrFeedbackInvalidAction
			}
			nextStage, nextStep = "processing", "suggestion_evaluation"
			if err := invalidateFeedbackResults(row, "suggestionEvaluation", "confirmation", "review"); err != nil {
				return "", nil, err
			}
		}
		module = "confirmation"
		data, err = mergeFeedbackModule(row, module, &copy)
	case "close", "return_confirmation":
		if row.Stage != "pending_review" || row.CurrentStep != "ts_review" {
			return "", nil, ErrFeedbackInvalidAction
		}
		if request.Action == "return_confirmation" {
			if err := invalidateFeedbackResults(row, "confirmation", "review"); err != nil {
				return "", nil, err
			}
			nextStage, nextStep = "pending_confirmation", "ts_confirmation"
		} else {
			if len(request.Fields.Review) == 0 {
				return "", nil, ErrFeedbackActionRequest
			}
			var review any = &types.FeedbackIssueReview{}
			if row.FeedbackType == "suggestion" {
				review = &types.FeedbackSuggestionReview{}
			}
			if decodeFeedbackStored(request.Fields.Review, review) != nil {
				return "", nil, ErrFeedbackActionRequest
			}
			if err := validateFeedbackReview(review, true); err != nil {
				return "", nil, err
			}

			nextStage, nextStep = "closed", "closed"
		}
		if len(request.Fields.Review) > 0 {
			if row.FeedbackType == "suggestion" {
				var value types.FeedbackSuggestionReview
				if decodeFeedbackStored(request.Fields.Review, &value) != nil {
					return "", nil, ErrFeedbackActionRequest
				}
				if err := validateFeedbackReviewChoices(&value); err != nil {
					return "", nil, err
				}
				module = "review"
				data, err = mergeFeedbackModule(row, module, value)
			} else {
				var value types.FeedbackIssueReview
				if decodeFeedbackStored(request.Fields.Review, &value) != nil {
					return "", nil, ErrFeedbackActionRequest
				}
				if err := validateFeedbackReviewChoices(&value); err != nil {
					return "", nil, err
				}
				module = "review"
				data, err = mergeFeedbackModule(row, module, value)
			}
		}
	case "suspend":
		if row.FeedbackType == "issue" && request.Fields.SuggestionEvaluation != nil {
			return "", nil, ErrFeedbackActionRequest
		}
		if row.FeedbackType == "suggestion" && row.Stage == "processing" && row.CurrentStep == "suggestion_evaluation" {
			var drafts types.FeedbackSuggestionNodeData
			if decodeFeedbackStored(row.NodeData, &drafts) != nil {
				return "", nil, ErrFeedbackActionRequest
			}
			value := request.Fields.SuggestionEvaluation
			if value == nil {
				value = drafts.SuggestionEvaluation
			}
			if value == nil || (feedbackConclusion(value.Conclusion) != "无法判断" && feedbackConclusion(value.Conclusion) != "有效建议") {
				return "", nil, ErrFeedbackInvalidAction
			}
			if feedbackConclusion(value.Conclusion) == "无法判断" && (value.Reply == nil || !feedbackDescriptionPresent(*value.Reply)) {
				return "", nil, feedbackFieldError("suggestionEvaluation.reply", "请填写 PD 反馈")
			}
			if request.Fields.SuggestionEvaluation != nil {
				if feedbackConclusion(value.Conclusion) == "无法判断" && (value.SuggestionType != nil || value.Priority != nil || value.Complexity != nil) {
					return "", nil, ErrFeedbackActionRequest
				}
				if _, e := mergeFeedbackModule(row, "suggestionEvaluation", value); e != nil {
					return "", nil, e
				}
			}
		} else if row.FeedbackType != "issue" || row.Stage != "processing" || (row.CurrentStep != "issue_evaluation" && row.CurrentStep != "issue_processing") {
			return "", nil, ErrFeedbackInvalidAction
		}
		if !feedbackRequired(request.Fields.SuspendReason) {
			return "", nil, feedbackFieldError("suspendReason", "请填写挂起原因")
		}
		if !feedbackRequired(request.Fields.NextFollowUpAt) {
			return "", nil, feedbackFieldError("nextFollowUpAt", "请选择下次跟进时间")
		}
		if _, e := time.Parse(time.RFC3339, *request.Fields.NextFollowUpAt); e != nil {
			return "", nil, feedbackFieldError("nextFollowUpAt", "请选择有效的下次跟进时间")
		}
		if row.FeedbackType == "issue" {
			if request.Fields.IssueEvaluation != nil {
				if _, e := mergeFeedbackModule(row, "issueEvaluation", request.Fields.IssueEvaluation); e != nil {
					return "", nil, e
				}
			}
		}
		if _, e := mergeFeedbackModule(row, "suspension", &types.FeedbackSuspension{NextFollowUpAt: *request.Fields.NextFollowUpAt, HandlerIDs: []string{}}); e != nil {
			return "", nil, e
		}
		row.IsSuspended = true
		row.SuspendReason = request.Fields.SuspendReason
	default:
		return "", nil, ErrFeedbackActionRequest
	}
	if err != nil {
		return "", nil, err
	}
	if nextStage != row.Stage || nextStep != row.CurrentStep {
		row.NodeAttempt++
	}
	if nextStage == "processing" && row.Stage != "processing" {
		row.ProcessingGeneration++
		row.ProcessingSubmitted = false
	}
	row.Stage, row.CurrentStep = nextStage, nextStep
	if request.Action == "close" {
		now := time.Now().UTC()
		row.ClosedAt = &now
	}
	*target = *row
	return module, data, nil
}

func executeFeedbackWorkflow(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord, request FeedbackActionRequest) (feedbackMutationResult, error) {
	before := *row
	oldStage, oldStep, oldSuspended, oldAttempt := row.Stage, row.CurrentStep, row.IsSuspended, row.NodeAttempt
	module, data, err := applyFeedbackWorkflow(row, request)
	result := feedbackMutationResult{Ticket: row}
	if err != nil {
		return result, err
	}
	if request.Action == "submit_processing" || request.Action == "submit_issue_evaluation" {
		if err := tx.validateFeedbackSubmissionLinks(row); err != nil {
			return result, err
		}
		if err := tx.reconcileFeedbackAssessmentLinks(&before, row, false); err != nil {
			return result, err
		}
	}
	if (request.Action == "submit_processing" || request.Action == "submit_issue_evaluation") && feedbackAssessmentNeedsLinks(row) {
		targets, err := repo.NewFeedbackProgressionRepository(tx.svcCtx.DefaultDB).Dependencies(tx.ctx, row, true)
		if err != nil {
			return result, err
		}
		complete, err := feedbackDependenciesComplete(row, targets)
		if err != nil {
			return result, feedbackSubmissionDependencyError(err)
		}
		row.ProcessingSubmitted = true
		if !complete {
			row.Stage, row.CurrentStep, row.NodeAttempt = oldStage, oldStep, oldAttempt
			result.Changes = []ActivityFieldChange{{Field: "nodeData", Label: "处理信息", OldValue: before.NodeData, NewValue: row.NodeData}}
			return result, nil
		}
	}
	result.Changes = []ActivityFieldChange{{Field: "stage", Label: "状态", OldValue: oldStage, NewValue: row.Stage}, {Field: "currentStep", Label: "当前步骤", OldValue: oldStep, NewValue: row.CurrentStep}, {Field: "isSuspended", Label: "挂起状态", OldValue: oldSuspended, NewValue: row.IsSuspended}}
	if request.Action == "suspend" {
		people, err := tx.svcCtx.FeedbackRepo.Participants(tx.ctx, row.ID)
		if err != nil {
			return result, err
		}
		ids := []string{}
		for _, p := range people {
			if strings.EqualFold(p.RoleCode, feedbackNodeRole(row)) {
				ids = append(ids, p.UserID)
			}
		}
		if _, err := mergeFeedbackModule(row, "suspension", &types.FeedbackSuspension{NextFollowUpAt: *request.Fields.NextFollowUpAt, HandlerIDs: ids}); err != nil {
			return result, err
		}
	}
	if module == "" {
		return result, nil
	}
	return recordFeedbackSubmission(tx, &before, row, request.Action, module, data, result)
}

func recordFeedbackSubmission(tx *LifecycleAPILogic, before, row *repo.FeedbackTicketRecord, action, module string, data json.RawMessage, result feedbackMutationResult) (feedbackMutationResult, error) {
	attachments, err := tx.svcCtx.FeedbackRepo.Attachments(tx.ctx, row.ID)
	if err != nil {
		return result, err
	}
	ids := []string{}
	for _, a := range attachments {
		if a.ModuleKey == module {
			ids = append(ids, a.ID)
		}
	}
	snapshot, err := tx.feedbackSubmissionSnapshot(before, data, ids)
	if err != nil {
		return result, err
	}
	actor, _ := GetUserIDFromCtx(tx.ctx)
	submission := &repo.FeedbackSubmissionRecord{FeedbackID: row.ID, ModuleKey: module, Action: action, SubmittedBy: actor, CycleNo: row.CycleNo, NodeAttempt: before.NodeAttempt, SubmittedVersion: row.Version + 1, OperationID: activityOperationID(tx.ctx), Snapshot: repo.JSONBytes(snapshot)}
	if err := tx.svcCtx.FeedbackRepo.CreateSubmission(tx.ctx, submission); err != nil {
		return result, err
	}
	var validity map[string]types.FeedbackResultValidity
	if err := decodeFeedbackStored(row.NodeResultValidity, &validity); err != nil {
		return result, err
	}
	if validity == nil {
		validity = map[string]types.FeedbackResultValidity{}
	}
	valid := action != "return_processing" && action != "return_confirmation"
	validity[module] = types.FeedbackResultValidity{SubmissionID: submission.ID, SubmittedVersion: submission.SubmittedVersion, CycleNo: submission.CycleNo, NodeAttempt: submission.NodeAttempt, Valid: valid}
	encoded, err := json.Marshal(validity)
	if err != nil {
		return result, err
	}
	row.NodeResultValidity = repo.JSONBytes(encoded)
	result.SubmissionID = submission.ID
	return result, nil
}
