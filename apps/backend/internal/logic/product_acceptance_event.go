package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/gorm"
)

func acceptanceResultLabel(result *productacceptance.Result) string {
	if result == nil {
		return "未选择"
	}
	switch *result {
	case productacceptance.Passed:
		return "通过"
	case productacceptance.ConditionalPassed:
		return "条件通过"
	case productacceptance.NotRequired:
		return "不需要复验"
	case productacceptance.Failed:
		return "不通过"
	}
	return "未选择"
}
func buildProductAcceptanceEvent(event productacceptance.Event, missionNo, title string) (CreateActivityEventCommand, error) {
	label := formatMissionNo(missionNo)
	actor := ActivityEventActorInput{Type: activityActorUser, UserID: event.ActorID}
	verb := ""
	switch event.Type {
	case "product_acceptance.task_created":
		verb = "创建了产品验收复核任务 " + title + " · " + label
		if event.ReviewerName != "" {
			verb += "（经办人 " + event.ReviewerName + "）"
		}
		actor = ActivityEventActorInput{Type: activityActorSystem, SystemKey: "codrive_system"}
	case "product_acceptance.result_confirmed":
		verb = "确认验收结果为「" + acceptanceResultLabel(event.NewResult) + "」（任务 " + label + "）"
	case "product_acceptance.result_changed":
		verb = "将验收结果从「" + acceptanceResultLabel(event.OldResult) + "」变更为「" + acceptanceResultLabel(event.NewResult) + "」（任务 " + label + "）"
	case "product_acceptance.task_completed":
		verb = "产品验收复核任务 " + label + " 已完成"
		actor = ActivityEventActorInput{Type: activityActorSystem, SystemKey: "codrive_system"}
	default:
		return CreateActivityEventCommand{}, fmt.Errorf("unsupported requirement acceptance event %q", event.Type)
	}
	oldResult, newResult := "", ""
	if event.OldResult != nil {
		oldResult = string(*event.OldResult)
	}
	if event.NewResult != nil {
		newResult = string(*event.NewResult)
	}
	return CreateActivityEventCommand{ObjectType: "requirement", ObjectID: event.RequirementID, EventType: event.Type, ActionType: "update", Actor: actor, OccurredAt: event.OccurredAt, Source: "system", DedupeKey: event.ID, OperationID: event.ID, Detail: &ActivityEventDetailInput{Sentence: &ActivityEventSentence{Template: ActivitySentenceAction, Verb: verb}, DetailTarget: map[string]any{"targetType": "relation", "objectType": "mission", "objectId": event.MissionID, "missionId": event.MissionID, "missionNo": label, "title": title, "oldResult": oldResult, "newResult": newResult, "reviewerId": event.ReviewerID, "reviewerName": event.ReviewerName}}}, nil
}

// Write the Activity intent on the exact transaction supplied by the domain
// store. Missing outbox configuration is an error, never a silent audit loss.
func (s *MissionService) acceptanceEventWriter(tx *gorm.DB, event productacceptance.Event) error {
	if s.svcCtx == nil || s.svcCtx.ActivityOutboxRepo == nil {
		return fmt.Errorf("acceptance activity outbox not configured")
	}
	var mission struct {
		MissionNo string
		Title     string
	}
	if err := tx.WithContext(s.ctx).Table("missions m").Select("m.mission_no,m.title").Joins("JOIN mission_acceptance_records ar ON ar.mission_id=m.id").Where("m.id=?", event.MissionID).Take(&mission).Error; err != nil {
		return err
	}
	// Mission writes already hold the task row lock. Reuse durable receipts for
	// dynamic ordering, without adding a task version or another stored counter.
	var sequence int64
	if err := tx.WithContext(s.ctx).Table("product_acceptance_action_receipts").Where("scope_id=? AND receipt_scope IN ('mission','result_history')", event.MissionID).Count(&sequence).Error; err != nil {
		return err
	}
	sequence++
	if event.Type == "product_acceptance.task_created" && event.ReviewerID != "" {
		var person struct{ Username string }
		if err := tx.WithContext(s.ctx).Table("users").Select("username").Where("id=? AND deleted_at IS NULL", event.ReviewerID).Take(&person).Error; err != nil {
			return err
		}
		event.ReviewerName = person.Username
	}
	commands, err := buildAcceptanceActivityCommands(s.ctx, s.svcCtx, event, mission.MissionNo, mission.Title)
	if err != nil {
		return err
	}
	for _, command := range commands {
		command.SourceSequence = sequence
		body, err := json.Marshal(command)
		if err != nil {
			return err
		}
		if _, err := s.svcCtx.ActivityOutboxRepo.CreateInTx(s.ctx, tx, repo.CreateActivityOutboxInput{OperationID: event.ID, EventPayload: body}); err != nil {
			return err
		}
	}
	return nil
}

// Viewer filtering intentionally reconstructs sentences. Keep enough frozen
// result facts on the relation target to reproduce the four public events.
func productAcceptanceSentence(eventType string, detail *ActivityEventDetailInput) *ActivityEventSentence {
	if detail == nil {
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "更新了产品验收复核任务"}
	}
	target := detail.DetailTarget
	oldResult := productacceptance.Result(activityDetailTargetString(target, "oldResult"))
	newResult := productacceptance.Result(activityDetailTargetString(target, "newResult"))
	event := productacceptance.Event{Type: eventType, OldResult: &oldResult, NewResult: &newResult, ReviewerID: activityDetailTargetString(target, "reviewerId"), ReviewerName: activityDetailTargetString(target, "reviewerName")}
	command, err := buildProductAcceptanceEvent(event, activityDetailTargetString(target, "missionNo"), activityDetailTargetString(target, "title"))
	if err != nil {
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "更新了产品验收复核任务"}
	}
	return command.Detail.Sentence
}

// Both subjects share the business transaction and operation identity; their
// dedupe keys remain distinct. Mission-only mutations never call the source
// event builder, which accepts exactly the four published requirement events.
func buildAcceptanceActivityCommands(ctx context.Context, s *svc.ServiceContext, event productacceptance.Event, missionNo, title string) ([]CreateActivityEventCommand, error) {
	if event.Type == "product_acceptance.mission_changed" && event.MissionChange == nil {
		return nil, fmt.Errorf("mission mutation context required")
	}
	if event.MissionChange != nil && (event.MissionChange.Before == nil || event.MissionChange.After == nil || event.MissionChange.Before.ID != event.MissionID || event.MissionChange.After.ID != event.MissionID) {
		return nil, fmt.Errorf("invalid mission mutation context")
	}
	commands := []CreateActivityEventCommand{}
	var source CreateActivityEventCommand
	if event.Type != "product_acceptance.mission_changed" {
		var err error
		source, err = buildProductAcceptanceEvent(event, missionNo, title)
		if err != nil {
			return nil, err
		}
		commands = append(commands, source)
	}
	if event.MissionChange != nil {
		change := event.MissionChange
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, event.ID)
		if event.ActorID != "" {
			ctx = context.WithValue(ctx, ctxkey.UserIDKey, event.ActorID)
		}
		taskEvents := buildMissionPatchActivityEvents(ctx, s, change.Before, change.After, "", "", change.BeforeReviewerID, change.AfterReviewerID)
		for i := range taskEvents {
			taskEvents[i].Reason = change.Reason
			taskEvents[i].OccurredAt = event.OccurredAt
		}
		commands = append(commands, taskEvents...)
	} else if event.Type != "product_acceptance.mission_changed" {
		task := source
		task.ObjectType = "mission"
		task.ObjectID = event.MissionID
		task.DedupeKey = source.DedupeKey + ":mission"
		commands = append(commands, task)
	}
	return commands, nil
}
