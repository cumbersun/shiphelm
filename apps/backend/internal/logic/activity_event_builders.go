package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type bugAssigneeActivityChange struct {
	OldUserIDs []string
	NewUserIDs []string
}

type ActivityScheduleChangeInput struct {
	ObjectType  string
	ObjectID    string
	OldStartAt  sql.NullTime
	NewStartAt  sql.NullTime
	OldEndAt    sql.NullTime
	NewEndAt    sql.NullTime
	Actor       ActivityEventActorInput
	OccurredAt  time.Time
	OperationID string
	Source      string
	Reason      string
}

func BuildScheduleActivityEvents(input ActivityScheduleChangeInput) []CreateActivityEventCommand {
	objectType := strings.TrimSpace(input.ObjectType)
	objectID := strings.TrimSpace(input.ObjectID)
	if objectType == "" || objectID == "" {
		return nil
	}
	startChanged := !sameActivityNullTime(input.OldStartAt, input.NewStartAt)
	endChanged := !sameActivityNullTime(input.OldEndAt, input.NewEndAt)
	if !startChanged && !endChanged {
		return nil
	}
	operationID := strings.TrimSpace(input.OperationID)
	if operationID == "" {
		operationID = activityOperationID(context.Background())
	}
	source := normalizeActivitySource(input.Source)
	occurredAt := input.OccurredAt
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	actor := input.Actor
	if strings.TrimSpace(actor.Type) == "" {
		actor = ActivityEventActorInput{Type: activityActorSystem, SystemKey: "codrive_system"}
	}

	buildCommand := func(eventType, field, label string, oldValue, newValue any, changes []ActivityFieldChange) CreateActivityEventCommand {
		if len(changes) == 0 {
			changes = []ActivityFieldChange{{Field: field, Label: label, OldValue: oldValue, NewValue: newValue}}
		}
		return CreateActivityEventCommand{
			ObjectType: objectType, ObjectID: objectID, EventType: eventType, ActionType: "schedule",
			Actor: actor, OccurredAt: occurredAt.UTC(), Source: source,
			Detail:      &ActivityEventDetailInput{Changes: changes, DetailTarget: map[string]any{"targetType": "field", "fieldKey": field}},
			Reason:      strings.TrimSpace(input.Reason),
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, objectType, objectID, eventType, ""),
		}
	}

	prefix := objectType + "_schedule"
	eventType := prefix + "_range_changed"
	if !input.NewStartAt.Valid && !input.NewEndAt.Valid {
		eventType = prefix + "_range_cleared"
	}
	return []CreateActivityEventCommand{buildCommand(eventType, "schedule", "排期", nil, nil, []ActivityFieldChange{
		{Field: "planned_start_at", Label: "计划开始时间", OldValue: activityNullTimeDisplay(input.OldStartAt), NewValue: activityNullTimeDisplay(input.NewStartAt)},
		{Field: "planned_end_at", Label: "计划完成时间", OldValue: activityNullTimeDisplay(input.OldEndAt), NewValue: activityNullTimeDisplay(input.NewEndAt)},
	})}
}

func scheduleEventType(prefix, edge string, oldValue, newValue sql.NullTime) string {
	switch {
	case !oldValue.Valid && newValue.Valid:
		return prefix + "_" + edge + "_set"
	case oldValue.Valid && !newValue.Valid:
		return prefix + "_" + edge + "_cleared"
	default:
		return prefix + "_" + edge + "_changed"
	}
}

func enqueueActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, commands []CreateActivityEventCommand) error {
	for _, command := range commands {
		if err := enqueueActivityEvent(ctx, svcCtx, command); err != nil {
			return err
		}
	}
	return nil
}

func enqueueRequirementMembersActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, before, after []types.CreateLifecycleProjectMemberRoleGroup, occurredAt time.Time) error {
	return enqueueActivityEvents(ctx, svcCtx, buildRequirementMembersActivityEvents(ctx, svcCtx, requirementID, before, after, occurredAt))
}

func buildRequirementMembersActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string, before, after []types.CreateLifecycleProjectMemberRoleGroup, occurredAt time.Time) []CreateActivityEventCommand {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	before = filterRequirementMembersForActivity(before)
	after = filterRequirementMembersForActivity(after)
	roleAdded, roleRemoved := diffRequirementRoles(before, after)
	beforeSets := requirementMemberUserSet(before)
	afterSets := requirementMemberUserSet(after)
	if len(roleAdded) == 0 && len(roleRemoved) == 0 && sameRequirementMemberUserSets(beforeSets, afterSets) {
		return nil
	}
	operationID := activityOperationID(ctx)
	actor := activityActorFromContext(ctx)
	source := activitySourceFromContext(ctx)
	occurredAt = nonZeroActivityTime(occurredAt)
	commands := make([]CreateActivityEventCommand, 0, len(roleAdded)+len(roleRemoved)+len(beforeSets)+len(afterSets))
	appendRoleChange := func(eventType string, roleKey string, userIDs []string, oldUserIDs []string) {
		userIDs = dedupActivityStrings(userIDs)
		oldUserIDs = dedupActivityStrings(oldUserIDs)
		if eventType == "" || roleKey == "" {
			return
		}
		if eventType == "requirement_member_changed" {
			if len(userIDs) == 0 && len(oldUserIDs) == 0 {
				return
			}
			commands = append(commands, CreateActivityEventCommand{
				ObjectType: "requirement", ObjectID: requirementID, EventType: eventType, ActionType: "update",
				Actor: actor, OccurredAt: occurredAt, Source: source,
				Detail: &ActivityEventDetailInput{
					Changes: []ActivityFieldChange{{
						Field:      "members",
						Label:      activityRoleLabel(roleKey),
						OldValue:   activityUserIDListRawValue(oldUserIDs),
						NewValue:   activityUserIDListRawValue(userIDs),
						OldDisplay: activityUserListDisplaySnapshot(ctx, svcCtx, oldUserIDs),
						NewDisplay: activityUserListDisplaySnapshot(ctx, svcCtx, userIDs),
					}},
					DetailTarget: map[string]any{"targetType": "members", "roleKey": roleKey},
				},
				OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, eventType, roleKey),
			})
			return
		}
		if len(userIDs) == 0 {
			return
		}
		changes := make([]ActivityFieldChange, 0, len(userIDs))
		for index, userID := range userIDs {
			change := ActivityFieldChange{
				Field:    "members",
				Label:    activityRoleLabel(roleKey),
				NewValue: userID,
			}
			if index < len(oldUserIDs) {
				change.OldValue = oldUserIDs[index]
			}
			changes = append(changes, change)
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "requirement", ObjectID: requirementID, EventType: eventType, ActionType: "update",
			Actor: actor, OccurredAt: occurredAt, Source: source,
			Detail: &ActivityEventDetailInput{
				Changes:      changes,
				DetailTarget: map[string]any{"targetType": "members", "roleKey": roleKey},
			},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, eventType, roleKey),
		})
	}
	appendRoleToggleChange := func(eventType string, roleKey string) {
		roleLabel := activityRoleLabel(roleKey)
		if roleLabel == "" {
			roleLabel = "成员"
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "requirement", ObjectID: requirementID, EventType: eventType, ActionType: "update",
			Actor: actor, OccurredAt: occurredAt, Source: source,
			Detail: &ActivityEventDetailInput{
				Changes: []ActivityFieldChange{{
					Field:    "role",
					Label:    "角色",
					NewValue: roleKey,
					NewDisplay: &ActivityDisplaySnapshot{
						Type:    ActivityDisplayTypeText,
						Raw:     roleKey,
						Display: roleLabel + "角色",
					},
				}},
				DetailTarget: map[string]any{"targetType": "members", "roleKey": roleKey, "targetField": "role"},
			},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, eventType, roleKey),
		})
	}
	for _, roleKey := range sortedActivityMapKeys(roleAdded) {
		appendRoleToggleChange("requirement_role_added", roleKey)
	}
	for _, roleKey := range sortedActivityMapKeys(roleRemoved) {
		appendRoleToggleChange("requirement_role_removed", roleKey)
	}
	roles := map[string]struct{}{}
	for roleKey := range beforeSets {
		roles[roleKey] = struct{}{}
	}
	for roleKey := range afterSets {
		roles[roleKey] = struct{}{}
	}
	for _, roleKey := range sortedActivityRoleKeys(roles) {
		oldIDs := sortedActivityStrings(activityStringSetKeys(beforeSets[roleKey]))
		newIDs := sortedActivityStrings(activityStringSetKeys(afterSets[roleKey]))
		if len(oldIDs) == 0 && len(newIDs) == 0 {
			continue
		}
		switch {
		case len(oldIDs) == 0:
			appendRoleChange("requirement_member_added", roleKey, newIDs, nil)
		case len(newIDs) == 0:
			appendRoleChange("requirement_member_removed", roleKey, oldIDs, nil)
		case sameActivityUserIDSet(oldIDs, newIDs):
			continue
		case activityUserIDSliceContainsAll(newIDs, oldIDs):
			appendRoleChange("requirement_member_added", roleKey, activityUserIDSliceSubtract(newIDs, oldIDs), nil)
		case activityUserIDSliceContainsAll(oldIDs, newIDs):
			appendRoleChange("requirement_member_removed", roleKey, activityUserIDSliceSubtract(oldIDs, newIDs), nil)
		default:
			appendRoleChange("requirement_member_changed", roleKey, newIDs, oldIDs)
		}
	}
	return commands
}

func filterRequirementMembersForActivity(members []types.CreateLifecycleProjectMemberRoleGroup) []types.CreateLifecycleProjectMemberRoleGroup {
	if len(members) == 0 {
		return nil
	}
	out := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(members))
	for _, group := range members {
		if strings.EqualFold(strings.TrimSpace(group.MemberType), "WATCHER") {
			continue
		}
		out = append(out, group)
	}
	return out
}

func diffRequirementMembers(before, after []types.CreateLifecycleProjectMemberRoleGroup) (added, removed map[string][]string) {
	beforeSet := requirementMemberUserSet(before)
	afterSet := requirementMemberUserSet(after)
	added = map[string][]string{}
	removed = map[string][]string{}
	roles := map[string]struct{}{}
	for roleKey := range beforeSet {
		roles[roleKey] = struct{}{}
	}
	for roleKey := range afterSet {
		roles[roleKey] = struct{}{}
	}
	for roleKey := range roles {
		for userID := range afterSet[roleKey] {
			if _, ok := beforeSet[roleKey][userID]; !ok {
				added[roleKey] = append(added[roleKey], userID)
			}
		}
		for userID := range beforeSet[roleKey] {
			if _, ok := afterSet[roleKey][userID]; !ok {
				removed[roleKey] = append(removed[roleKey], userID)
			}
		}
	}
	return added, removed
}

func diffRequirementRoles(before, after []types.CreateLifecycleProjectMemberRoleGroup) (added, removed map[string][]string) {
	beforeSet := requirementRoleSet(before)
	afterSet := requirementRoleSet(after)
	added = map[string][]string{}
	removed = map[string][]string{}
	for roleKey := range afterSet {
		if _, ok := beforeSet[roleKey]; !ok {
			added[roleKey] = []string{roleKey}
		}
	}
	for roleKey := range beforeSet {
		if _, ok := afterSet[roleKey]; !ok {
			removed[roleKey] = []string{roleKey}
		}
	}
	return added, removed
}

func requirementRoleSet(members []types.CreateLifecycleProjectMemberRoleGroup) map[string]struct{} {
	out := map[string]struct{}{}
	for _, group := range members {
		roleKey := strings.ToUpper(strings.TrimSpace(group.RoleKey))
		if roleKey == "" {
			continue
		}
		out[roleKey] = struct{}{}
	}
	return out
}

func requirementMemberUserSet(members []types.CreateLifecycleProjectMemberRoleGroup) map[string]map[string]struct{} {
	out := map[string]map[string]struct{}{}
	for _, group := range members {
		roleKey := strings.ToUpper(strings.TrimSpace(group.RoleKey))
		if roleKey == "" {
			continue
		}
		if _, ok := out[roleKey]; !ok {
			out[roleKey] = map[string]struct{}{}
		}
		for _, userID := range group.Users {
			userID = strings.TrimSpace(userID)
			if userID == "" {
				continue
			}
			out[roleKey][userID] = struct{}{}
		}
	}
	return out
}

func activityStringSetKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func activityUserIDSliceContainsAll(values, candidates []string) bool {
	if len(candidates) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		seen[strings.TrimSpace(value)] = struct{}{}
	}
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; !ok {
			return false
		}
	}
	return true
}

func activityUserIDSliceSubtract(values, excluded []string) []string {
	excludedSet := make(map[string]struct{}, len(excluded))
	for _, value := range excluded {
		excludedSet[strings.TrimSpace(value)] = struct{}{}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := excludedSet[value]; ok {
			continue
		}
		out = append(out, value)
	}
	return out
}

func sameRequirementMemberUserSets(left, right map[string]map[string]struct{}) bool {
	if len(left) != len(right) {
		return false
	}
	for roleKey, leftUsers := range left {
		rightUsers, ok := right[roleKey]
		if !ok || len(leftUsers) != len(rightUsers) {
			return false
		}
		for userID := range leftUsers {
			if _, ok := rightUsers[userID]; !ok {
				return false
			}
		}
	}
	return true
}

func activityRoleLabel(roleKey string) string {
	roleKey = strings.ToUpper(strings.TrimSpace(roleKey))
	if roleKey == "PM" {
		roleKey = "PMO"
	}
	if label := activityEnumDisplayName(enums.RequirementInvolvedRolesOptions, roleKey); strings.TrimSpace(label) != "" {
		return label
	}
	return "成员"
}

func sortedActivityMapKeys(values map[string][]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedActivityRoleKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedActivityStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func buildWorkItemCreatedScheduleActivityEvents(ctx context.Context, wi *model.WorkItems, operationID string) []CreateActivityEventCommand {
	return BuildScheduleActivityEvents(ActivityScheduleChangeInput{
		ObjectType: "task", ObjectID: wi.Id,
		NewStartAt: wi.PlannedStartAt, NewEndAt: wi.PlannedEndAt,
		Actor: activityActorFromContext(ctx), OccurredAt: wi.CreatedAt, OperationID: operationID,
	})
}

func enqueueWorkItemCreatedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, wi *model.WorkItems) error {
	if wi == nil {
		return nil
	}
	objectID := strings.TrimSpace(wi.Id)
	if objectID == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	if err := enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "task", ObjectID: objectID, EventType: "task_created", ActionType: "create",
		Actor: activityActorFromContext(ctx), OccurredAt: wi.CreatedAt, Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "task", objectID, "task_created", ""),
	}); err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(wi.WorkItemType), "bug") {
		return nil
	}
	if err := enqueueActivityEvents(ctx, svcCtx, buildWorkItemCreatedScheduleActivityEvents(ctx, wi, operationID)); err != nil {
		return err
	}
	if err := enqueueActivityEvents(ctx, svcCtx, buildRequirementTaskScheduleActivityEvents(ctx, &model.WorkItems{Id: wi.Id, RequirementId: wi.RequirementId}, wi)); err != nil {
		return err
	}
	return enqueueRequirementTaskLinkedEvent(ctx, svcCtx, wi.RequirementId, objectID, wi.Title)
}

func enqueueWorkItemPatchActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, before, after *model.WorkItems) error {
	return enqueueActivityEvents(ctx, svcCtx, buildWorkItemPatchActivityEvents(ctx, before, after))
}

func enqueueMissionPatchActivityEvents(
	ctx context.Context,
	svcCtx *svc.ServiceContext,
	before *model.Mission,
	after *model.Mission,
	beforeLeadBusinessID string,
	afterLeadBusinessID string,
	beforeAssigneeUserID string,
	afterAssigneeUserID string,
) error {
	return enqueueActivityEvents(
		ctx,
		svcCtx,
		buildMissionPatchActivityEvents(
			ctx,
			svcCtx,
			before,
			after,
			beforeLeadBusinessID,
			afterLeadBusinessID,
			beforeAssigneeUserID,
			afterAssigneeUserID,
		),
	)
}

func buildMissionPatchActivityEvents(
	ctx context.Context,
	svcCtx *svc.ServiceContext,
	before *model.Mission,
	after *model.Mission,
	beforeLeadBusinessID string,
	afterLeadBusinessID string,
	beforeAssigneeUserID string,
	afterAssigneeUserID string,
) []CreateActivityEventCommand {
	if before == nil || after == nil || strings.TrimSpace(after.ID) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	occurredAt := nonZeroActivityTime(after.UpdatedAt)
	actor := activityActorFromContext(ctx)
	source := activitySourceFromContext(ctx)
	commands := make([]CreateActivityEventCommand, 0, 6)

	appendFieldChange := func(eventType, actionType, field, label string, oldValue, newValue any, oldDisplay, newDisplay *ActivityDisplaySnapshot) {
		if activityDisplayValue(oldValue) == activityDisplayValue(newValue) {
			return
		}
		change := ActivityFieldChange{
			Field:      field,
			Label:      label,
			OldValue:   oldValue,
			NewValue:   newValue,
			OldDisplay: oldDisplay,
			NewDisplay: newDisplay,
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "mission",
			ObjectID:   after.ID,
			EventType:  eventType,
			ActionType: actionType,
			Actor:      actor,
			OccurredAt: occurredAt,
			Source:     source,
			Detail: &ActivityEventDetailInput{
				Changes:      []ActivityFieldChange{change},
				DetailTarget: map[string]any{"targetType": "field", "fieldKey": field},
			},
			OperationID: operationID,
			DedupeKey:   activityDedupeKey(operationID, "mission", after.ID, eventType, ""),
		})
	}

	appendFieldChange(
		"mission_status_changed",
		"status_flow",
		"status",
		"状态",
		emptyActivityStringAsNil(strings.TrimSpace(before.Status)),
		emptyActivityStringAsNil(strings.TrimSpace(after.Status)),
		nil,
		nil,
	)
	appendFieldChange(
		"mission_priority_changed",
		"update",
		"priority",
		"优先级",
		emptyActivityStringAsNil(strings.TrimSpace(before.Priority)),
		emptyActivityStringAsNil(strings.TrimSpace(after.Priority)),
		nil,
		nil,
	)
	oldAssignee := strings.TrimSpace(beforeAssigneeUserID)
	newAssignee := strings.TrimSpace(afterAssigneeUserID)
	appendFieldChange(
		"mission_assignee_changed",
		"update",
		"assignee",
		"经办人",
		emptyActivityStringAsNil(oldAssignee),
		emptyActivityStringAsNil(newAssignee),
		activityUserSnapshot(ctx, activityUsersModel(svcCtx), oldAssignee, oldAssignee),
		activityUserSnapshot(ctx, activityUsersModel(svcCtx), newAssignee, newAssignee),
	)
	appendFieldChange(
		"mission_estimate_days_changed",
		"update",
		"estimate_days",
		"估分",
		missionEstimateDaysDisplay(before.EstimateDays),
		missionEstimateDaysDisplay(after.EstimateDays),
		nil,
		nil,
	)
	oldLeadBusinessID := strings.TrimSpace(beforeLeadBusinessID)
	newLeadBusinessID := strings.TrimSpace(afterLeadBusinessID)
	appendFieldChange(
		"mission_lead_business_changed",
		"update",
		"lead_business",
		"主导业务线",
		emptyActivityStringAsNil(oldLeadBusinessID),
		emptyActivityStringAsNil(newLeadBusinessID),
		activityBusinessDisplaySnapshot(ctx, svcCtx, oldLeadBusinessID),
		activityBusinessDisplaySnapshot(ctx, svcCtx, newLeadBusinessID),
	)

	commands = append(commands, BuildScheduleActivityEvents(ActivityScheduleChangeInput{
		ObjectType:  "mission",
		ObjectID:    after.ID,
		OldStartAt:  before.PlannedStartAt,
		NewStartAt:  after.PlannedStartAt,
		OldEndAt:    before.PlannedEndAt,
		NewEndAt:    after.PlannedEndAt,
		Actor:       actor,
		OccurredAt:  occurredAt,
		OperationID: operationID,
		Source:      source,
	})...)

	return commands
}

func missionEstimateDaysDisplay(value sql.NullString) any {
	if !value.Valid {
		return nil
	}
	text := strings.TrimSpace(value.String)
	if text == "" {
		return nil
	}
	return text
}

func activityBusinessDisplaySnapshot(ctx context.Context, svcCtx *svc.ServiceContext, businessID string) *ActivityDisplaySnapshot {
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return nil
	}
	display := businessID
	if svcCtx != nil && svcCtx.BusinessRepo != nil {
		if business, err := svcCtx.BusinessRepo.Get(ctx, businessID); err == nil {
			if name := strings.TrimSpace(business.Name); name != "" {
				display = name
			}
		}
	}
	return &ActivityDisplaySnapshot{
		Type:    ActivityDisplayTypeRelation,
		Raw:     businessID,
		Display: display,
		Icon:    "rules",
	}
}

func buildWorkItemPatchActivityEvents(ctx context.Context, before, after *model.WorkItems) []CreateActivityEventCommand {
	if before == nil || after == nil || strings.TrimSpace(after.Id) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	commands := make([]CreateActivityEventCommand, 0, 6)
	appendFieldChange := func(eventType, actionType, field, label string, oldValue, newValue any) {
		if activityDisplayValue(oldValue) == activityDisplayValue(newValue) {
			return
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "task", ObjectID: after.Id, EventType: eventType, ActionType: actionType,
			Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), Source: activitySourceFromContext(ctx),
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: field, Label: label, OldValue: oldValue, NewValue: newValue}}, DetailTarget: map[string]any{"targetType": "field", "fieldKey": field}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "task", after.Id, eventType, ""),
		})
	}
	if shouldEmitTaskStartedActivity(before.Status, after.Status, before.StartedAt.Valid) {
		appendFieldChange("task_started", "status_flow", "status", "状态", before.Status, after.Status)
	} else {
		appendFieldChange("task_status_changed", "status_flow", "status", "状态", before.Status, after.Status)
	}
	appendFieldChange("task_assignee_changed", "update", "assignee", "执行人", nullableString(before.AssigneeUserId), nullableString(after.AssigneeUserId))
	appendFieldChange("task_priority_changed", "update", "priority", "优先级", workItemActivityPriority(before), workItemActivityPriority(after))
	appendFieldChange("task_due_date_changed", "schedule", "due_date", "截止日期", workItemActivityDueDate(before), workItemActivityDueDate(after))
	commands = append(commands, BuildScheduleActivityEvents(ActivityScheduleChangeInput{
		ObjectType: "task", ObjectID: after.Id, OldStartAt: before.PlannedStartAt, NewStartAt: after.PlannedStartAt, OldEndAt: before.PlannedEndAt, NewEndAt: after.PlannedEndAt,
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), OperationID: operationID, Source: activitySourceFromContext(ctx),
	})...)
	commands = append(commands, buildRequirementTaskScheduleActivityEvents(ctx, before, after)...)
	return commands
}
func buildRequirementTaskScheduleActivityEvents(ctx context.Context, before, after *model.WorkItems) []CreateActivityEventCommand {
	if before == nil || after == nil || strings.TrimSpace(after.RequirementId) == "" || strings.TrimSpace(after.Id) == "" {
		return nil
	}
	startChanged := !sameActivityNullTime(before.PlannedStartAt, after.PlannedStartAt)
	endChanged := !sameActivityNullTime(before.PlannedEndAt, after.PlannedEndAt)
	if !startChanged && !endChanged {
		return nil
	}
	operationID := activityOperationID(ctx)
	target := map[string]any{"targetType": "relation", "objectType": "task", "objectId": after.Id, "objectName": strings.TrimSpace(after.Title)}
	if after.TaskKind.Valid {
		if taskKind := strings.TrimSpace(after.TaskKind.String); taskKind != "" {
			target["taskKind"] = taskKind
		}
	}
	build := func(eventType string, change ActivityFieldChange) CreateActivityEventCommand {
		return CreateActivityEventCommand{
			ObjectType: "requirement", ObjectID: after.RequirementId, EventType: eventType, ActionType: "schedule",
			Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), Source: activitySourceFromContext(ctx),
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{change}, DetailTarget: target},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", after.RequirementId, eventType, after.Id),
		}
	}
	oldStart, newStart := activityNullTimeDisplay(before.PlannedStartAt), activityNullTimeDisplay(after.PlannedStartAt)
	oldEnd, newEnd := activityNullTimeDisplay(before.PlannedEndAt), activityNullTimeDisplay(after.PlannedEndAt)
	eventType := "requirement_task_schedule_range_changed"
	if !after.PlannedStartAt.Valid && !after.PlannedEndAt.Valid {
		eventType = "requirement_task_schedule_range_cleared"
	}
	return []CreateActivityEventCommand{build(eventType, ActivityFieldChange{
		Field: "task_schedule", Label: "排期",
		OldValue:   joinActivityDateRange(activityDisplayValue(oldStart), activityDisplayValue(oldEnd)),
		NewValue:   joinActivityDateRange(activityDisplayValue(newStart), activityDisplayValue(newEnd)),
		OldDisplay: snapshotActivityDateRange(ctx, nil, oldStart, oldEnd),
		NewDisplay: snapshotActivityDateRange(ctx, nil, newStart, newEnd),
	})}
}

func enqueueTaskStartedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, workItemID, oldStatus, newStatus string, alreadyStarted bool) error {
	workItemID = strings.TrimSpace(workItemID)
	if workItemID == "" || activityDisplayValue(oldStatus) == activityDisplayValue(newStatus) {
		return nil
	}
	eventType := "task_status_changed"
	if shouldEmitTaskStartedActivity(oldStatus, newStatus, alreadyStarted) {
		eventType = "task_started"
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "task", ObjectID: workItemID, EventType: eventType, ActionType: "status_flow",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: emptyActivityStringAsNil(oldStatus), NewValue: emptyActivityStringAsNil(newStatus)}}, DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"}},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "task", workItemID, eventType, ""),
	})
}

func enqueueProjectCreatedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, project repo.ProjectRecord) error {
	objectID := strings.TrimSpace(project.ID)
	if objectID == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "project", ObjectID: objectID, EventType: "project_created", ActionType: "create",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(project.CreatedAt), Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "project", objectID, "project_created", ""),
	})
}

func enqueueProjectPatchActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, before, after repo.ProjectRecord) error {
	objectID := strings.TrimSpace(after.ID)
	if objectID == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	commands := make([]CreateActivityEventCommand, 0, 9)
	appendFieldChange := func(eventType, actionType, field, label string, oldValue, newValue any) {
		if activityDisplayValue(oldValue) == activityDisplayValue(newValue) {
			return
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "project", ObjectID: objectID, EventType: eventType, ActionType: actionType,
			Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), Source: activitySourceFromContext(ctx),
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: field, Label: label, OldValue: oldValue, NewValue: newValue}}, DetailTarget: map[string]any{"targetType": "field", "fieldKey": field}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "project", objectID, eventType, ""),
		})
	}
	appendFieldChange("project_status_changed", "status_flow", "status", "状态", mapProjectStatusForResponse(before.Status), mapProjectStatusForResponse(after.Status))
	appendFieldChange("project_implementation_status_changed", "update", "implementation_status", "项目实施状态", projectImplementationStatus(before), projectImplementationStatus(after))
	appendFieldChange("project_owner_changed", "update", "owner", "负责人", before.OwnerUserID, after.OwnerUserID)
	appendFieldChange("project_priority_changed", "update", "priority", "优先级", before.Priority, after.Priority)
	appendFieldChange("project_planned_delivery_changed", "schedule", "planned_delivery_date", "计划交付时间", emptyActivityStringAsNil(before.PlannedDeliveryDate), emptyActivityStringAsNil(after.PlannedDeliveryDate))
	appendFieldChange("project_planned_closed_changed", "schedule", "planned_closed_date", "计划结项时间", emptyActivityStringAsNil(before.PlannedClosedDate), emptyActivityStringAsNil(after.PlannedClosedDate))
	appendFieldChange("project_health_status_changed", "update", "health_status", "项目健康度", emptyActivityStringAsNil(before.HealthStatus), emptyActivityStringAsNil(after.HealthStatus))
	appendFieldChange("project_level_changed", "update", "project_level", "项目等级", emptyActivityStringAsNil(before.ProjectLevel), emptyActivityStringAsNil(after.ProjectLevel))
	appendFieldChange("project_progress_description_changed", "update", "progress_description", "进度说明", emptyActivityStringAsNil(before.ProgressDescription), emptyActivityStringAsNil(after.ProgressDescription))
	return enqueueActivityEvents(ctx, svcCtx, commands)
}

func enqueueProjectMembersActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, projectID, memberType, roleKey, eventType string, userIDs []string) error {
	projectID = strings.TrimSpace(projectID)
	eventType = strings.TrimSpace(eventType)
	if projectID == "" || eventType == "" || len(userIDs) == 0 {
		return nil
	}
	operationID := activityOperationID(ctx)
	memberValue := strings.Join(dedupActivityStrings(userIDs), "、")
	discriminator := ""
	if len(userIDs) == 1 {
		discriminator = strings.TrimSpace(userIDs[0])
	}
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "project", ObjectID: projectID, EventType: eventType, ActionType: "update",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{
			Changes:      []ActivityFieldChange{{Field: "members", Label: "成员", OldValue: nil, NewValue: memberValue}},
			DetailTarget: map[string]any{"targetType": "members", "memberType": strings.ToUpper(strings.TrimSpace(memberType)), "roleKey": strings.TrimSpace(roleKey)},
		},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "project", projectID, eventType, discriminator),
	})
}

func enqueueProjectDeletedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, project repo.ProjectRecord) error {
	objectID := strings.TrimSpace(project.ID)
	if objectID == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "project", ObjectID: objectID, EventType: "project_deleted", ActionType: "delete",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "project", objectID, "project_deleted", ""),
	})
}

func enqueueProjectRequirementAddedSummary(ctx context.Context, svcCtx *svc.ServiceContext, projectID, requirementID, requirementTitle string) error {
	projectID = strings.TrimSpace(projectID)
	requirementID = strings.TrimSpace(requirementID)
	if projectID == "" {
		return nil
	}
	title := strings.TrimSpace(requirementTitle)
	if title == "" {
		title = "未命名需求"
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "project", ObjectID: projectID, EventType: "project_requirement_added_summary", ActionType: "relation",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		Summary:     "新增需求「" + title + "」",
		Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "requirement", Label: "需求", NewValue: title}}, DetailTarget: map[string]any{"targetType": "relation", "objectType": "requirement", "objectId": requirementID}},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "project", projectID, "project_requirement_added_summary", requirementID),
	})
}

func enqueueProjectRiskActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, projectID, riskID, eventType, oldValue, newValue string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "project", ObjectID: projectID, EventType: eventType, ActionType: "risk",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{
			Changes:      []ActivityFieldChange{{Field: "risk", Label: "风险", OldValue: emptyActivityStringAsNil(oldValue), NewValue: emptyActivityStringAsNil(newValue)}},
			DetailTarget: map[string]any{"targetType": "risk", "riskId": strings.TrimSpace(riskID)},
		},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "project", projectID, eventType, strings.TrimSpace(riskID)),
	})
}

func enqueueBugCreatedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, bug *model.Bugs) error {
	if bug == nil || strings.TrimSpace(bug.Id) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	if err := enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "bug", ObjectID: bug.Id, EventType: "bug_created", ActionType: "create",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(bug.CreatedAt), Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", bug.Id, "bug_created", ""),
	}); err != nil {
		return err
	}
	return enqueueBugRequirementLinkedEventsFromBug(ctx, svcCtx, bug)
}

func enqueueBugPatchActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, before, after *model.Bugs, assigneeChange ...*bugAssigneeActivityChange) error {
	return enqueueActivityEvents(ctx, svcCtx, buildBugPatchActivityEvents(ctx, svcCtx, before, after, assigneeChange...))
}

func buildBugPatchActivityEvents(ctx context.Context, svcCtx *svc.ServiceContext, before, after *model.Bugs, assigneeChange ...*bugAssigneeActivityChange) []CreateActivityEventCommand {
	if before == nil || after == nil || strings.TrimSpace(after.Id) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	commands := make([]CreateActivityEventCommand, 0, 6)
	appendFieldChange := func(eventType, actionType, field, label string, oldValue, newValue any) {
		if activityDisplayValue(oldValue) == activityDisplayValue(newValue) {
			return
		}
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "bug", ObjectID: after.Id, EventType: eventType, ActionType: actionType,
			Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), Source: activitySourceFromContext(ctx),
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: field, Label: label, OldValue: oldValue, NewValue: newValue}}, DetailTarget: map[string]any{"targetType": "field", "fieldKey": field}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", after.Id, eventType, ""),
		})
	}
	appendFieldChange("bug_severity_changed", "update", "severity", "优先级", before.Severity, after.Severity)
	appendFieldChange("bug_type_changed", "update", "bug_type", "缺陷类型", before.BugType, after.BugType)
	appendFieldChange("bug_platform_changed", "update", "client_type", "所属端", before.ClientType, after.ClientType)
	appendFieldChange("bug_found_stage_changed", "update", "discovery_phase", "发现阶段", before.DiscoveryPhase, after.DiscoveryPhase)
	appendFieldChange("bug_reproducibility_changed", "update", "reproducible", "是否必现", before.Reproducible, after.Reproducible)
	beforeCause := bugRootCauseDisplay(before.Note)
	afterCause := bugRootCauseDisplay(after.Note)
	if activityDisplayValue(beforeCause) == "" && activityDisplayValue(afterCause) != "" {
		appendFieldChange("bug_root_cause_filled", "update", "root_cause", "缺陷根因", nil, afterCause)
	} else {
		appendFieldChange("bug_root_cause_changed", "update", "root_cause", "缺陷根因", beforeCause, afterCause)
	}
	// REQ-4550：复盘字段变动先记一条整体事件，逐字段 diff 二期再做
	if nullableStringOrEmpty(before.Retrospective) != nullableStringOrEmpty(after.Retrospective) {
		commands = append(commands, CreateActivityEventCommand{
			ObjectType: "bug", ObjectID: after.Id, EventType: "bug_retrospective_updated", ActionType: "update",
			Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), Source: activitySourceFromContext(ctx),
			Detail:      &ActivityEventDetailInput{DetailTarget: map[string]any{"targetType": "field", "fieldKey": "retrospective"}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", after.Id, "bug_retrospective_updated", ""),
		})
	}
	if len(assigneeChange) > 0 && assigneeChange[0] != nil {
		if command := buildBugAssigneeChangedActivityEvent(ctx, svcCtx, after, operationID, *assigneeChange[0]); command != nil {
			commands = append(commands, *command)
		}
	} else {
		appendFieldChange("bug_assignee_changed", "update", "assignee", "经办人", nullableStringOrEmpty(before.AssigneeUserId), nullableStringOrEmpty(after.AssigneeUserId))
	}
	beforeReq := nullableStringOrEmpty(before.RequirementId)
	afterReq := nullableStringOrEmpty(after.RequirementId)
	if afterReq == "" || afterReq == beforeReq {
		appendFieldChange("bug_requirement_changed", "update", "requirement", "关联需求", bugRequirementDisplay(ctx, svcCtx, beforeReq), bugRequirementDisplay(ctx, svcCtx, afterReq))
	} else {
		commands = append(commands, buildBugRequirementLinkedCommands(ctx, svcCtx, after, operationID)...)
	}
	return commands
}

func buildBugAssigneeChangedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, bug *model.Bugs, operationID string, change bugAssigneeActivityChange) *CreateActivityEventCommand {
	if bug == nil || strings.TrimSpace(bug.Id) == "" {
		return nil
	}
	oldUserIDs := normalizeActivityUserIDList(change.OldUserIDs)
	newUserIDs := normalizeActivityUserIDList(change.NewUserIDs)
	if sameActivityUserIDSet(oldUserIDs, newUserIDs) {
		return nil
	}
	command := CreateActivityEventCommand{
		ObjectType: "bug", ObjectID: bug.Id, EventType: "bug_assignee_changed", ActionType: "update",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(bug.UpdatedAt), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{
			Field:      "assignee",
			Label:      "经办人",
			OldValue:   activityUserIDListRawValue(oldUserIDs),
			NewValue:   activityUserIDListRawValue(newUserIDs),
			OldDisplay: activityUserListDisplaySnapshot(ctx, svcCtx, oldUserIDs),
			NewDisplay: activityUserListDisplaySnapshot(ctx, svcCtx, newUserIDs),
		}}, DetailTarget: map[string]any{"targetType": "field", "fieldKey": "assignee"}},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", bug.Id, "bug_assignee_changed", ""),
	}
	return &command
}

func normalizeActivityUserIDList(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func sameActivityUserIDSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := make(map[string]struct{}, len(left))
	for _, id := range left {
		seen[id] = struct{}{}
	}
	for _, id := range right {
		if _, ok := seen[id]; !ok {
			return false
		}
	}
	return true
}

func activityUserIDListRawValue(ids []string) any {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) == 1 {
		return ids[0]
	}
	return ids
}

func activityUserListDisplaySnapshot(ctx context.Context, svcCtx *svc.ServiceContext, ids []string) *ActivityDisplaySnapshot {
	return snapshotActivityUserList(ctx, activityUsersModel(svcCtx), ids)
}

func snapshotActivityUserList(ctx context.Context, finder activityUserFinder, ids []string) *ActivityDisplaySnapshot {
	if len(ids) == 0 {
		return nil
	}
	users := make([]ActivityDisplayUser, 0, len(ids))
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		snapshot := activityUserSnapshot(ctx, finder, id, id)
		display := strings.TrimSpace(snapshot.Display)
		if display == "" {
			display = strings.TrimSpace(id)
		}
		names = append(names, display)
		if snapshot.User != nil {
			users = append(users, *snapshot.User)
		} else {
			users = append(users, ActivityDisplayUser{ID: strings.TrimSpace(id), Name: display})
		}
	}
	display := strings.Join(names, "、")
	snapshot := &ActivityDisplaySnapshot{Type: ActivityDisplayTypeUser, Raw: activityUserIDListRawValue(ids), Display: display, Users: users}
	if len(users) == 1 {
		snapshot.User = &users[0]
	}
	return snapshot
}

func activityUserDisplayName(ctx context.Context, svcCtx *svc.ServiceContext, id string) string {
	id = strings.TrimSpace(id)
	users := activityUsersModel(svcCtx)
	if users == nil {
		return id
	}
	user, err := users.FindOne(ctx, id)
	if err != nil || user == nil || strings.TrimSpace(user.Username) == "" {
		return id
	}
	return strings.TrimSpace(user.Username)
}

func activityUsersModel(svcCtx *svc.ServiceContext) activityUserFinder {
	if svcCtx == nil {
		return nil
	}
	return svcCtx.UsersModel
}

func enqueueBugStatusActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, before, after *model.Bugs, rootCauseSubmitted bool) error {
	command := buildBugStatusActivityEvent(ctx, before, after, rootCauseSubmitted)
	if command == nil {
		return nil
	}
	return enqueueActivityEvent(ctx, svcCtx, *command)
}

func buildBugStatusActivityEvent(ctx context.Context, before, after *model.Bugs, rootCauseSubmitted bool) *CreateActivityEventCommand {
	if before == nil || after == nil || strings.TrimSpace(after.Id) == "" || before.Status == after.Status {
		return nil
	}
	operationID := activityOperationID(ctx)
	changes := []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: before.Status, NewValue: after.Status}}
	beforeCause := bugRootCauseDisplay(before.Note)
	afterCause := bugRootCauseDisplay(after.Note)
	if after.Status == types.BugStatusResolved && activityDisplayValue(afterCause) != "" && (rootCauseSubmitted || activityDisplayValue(beforeCause) != activityDisplayValue(afterCause)) {
		rootCauseOldValue := beforeCause
		if activityDisplayValue(rootCauseOldValue) == "" {
			rootCauseOldValue = nil
		}
		changes = append(changes, ActivityFieldChange{Field: "root_cause", Label: "缺陷根因", OldValue: rootCauseOldValue, NewValue: afterCause})
	}
	detail := &ActivityEventDetailInput{Changes: changes, DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"}}
	if len(changes) > 1 {
		detail.Sentence = &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将BUG从", Connector: "变更为"}
	}
	return &CreateActivityEventCommand{
		ObjectType: "bug", ObjectID: after.Id, EventType: "bug_status_changed", ActionType: "status_flow",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(after.UpdatedAt), Source: activitySourceFromContext(ctx),
		Detail:      detail,
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", after.Id, "bug_status_changed", ""),
	}
}

func enqueueBugDeletedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, bug *model.Bugs) error {
	if bug == nil || strings.TrimSpace(bug.Id) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "bug", ObjectID: bug.Id, EventType: "bug_deleted", ActionType: "delete",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(bug.UpdatedAt), Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", bug.Id, "bug_deleted", ""),
	})
}

func nonZeroActivityTime(value time.Time) time.Time {
	if value.IsZero() {
		return time.Now().UTC()
	}
	return value.UTC()
}
func bugRequirementDisplay(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) any {
	id := strings.TrimSpace(requirementID)
	if id == "" {
		return nil
	}
	if svcCtx == nil || svcCtx.RequirementsModel == nil {
		return id
	}
	requirement, err := svcCtx.RequirementsModel.FindOne(ctx, id)
	if err != nil || requirement == nil {
		return id
	}
	if title := strings.TrimSpace(requirement.Title); title != "" {
		return title
	}
	return id
}

func enqueueBugRequirementLinkedEventsFromBug(ctx context.Context, svcCtx *svc.ServiceContext, bug *model.Bugs) error {
	if bug == nil {
		return nil
	}
	return enqueueActivityEvents(ctx, svcCtx, buildBugRequirementLinkedCommands(ctx, svcCtx, bug, activityOperationID(ctx)))
}

func enqueueBugRequirementLinkedEvents(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, requirementTitle, bugID, bugTitle string) error {
	return enqueueActivityEvents(ctx, svcCtx, buildBugRequirementLinkedCommandsFromValues(ctx, requirementID, requirementTitle, bugID, bugTitle, activityOperationID(ctx)))
}

func buildBugRequirementLinkedCommands(ctx context.Context, svcCtx *svc.ServiceContext, bug *model.Bugs, operationID string) []CreateActivityEventCommand {
	if bug == nil {
		return nil
	}
	requirementID := nullableStringOrEmpty(bug.RequirementId)
	if requirementID == "" || strings.TrimSpace(bug.Id) == "" {
		return nil
	}
	return buildBugRequirementLinkedCommandsFromValues(
		ctx,
		requirementID,
		activityRequirementTitle(ctx, svcCtx, requirementID),
		bug.Id,
		bug.Title,
		operationID,
	)
}

func buildBugRequirementLinkedCommandsFromValues(ctx context.Context, requirementID, requirementTitle, bugID, bugTitle, operationID string) []CreateActivityEventCommand {
	requirementID = strings.TrimSpace(requirementID)
	bugID = strings.TrimSpace(bugID)
	if requirementID == "" || bugID == "" {
		return nil
	}
	if strings.TrimSpace(operationID) == "" {
		operationID = activityOperationID(ctx)
	}
	actor := activityActorFromContext(ctx)
	source := activitySourceFromContext(ctx)
	now := time.Now().UTC()

	bugDisplay := strings.TrimSpace(bugTitle)
	if bugDisplay == "" {
		bugDisplay = bugID
	}
	reqDisplay := strings.TrimSpace(requirementTitle)
	if reqDisplay == "" {
		reqDisplay = requirementID
	}

	return []CreateActivityEventCommand{
		{
			ObjectType: "bug", ObjectID: bugID, EventType: "bug_requirement_linked", ActionType: "relation",
			Actor: actor, OccurredAt: now, Source: source,
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "requirement", Label: "关联需求", NewValue: reqDisplay}}, DetailTarget: map[string]any{"targetType": "relation", "objectId": requirementID, "objectType": "requirement"}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "bug", bugID, "bug_requirement_linked", requirementID),
		},
	}
}

func enqueueRequirementTaskLinkedEvent(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, taskID, taskTitle string) error {
	command := buildRequirementTaskLinkedCommand(ctx, requirementID, taskID, taskTitle, activityOperationID(ctx))
	if command == nil {
		return nil
	}
	return enqueueActivityEvent(ctx, svcCtx, *command)
}

func buildRequirementTaskLinkedCommand(ctx context.Context, requirementID, taskID, taskTitle, operationID string) *CreateActivityEventCommand {
	requirementID = strings.TrimSpace(requirementID)
	taskID = strings.TrimSpace(taskID)
	if requirementID == "" || taskID == "" {
		return nil
	}
	if strings.TrimSpace(operationID) == "" {
		operationID = activityOperationID(ctx)
	}
	taskDisplay := strings.TrimSpace(taskTitle)
	if taskDisplay == "" {
		taskDisplay = taskID
	}
	command := CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: "requirement_task_linked", ActionType: "relation",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "task", Label: "关联任务", NewValue: taskDisplay}}, DetailTarget: map[string]any{"targetType": "relation", "objectId": taskID, "objectType": "task"}},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, "requirement_task_linked", taskID),
	}
	return &command
}

func activityRequirementTitle(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) string {
	return strings.TrimSpace(activityDisplayValue(bugRequirementDisplay(ctx, svcCtx, requirementID)))
}

func enqueueRequirementCreatedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, row *model.Requirements) error {
	if row == nil || strings.TrimSpace(row.Id) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: row.Id, EventType: "requirement_created", ActionType: "create",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(row.CreatedAt), Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", row.Id, "requirement_created", ""),
	})
}

func enqueueRequirementStatusActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, row *model.Requirements, oldStatus string, oldDisplayStatus ...string) error {
	if row == nil || strings.TrimSpace(row.Id) == "" {
		return nil
	}
	oldStatus = strings.TrimSpace(oldStatus)
	newStatus := strings.TrimSpace(row.Status)
	if oldStatus == newStatus {
		return nil
	}
	if strings.EqualFold(newStatus, "TERMINATED") {
		return enqueueRequirementTerminatedActivityEvent(ctx, svcCtx, row)
	}
	if len(oldDisplayStatus) > 0 && strings.TrimSpace(oldDisplayStatus[0]) != "" {
		oldStatus = strings.TrimSpace(oldDisplayStatus[0])
	}
	if len(oldDisplayStatus) > 1 {
		return enqueueRequirementStatusActivityEventWithDisplay(ctx, svcCtx, row.Id, oldStatus, larknotify.FormatRequirementDBStatusPlain(newStatus), row.UpdatedAt, oldDisplayStatus[1])
	}
	return enqueueRequirementStatusActivityEventWithDisplay(ctx, svcCtx, row.Id, oldStatus, larknotify.FormatRequirementDBStatusPlain(newStatus), row.UpdatedAt)
}

func enqueueRequirementStatusActivityEventWithDisplay(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, oldStatus, newStatus string, occurredAt time.Time, actorUserID ...string) error {
	requirementID = strings.TrimSpace(requirementID)
	oldStatus = strings.TrimSpace(oldStatus)
	newStatus = strings.TrimSpace(newStatus)
	if requirementID == "" || oldStatus == "" || newStatus == "" || oldStatus == newStatus {
		return nil
	}
	operationID := activityOperationID(ctx)
	actor := activityActorFromContext(ctx)
	if len(actorUserID) > 0 && strings.TrimSpace(actorUserID[0]) != "" {
		actor = ActivityEventActorInput{Type: activityActorUser, UserID: strings.TrimSpace(actorUserID[0])}
	}
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: "requirement_status_changed", ActionType: "status_flow",
		Actor: actor, OccurredAt: nonZeroActivityTime(occurredAt), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{
				Field: "status", Label: "状态",
				OldValue: emptyActivityStringAsNil(oldStatus),
				NewValue: emptyActivityStringAsNil(newStatus),
			}},
			DetailTarget: map[string]any{"targetType": "field", "fieldKey": "status"},
		},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, "requirement_status_changed", ""),
	})
}

func enqueueRequirementTerminatedActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, row *model.Requirements) error {
	if row == nil || strings.TrimSpace(row.Id) == "" {
		return nil
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: row.Id, EventType: "requirement_terminated", ActionType: "terminate",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(row.UpdatedAt), Source: activitySourceFromContext(ctx),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", row.Id, "requirement_terminated", ""),
	})
}

func enqueueRequirementNodeStatusActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, nodeID, nodeTitle, oldStatus, newStatus string, occurredAt time.Time, reason string) error {
	requirementID = strings.TrimSpace(requirementID)
	eventType := requirementNodeActivityEventType(oldStatus, newStatus)
	if requirementID == "" || eventType == "" {
		return nil
	}
	title := strings.TrimSpace(nodeTitle)
	if title == "" {
		title = strings.TrimSpace(nodeID)
	}
	if title == "" {
		title = "节点"
	}
	field, label := "node", "节点"
	var oldValue any = emptyActivityStringAsNil(oldStatus)
	var newValue any = title
	if eventType == "requirement_node_completed" {
		field, label = "status", "状态"
		sourceStatus, err := loadActivityNodeStatus(ctx, svcCtx, nodeID, title)
		if err != nil {
			return err
		}
		oldValue = emptyActivityStringAsNil(sourceStatus)
		nextStatusText, err := loadRequirementActivityStatusLabel(ctx, svcCtx, requirementID)
		if err != nil {
			return err
		}
		nextStatusText = strings.TrimSpace(nextStatusText)
		// The last visible node is represented by the requirement completion
		// event. Do not persist a node-completed event with an empty next status;
		// the UI would otherwise render the empty value as "进行中".
		if nextStatusText == "" {
			return nil
		}
		newValue = emptyActivityStringAsNil(nextStatusText)
		if oldValue != nil && oldValue == newValue {
			return nil
		}
	}
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: eventType, ActionType: "status_flow",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(occurredAt), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{
				Field: field, Label: label,
				OldValue: oldValue,
				NewValue: newValue,
			}},
			DetailTarget: map[string]any{"targetType": "node", "objectId": strings.TrimSpace(nodeID), "objectType": "node"},
		},
		Reason:      strings.TrimSpace(reason),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, eventType, strings.TrimSpace(nodeID)),
	})
}

// enqueueRequirementNodeRollbackActivityEvent writes one reopen event for a card rollback.
// fromTitle is the last completed downstream node the flow rolls back from; toTitle is the rolled-back node.
func enqueueRequirementNodeRollbackActivityEvent(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, targetNodeID, fromTitle, toTitle, reason string, occurredAt time.Time, targetNodeTitle ...string) error {
	requirementID = strings.TrimSpace(requirementID)
	targetNodeID = strings.TrimSpace(targetNodeID)
	if requirementID == "" || targetNodeID == "" {
		return nil
	}
	toTitle = strings.TrimSpace(toTitle)
	if toTitle == "" {
		toTitle = targetNodeID
	}
	fromTitle = strings.TrimSpace(fromTitle)
	if fromTitle == "" || fromTitle == toTitle || isActivityNodeLifecycleStatus(fromTitle) {
		nodeTitle := toTitle
		if len(targetNodeTitle) > 0 {
			nodeTitle = targetNodeTitle[0]
		}
		return enqueueRequirementNodeStatusActivityEvent(ctx, svcCtx, requirementID, targetNodeID, nodeTitle, string(types.LifecycleCardStatusDone), string(types.LifecycleCardStatusActive), occurredAt, reason)
	}
	fromTitle = normalizeActivityRequirementStatus(fromTitle)
	toTitle = normalizeActivityRequirementStatus(toTitle)
	operationID := activityOperationID(ctx)
	return enqueueActivityEvent(ctx, svcCtx, CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: "requirement_node_reopened", ActionType: "status_flow",
		Actor: activityActorFromContext(ctx), OccurredAt: nonZeroActivityTime(occurredAt), Source: activitySourceFromContext(ctx),
		Detail: &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{
				Field: "status", Label: "状态",
				OldValue: fromTitle,
				NewValue: toTitle,
			}},
			DetailTarget: map[string]any{"targetType": "node", "objectId": targetNodeID, "objectType": "node"},
		},
		Reason:      strings.TrimSpace(reason),
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, "requirement_node_reopened", targetNodeID),
	})
}

func firstRollbackFromNodeTitle(target *model.RequirementNodes, downstream []*model.RequirementNodes, phaseOrder map[string]int64) string {
	if node := firstRollbackFromNode(target, downstream, phaseOrder); node != nil {
		return strings.TrimSpace(node.Title)
	}
	return ""
}
func firstRollbackFromNode(target *model.RequirementNodes, downstream []*model.RequirementNodes, phaseOrder map[string]int64) *model.RequirementNodes {
	if target == nil {
		return nil
	}
	targetPhase := phaseOrder[target.RequirementPhaseId]
	var best *model.RequirementNodes
	var bestPhase int64
	for _, node := range downstream {
		if node == nil {
			continue
		}
		phase := phaseOrder[node.RequirementPhaseId]
		if phase < targetPhase || (phase == targetPhase && node.SortOrder <= target.SortOrder) {
			continue
		}
		if best == nil || phase > bestPhase || (phase == bestPhase && node.SortOrder > best.SortOrder) {
			best = node
			bestPhase = phase
		}
	}
	if best == nil {
		return nil
	}
	return best
}

func requirementNodeActivityEventType(oldStatus, newStatus string) string {
	oldStatus = strings.ToLower(strings.TrimSpace(oldStatus))
	newStatus = strings.ToLower(strings.TrimSpace(newStatus))
	if oldStatus == newStatus || newStatus == "" {
		return ""
	}
	switch newStatus {
	case "done":
		return "requirement_node_completed"
	case "skipped":
		return "requirement_node_skipped"
	case "terminated":
		return "requirement_node_terminated"
	case "active":
		if oldStatus == "done" || oldStatus == "skipped" || oldStatus == "terminated" {
			return "requirement_node_reopened"
		}
		return "requirement_node_started"
	case "pending":
		if oldStatus == "done" || oldStatus == "skipped" || oldStatus == "terminated" {
			return "requirement_node_reopened"
		}
		return ""
	default:
		return ""
	}
}

func enqueueRequirementRelationLinkedEvents(ctx context.Context, svcCtx *svc.ServiceContext, parentID, parentTitle, childID, childTitle string) error {
	parentID = strings.TrimSpace(parentID)
	childID = strings.TrimSpace(childID)
	if parentID == "" || childID == "" {
		return nil
	}
	parentDisplay := strings.TrimSpace(parentTitle)
	if parentDisplay == "" {
		parentDisplay = parentID
	}
	childDisplay := strings.TrimSpace(childTitle)
	if childDisplay == "" {
		childDisplay = childID
	}
	operationID := activityOperationID(ctx)
	actor := activityActorFromContext(ctx)
	source := activitySourceFromContext(ctx)
	now := time.Now().UTC()
	return enqueueActivityEvents(ctx, svcCtx, []CreateActivityEventCommand{
		{
			ObjectType: "requirement", ObjectID: parentID, EventType: "requirement_child_linked", ActionType: "relation",
			Actor: actor, OccurredAt: now, Source: source,
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "requirement", Label: "子需求", NewValue: childDisplay}}, DetailTarget: map[string]any{"targetType": "relation", "objectId": childID, "objectType": "requirement"}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", parentID, "requirement_child_linked", childID),
		},
		{
			ObjectType: "requirement", ObjectID: childID, EventType: "requirement_parent_linked", ActionType: "relation",
			Actor: actor, OccurredAt: now, Source: source,
			Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "requirement", Label: "父需求", NewValue: parentDisplay}}, DetailTarget: map[string]any{"targetType": "relation", "objectId": parentID, "objectType": "requirement"}},
			OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", childID, "requirement_parent_linked", parentID),
		},
	})
}

func enqueueRequirementArtifactFinalizedIfFinal(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, artifactID, artifactTitle, artifactType string) error {
	if !strings.EqualFold(strings.TrimSpace(artifactType), types.ArtifactTypeFinal) {
		return nil
	}
	return enqueueRequirementArtifactFinalizedEvent(ctx, svcCtx, requirementID, artifactID, artifactTitle)
}

func enqueueRequirementArtifactFinalizedEvent(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, artifactID, artifactTitle string) error {
	nodeTitle, taskTitle, artifactKind, sourceURL := loadActivityArtifactScopeTitles(ctx, svcCtx, artifactID)
	command := buildRequirementArtifactFinalizedCommand(ctx, requirementID, artifactID, artifactTitle, nodeTitle, taskTitle, artifactKind, sourceURL, activityOperationID(ctx))
	if command == nil {
		return nil
	}
	return enqueueActivityEvent(ctx, svcCtx, *command)
}

func buildRequirementArtifactFinalizedCommand(ctx context.Context, requirementID, artifactID, artifactTitle, nodeTitle, taskTitle, artifactKind, sourceURL, operationID string) *CreateActivityEventCommand {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	title := strings.TrimSpace(artifactTitle)
	if title == "" {
		title = "产物"
	}
	target := map[string]any{"targetType": "artifact", "objectId": strings.TrimSpace(artifactID)}
	if nodeTitle = strings.TrimSpace(nodeTitle); nodeTitle != "" {
		target["nodeTitle"] = nodeTitle
	}
	if taskTitle = strings.TrimSpace(taskTitle); taskTitle != "" {
		target["taskTitle"] = taskTitle
	}
	if strings.EqualFold(strings.TrimSpace(artifactKind), types.ArtifactKindLink) {
		target["artifactKind"] = types.ArtifactKindLink
		if sourceURL = strings.TrimSpace(sourceURL); sourceURL != "" {
			target["sourceUrl"] = sourceURL
		}
	}
	return &CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: "requirement_artifact_finalized", ActionType: "update",
		Actor: activityActorFromContext(ctx), OccurredAt: time.Now().UTC(), Source: activitySourceFromContext(ctx),
		Detail:      &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "artifact", Label: "产物", NewValue: title}}, DetailTarget: target},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, "requirement_artifact_finalized", strings.TrimSpace(artifactID)),
	}
}

func loadActivityArtifactScopeTitles(ctx context.Context, svcCtx *svc.ServiceContext, artifactID string) (nodeTitle, taskTitle, artifactKind, sourceURL string) {
	artifactID = strings.TrimSpace(artifactID)
	if svcCtx == nil || artifactID == "" {
		return "", "", "", ""
	}
	nodeID, workItemID := "", ""
	if svcCtx.TaskArtifactsModel != nil {
		if record, err := svcCtx.TaskArtifactsModel.FindOne(ctx, artifactID); err == nil && record != nil {
			nodeID = strings.TrimSpace(record.RequirementNodeId)
			artifactKind = strings.TrimSpace(record.ArtifactKind)
			if record.SourceUrl.Valid {
				sourceURL = strings.TrimSpace(record.SourceUrl.String)
			}
			if record.WorkItemId.Valid {
				workItemID = strings.TrimSpace(record.WorkItemId.String)
			}
		}
	}
	if (nodeID == "" || workItemID == "" || artifactKind == "" || sourceURL == "") && svcCtx.TaskArtifactRepo != nil {
		if record, err := svcCtx.TaskArtifactRepo.Find(ctx, artifactID); err == nil {
			if nodeID == "" {
				nodeID = strings.TrimSpace(record.RequirementNodeID)
			}
			if workItemID == "" {
				workItemID = strings.TrimSpace(record.WorkItemID)
			}
			if artifactKind == "" {
				artifactKind = strings.TrimSpace(record.ArtifactKind)
			}
			if sourceURL == "" {
				sourceURL = strings.TrimSpace(record.SourceURL)
			}
		}
	}
	if nodeID != "" && svcCtx.RequirementNodesModel != nil {
		if node, err := svcCtx.RequirementNodesModel.FindOne(ctx, nodeID); err == nil && node != nil {
			nodeTitle = strings.TrimSpace(node.Title)
		}
	}
	if workItemID != "" && svcCtx.WorkItemsModel != nil {
		if workItem, err := svcCtx.WorkItemsModel.FindOne(ctx, workItemID); err == nil && workItem != nil {
			taskTitle = strings.TrimSpace(workItem.Title)
		}
	}
	return nodeTitle, taskTitle, artifactKind, sourceURL
}

func isActivityTaskStartedStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "in_progress", "in-progress", "doing", "running", "handling", "active":
		return true
	default:
		return false
	}
}

func shouldEmitTaskStartedActivity(oldStatus, newStatus string, alreadyStarted bool) bool {
	return !alreadyStarted && isActivityTaskStartedStatus(newStatus) && !isActivityTaskStartedStatus(oldStatus)
}

func workItemActivityPriority(wi *model.WorkItems) any {
	if wi == nil {
		return nil
	}
	return emptyActivityStringAsNil(activityExtraField(wi.Extra, "priority", "agent_fields.priority"))
}

func workItemActivityDueDate(wi *model.WorkItems) any {
	if wi == nil {
		return nil
	}
	return emptyActivityStringAsNil(activityExtraField(wi.Extra, "due_date", "dueDate", "deadline"))
}

func projectImplementationStatus(project repo.ProjectRecord) any {
	return emptyActivityStringAsNil(activityExtraField(string(project.Extra), "implementation_status", "implementationStatus"))
}

func bugRootCauseDisplay(raw sql.NullString) any {
	display := strings.TrimSpace(raw.String)
	if !raw.Valid || display == "" {
		return nil
	}
	return display
}

func activityExtraField(raw string, keys ...string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return ""
	}
	for _, key := range keys {
		if value := lookupActivityExtraValue(payload, key); value != "" {
			return value
		}
	}
	return ""
}

func lookupActivityExtraValue(payload map[string]any, key string) string {
	current := any(payload)
	for _, part := range strings.Split(key, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = object[part]
	}
	switch typed := current.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(encoded))
	}
}

type nextRequirementNodeCandidate struct {
	ID       string
	Title    string
	NodeCode string
	RoleKey  string
}

func pickNextVisibleRequirementNodeTitle(candidates []nextRequirementNodeCandidate, enabledRoleKeys map[string]struct{}) string {
	for _, candidate := range candidates {
		if !requirementNodeRoleVisible(candidate.RoleKey, enabledRoleKeys) {
			continue
		}
		if title := strings.TrimSpace(candidate.Title); title != "" {
			return title
		}
		if code := strings.TrimSpace(candidate.NodeCode); code != "" {
			return code
		}
	}
	return ""
}

func loadNextRequirementNodeTitle(ctx context.Context, svcCtx *svc.ServiceContext, requirementID, completedNodeID string, returnNodeID ...bool) string {
	requirementID = strings.TrimSpace(requirementID)
	completedNodeID = strings.TrimSpace(completedNodeID)
	if svcCtx == nil || svcCtx.DefaultDB == nil || requirementID == "" || completedNodeID == "" {
		return ""
	}
	var extraRaw sql.NullString
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(
		"SELECT extra FROM requirements WHERE id = ? AND deleted_at IS NULL",
		requirementID,
	).Scan(&extraRaw).Error; err != nil {
		return ""
	}
	var candidates []nextRequirementNodeCandidate
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT rn.id, rn.title, rn.node_code, r.role_key
		FROM requirement_nodes rn
		JOIN requirement_phases rp ON rp.id = rn.requirement_phase_id AND rp.deleted_at IS NULL
		JOIN requirement_nodes cur ON cur.id = ? AND cur.deleted_at IS NULL
		JOIN requirement_phases curp ON curp.id = cur.requirement_phase_id AND curp.deleted_at IS NULL
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ?
		  AND rn.deleted_at IS NULL
		  AND rn.id <> ?
		  AND lower(trim(rn.status)) NOT IN ('done', 'skipped', 'terminated')
		  AND (
		    rp.phase_order > curp.phase_order
		    OR (rp.phase_order = curp.phase_order AND rn.sort_order > cur.sort_order)
		  )
		ORDER BY rp.phase_order ASC, rn.sort_order ASC
	`, completedNodeID, requirementID, completedNodeID).Scan(&candidates).Error
	if err != nil {
		return ""
	}
	if len(returnNodeID) > 0 && returnNodeID[0] {
		roles := parseEnabledRequirementRoleKeys(extraRaw.String)
		for _, candidate := range candidates {
			if requirementNodeRoleVisible(candidate.RoleKey, roles) {
				return candidate.ID
			}
		}
		return ""
	}
	return pickNextVisibleRequirementNodeTitle(candidates, parseEnabledRequirementRoleKeys(extraRaw.String))
}

// requirementCurrentNodeDisplay 返回需求当前可见节点的展示名，与详情页右侧属性一致：
// 节点标题 → 节点 code（title 为空时退回 code）。
func requirementCurrentNodeDisplay(title, nodeCode string) string {
	if text := strings.TrimSpace(title); text != "" {
		return text
	}
	return strings.TrimSpace(nodeCode)
}

// loadRequirementCurrentVisibleNodeDisplay snapshots the effective requirement status
// for a new activity event. Persisted activities are never recomputed on read.
func loadRequirementCurrentVisibleNodeDisplay(ctx context.Context, svcCtx *svc.ServiceContext, requirementID string) string {
	statuses, err := loadEffectiveRequirementStatuses(ctx, svcCtx, []string{strings.TrimSpace(requirementID)})
	if err != nil {
		return ""
	}
	return statuses[strings.TrimSpace(requirementID)]
}

func emptyActivityStringAsNil(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func sameActivityNullTime(left, right sql.NullTime) bool {
	if left.Valid != right.Valid {
		return false
	}
	if !left.Valid {
		return true
	}
	return left.Time.UTC().Equal(right.Time.UTC())
}

func activityNullTimeDisplay(value sql.NullTime) any {
	if !value.Valid || value.Time.IsZero() {
		return nil
	}
	return value.Time.In(cstTimezone).Format("2006-01-02")
}

// Resolve the operated node's template status, independent of the requirement's
// current position. Node IDs avoid ambiguous titles or codes across phases.
func loadActivityNodeStatus(ctx context.Context, svcCtx *svc.ServiceContext, nodeID, fallback string) (string, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return normalizeActivityRequirementStatus(fallback), nil
	}
	var row struct{ StatusText string }
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
 SELECT COALESCE(NULLIF(BTRIM(tn.status_text), ''), n.title) AS status_text
 FROM requirement_nodes n
 JOIN requirements r ON r.id = n.requirement_id AND r.deleted_at IS NULL
 JOIN requirement_phases p ON p.id = n.requirement_phase_id AND p.deleted_at IS NULL
 LEFT JOIN requirement_template_phases tp ON tp.template_id = r.template_id AND tp.phase_code = p.phase_code AND tp.deleted_at IS NULL
 LEFT JOIN requirement_template_nodes tn ON tn.template_phase_id = tp.id AND tn.node_code = n.node_code AND tn.deleted_at IS NULL
 WHERE n.id = ? AND n.deleted_at IS NULL
 LIMIT 1`, nodeID).Scan(&row).Error
	if err != nil {
		return "", err
	}
	if row.StatusText == "" {
		row.StatusText = fallback
	}
	return normalizeActivityRequirementStatus(row.StatusText), nil
}
