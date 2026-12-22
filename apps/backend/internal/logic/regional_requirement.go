package logic

import (
	"database/sql"
	"errors"
	"fmt"
	"html"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

const (
	regionalTemplateKey       = "ldt_request"
	legacyRegionalTemplateKey = "regional_requirement"
	regionalRequirementType   = "REGIONAL"
	regionalFollowupNode      = "rg_followup"
	regionalPreReleaseNode    = "pre_release_1"
)

type regionalCreateFieldsError struct{ error }

var ErrRegionalReplacementDraftRequired = errors.New("分站需求的关联新建需通过新建表单提交")

func isLegacyRegionalTemplate(template *repo.RequirementTemplate) bool {
	return isRegionalTemplateKey(template.TemplateKey) && template.LegacyRegionalFlow
}

func isRegionalTemplateKey(key string) bool {
	return key == regionalTemplateKey || key == legacyRegionalTemplateKey
}

// Existing requirements retain the lifecycle selected when they were created.
func isRegionalRequirement(row *model.Requirements) bool {
	return row != nil && row.RequirementType == regionalRequirementType
}

var regionalHTMLTag = regexp.MustCompile(`<[^>]*>`)

func regionalDescriptionPresent(description string) bool {
	if strings.Contains(strings.ToLower(description), "<img ") {
		return true
	}
	content := strings.Join(strings.Fields(html.UnescapeString(regionalHTMLTag.ReplaceAllString(description, " "))), " ")
	return content != "" && content != "需求背景 初步方案" &&
		content != "背景 原始需求： 要解决的问题： 初步方案 计划怎么解决：（1～2 句话）"
}

func validateRegionalSites(sites []string, required bool) error {
	if slices.Contains(sites, "NONE") {
		return fmt.Errorf("分站需求的所属站点不能选择「不涉及」")
	}
	if required && len(sites) == 0 {
		return fmt.Errorf("所属站点为必填，至少保留 1 个站点")
	}
	return review.ValidateSites(sites, false)
}

func patchRegionalFields(info types.RegionalRequirementFields, patch *types.RegionalRequirementFields) (types.RegionalRequirementFields, []ActivityFieldChange, error) {
	if patch == nil {
		return info, nil, nil
	}
	fields := []struct {
		key, label string
		prev       **string
		next       *string
		options    []string
	}{
		{"publicity", "是否宣发", &info.Publicity, patch.Publicity, []string{"是", "否", "暂定"}},
		{"operations", "运营需求", &info.Operations, patch.Operations, []string{"是", "否"}},
		{"source", "需求来源", &info.Source, patch.Source, []string{"高层", "运营", "商务", "合规", "其他"}},
		{"collaborationTeam", "协作团队", &info.CollaborationTeam, patch.CollaborationTeam, []string{"分站团队", "主站（外部团队）"}},
		{"plannedCompletionDate", "计划完成时间", &info.PlannedCompletionDate, patch.PlannedCompletionDate, nil},
	}
	var changes []ActivityFieldChange
	for _, field := range fields {
		if field.next == nil {
			continue
		}
		next := strings.TrimSpace(*field.next)
		if next != "" && field.options != nil && !slices.Contains(field.options, next) {
			return info, nil, fmt.Errorf("%s选项无效", field.label)
		}
		if next != "" && field.key == "plannedCompletionDate" {
			date, err := time.Parse(time.DateOnly, next)
			if err != nil || date.Year() < 1 {
				return info, nil, fmt.Errorf("计划完成时间须为 YYYY-MM-DD")
			}
		}
		var before string
		if *field.prev != nil {
			before = **field.prev
		}
		if before == next {
			continue
		}
		changes = append(changes, ActivityFieldChange{Field: field.key, Label: field.label, OldValue: before, NewValue: next})
		*field.prev = nil
		if next != "" {
			*field.prev = &next
		}
	}
	return info, changes, nil
}

func (l *LifecycleAPILogic) resolveRegionalPlaceholderProject(req *types.LifecycleCreateRequirementRequest) (string, error) {
	spaceID := strings.TrimSpace(req.SpaceID)
	if businessID := strings.TrimSpace(req.LeadBusinessID); businessID != "" && l.svcCtx.BusinessRepo != nil {
		business, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID)
		if err != nil {
			return "", err
		}
		spaceID = firstNonEmpty(business.SpaceID, spaceID)
	}
	if err := ensureCallerMayCreateInSpace(l.ctx, l.svcCtx, spaceID); err != nil {
		return "", err
	}
	ownership, found, err := resolveOrCreatePlaceholderOwnership(l.ctx, l.svcCtx.DefaultDB, spaceID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", errUnknownSpaceOrPlaceholderMissing(l.ctx, l.svcCtx.DefaultDB, spaceID)
	}
	return ownership.ProjectID, nil
}

type regionalFlowNode struct {
	ID, Code, Title, Status string
	Protected               bool
}

var regionalControls = []struct{ key, label, node string }{
	{"assessment", "需求评估", "rg_assess"},
	{"localReview", "本地审核", "rg_local_review"},
	{"development", "研发流程", regionalFollowupNode},
	{"preRelease", "预发验证", regionalPreReleaseNode},
	{"localAcceptance", "本地验收", "rg_accept"},
}

var regionalDevelopmentNodes = []string{"research_1", "review_1", "scheduling_1", "implement_1", "test_1", regionalPreReleaseNode, "release_1"}

// Older instances retain their original node codes and rule snapshots.
var legacyRegionalNodeCodes = map[string]string{
	"rg_start": "start_1", "rg_design": "research_1", "rg_review": "review_1", "rg_scheduling": "scheduling_1",
	"rg_develop": "implement_1", "rg_test": "test_1", "rg_pre_release": regionalPreReleaseNode, "rg_release": "release_1",
}

func regionalTemplateNodeCode(code string) string {
	if canonical, exists := legacyRegionalNodeCodes[code]; exists {
		return canonical
	}
	return code
}

func isRegionalDevelopmentNode(code string) bool {
	return slices.Contains(regionalDevelopmentNodes, regionalTemplateNodeCode(code))
}

func loadRegionalFlowNodes(l *LifecycleAPILogic, requirementID string) ([]regionalFlowNode, error) {
	var nodes []regionalFlowNode
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT n.id, n.node_code AS code, n.title, n.status,
			(EXISTS (SELECT 1 FROM work_items w WHERE w.requirement_node_id::text=n.id::text AND w.deleted_at IS NULL
				AND w.status IN ('active','in_progress','success','completed','done'))
			 OR EXISTS (SELECT 1 FROM task_artifacts a WHERE a.requirement_node_id::text=n.id::text AND a.deleted_at IS NULL AND a.status='ACTIVE')
			 OR EXISTS (SELECT 1 FROM requirement_assets a WHERE a.requirement_node_id::text=n.id::text AND a.deleted_at IS NULL)) AS protected
		FROM requirement_nodes n JOIN requirement_phases p ON n.requirement_phase_id=p.id AND p.deleted_at IS NULL
		WHERE n.requirement_id=? AND n.deleted_at IS NULL ORDER BY p.phase_order,n.sort_order
	`, requirementID).Scan(&nodes).Error
	return nodes, err
}

func regionalFlowControlsFor(nodes []regionalFlowNode, status string) (map[string]types.RegionalFlowControl, string) {
	indices := make(map[string]int, len(nodes))
	current := len(nodes)
	currentCode := ""
	for i, node := range nodes {
		indices[regionalTemplateNodeCode(node.Code)] = i
		if currentCode == "" && !isNodeTerminal(node.Status) {
			current, currentCode = i, node.Code
		}
	}
	state := make(map[string]types.RegionalFlowControl, len(regionalControls))
	followupIndex, exists := indices[regionalFollowupNode]
	development := exists && nodes[followupIndex].Status == "skipped"
	for _, control := range regionalControls {
		index, found := indices[control.node]
		if !found || (control.key == "preRelease" && !development) {
			continue
		}
		node := nodes[index]
		item := types.RegionalFlowControl{Enabled: node.Status != "skipped"}
		switch {
		case status == "SUSPENDED":
			item.DisabledReason = "需求已挂起"
		case status == "DONE":
			item.DisabledReason = "需求已完成"
		case status == "TERMINATED":
			item.DisabledReason = "需求已终止"
		case control.key == "development":
			item.Enabled = development
			if development {
				for _, candidate := range nodes {
					if isRegionalDevelopmentNode(candidate.Code) && (candidate.Status == "done" || candidate.Protected) {
						item.DisabledReason = "研发节点已有进行中的任务、已完成任务或产物，不可关闭"
						break
					}
				}
			} else if node.Status == "done" || node.Protected {
				item.DisabledReason = "「进行中」已有进行中的任务、已完成任务或产物，不可开启研发流程"
			}
		case item.Enabled && (node.Status == "done" || node.Protected):
			item.DisabledReason = "「" + node.Title + "」已完成或已有任务进展，不可关闭"
		case !item.Enabled && index < current && !canRestoreRegionalEarlyStep(nodes, index):
			item.DisabledReason = "位于当前节点之前，不可开启"
		}
		if control.key == "development" {
			item.Enabled = development
		}
		state[control.key] = item
	}
	return state, currentCode
}

func canRestoreRegionalEarlyStep(nodes []regionalFlowNode, index int) bool {
	switch nodes[index].Code {
	case "rg_assess", "rg_local_review":
		return !slices.ContainsFunc(nodes[index+1:], func(node regionalFlowNode) bool {
			return node.Status == "done" || node.Protected
		})
	default:
		return false
	}
}

func planRegionalFlow(nodes []regionalFlowNode, status string, change *types.RegionalFlowChange, skipPreRelease bool) (map[string]string, error) {
	controls, _ := regionalFlowControlsFor(nodes, status)
	control, exists := controls[change.Control]
	if !exists || change.Enabled == nil {
		return nil, fmt.Errorf("流程开关无效或当前不可用")
	}
	if control.Enabled == *change.Enabled {
		return nil, nil
	}
	if control.DisabledReason != "" {
		return nil, fmt.Errorf("%s", control.DisabledReason)
	}
	next := "skipped"
	if *change.Enabled {
		next = "pending"
	}
	if change.Control != "development" {
		for _, def := range regionalControls {
			if def.key == change.Control {
				for _, node := range nodes {
					if regionalTemplateNodeCode(node.Code) == def.node {
						return map[string]string{node.Code: next}, nil
					}
				}
			}
		}
	}
	plan := make(map[string]string, len(regionalDevelopmentNodes)+1)
	for _, node := range nodes {
		if !isRegionalDevelopmentNode(node.Code) {
			continue
		}
		plan[node.Code] = next
		if *change.Enabled && skipPreRelease && regionalTemplateNodeCode(node.Code) == regionalPreReleaseNode {
			plan[node.Code] = "skipped"
		}
	}
	plan[regionalFollowupNode] = "pending"
	if *change.Enabled {
		plan[regionalFollowupNode] = "skipped"
	}
	return plan, nil
}

func (l *LifecycleAPILogic) patchRegionalLifecycle(id string, req *types.LifecyclePatchRequirementRequest) (*types.LifecycleRequirement, error) {
	remaining := *req
	remaining.RegionalFlowChange, remaining.RegionalSuspended = nil, nil
	if !reflect.DeepEqual(remaining, types.LifecyclePatchRequirementRequest{}) || (req.RegionalFlowChange != nil && req.RegionalSuspended != nil) {
		return nil, fmt.Errorf("流程操作需单独提交")
	}
	row, extra, err := l.loadRequirementRowWithLock(id, true)
	if err != nil {
		return nil, err
	}
	if !isRegionalRequirement(row) {
		return nil, fmt.Errorf("仅分站需求支持此操作")
	}
	beforeStatus := row.Status
	eventType := "requirement_regional_flow_changed"
	var nodeTitle string
	var changes []ActivityFieldChange
	if req.RegionalSuspended != nil {
		if err := l.ensureRequirementLifecyclePermission(row); err != nil {
			return nil, err
		}
		if beforeStatus != "ACTIVE" && beforeStatus != "SUSPENDED" {
			return nil, fmt.Errorf("仅进行中或挂起的分站需求支持此操作")
		}
		if *req.RegionalSuspended == (beforeStatus == "SUSPENDED") {
			return l.buildRequirementDetailFromID(id)
		}
		row.Status, eventType = "SUSPENDED", "requirement_regional_suspended"
		if !*req.RegionalSuspended {
			row.Status, eventType = "ACTIVE", "requirement_regional_resumed"
		}
		if row.CurrentVisibleNodeId.Valid {
			node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, row.CurrentVisibleNodeId.String)
			if err != nil {
				return nil, err
			}
			nodeTitle = node.Title
		}
	} else {
		if err := l.ensureRequirementModifiableRow(id, row); err != nil {
			return nil, err
		}
		nodes, err := loadRegionalFlowNodes(l, id)
		if err != nil {
			return nil, err
		}
		plan, err := planRegionalFlow(nodes, row.Status, req.RegionalFlowChange, extra.RegionalSkipPreRelease)
		if err != nil {
			return nil, err
		}
		if len(plan) == 0 {
			return l.buildRequirementDetailFromID(id)
		}
		now := time.Now()
		opened := make(map[string]bool)
		for _, item := range nodes {
			next, ok := plan[item.Code]
			if !ok || item.Status == next {
				continue
			}
			node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, item.ID)
			if err != nil {
				return nil, err
			}
			node.Status, node.UpdatedAt = next, now
			node.CompletedAt = sql.NullTime{Time: now, Valid: next == "skipped"}
			if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
				return nil, err
			}
			card := extra.Cards[item.Code]
			card.Status, card.RunCompleted = types.LifecycleCardStatus(next), false
			extra.Cards[item.Code] = card
			l.publishRequirementNodeWebhookEventAfterCommitAsync(row, node, "node.status_changed")
			if next == "pending" {
				opened[item.Code] = true
			}
		}
		if req.RegionalFlowChange.Control == "preRelease" {
			extra.RegionalSkipPreRelease = !*req.RegionalFlowChange.Enabled
		}
		for _, control := range regionalControls {
			if control.key == req.RegionalFlowChange.Control {
				changes = []ActivityFieldChange{{Field: control.key, Label: control.label, OldValue: !*req.RegionalFlowChange.Enabled, NewValue: *req.RegionalFlowChange.Enabled}}
			}
		}
		row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
		if len(opened) > 0 {
			if err := l.syncRuleTasksFromMembersDelta(id, nil, extra.Members, func(code, _ string) bool {
				return opened[code]
			}); err != nil {
				return nil, err
			}
		}
	}
	row.UpdatedAt = time.Now()
	if err := l.saveRequirementExtra(row, extra); err != nil {
		return nil, err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return nil, err
	}
	if req.RegionalFlowChange != nil {
		l.autoCompleteRequirementWhenAllCardsDone(id, row, extra)
		refreshCurrentVisibleNode(l.ctx, l.svcCtx, id)
	}
	if err := l.enqueueRegionalActivity(id, eventType, nodeTitle, changes); err != nil {
		return nil, err
	}
	out, err := l.buildRequirementDetailFromID(id)
	if err != nil {
		return nil, err
	}
	l.publishRequirementWebhookEventAfterCommitAsync(*out, "requirement.updated")
	return out, nil
}

func (l *LifecycleAPILogic) enqueueRegionalActivity(id, eventType, nodeTitle string, changes []ActivityFieldChange) error {
	now := time.Now()
	return enqueueActivityEvents(l.ctx, l.svcCtx, []CreateActivityEventCommand{{
		ObjectType: "requirement", ObjectID: id, EventType: eventType, ActionType: "update",
		Actor: activityActorFromContext(l.ctx), OccurredAt: now, Source: activitySourceFromContext(l.ctx),
		Detail:      &ActivityEventDetailInput{Changes: changes, DetailTarget: map[string]any{"nodeTitle": nodeTitle}},
		OperationID: activityOperationID(l.ctx), DedupeKey: fmt.Sprintf("regional:%s:%d", id, now.UnixNano()),
	}})
}

var ErrRegionalTaskRule = errors.New("分站任务操作受限")

func regionalSingleDateNode(code string) bool {
	return code == "rg_assess" || code == "rg_local_review"
}

func sameRegionalScheduleDay(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	start, left := types.ParseTimeISO(a)
	end, right := types.ParseTimeISO(b)
	zone := time.FixedZone("UTC+8", 8*60*60)
	return left == nil && right == nil && start.In(zone).Format(time.DateOnly) == end.In(zone).Format(time.DateOnly)
}

func normalizeRegionalTaskSchedule(req *types.PatchWorkItemRequest) error {
	if req.EstimateDays.Set && !req.EstimateDays.Null {
		return fmt.Errorf("%w：此节点不估时", ErrRegionalTaskRule)
	}
	if req.PlannedStartAt.Set && req.PlannedEndAt.Set &&
		(req.PlannedStartAt.Null != req.PlannedEndAt.Null || !sameRegionalScheduleDay(req.PlannedStartAt.Value, req.PlannedEndAt.Value)) {
		return fmt.Errorf("%w：此节点只支持单日排期", ErrRegionalTaskRule)
	}
	if req.PlannedStartAt.Set && !req.PlannedEndAt.Set {
		req.PlannedEndAt = req.PlannedStartAt
	} else if req.PlannedEndAt.Set && !req.PlannedStartAt.Set {
		req.PlannedStartAt = req.PlannedEndAt
	}
	return nil
}

func (s *WorkItemService) validateRegionalTaskNode(row *model.Requirements, nodeID string, advancing bool) (*model.RequirementNodes, error) {
	node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if node.DeletedAt.Valid || node.RequirementId != row.Id || node.SkipTaskGeneration || node.Status == "skipped" || node.Status == "terminated" {
		return nil, fmt.Errorf("%w：此节点不能操作任务", ErrRegionalTaskRule)
	}
	if advancing {
		if !row.CurrentVisibleNodeId.Valid || row.CurrentVisibleNodeId.String != nodeID || isNodeTerminal(node.Status) {
			return nil, fmt.Errorf("%w：仅当前节点可推进任务", ErrRegionalTaskRule)
		}
		if err := ensureRequirementOwnershipResolved(s.ctx, s.svcCtx.DefaultDB, row); err != nil {
			return nil, fmt.Errorf("%w：%v", ErrRegionalTaskRule, err)
		}
	}
	return node, nil
}

func (s *WorkItemService) validateRegionalTaskReopen(row *model.Requirements, node *model.RequirementNodes) error {
	if node.Status != "done" {
		return fmt.Errorf("%w：仅当前或已完成的节点可取消任务完成", ErrRegionalTaskRule)
	}
	nodes, err := loadRegionalFlowNodes(NewLifecycleAPILogic(s.ctx, s.svcCtx), row.Id)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(nodes, func(candidate regionalFlowNode) bool { return candidate.ID == node.Id })
	if index < 0 || slices.ContainsFunc(nodes[:index], func(candidate regionalFlowNode) bool {
		return !isNodeTerminal(candidate.Status)
	}) || slices.ContainsFunc(nodes[index+1:], func(candidate regionalFlowNode) bool {
		return candidate.Status == "done" || candidate.Protected
	}) {
		return fmt.Errorf("%w：已有其他节点进展，请使用回滚节点", ErrRegionalTaskRule)
	}
	return nil
}

func (s *WorkItemService) checkRegionalMinimumTasks(nodeID string) error {
	count, err := s.svcCtx.WorkItemsModel.Count(s.ctx, model.WorkItemsFilter{RequirementNodeID: nodeID, ExcludeWorkItemType: review.WorkItemTypeReview})
	if err != nil {
		return err
	}
	if count <= 1 {
		return fmt.Errorf("%w：节点至少保留 1 项任务", ErrRegionalTaskRule)
	}
	return nil
}
