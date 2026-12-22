package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
)

// Other Activity objects retain their existing permission behavior. Feedback
// always uses its current ticket read scope, including indirect item IDs.
func (l *ActivityLogic) authorizeFeedbackActivityObject(objectType, objectID string) error {
	if strings.TrimSpace(objectType) != string(types.ActivityObjectTypeFeedback) {
		return nil
	}
	_, err := readAuthorizedFeedback(l.ctx, l.svcCtx, objectID)
	if errors.Is(err, ErrFeedbackReadDenied) {
		return ErrActivityForbidden
	}
	return err
}

func (l *ActivityLogic) feedbackActivityReadOnly(objectType, objectID string) (bool, error) {
	if strings.TrimSpace(objectType) != string(types.ActivityObjectTypeFeedback) {
		return false, nil
	}
	row, err := readAuthorizedFeedback(l.ctx, l.svcCtx, objectID)
	if errors.Is(err, ErrFeedbackReadDenied) {
		return false, ErrActivityForbidden
	}
	if err != nil {
		return false, err
	}
	return row.Stage == "closed" || row.TerminatedAt != nil, nil
}

func (l *ActivityLogic) authorizeFeedbackActivityMutation(objectType, objectID string) error {
	readOnly, err := l.feedbackActivityReadOnly(objectType, objectID)
	if err != nil {
		return err
	}
	if readOnly {
		return ErrActivityForbidden
	}
	return nil
}

func enrichFeedbackActivityChange(ctx context.Context, users activityUserFinder, change ActivityFieldChange) ActivityFieldChange {
	var options []enums.EnumOption
	switch change.Field {
	case "description":
		snapshot := func(raw any) *ActivityDisplaySnapshot {
			text := feedbackActivityValueText(raw)
			if text == "" {
				text = "未填写"
			}
			return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: text}
		}
		change.OldDisplay, change.NewDisplay = snapshot(change.OldValue), snapshot(change.NewValue)
		return change
	case "attributes", "userInfo", "nodeData":
		return feedbackActivityJSONChangeDisplays(change)
	case "participants":
		return feedbackParticipantChangeDisplays(ctx, users, change)
	case "isSuspended":
		snapshot := func(raw any, current *ActivityDisplaySnapshot) *ActivityDisplaySnapshot {
			value, ok := raw.(bool)
			if !ok {
				return current
			}
			display := "未挂起"
			if value {
				display = "已挂起"
			}
			return activityStatusSnapshot(raw, display)
		}
		change.OldDisplay, change.NewDisplay = snapshot(change.OldValue, change.OldDisplay), snapshot(change.NewValue, change.NewDisplay)
		return change
	case "stage":
		options = enums.FeedbackStageOptions
	case "list_state":
		options = enums.FeedbackListStateOptions
	case "currentStep":
		options = []enums.EnumOption{
			{Value: "acceptance", DisplayName: "待受理"},
			{Value: "suggestion_evaluation", DisplayName: "建议评估"},
			{Value: "issue_evaluation", DisplayName: "QC 评估"},
			{Value: "issue_processing", DisplayName: "问题处理"},
			{Value: "ts_confirmation", DisplayName: "确认"},
			{Value: "ts_review", DisplayName: "审核"},
			{Value: "closed", DisplayName: "已关闭"},
		}
	default:
		return change
	}
	change.OldDisplay = activityStatusSnapshot(change.OldValue, activityEnumDisplayName(options, activityDisplayValue(change.OldValue)))
	change.NewDisplay = activityStatusSnapshot(change.NewValue, activityEnumDisplayName(options, activityDisplayValue(change.NewValue)))
	return change
}

func feedbackActivityParticipants(raw any) ([]FeedbackParticipantInput, bool) {
	encoded, err := bson.MarshalExtJSON(bson.M{"participants": raw}, false, false)
	if err != nil {
		return nil, false
	}
	var value struct {
		Participants []FeedbackParticipantInput `json:"participants"`
	}
	if json.Unmarshal(encoded, &value) != nil {
		return nil, false
	}
	return value.Participants, true
}

// Only changed roles belong in the display diff. Keep the complete raw audit
// arrays, and retain frozen names when hydrating legacy Mongo events.
func feedbackParticipantChangeDisplays(ctx context.Context, users activityUserFinder, change ActivityFieldChange) ActivityFieldChange {
	before, oldOK := feedbackActivityParticipants(change.OldValue)
	after, newOK := feedbackActivityParticipants(change.NewValue)
	if !oldOK || !newOK {
		return change
	}
	changed := feedbackChangedParticipantRoles(before, after)
	snapshot := func(people []FeedbackParticipantInput, current *ActivityDisplaySnapshot) *ActivityDisplaySnapshot {
		selected := make([]FeedbackParticipantInput, 0)
		for _, person := range people {
			if changed[person.RoleCode] {
				selected = append(selected, person)
			}
		}
		if current != nil {
			copy := *current
			parts := []string{}
			for _, part := range strings.Split(current.Display, "、") {
				role, _, ok := strings.Cut(part, "：")
				if ok && changed[role] {
					parts = append(parts, part)
				}
			}
			copy.Display = strings.Join(parts, "、")
			current = &copy
		}
		return feedbackParticipantDisplaySnapshot(ctx, users, selected, current)
	}
	change.OldDisplay, change.NewDisplay = snapshot(before, change.OldDisplay), snapshot(after, change.NewDisplay)
	return change
}

// Older events froze the participant array as Go map text. Resolve those
// snapshots on read as well as when writing new events, retaining raw audit data.
func feedbackParticipantDisplaySnapshot(ctx context.Context, users activityUserFinder, raw any, current *ActivityDisplaySnapshot) *ActivityDisplaySnapshot {
	// BSON documents decoded into any are primitive.D, whose ordinary JSON
	// encoding is a key/value array. Extended JSON restores the document shape.
	encoded, err := bson.MarshalExtJSON(bson.M{"participants": raw}, false, false)
	if err != nil {
		return current
	}
	var value struct {
		Participants []FeedbackParticipantInput `json:"participants"`
	}
	if err := json.Unmarshal(encoded, &value); err != nil {
		return current
	}
	people := value.Participants
	if len(people) == 0 {
		if people == nil {
			return nil
		}
		return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: "未设置"}
	}
	if current != nil && strings.TrimSpace(current.Display) != "" {
		unresolved := false
		for _, person := range people {
			if person.UserID != "" && strings.Contains(current.Display, person.UserID) {
				unresolved = true
				break
			}
		}
		if !unresolved {
			return current
		}
	}
	parts := make([]string, 0, len(people))
	names := make(map[string]string)
	for _, person := range people {
		id := strings.TrimSpace(person.UserID)
		if id == "" {
			continue
		}
		name, exists := names[id]
		if !exists {
			name = activityUserSnapshot(ctx, users, id, id).Display
			names[id] = name
		}
		parts = append(parts, strings.TrimSpace(person.RoleCode)+"："+name)
	}
	if len(parts) == 0 {
		return current
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: strings.Join(parts, "、")}
}
