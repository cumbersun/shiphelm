package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/iteration"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
)

const (
	ActivityDisplayTypeText      = "text"
	ActivityDisplayTypeStatus    = "status"
	ActivityDisplayTypePriority  = "priority"
	ActivityDisplayTypeUser      = "user"
	ActivityDisplayTypeDate      = "date"
	ActivityDisplayTypeDateRange = "date_range"
	ActivityDisplayTypeIteration = "iteration"
	ActivityDisplayTypeRelation  = "relation"
	ActivityDisplayTypeReason    = "reason"

	ActivitySentenceAction = "action"
	ActivitySentenceFromTo = "from_to"
	ActivitySentenceSet    = "set"
	ActivitySentenceClear  = "clear"
	ActivitySentenceRange  = "range"
	ActivitySentenceAppend = "append"
)

// ActivityDisplayUser is a frozen person chip for system-event rendering.
type ActivityDisplayUser struct {
	ID        string `json:"id,omitempty" bson:"id,omitempty"`
	Name      string `json:"name" bson:"name"`
	AvatarURL string `json:"avatarUrl,omitempty" bson:"avatar_url,omitempty"`
	UserKey   string `json:"userKey,omitempty" bson:"user_key,omitempty"`
}

// ActivityDisplayRelationTarget is supplied only after the target passes current read checks.
type ActivityDisplayRelationTarget struct {
	ObjectType string `json:"objectType" bson:"object_type"`
	ObjectID   string `json:"objectId" bson:"object_id"`
	SpaceID    string `json:"spaceId" bson:"space_id"`
}

// ActivityDisplaySnapshot is a permission-filtered, render-ready value token.
type ActivityDisplaySnapshot struct {
	Type           string                         `json:"type" bson:"type"`
	Raw            any                            `json:"raw,omitempty" bson:"raw,omitempty"`
	Display        string                         `json:"display" bson:"display"`
	ColorToken     string                         `json:"colorToken,omitempty" bson:"color_token,omitempty"`
	Icon           string                         `json:"icon,omitempty" bson:"icon,omitempty"`
	User           *ActivityDisplayUser           `json:"user,omitempty" bson:"user,omitempty"`
	Users          []ActivityDisplayUser          `json:"users,omitempty" bson:"users,omitempty"`
	StartAt        string                         `json:"startAt,omitempty" bson:"start_at,omitempty"`
	EndAt          string                         `json:"endAt,omitempty" bson:"end_at,omitempty"`
	RelationTarget *ActivityDisplayRelationTarget `json:"relationTarget,omitempty" bson:"relation_target,omitempty"`
}

// ActivityEventSentence describes how the frontend composes one system-event line.
type ActivityEventSentence struct {
	Template  string `json:"template" bson:"template"`
	Verb      string `json:"verb" bson:"verb"`
	Connector string `json:"connector,omitempty" bson:"connector,omitempty"`
}

var (
	activityDateOnlyPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	activityEmojiPrefix     = regexp.MustCompile(`^[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]\s*`)
)

func enrichActivityEventDetail(ctx context.Context, users activityUserFinder, objectType, eventType string, detail *ActivityEventDetailInput) *ActivityEventDetailInput {
	if detail == nil {
		detail = &ActivityEventDetailInput{}
	} else {
		cloned := *detail
		cloned.DetailTarget = cloneActivityDetailTarget(detail.DetailTarget)
		cloned.Changes = append([]ActivityFieldChange(nil), detail.Changes...)
		detail = &cloned
	}
	if (strings.Contains(eventType, "schedule_range_changed") || strings.Contains(eventType, "schedule_range_cleared")) && len(detail.Changes) >= 2 {
		detail.Changes = []ActivityFieldChange{collapseScheduleRangeChange(ctx, users, detail.Changes[0], detail.Changes[1])}
	} else {
		for i := range detail.Changes {
			if objectType == "project" {
				detail.Changes[i] = enrichProjectActivityChange(ctx, users, eventType, detail.Changes[i])
			}
			detail.Changes[i] = enrichActivityFieldChange(ctx, users, eventType, detail.Changes[i])
			if objectType == "feedback" {
				detail.Changes[i] = enrichFeedbackActivityChange(ctx, users, detail.Changes[i])
			}
			if objectType == "requirement" && (isRequirementStatusDisplay(eventType) || eventType == "requirement_node_completed" || eventType == "requirement_node_reopened") {
				change := &detail.Changes[i]
				if change.Field == "status" || change.Field == "statusText" || change.Field == "current_visible_node" {
					change.OldValue = normalizeActivityRequirementStatusValue(change.OldValue)
					change.NewValue = normalizeActivityRequirementStatusValue(change.NewValue)
					for _, target := range []**ActivityDisplaySnapshot{&change.OldDisplay, &change.NewDisplay} {
						if *target != nil {
							copy := **target
							copy.Display = normalizeActivityRequirementStatus(copy.Display)
							copy.Raw = normalizeActivityRequirementStatusValue(copy.Raw)
							*target = &copy
						}
					}
				}
			}
		}
	}
	if detail.Sentence == nil || shouldRebuildActivitySentence(eventType, detail.Sentence, detail) {
		detail.Sentence = buildActivitySentence(objectType, eventType, detail)
	}
	return detail
}

func isProjectActivityDisplayEvent(eventType string) bool {
	return eventType == "project_status_changed" || eventType == "project_member_added"
}

// Repair only unresolved project tokens; valid historical names remain frozen.
// This runs on both event creation and read-only hydration of legacy events.
func enrichProjectActivityChange(ctx context.Context, users activityUserFinder, eventType string, change ActivityFieldChange) ActivityFieldChange {
	if !isProjectActivityDisplayEvent(eventType) {
		return change
	}
	enrich := func(raw any, snapshot *ActivityDisplaySnapshot) *ActivityDisplaySnapshot {
		text, ok := raw.(string)
		text = strings.TrimSpace(text)
		if !ok || text == "" {
			return snapshot
		}
		if snapshot != nil && strings.TrimSpace(snapshot.Display) != "" && strings.TrimSpace(snapshot.Display) != text {
			return snapshot
		}
		if eventType == "project_status_changed" && change.Field == "status" {
			return activityProjectStatusSnapshot(raw, text)
		}
		if change.Field != "members" || eventType == "project_status_changed" {
			return snapshot
		}
		ids := normalizeActivityUserIDList(strings.Split(text, "、"))
		for _, id := range ids {
			if _, err := uuid.Parse(id); err != nil {
				return snapshot
			}
		}
		if len(ids) == 0 {
			return snapshot
		}
		resolved := snapshotActivityUserList(ctx, users, ids)
		resolved.Raw = raw
		return resolved
	}
	change.OldDisplay = enrich(change.OldValue, change.OldDisplay)
	change.NewDisplay = enrich(change.NewValue, change.NewDisplay)
	return change
}

func activityProjectStatusSnapshot(raw any, text string) *ActivityDisplaySnapshot {
	snapshot := activityStatusSnapshot(raw, text)
	snapshot.Display = activityEnumDisplayName(enums.ProjectStatusOptions, text)
	switch strings.ToLower(text) {
	case "pending_approval", "pending_closure":
		snapshot.ColorToken = "--tag-status-warning-fg"
	case "executing", "verifying":
		snapshot.ColorToken = "--tag-status-success-fg"
	}
	return snapshot
}

func enrichActivityFieldChange(ctx context.Context, users activityUserFinder, eventType string, change ActivityFieldChange) ActivityFieldChange {
	if eventType == "requirement_node_completed" || (eventType == "requirement_node_reopened" && activityRollbackHasNodeFromToValues(change.OldValue, change.NewValue)) {
		change.Field = "status"
		change.Label = "状态"
		if change.OldDisplay == nil {
			change.OldDisplay = snapshotActivityNodeName(change.OldValue)
		}
		if change.NewDisplay == nil {
			change.NewDisplay = snapshotActivityNodeName(change.NewValue)
		}
		return change
	}
	valueType := inferActivityDisplayType(eventType, change.Field, change.OldValue, change.NewValue)
	if change.OldDisplay == nil {
		change.OldDisplay = snapshotActivityDisplayValue(ctx, users, eventType, change.Field, valueType, change.OldValue)
	}
	if change.NewDisplay == nil {
		change.NewDisplay = snapshotActivityDisplayValue(ctx, users, eventType, change.Field, valueType, change.NewValue)
	}
	return change
}

func activityIterationDisplaySnapshot(row model.Iteration) *ActivityDisplaySnapshot {
	id := strings.TrimSpace(row.ID)
	if id == "" {
		return nil
	}
	name := iteration.FormatListDisplayName(row.Year, row.Name)
	if name == "" || row.StartDate.IsZero() || row.EndDate.IsZero() {
		return nil
	}
	return &ActivityDisplaySnapshot{
		Type:    ActivityDisplayTypeIteration,
		Raw:     id,
		Display: fmt.Sprintf("%s（%d.%d～%d.%d）", name, row.StartDate.Month(), row.StartDate.Day(), row.EndDate.Month(), row.EndDate.Day()),
		Icon:    "iteration",
		StartAt: row.StartDate.Format("2006-01-02"),
		EndAt:   row.EndDate.Format("2006-01-02"),
	}
}

func loadActivityIterationDisplaySnapshots(ctx context.Context, db *gorm.DB, values ...any) map[string]*ActivityDisplaySnapshot {
	if db == nil {
		return nil
	}
	ids := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		id := strings.TrimSpace(fmt.Sprint(value))
		if id == "" || id == "<nil>" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	var rows []model.Iteration
	if err := db.WithContext(ctx).Unscoped().Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil
	}
	snapshots := make(map[string]*ActivityDisplaySnapshot, len(rows))
	for _, row := range rows {
		if snapshot := activityIterationDisplaySnapshot(row); snapshot != nil {
			snapshots[row.ID] = snapshot
		}
	}
	return snapshots
}

func activityIterationDisplaySnapshotForValue(snapshots map[string]*ActivityDisplaySnapshot, value any) *ActivityDisplaySnapshot {
	if len(snapshots) == 0 {
		return nil
	}
	return snapshots[strings.TrimSpace(fmt.Sprint(value))]
}

func collapseScheduleRangeChange(ctx context.Context, users activityUserFinder, start, end ActivityFieldChange) ActivityFieldChange {
	return ActivityFieldChange{
		Field:      "schedule",
		Label:      "排期",
		OldValue:   joinActivityDateRange(activityDisplayValue(start.OldValue), activityDisplayValue(end.OldValue)),
		NewValue:   joinActivityDateRange(activityDisplayValue(start.NewValue), activityDisplayValue(end.NewValue)),
		OldDisplay: snapshotActivityDateRange(ctx, users, start.OldValue, end.OldValue),
		NewDisplay: snapshotActivityDateRange(ctx, users, start.NewValue, end.NewValue),
	}
}

func inferActivityDisplayType(eventType, field string, oldValue, newValue any) string {
	field = strings.ToLower(strings.TrimSpace(field))
	switch {
	case strings.Contains(eventType, "priority") || field == "priority" || field == "severity":
		return ActivityDisplayTypePriority
	case strings.Contains(eventType, "status") || field == "status":
		return ActivityDisplayTypeStatus
	case field == "owner" || field == "assignee" || field == "creator" || field == "members" || strings.Contains(eventType, "member") || strings.Contains(eventType, "creator") || strings.Contains(field, "user"):
		return ActivityDisplayTypeUser
	case field == "iteration":
		return ActivityDisplayTypeIteration
	case strings.Contains(eventType, "schedule") || strings.Contains(field, "planned") || strings.Contains(field, "date"):
		return ActivityDisplayTypeDate
	case field == "bug" || field == "requirement" || field == "task" || strings.Contains(eventType, "linked"):
		return ActivityDisplayTypeRelation
	case field == "risk" || strings.Contains(eventType, "blocked"):
		return ActivityDisplayTypeReason
	case looksLikeActivityDate(oldValue) || looksLikeActivityDate(newValue):
		return ActivityDisplayTypeDate
	default:
		return ActivityDisplayTypeText
	}
}

func snapshotActivityDisplayValue(ctx context.Context, users activityUserFinder, eventType, field, valueType string, raw any) *ActivityDisplaySnapshot {
	if raw == nil {
		return nil
	}
	text := strings.TrimSpace(fmt.Sprint(raw))
	if text == "" {
		return nil
	}
	var snapshot *ActivityDisplaySnapshot
	switch valueType {
	case ActivityDisplayTypePriority:
		if isBugSeverityDisplay(eventType, field) {
			snapshot = activityBugSeveritySnapshot(raw, text)
		} else {
			snapshot = activityPrioritySnapshot(raw, text)
		}
	case ActivityDisplayTypeStatus:
		switch {
		case isBugStatusDisplay(eventType):
			snapshot = activityBugStatusSnapshot(raw, text)
		case isRequirementStatusDisplay(eventType):
			snapshot = activityRequirementStatusSnapshot(raw, text)
		case isTaskStatusDisplay(eventType):
			snapshot = activityTaskStatusSnapshot(raw, text)
		default:
			snapshot = activityStatusSnapshot(raw, text)
		}
	case ActivityDisplayTypeUser:
		snapshot = activityUserSnapshot(ctx, users, raw, text)
	case ActivityDisplayTypeDate:
		snapshot = activityDateSnapshot(raw, text)
	case ActivityDisplayTypeIteration:
		snapshot = &ActivityDisplaySnapshot{Type: ActivityDisplayTypeIteration, Raw: raw, Display: text, Icon: "iteration"}
	case ActivityDisplayTypeRelation:
		snapshot = &ActivityDisplaySnapshot{Type: ActivityDisplayTypeRelation, Raw: raw, Display: text, Icon: "rules"}
	case ActivityDisplayTypeReason:
		snapshot = &ActivityDisplaySnapshot{Type: ActivityDisplayTypeReason, Raw: raw, Display: text}
	default:
		snapshot = activityBugTextSnapshot(eventType, field, raw, text)
	}
	if snapshot != nil && snapshot.Icon == "" {
		snapshot.Icon = activityDisplayIcon(eventType, field, snapshot.Display, text)
	}
	return snapshot
}

func isBugSeverityDisplay(eventType, field string) bool {
	return strings.Contains(eventType, "severity") || strings.EqualFold(strings.TrimSpace(field), "severity")
}

func isBugStatusDisplay(eventType string) bool {
	return strings.Contains(eventType, "bug_status")
}

func isRequirementStatusDisplay(eventType string) bool {
	return strings.Contains(eventType, "requirement_status")
}

func snapshotActivityNodeName(raw any) *ActivityDisplaySnapshot {
	display := strings.TrimSpace(activityDisplayValue(raw))
	if display == "" || display == "未设置" {
		return nil
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: display}
}

func isTaskStatusDisplay(eventType string) bool {
	return strings.Contains(eventType, "task_status") || strings.Contains(eventType, "mission_status") || eventType == "task_started"
}

func snapshotActivityDateRange(_ context.Context, _ activityUserFinder, startRaw, endRaw any) *ActivityDisplaySnapshot {
	startText := formatActivityDateDisplay(activityDisplayValue(startRaw))
	endText := formatActivityDateDisplay(activityDisplayValue(endRaw))
	if startText == "未设置" && endText == "未设置" {
		return nil
	}
	display := joinActivityDateRange(startText, endText)
	return &ActivityDisplaySnapshot{
		Type:    ActivityDisplayTypeDateRange,
		Display: display,
		Icon:    "calendar",
		StartAt: nullableActivityDate(startRaw),
		EndAt:   nullableActivityDate(endRaw),
	}
}

func activityPrioritySnapshot(raw any, text string) *ActivityDisplaySnapshot {
	code := strings.ToUpper(strings.TrimSpace(text))
	display := text
	token := ""
	switch {
	case code == "P0" || strings.Contains(strings.ToLower(text), "blocker") || strings.Contains(text, "致命"):
		display, token = "紧急 P0", "--tag-priority-p0-fg"
	case code == "P1" || strings.Contains(strings.ToLower(text), "critical") || strings.Contains(text, "高"):
		display, token = "高 P1", "--tag-priority-p1-fg"
	case code == "P2" || strings.Contains(strings.ToLower(text), "major") || strings.Contains(text, "中"):
		display, token = "中 P2", "--tag-priority-p2-fg"
	case code == "P3" || strings.Contains(strings.ToLower(text), "minor") || strings.Contains(strings.ToLower(text), "trivial") || strings.Contains(text, "低"):
		display, token = "低 P3", "--tag-priority-p3-fg"
	default:
		display = stripActivityEmojiPrefix(text)
		token = "--tag-status-muted-fg"
	}
	if code != "P0" && code != "P1" && code != "P2" && code != "P3" {
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "blocker":
			display, token = "紧急 P0", "--tag-priority-p0-fg"
		case "critical":
			display, token = "高 P1", "--tag-priority-p1-fg"
		case "major":
			display, token = "中 P2", "--tag-priority-p2-fg"
		case "minor", "trivial":
			display, token = "低 P3", "--tag-priority-p3-fg"
		}
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypePriority, Raw: raw, Display: display, ColorToken: token}
}

func activityStatusSnapshot(raw any, text string) *ActivityDisplaySnapshot {
	display := stripActivityEmojiPrefix(text)
	normalized := strings.ToLower(strings.TrimSpace(display))
	token := "--tag-status-muted-fg"
	switch {
	case strings.Contains(normalized, "完成") || normalized == "done" || normalized == "completed" || normalized == "closed" || normalized == "resolved":
		token = "--tag-status-success-fg"
	case strings.Contains(normalized, "终止") || strings.Contains(normalized, "取消") || normalized == "terminated" || normalized == "cancelled":
		token = "--tag-status-warning-fg"
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeStatus, Raw: raw, Display: display, ColorToken: token}
}

func activityRequirementStatusSnapshot(raw any, text string) *ActivityDisplaySnapshot {
	display := stripActivityEmojiPrefix(text)
	switch strings.ToUpper(strings.TrimSpace(display)) {
	case "ACTIVE", "IN_PROGRESS":
		display = "进行中"
	case "DONE", "COMPLETED":
		display = "已完成"
	case "TERMINATED", "ENDED":
		display = "已终止"
	}
	normalized := strings.ToLower(strings.TrimSpace(display))
	token := "--tag-status-success-fg"
	if strings.Contains(normalized, "完成") || strings.Contains(normalized, "结束") || strings.Contains(normalized, "终止") || normalized == "done" || normalized == "completed" || normalized == "terminated" || normalized == "ended" {
		token = "--tag-status-muted-fg"
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeStatus, Raw: raw, Display: display, ColorToken: token}
}

func activityTaskStatusSnapshot(raw any, text string) *ActivityDisplaySnapshot {
	code := strings.ToLower(strings.TrimSpace(text))
	display := stripActivityEmojiPrefix(text)
	token := "--tag-status-muted-fg"
	switch {
	case code == "pending" || code == "created" || code == "opened" || code == "todo" || display == "待开始" || display == "待执行":
		display, token = "待开始", "--tag-status-warning-fg"
	case code == "in_progress" || code == "in-progress" || code == "running" || code == "doing" || code == "active" || display == "进行中" || display == "运行中":
		display, token = "进行中", "--tag-status-success-fg"
	case code == "completed" || code == "done" || display == "已完成":
		display, token = "已完成", "--tag-status-muted-fg"
	case code == "canceled" || code == "cancelled" || display == "已取消":
		display, token = "已取消", "--tag-status-muted-fg"
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeStatus, Raw: raw, Display: display, ColorToken: token}
}

func activityBugSeveritySnapshot(raw any, text string) *ActivityDisplaySnapshot {
	normalized := strings.ToLower(strings.TrimSpace(text))
	display := activityEnumDisplayName(enums.BugSeverityOptions, text)
	token := "--tag-status-muted-fg"
	switch {
	case normalized == "blocker" || normalized == "p0" || strings.Contains(text, "致命"):
		display, token = "致命 P0", "--tag-priority-p0-fg"
	case normalized == "critical" || normalized == "p1" || strings.Contains(text, "严重"):
		display, token = "严重 P1", "--tag-priority-p1-fg"
	case normalized == "major" || normalized == "p2" || strings.Contains(text, "主要"):
		display, token = "主要 P2", "--tag-priority-p2-fg"
	case normalized == "minor" || normalized == "p3" || strings.Contains(text, "次要"):
		display, token = "次要 P3", "--tag-priority-p3-fg"
	case normalized == "trivial" || normalized == "p4" || strings.Contains(text, "轻微"):
		display, token = "轻微 P4", "--tag-priority-p3-fg"
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypePriority, Raw: raw, Display: display, ColorToken: token}
}

func activityBugStatusSnapshot(raw any, text string) *ActivityDisplaySnapshot {
	display := activityEnumDisplayName(enums.BugStatusOptions, text)
	code := strings.ToLower(strings.TrimSpace(text))
	label := strings.TrimSpace(display)
	token := "--tag-status-muted-fg"
	switch {
	case code == "handling" || label == "处理中":
		token = "--tag-status-success-fg"
	case code == "resolved" || label == "已解决" || code == "closed" || label == "已关闭":
		token = "--tag-status-muted-fg"
	case code == "new" || label == "新建" || code == "reopened" || label == "重新打开" || code == "suspended" || label == "已挂起":
		token = "--tag-status-warning-fg"
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeStatus, Raw: raw, Display: display, ColorToken: token}
}

func activityBugTextSnapshot(eventType, field string, raw any, text string) *ActivityDisplaySnapshot {
	display := stripActivityEmojiPrefix(text)
	switch {
	case field == "bug_type" || eventType == "bug_type_changed":
		display = activityEnumDisplayName(enums.BugTypeOptions, text)
	case field == "client_type" || strings.Contains(eventType, "platform"):
		display = activityJoinEnumDisplayNames(enums.BugClientTypeOptions, text)
	case field == "discovery_phase" || strings.Contains(eventType, "found_stage"):
		display = activityEnumDisplayName(enums.BugDiscoveryPhaseOptions, text)
	case field == "reproducible" || strings.Contains(eventType, "reproducib"):
		display = activityEnumDisplayName(enums.BugReproducibleOptions, text)
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Raw: raw, Display: display}
}

func activityDisplayIcon(eventType, field, display, rawText string) string {
	field = strings.ToLower(strings.TrimSpace(field))
	switch {
	case field == "requirement" || field == "bug" || field == "task" || strings.Contains(eventType, "linked"):
		return "rules"
	case field == "reproducible" || strings.Contains(eventType, "reproducib"):
		normalized := strings.ToLower(strings.TrimSpace(display + " " + rawText))
		if strings.Contains(normalized, "occasional") || strings.Contains(normalized, "偶现") {
			return "subtract"
		}
		return "success"
	case field == "discovery_phase" || strings.Contains(eventType, "found_stage"):
		return "show"
	case field == "client_type" || strings.Contains(eventType, "platform"):
		return "phone"
	case field == "bug_type" || eventType == "bug_type_changed":
		return "lost"
	default:
		return ""
	}
}

func activityEnumDisplayName(options []enums.EnumOption, raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return text
	}
	lower := strings.ToLower(text)
	for _, option := range options {
		if strings.EqualFold(option.Value, text) || strings.EqualFold(option.DisplayName, text) || strings.ToLower(option.DisplayName) == lower {
			return option.DisplayName
		}
	}
	return stripActivityEmojiPrefix(text)
}

func activityJoinEnumDisplayNames(options []enums.EnumOption, raw string) string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '、' || r == ';' || r == '|'
	})
	if len(parts) == 0 {
		return activityEnumDisplayName(options, raw)
	}
	mapped := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		mapped = append(mapped, activityEnumDisplayName(options, part))
	}
	if len(mapped) == 0 {
		return stripActivityEmojiPrefix(raw)
	}
	return strings.Join(mapped, "、")
}

func activityUserSnapshot(ctx context.Context, users activityUserFinder, raw any, text string) *ActivityDisplaySnapshot {
	snapshot := &ActivityDisplaySnapshot{Type: ActivityDisplayTypeUser, Raw: raw, Display: stripActivityEmojiPrefix(text)}
	userID := strings.TrimSpace(text)
	if _, err := uuid.Parse(userID); err != nil {
		return snapshot
	}
	if users == nil {
		return snapshot
	}
	user, err := users.FindOne(ctx, userID)
	if err != nil || user == nil {
		return snapshot
	}
	actor := userToActivityActor(user)
	snapshot.Display = actor.Name
	snapshot.User = &ActivityDisplayUser{ID: actor.ID, Name: actor.Name, AvatarURL: actor.AvatarURL}
	return snapshot
}

func activityDateSnapshot(raw any, text string) *ActivityDisplaySnapshot {
	display := formatActivityDateDisplay(text)
	if display == "未设置" {
		return nil
	}
	return &ActivityDisplaySnapshot{Type: ActivityDisplayTypeDate, Raw: raw, Display: display, Icon: "calendar", StartAt: nullableActivityDate(raw)}
}

func shouldRebuildActivitySentence(eventType string, sentence *ActivityEventSentence, detail *ActivityEventDetailInput) bool {
	switch eventType {
	case "product_acceptance.task_created", "product_acceptance.result_confirmed", "product_acceptance.result_changed", "product_acceptance.task_completed":
		return sentence == nil || sentence.Template != ActivitySentenceAction || strings.TrimSpace(sentence.Verb) == ""
	}
	if sentence == nil {
		return true
	}
	if strings.Contains(eventType, "schedule_") || strings.Contains(eventType, "_schedule_") {
		return true
	}
	if strings.Contains(eventType, "owner_changed") || strings.Contains(eventType, "creator_changed") || eventType == "requirement_member_changed" {
		return true
	}
	return sentence.Template != ActivitySentenceAppend || strings.TrimSpace(sentence.Verb) != activityArtifactFinalizedVerb(detail)
}

func buildActivitySentence(objectType, eventType string, detail *ActivityEventDetailInput) *ActivityEventSentence {
	objectName := activityObjectName(objectType)
	label := firstActivityChangeLabel(detail)
	oldText, newText := firstActivityChangeTexts(detail)
	switch {
	case strings.HasPrefix(eventType, "product_acceptance."):
		return productAcceptanceSentence(eventType, detail)
	case strings.HasPrefix(eventType, "nimbus_release_"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: nimbusReleaseActivityVerb(eventType, detail)}
	case objectType == "feedback" && eventType == "feedback_create":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "创建了反馈单"}
	case objectType == "feedback" && eventType == "feedback_terminate":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "终止了反馈单"}
	case objectType == "feedback" && eventType == "feedback_restart":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "重启了反馈单"}
	case objectType == "feedback" && eventType == "feedback_rollback_node":
		if activityRollbackHasNodeFromTo(detail) {
			return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "从", Connector: "回滚到"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "回滚了反馈节点"}
	case objectType == "feedback" && (eventType == "feedback_return_confirmation" || eventType == "feedback_return_processing") && activityRollbackHasNodeFromTo(detail):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "从", Connector: "退回到"}
	case objectType == "feedback" && eventType == "feedback_auto_advance":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "关联项全部完成，自动进入确认中"}
	case objectType == "feedback" && eventType == "feedback_linked_status_changed":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "关联需求或 Bug 状态已变化"}
	case objectType == "feedback" && eventType == "feedback_progression_blocked":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "关联异常，自动推进已阻止"}
	case eventType == "requirement_regional_suspended" || eventType == "requirement_regional_resumed":
		verb := "挂起了需求"
		if eventType == "requirement_regional_resumed" {
			verb = "恢复了需求"
		}
		if detail != nil {
			if node := activityDetailTargetString(detail.DetailTarget, "nodeTitle"); node != "" {
				verb += "，当前节点：「" + node + "」"
			}
		}
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: verb}
	case eventType == "requirement_regional_flow_changed":
		verb := "关闭了"
		if detail != nil && len(detail.Changes) > 0 {
			if enabled, _ := detail.Changes[0].NewValue.(bool); enabled {
				verb = "开启了"
			}
		}
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: verb + label}
	case eventType == "requirement_regional_field_changed":
		if label == "" || (detail != nil && len(detail.Changes) > 1) {
			return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "更新了分站信息"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将" + label + "从", Connector: "修改为"}
	case eventType == "requirement_node_started":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "开始处理节点「" + fallbackActivityNodeTitle(newText) + "」"}
	case eventType == "requirement_scheduling_completed":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "自动完成了「评估排期」"}
	case eventType == "requirement_node_completed":
		if detail != nil && activityDetailTargetString(detail.DetailTarget, "objectType") == "review" {
			return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将「" + fallbackActivityNodeTitle(activityDetailTargetString(detail.DetailTarget, "nodeTitle")) + "」状态从", Connector: "变更为"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将需求状态从", Connector: "变更为"}
	case eventType == "requirement_node_reopened":
		if activityRollbackHasNodeFromTo(detail) {
			return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "从", Connector: "回滚到"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "回滚了节点「" + fallbackActivityNodeTitle(newText) + "」"}
	case eventType == "requirement_node_skipped":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "跳过了节点「" + fallbackActivityNodeTitle(newText) + "」"}
	case eventType == "requirement_node_terminated":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "终止了节点「" + fallbackActivityNodeTitle(newText) + "」"}
	case eventType == "requirement_parent_linked":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "关联了父需求"}
	case eventType == "requirement_child_linked":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "关联了子需求"}
	case strings.Contains(eventType, "started"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "开始处理该" + objectName}
	case strings.Contains(eventType, "artifact_finalized"):
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: activityArtifactFinalizedVerb(detail)}
	case eventType == "project_requirement_added_summary":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "新增需求"}
	case eventType == "requirement_role_added":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "新增了"}
	case eventType == "requirement_role_removed":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "移除了"}
	case eventType == "requirement_member_added":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "将", Connector: "添加为" + fallbackActivityRoleLabel(label)}
	case eventType == "requirement_member_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将" + fallbackActivityRoleLabel(label) + "从", Connector: "变更为"}
	case eventType == "requirement_member_removed":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "将", Connector: "移出" + fallbackActivityRoleLabel(label)}
	case strings.Contains(eventType, "member_added"):
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "添加了项目成员"}
	case strings.Contains(eventType, "member_removed"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "移出了项目成员"}
	case strings.Contains(eventType, "risk_created"):
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "新增风险"}
	case strings.Contains(eventType, "created"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "创建了该" + objectName}
	case strings.Contains(eventType, "deleted"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "删除了该" + objectName}
	case strings.Contains(eventType, "terminated"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "终止了该" + objectName}
	case strings.Contains(eventType, "reopened"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "重新打开了该" + objectName}
	case strings.Contains(eventType, "cancelled") || strings.Contains(eventType, "canceled"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "取消了该" + objectName}
	case strings.Contains(eventType, "completed"):
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "完成了该" + objectName}
	case strings.Contains(eventType, "blocked"):
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "将该" + objectName + "标记为阻塞"}
	case eventType == "requirement_bug_linked":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "关联了"}
	case eventType == "bug_requirement_linked" || eventType == "bug_requirement_changed":
		if newText == "" || newText == "未设置" {
			return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了关联需求"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "关联需求"}
	case eventType == "bug_assignee_changed":
		if newText == "" || newText == "未设置" {
			return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了经办人"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将BUG指派给"}
	case eventType == "bug_severity_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将优先级从", Connector: "变更为"}
	case eventType == "bug_status_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将BUG状态从", Connector: "变更为"}
	case eventType == "bug_type_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将缺陷类型从", Connector: "变更为"}
	case eventType == "requirement_type_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将需求类型从", Connector: "变更为"}
	case eventType == "bug_platform_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将所属端从", Connector: "变更为"}
	case eventType == "bug_found_stage_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将发现阶段从", Connector: "变更为"}
	case eventType == "bug_reproducibility_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将是否必现从", Connector: "变更为"}
	case eventType == "bug_retrospective_updated":
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "更新了复盘信息"}
	case eventType == "requirement_task_linked":
		return &ActivityEventSentence{Template: ActivitySentenceAppend, Verb: "关联了子任务"}
	case eventType == "requirement_owner_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将负责人从", Connector: "变更为"}
	case eventType == "requirement_creator_changed":
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将创建人从", Connector: "变更为"}
	case strings.Contains(eventType, "task_schedule_range_cleared") && objectType == "task":
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了排期，原排期为"}
	case strings.Contains(eventType, "owner_changed"):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将负责人从", Connector: "变更为"}
	case strings.Contains(eventType, "creator_changed"):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将创建人从", Connector: "变更为"}
	case strings.Contains(eventType, "task_schedule_range_cleared") && objectType == "requirement":
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了任务排期，原排期为"}
	case strings.Contains(eventType, "task_schedule_range_changed") && objectType == "requirement":
		if oldText == "未设置" && newText != "" && newText != "未设置" {
			return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将任务排期设置为"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将任务排期从", Connector: "调整为"}
	case objectType == "requirement" && (strings.Contains(eventType, "task_schedule_start_set") || strings.Contains(eventType, "task_schedule_end_set")):
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将任务排期设置为"}
	case objectType == "requirement" && (strings.Contains(eventType, "task_schedule_start_changed") || strings.Contains(eventType, "task_schedule_end_changed")):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将任务排期从", Connector: "调整为"}
	case strings.Contains(eventType, "task_schedule_start_cleared") || strings.Contains(eventType, "task_schedule_end_cleared"):
		if objectType == "requirement" {
			return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了任务排期，原排期为"}
		}
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了排期，原排期为"}
	case strings.Contains(eventType, "schedule_range_changed") && objectType == "task" && oldText == "未设置" && newText != "" && newText != "未设置":
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将任务排期设置为"}
	case strings.Contains(eventType, "schedule_range_changed"):
		return &ActivityEventSentence{Template: ActivitySentenceRange, Verb: "将排期从", Connector: "调整为"}
	case strings.Contains(eventType, "schedule_start_set"):
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将计划开始时间设置为"}
	case strings.Contains(eventType, "schedule_start_changed"):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将计划时间从", Connector: "调整为"}
	case strings.Contains(eventType, "schedule_start_cleared"):
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了排期，原排期为"}
	case strings.Contains(eventType, "schedule_end_set"):
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将计划完成时间设置为"}
	case strings.Contains(eventType, "schedule_end_changed"):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将排期从", Connector: "调整为"}
	case strings.Contains(eventType, "schedule_end_cleared"):
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了排期，原排期为"}
	case objectType == "requirement" && strings.Contains(eventType, "schedule"):
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "调整了需求排期"}
	case strings.HasSuffix(eventType, "_set"):
		if label == "" {
			label = "排期"
		}
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将" + label + "设置为"}
	case strings.HasSuffix(eventType, "_cleared"):
		if label == "" {
			label = "排期"
		}
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了" + label + "，原计划为"}
	case strings.Contains(eventType, "status_changed"):
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将" + objectName + "状态从", Connector: "变更为"}
	case oldText == "未设置" && newText != "未设置":
		return &ActivityEventSentence{Template: ActivitySentenceSet, Verb: "将" + fallbackActivityLabel(label) + "设置为"}
	case newText == "未设置" && oldText != "未设置":
		return &ActivityEventSentence{Template: ActivitySentenceClear, Verb: "清空了" + fallbackActivityLabel(label)}
	case oldText != "" || newText != "":
		connector := "调整为"
		if strings.Contains(eventType, "status") || strings.Contains(eventType, "priority") || strings.Contains(eventType, "owner") || strings.Contains(eventType, "creator") || strings.Contains(eventType, "assignee") {
			connector = "变更为"
		}
		return &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将" + fallbackActivityLabel(label) + "从", Connector: connector}
	default:
		return &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "更新了该" + objectName}
	}
}

var activityMarkdownLinkPattern = regexp.MustCompile(`\[([^\]\n]+)\]\([^)\s]+\)`)

func stripActivityMarkdownLinks(text string) string {
	return activityMarkdownLinkPattern.ReplaceAllString(text, "$1")
}

func renderActivitySummaryFromDetail(objectType, eventType string, detail *ActivityEventDetailInput) string {
	detail = enrichActivityEventDetail(context.Background(), nil, objectType, eventType, detail)
	if detail == nil || detail.Sentence == nil {
		return "更新了该" + activityObjectName(objectType)
	}
	sentence := detail.Sentence
	oldText, newText := firstActivityChangeTexts(detail)
	if eventType == "bug_status_changed" {
		for _, change := range detail.Changes {
			if change.Field != "root_cause" {
				continue
			}
			rootCause := activitySnapshotText(change.NewDisplay, change.NewValue)
			if rootCause == "" || rootCause == "未设置" {
				break
			}
			base := strings.TrimSpace(sentence.Verb + "「" + oldText + "」" + sentence.Connector + "「" + newText + "」")
			previousCause := activitySnapshotText(change.OldDisplay, change.OldValue)
			if previousCause == "" || previousCause == "未设置" {
				return base + "，缺陷根因:「" + rootCause + "」"
			}
			return base + "，缺陷根因从「" + previousCause + "」调整为「" + rootCause + "」"
		}
	}
	if eventType == "requirement_role_added" || eventType == "requirement_role_removed" {
		joined := joinActivityChangeNewTexts(detail)
		if joined == "" {
			joined = newText
		}
		if joined == "" || joined == "未设置" {
			return strings.TrimSpace(sentence.Verb)
		}
		return strings.TrimSpace(sentence.Verb + joined)
	}
	switch sentence.Template {
	case ActivitySentenceAction:
		return stripActivityMarkdownLinks(sentence.Verb)
	case ActivitySentenceSet:
		return strings.TrimSpace(sentence.Verb + "「" + newText + "」")
	case ActivitySentenceClear:
		if eventType == "task_schedule_range_cleared" {
			if oldText != "" && oldText != "未设置" {
				return sentence.Verb + "「" + oldText + "」"
			}
			return "清空了排期"
		}
		if oldText != "" && oldText != "未设置" {
			return sentence.Verb + "，原值为「" + oldText + "」"
		}
		return sentence.Verb
	case ActivitySentenceAppend:
		joined := joinActivityChangeNewTexts(detail)
		if joined == "" {
			joined = newText
		}
		line := sentence.Verb
		if joined != "" && joined != "未设置" {
			line = strings.TrimSpace(line + "「" + joined + "」")
		}
		if connector := strings.TrimSpace(sentence.Connector); connector != "" {
			line = strings.TrimSpace(line + connector)
		}
		if strings.TrimSpace(line) == "" {
			return sentence.Verb
		}
		return line
	case ActivitySentenceRange, ActivitySentenceFromTo:
		return strings.TrimSpace(sentence.Verb + "「" + oldText + "」" + sentence.Connector + "「" + newText + "」")
	default:
		return sentence.Verb
	}
}

func firstActivityChangeLabel(detail *ActivityEventDetailInput) string {
	if detail == nil || len(detail.Changes) == 0 {
		return ""
	}
	if label := strings.TrimSpace(detail.Changes[0].Label); label != "" {
		return label
	}
	return strings.TrimSpace(detail.Changes[0].Field)
}

func firstActivityChangeTexts(detail *ActivityEventDetailInput) (string, string) {
	if detail == nil || len(detail.Changes) == 0 {
		return "", ""
	}
	change := detail.Changes[0]
	return activitySnapshotText(change.OldDisplay, change.OldValue), activitySnapshotText(change.NewDisplay, change.NewValue)
}

func joinActivityChangeNewTexts(detail *ActivityEventDetailInput) string {
	if detail == nil || len(detail.Changes) == 0 {
		return ""
	}
	parts := make([]string, 0, len(detail.Changes))
	for _, change := range detail.Changes {
		text := strings.TrimSpace(activitySnapshotText(change.NewDisplay, change.NewValue))
		if text == "" || text == "未设置" {
			continue
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "、")
}

func activitySnapshotText(snapshot *ActivityDisplaySnapshot, raw any) string {
	if snapshot != nil && strings.TrimSpace(snapshot.Display) != "" {
		return snapshot.Display
	}
	return activityDisplayValue(raw)
}

func fallbackActivityLabel(label string) string {
	if strings.TrimSpace(label) == "" {
		return "字段"
	}
	return strings.TrimSpace(label)
}

func fallbackActivityNodeTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" || title == "未设置" {
		return "节点"
	}
	return title
}

func activityArtifactFinalizedVerb(detail *ActivityEventDetailInput) string {
	nodeTitle, taskTitle := "", ""
	if detail != nil {
		nodeTitle = activityDetailTargetString(detail.DetailTarget, "nodeTitle")
		taskTitle = activityDetailTargetString(detail.DetailTarget, "taskTitle")
	}
	switch {
	case nodeTitle != "" && taskTitle != "":
		return "将" + nodeTitle + "(" + taskTitle + ")产物定稿为"
	case nodeTitle != "":
		return "将" + nodeTitle + "产物定稿为"
	case taskTitle != "":
		return "将" + taskTitle + "产物定稿为"
	default:
		return "将产物定稿为"
	}
}

func activityDetailTargetString(target map[string]any, key string) string {
	if len(target) == 0 {
		return ""
	}
	value, ok := target[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func activityHasPreviousPerson(detail *ActivityEventDetailInput) bool {
	if detail == nil || len(detail.Changes) == 0 {
		return false
	}
	change := detail.Changes[0]
	if change.OldDisplay != nil {
		if change.OldDisplay.User != nil && strings.TrimSpace(change.OldDisplay.User.Name) != "" {
			return true
		}
		for _, user := range change.OldDisplay.Users {
			if strings.TrimSpace(user.Name) != "" {
				return true
			}
		}
	}
	return false
}

func activityRollbackHasNodeFromTo(detail *ActivityEventDetailInput) bool {
	if detail == nil || len(detail.Changes) == 0 {
		return false
	}
	return activityRollbackHasNodeFromToValues(detail.Changes[0].OldValue, detail.Changes[0].NewValue)
}

func activityRollbackHasNodeFromToValues(oldValue, newValue any) bool {
	oldText := strings.TrimSpace(activityDisplayValue(oldValue))
	newText := strings.TrimSpace(activityDisplayValue(newValue))
	if oldText == "" || newText == "" || oldText == "未设置" || newText == "未设置" || oldText == newText {
		return false
	}
	return !isActivityNodeLifecycleStatus(oldText) && !isActivityNodeLifecycleStatus(newText)
}

func isActivityNodeLifecycleStatus(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "done", "active", "pending", "skipped", "terminated", "in_progress":
		return true
	default:
		return false
	}
}

func fallbackActivityRoleLabel(label string) string {
	label = strings.TrimSpace(label)
	if label == "" || label == "未设置" {
		return "成员"
	}
	return label
}

func looksLikeActivityDate(raw any) bool {
	text := strings.TrimSpace(fmt.Sprint(raw))
	return activityDateOnlyPattern.MatchString(text)
}

func formatActivityDateDisplay(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || text == "未设置" {
		return "未设置"
	}
	if parsed, err := time.Parse("2006-01-02", text[:min(len(text), 10)]); err == nil && activityDateOnlyPattern.MatchString(text) {
		return parsed.Format("2006/01/02")
	}
	return stripActivityEmojiPrefix(text)
}

func nullableActivityDate(raw any) string {
	text := strings.TrimSpace(fmt.Sprint(raw))
	if !activityDateOnlyPattern.MatchString(text) {
		return ""
	}
	return text[:10]
}

func joinActivityDateRange(start, end string) string {
	if start == "未设置" {
		start = ""
	}
	if end == "未设置" {
		end = ""
	}
	switch {
	case start != "" && end != "":
		return start + " - " + end
	case start != "":
		return start
	default:
		return end
	}
}

func stripActivityEmojiPrefix(text string) string {
	text = strings.TrimSpace(text)
	text = activityEmojiPrefix.ReplaceAllString(text, "")
	return strings.TrimLeftFunc(text, func(r rune) bool {
		return unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r)
	})
}

// Historical activity events stored node titles in status fields. Keep these
// aliases local to activity display; node labels and general filters are unchanged.
func normalizeActivityRequirementStatus(value string) string {
	switch value {
	case "需求方案设计", "需求信息审查", "需求质量审查":
		return "设计中"
	case "需求提出":
		return "新建"
	default:
		return requirementstatus.Normalize(value)
	}
}
func normalizeActivityRequirementStatusValue(value any) any {
	if text, ok := value.(string); ok {
		return normalizeActivityRequirementStatus(text)
	}
	return requirementstatus.NormalizeValue(value)
}
