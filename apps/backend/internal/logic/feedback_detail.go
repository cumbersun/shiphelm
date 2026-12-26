package logic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/gorm"
)

// Read the ticket, result pointers and dependencies from one PostgreSQL
// snapshot. A concurrent return must not mix a new node with old validity.
func GetFeedbackDetail(ctx context.Context, svcCtx *svc.ServiceContext, id string) (any, error) {
	if _, err := feedbackAuthorizedSpaceIDs(ctx, svcCtx); err != nil {
		return nil, err
	}
	if svcCtx == nil {
		return nil, errors.New("feedback service unavailable")
	}
	if svcCtx.DefaultDB == nil {
		return buildFeedbackDetail(ctx, svcCtx, id)
	}
	db, err := svcCtx.DefaultDB.DB()
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	gdb := svcCtx.DefaultDB.Session(&gorm.Session{NewDB: true, Context: ctx})
	gdb.Statement.ConnPool = tx
	conn := sqladapter.ModelConn(gosql.NewSqlConnFromSession(gosql.NewSessionFromTx(tx)))
	origDefaultDB := svcCtx.DefaultDB
	origModelStores := svcCtx.ModelStores
	origFeedbackRepo := svcCtx.FeedbackRepo
	svcCtx.DefaultDB = gdb
	svcCtx.ModelStores = svc.NewModelStores(conn, gdb)
	svcCtx.FeedbackRepo = repo.NewFeedbackRepository(gdb)
	defer func() {
		svcCtx.DefaultDB = origDefaultDB
		svcCtx.ModelStores = origModelStores
		svcCtx.FeedbackRepo = origFeedbackRepo
	}()
	result, err := buildFeedbackDetail(ctx, svcCtx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func decodeFeedbackStored(data []byte, output any) error {
	if len(data) == 0 {
		data = []byte("{}")
	}
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return errors.New("feedback data must be an object")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("invalid feedback data tail")
	}
	return nil
}

func buildFeedbackDetail(ctx context.Context, service *svc.ServiceContext, id string) (any, error) {
	ticket, err := readAuthorizedFeedback(ctx, service, id)
	if err != nil {
		return nil, err
	}
	base := types.FeedbackDetailBase{
		IsTerminated: ticket.TerminatedAt != nil, TerminatedAt: ticket.TerminatedAt, HandlingMeasuredAt: time.Now().UTC(),
		FeedbackSource: ticket.FeedbackSource, CollaborationGroups: []types.FeedbackCollaborationGroup{},
		ID: ticket.ID, FeedbackNo: ticket.FeedbackNo, SpaceID: ticket.SpaceID, FeedbackType: ticket.FeedbackType,
		Title: ticket.Title, Description: ticket.Description, BusinessID: ticket.BusinessID,
		Stage: ticket.Stage, CurrentStep: ticket.CurrentStep, IsSuspended: ticket.IsSuspended, SuspendReason: ticket.SuspendReason,
		Resolution: ticket.Resolution, Version: ticket.Version, CycleNo: ticket.CycleNo, NodeAttempt: ticket.NodeAttempt,
		CreatedBy: ticket.CreatedBy, UpdatedBy: ticket.UpdatedBy, CreatedAt: ticket.CreatedAt, UpdatedAt: ticket.UpdatedAt, ClosedAt: ticket.ClosedAt,
		Participants: []types.FeedbackParticipant{}, CurrentAssignees: []types.FeedbackParticipant{}, Links: []types.FeedbackLink{}, Attachments: []types.FeedbackAttachment{},
		AllowedActions: []types.FeedbackAllowedAction{}, FieldRules: map[string]types.FeedbackFieldRule{}, BlockedReasons: []types.FeedbackBlockedReason{},
	}
	base.HandlingDurationMS, base.HandlingRunning = feedbackHandlingDuration(ticket, base.HandlingMeasuredAt)
	lifecycleAuthErr := authorizeFeedbackLifecycleAction(ctx, service, ticket)
	if lifecycleAuthErr != nil && !errors.Is(lifecycleAuthErr, ErrFeedbackActionDenied) {
		return nil, lifecycleAuthErr
	}
	canManageLifecycle := lifecycleAuthErr == nil
	base.Permissions.Delete = canManageLifecycle
	if service.DefaultDB != nil {
		groups, err := (repo.FeedbackChatBindingRepository{DB: service.DefaultDB}).List(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			base.CollaborationGroups = append(base.CollaborationGroups, types.FeedbackCollaborationGroup{ChatID: group.ChatID, Name: group.ChatName, ChatURL: larkChatApplink(group.ChatID)})
		}
	}
	if err := decodeFeedbackStored(ticket.UserInfo, &base.UserInfo); err != nil {
		return nil, err
	}
	base.Attributes = types.FeedbackAttributes{CollaborationBusinessIDs: []string{}, ClientTypes: []string{}, TagIDs: []string{}}
	if err := decodeFeedbackStored(ticket.Attributes, &base.Attributes); err != nil {
		return nil, err
	}
	var suspension struct {
		Suspension *types.FeedbackSuspension `json:"suspension"`
	}
	if err := json.Unmarshal(ticket.NodeData, &suspension); err != nil {
		return nil, err
	}
	base.Suspension = suspension.Suspension
	module, err := feedbackCurrentModule(ticket)
	if err != nil {
		return nil, err
	}
	validity := map[string]types.FeedbackResultValidity{}
	if err := decodeFeedbackStored(ticket.NodeResultValidity, &validity); err != nil {
		return nil, err
	}
	allowedModules := []string{"suggestionEvaluation", "confirmation", "review"}
	if ticket.FeedbackType == "issue" {
		allowedModules = []string{"issueEvaluation", "issueProcessing", "confirmation", "review"}
	}
	ids := []string{}
	for key, pointer := range validity {
		allowed := false
		for _, candidate := range allowedModules {
			if candidate == key {
				allowed = true
			}
		}
		if !allowed || pointer.SubmissionID == "" {
			return nil, errors.New("invalid feedback result pointer")
		}
		ids = append(ids, pointer.SubmissionID)
	}
	rows, err := service.FeedbackRepo.SubmissionsByIDs(ctx, id, ids)
	if err != nil {
		return nil, err
	}
	results := map[string]repo.FeedbackSubmissionRecord{}
	for _, row := range rows {
		pointer, ok := validity[row.ModuleKey]
		if !ok || row.FeedbackID != id || pointer.SubmissionID != row.ID || pointer.SubmittedVersion != row.SubmittedVersion || pointer.CycleNo != row.CycleNo || pointer.NodeAttempt != row.NodeAttempt {
			return nil, errors.New("invalid feedback result reference")
		}
		results[row.ModuleKey] = row
	}
	if len(results) != len(validity) {
		return nil, errors.New("feedback result missing")
	}
	if err := fillFeedbackDetailRelations(ctx, service, ticket, &base); err != nil {
		return nil, err
	}
	for _, permission := range []struct {
		authorize func(context.Context, *svc.ServiceContext, *repo.FeedbackTicketRecord) error
		target    *bool
	}{
		{authorizeFeedbackWrite, &base.Permissions.EditBasics},
		{authorizeFeedbackParticipantEdit, &base.Permissions.ManageParticipants},
	} {
		if err := permission.authorize(ctx, service, ticket); err == nil {
			*permission.target = true
		} else if !errors.Is(err, ErrFeedbackActionDenied) {
			return nil, err
		}
	}
	for _, name := range allowedModules {
		if name != module {
			if _, exists := results[name]; !exists {
				continue
			}
		}
		for _, path := range feedbackModuleFields(ticket.FeedbackType, name) {
			base.FieldRules[name+"."+path] = types.FeedbackFieldRule{Visible: true, ReadOnly: true}
		}
	}
	for _, action := range feedbackWorkflowActionCodes(ticket) {
		if err := authorizeFeedbackNodeAction(ctx, service, ticket, action); err != nil {
			if !errors.Is(err, ErrFeedbackActionDenied) {
				return nil, err
			}
			continue
		}
		required, err := feedbackActionRequiredFields(ticket, action)
		if err != nil {
			return nil, err
		}
		base.AllowedActions = append(base.AllowedActions, types.FeedbackAllowedAction{Code: action, RequiredFields: required, AllowedFieldValues: feedbackActionAllowedFieldValues(ticket, action)})
		if action == "submit_processing" || action == "submit_issue_evaluation" || action == "confirm_pass" || action == "close" {
			for _, path := range feedbackModuleFields(ticket.FeedbackType, module) {
				if path == "passed" {
					continue
				}
				base.FieldRules[module+"."+path] = types.FeedbackFieldRule{Visible: true, ReadOnly: false}
			}
			for _, field := range required {
				rule := base.FieldRules[field]
				rule.Required = true
				base.FieldRules[field] = rule
			}
		}
	}
	if canManageLifecycle {
		for _, action := range feedbackLifecycleCodes(ticket) {
			base.AllowedActions = append(base.AllowedActions, types.FeedbackAllowedAction{Code: action, RequiredFields: []string{}})
		}
	}
	if ticket.FeedbackType == "suggestion" && module == "suggestionEvaluation" {
		var drafts types.FeedbackSuggestionNodeData
		if err := decodeFeedbackStored(ticket.NodeData, &drafts); err != nil {
			return nil, err
		}
		if drafts.SuggestionEvaluation != nil {
			conclusion := feedbackConclusion(drafts.SuggestionEvaluation.Conclusion)
			if conclusion == "无效建议" || conclusion == "无法判断" {
				for _, field := range []string{"suggestionType", "priority", "complexity"} {
					base.FieldRules[module+"."+field] = types.FeedbackFieldRule{Visible: false, ReadOnly: true}
				}
			}
		}
	}
	if ticket.FeedbackType == "issue" && module == "issueEvaluation" {
		var drafts types.FeedbackIssueNodeData
		if err := decodeFeedbackStored(ticket.NodeData, &drafts); err != nil {
			return nil, err
		}
		if drafts.IssueEvaluation == nil || feedbackConclusion(drafts.IssueEvaluation.EngineeringConclusion) != "确认 Bug" {
			base.FieldRules[module+".issueType"] = types.FeedbackFieldRule{Visible: false, ReadOnly: true}
		}
	}
	if len(base.AllowedActions) == 0 && ticket.Stage != "closed" {
		base.BlockedReasons = append(base.BlockedReasons, types.FeedbackBlockedReason{Code: "node_permission_required", Message: "当前用户无此节点操作权限"})
	}
	if ticket.Stage == "processing" && ticket.ProcessingSubmitted && feedbackAssessmentNeedsLinks(ticket) && service.DefaultDB != nil {
		var job repo.FeedbackProgressionJob
		err := service.DefaultDB.WithContext(ctx).Where("feedback_id = ? AND processing_generation = ?", ticket.ID, ticket.ProcessingGeneration).Take(&job).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if err == nil {
			base.Progression = &types.FeedbackProgressionState{Status: job.Status, ProcessingGeneration: job.ProcessingGeneration, RetryCount: job.RetryCount, LastError: feedbackProgressionPublicError(job), RequestID: job.RequestID}
		}
	}

	var result any
	if ticket.FeedbackType == "suggestion" {
		var drafts types.FeedbackSuggestionNodeData
		if err := decodeFeedbackStored(ticket.NodeData, &drafts); err != nil {
			return nil, err
		}
		detail := &types.FeedbackSuggestionDetail{FeedbackDetailBase: base, NodeResultValidity: validity}
		switch module {
		case "suggestionEvaluation":
			detail.NodeData.SuggestionEvaluation = drafts.SuggestionEvaluation
		case "confirmation":
			detail.NodeData.Confirmation = drafts.Confirmation
		case "review":
			detail.NodeData.Review = drafts.Review
		}
		if err := feedbackNodeResult(results, "suggestionEvaluation", &detail.NodeResults.SuggestionEvaluation); err != nil {
			return nil, err
		}
		if err := feedbackNodeResult(results, "confirmation", &detail.NodeResults.Confirmation); err != nil {
			return nil, err
		}
		if err := feedbackNodeResult(results, "review", &detail.NodeResults.Review); err != nil {
			return nil, err
		}
		result = detail
	} else {
		var drafts types.FeedbackIssueNodeData
		if err := decodeFeedbackStored(ticket.NodeData, &drafts); err != nil {
			return nil, err
		}
		detail := &types.FeedbackIssueDetail{FeedbackDetailBase: base, NodeResultValidity: validity}
		switch module {
		case "issueEvaluation":
			detail.NodeData.IssueEvaluation = drafts.IssueEvaluation
		case "issueProcessing":
			detail.NodeData.IssueProcessing = drafts.IssueProcessing
		case "confirmation":
			detail.NodeData.Confirmation = drafts.Confirmation
		case "review":
			detail.NodeData.Review = drafts.Review
		}
		if err := feedbackNodeResult(results, "issueEvaluation", &detail.NodeResults.IssueEvaluation); err != nil {
			return nil, err
		}
		if err := feedbackNodeResult(results, "issueProcessing", &detail.NodeResults.IssueProcessing); err != nil {
			return nil, err
		}
		if err := feedbackNodeResult(results, "confirmation", &detail.NodeResults.Confirmation); err != nil {
			return nil, err
		}
		if err := feedbackNodeResult(results, "review", &detail.NodeResults.Review); err != nil {
			return nil, err
		}
		result = detail
	}
	return result, nil
}

func feedbackCurrentModule(ticket *repo.FeedbackTicketRecord) (string, error) {
	if ticket.FeedbackType != "suggestion" && ticket.FeedbackType != "issue" {
		return "", errors.New("invalid feedback type")
	}
	switch ticket.Stage + "/" + ticket.CurrentStep {
	case "pending_acceptance/acceptance", "closed/closed":
		return "", nil
	case "processing/suggestion_evaluation":
		if ticket.FeedbackType == "suggestion" {
			return "suggestionEvaluation", nil
		}
	case "processing/issue_evaluation":
		if ticket.FeedbackType == "issue" {
			return "issueEvaluation", nil
		}
	case "processing/issue_processing":
		if ticket.FeedbackType == "issue" {
			return "issueEvaluation", nil
		}
	case "pending_confirmation/ts_confirmation":
		return "confirmation", nil
	case "pending_review/ts_review":
		return "review", nil
	}
	return "", errors.New("invalid feedback node")
}

func feedbackNodeResult[T any](rows map[string]repo.FeedbackSubmissionRecord, module string, output **types.FeedbackNodeResult[T]) error {
	row, ok := rows[module]
	if !ok {
		return nil
	}
	var snapshot types.FeedbackSnapshot[*T]
	if err := decodeFeedbackStored(row.Snapshot, &snapshot); err != nil {
		return err
	}
	if snapshot.Data == nil {
		return errors.New("feedback result data missing")
	}
	if snapshot.AttachmentIDs == nil {
		snapshot.AttachmentIDs = []string{}
	}
	*output = &types.FeedbackNodeResult[T]{SubmissionID: row.ID, SubmittedBy: row.SubmittedBy, SubmittedAt: row.SubmittedAt, Data: *snapshot.Data, AttachmentIDs: snapshot.AttachmentIDs}
	return nil
}

func fillFeedbackDetailRelations(ctx context.Context, service *svc.ServiceContext, ticket *repo.FeedbackTicketRecord, base *types.FeedbackDetailBase) error {
	participants, err := service.FeedbackRepo.Participants(ctx, ticket.ID)
	if err != nil {
		return err
	}
	role := feedbackNodeRole(ticket)
	var creator *types.FeedbackParticipant
	for _, row := range participants {
		if row.FeedbackID != ticket.ID || row.DeletedAt != nil {
			return errors.New("invalid feedback participant")
		}
		participant := types.FeedbackParticipant{ID: row.ID, RoleCode: row.RoleCode, UserID: row.UserID}
		if row.Name != nil {
			participant.Name = *row.Name
		}
		if row.AvatarURL != nil {
			participant.AvatarURL = *row.AvatarURL
		}
		base.Participants = append(base.Participants, participant)
		if row.UserID == ticket.CreatedBy {
			copy := participant
			creator = &copy
		}
		if role != "" && strings.EqualFold(row.RoleCode, role) {
			base.CurrentAssignees = append(base.CurrentAssignees, participant)
		}
	}
	if ticket.CurrentStep == "acceptance" && ticket.CreatedBy != "" {
		if creator == nil {
			creator = &types.FeedbackParticipant{UserID: ticket.CreatedBy, Name: ticket.CreatedBy}
		}
		base.CurrentAssignees = []types.FeedbackParticipant{*creator}
	}
	links, err := service.FeedbackRepo.Links(ctx, ticket.ID)
	if err != nil {
		return err
	}
	l := NewLifecycleAPILogic(ctx, service)
	for _, row := range links {
		if row.FeedbackID != ticket.ID || row.DeletedAt != nil {
			return errors.New("invalid feedback link")
		}
		link := types.FeedbackLink{ID: row.ID, Source: row.Source}
		if row.RequirementID != nil && row.BugID == nil && ticket.FeedbackType == "suggestion" {
			link.TargetType, link.TargetID = "requirement", *row.RequirementID
			err = l.EnsureRequirementReadable(link.TargetID)
			if err == nil {
				target, readErr := service.RequirementsModel.FindOne(ctx, link.TargetID)
				if readErr != nil {
					return readErr
				}
				link.CanOpen, link.Number, link.Title, link.Status = true, target.RequirementNo, target.Title, target.Status
			}
		} else if row.BugID != nil && row.RequirementID == nil && ticket.FeedbackType == "issue" {
			link.TargetType, link.TargetID = "bug", *row.BugID
			err = l.EnsureBugReadable(link.TargetID)
			if err == nil {
				target, readErr := service.BugsModel.FindOne(ctx, link.TargetID)
				if readErr != nil {
					return readErr
				}
				link.CanOpen, link.Number, link.Title, link.Status = true, target.BugNo, target.Title, target.Status
			}
		} else {
			return errors.New("invalid feedback link type")
		}
		if err != nil && !errors.Is(err, ErrAgentRequirementPermissionDenied) && !errors.Is(err, ErrAgentBugPermissionDenied) && !errors.Is(err, model.ErrNotFound) && err.Error() != "requirement not found" && err.Error() != "bug not found" {
			return err
		}
		base.Links = append(base.Links, link)
	}
	attachments, err := service.FeedbackRepo.Attachments(ctx, ticket.ID)
	if err != nil {
		return err
	}
	for _, row := range attachments {
		base.Attachments = append(base.Attachments, types.FeedbackAttachment{ID: row.ID, StorageObjectID: row.StorageObjectID, ModuleKey: row.ModuleKey, FileName: row.FileName, SizeBytes: row.SizeBytes, ContentType: row.ContentType, CreatedAt: row.CreatedAt})
	}
	return nil
}

func feedbackModuleFields(kind, module string) []string {
	switch module {
	case "suggestionEvaluation":
		return []string{"conclusion", "suggestionType", "priority", "complexity", "reply"}
	case "issueEvaluation":
		return []string{"engineeringConclusion", "issueType", "comment"}
	case "issueProcessing":
		return []string{"hasFinancialLoss", "financialLossAmount", "needsRetrospective", "retrospectiveUrl", "rootCause"}
	case "confirmation":
		return []string{"passed", "completed", "comment"}
	case "review":
		if kind == "suggestion" {
			return []string{"timeliness", "accuracy", "resolutionRate", "timelinessDescription", "accuracyDescription", "resolutionRateDescription"}
		}
		return []string{"timeliness.result", "timeliness.problemDescription", "analysis.result", "analysis.problemDescription", "accuracy.result", "accuracy.problemDescription", "reasonableness.result", "reasonableness.problemDescription", "productSuggestion"}
	}
	return nil
}
