package logic

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sort"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	reqsource "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

var agentRequirementGroupFields = map[string]struct{}{
	"lead_business": {}, "initiator_business": {}, "complexity": {}, "workflow_status": {}, "entered_workflow_status": {},
}

func (n *normalizedAgentRequirementListRequest) hasStatisticsDimensions() bool {
	return n.Filter != nil || n.EnteredStages != nil || len(n.SpaceIDs) > 0 || len(n.Complexities)+len(n.WorkflowStatuses)+len(n.GroupBy)+len(n.LeadBusinessIDs)+len(n.InitiatorBusinessIDs) > 0
}

func normalizeAgentRequirementStatistics(req *types.AgentRequirementListRequest, n *normalizedAgentRequirementListRequest) error {
	if req.AllVisibleSpaces && (n.SpaceID != "" || len(req.SpaceIDs) > 0) {
		return fmt.Errorf("%w: all_visible_spaces cannot be combined with space_id", ErrAgentValidation)
	}
	var err error
	if req.GroupBy != nil {
		allowed := map[string]struct{}{}
		for key := range agentRequirementGroupFields {
			allowed[key] = struct{}{}
		}
		resource, _ := getQueryResource("requirement")
		for _, field := range resource.Fields {
			if field.Capability.Groupable {
				allowed[field.Key] = struct{}{}
			}
		}
		n.GroupBy, err = normalizeAgentRequirementListValues(req.GroupBy, allowed, 3, "group_by")
		if err != nil {
			return err
		}
	}
	if req.Complexities != nil {
		n.Complexities, err = normalizeAgentRequirementListValues(req.Complexities, map[string]struct{}{"L1": {}, "L2": {}, "L3": {}, "L4": {}}, 4, "complexities")
		if err != nil {
			return err
		}
	}
	if req.WorkflowStatuses != nil {
		if len(req.WorkflowStatuses) == 0 || len(req.WorkflowStatuses) > 30 {
			return fmt.Errorf("%w: workflow_statuses must contain 1 to 30 values", ErrAgentValidation)
		}
		for _, s := range req.WorkflowStatuses {
			value, err := normalizeOptionalAgentRequirementListText(&s, 100, "workflow_statuses")
			if err != nil {
				return err
			}
			switch value {
			case "已完成":
				value = "completed"
			case "已终止":
				value = "terminated"
			default:
				value = requirementstatus.Normalize(value)
			}
			n.WorkflowStatuses = append(n.WorkflowStatuses, value)
		}
	}
	for _, f := range []struct {
		name   string
		input  []string
		output *[]string
	}{
		{"lead_business_ids", req.LeadBusinessIDs, &n.LeadBusinessIDs},
		{"initiator_business_ids", req.InitiatorBusinessIDs, &n.InitiatorBusinessIDs},
	} {
		if f.input == nil {
			continue
		}
		if len(f.input) == 0 || len(f.input) > 100 {
			return fmt.Errorf("%w: %s must contain 1 to 100 UUIDs", ErrAgentValidation, f.name)
		}
		for _, s := range f.input {
			parsed, err := uuid.Parse(strings.TrimSpace(s))
			if err != nil {
				return fmt.Errorf("%w: %s must contain UUIDs", ErrAgentValidation, f.name)
			}
			*f.output = append(*f.output, parsed.String())
		}
	}
	if req.SpaceIDs != nil {
		if n.SpaceID != "" || len(req.SpaceIDs) == 0 || len(req.SpaceIDs) > 100 {
			return fmt.Errorf("%w: space_ids requires 1 to 100 UUIDs and cannot combine with space_id", ErrAgentValidation)
		}
		for _, id := range req.SpaceIDs {
			parsed, e := uuid.Parse(id)
			if e != nil {
				return fmt.Errorf("%w: space_ids must contain UUIDs", ErrAgentValidation)
			}
			n.SpaceIDs = append(n.SpaceIDs, parsed.String())
		}
	}
	if req.Filter != nil {
		count := 0
		filter, e := agentStatisticsFilter(*req.Filter, 0, &count)
		if e != nil {
			return e
		}
		n.Filter = &filter
	}
	if req.EnteredStages != nil {
		n.EnteredFrom, err = normalizeOptionalAgentRequirementListDate(&req.EnteredStages.From, "entered_stages.from")
		if err != nil {
			return err
		}
		n.EnteredTo, err = normalizeOptionalAgentRequirementListDate(&req.EnteredStages.To, "entered_stages.to")
		if err != nil {
			return err
		}
		if n.EnteredFrom.After(*n.EnteredTo) {
			return fmt.Errorf("%w: entered_stages.from must not exceed to", ErrAgentValidation)
		}
		if len(req.EnteredStages.Statuses) == 0 || len(req.EnteredStages.Statuses) > 30 {
			return fmt.Errorf("%w: entered_stages.statuses requires 1 to 30 values", ErrAgentValidation)
		}
		stages := *req.EnteredStages
		stages.Statuses = nil
		for _, v := range req.EnteredStages.Statuses {
			v = strings.TrimSpace(v)
			if v == "" {
				return fmt.Errorf("%w: entered stage cannot be empty", ErrAgentValidation)
			}
			stages.Statuses = append(stages.Statuses, agentStatisticsStage(v))
		}
		n.EnteredStages = &stages
	}
	for _, key := range n.GroupBy {
		if key == "entered_workflow_status" && n.EnteredStages == nil {
			return fmt.Errorf("%w: entered_workflow_status requires entered_stages", ErrAgentValidation)
		}
	}
	if n.hasStatisticsDimensions() && (!n.SummaryOnly || n.UserID != "") {
		return fmt.Errorf("%w: dimension statistics requires summary_only=true and does not support user_id", ErrAgentValidation)
	}
	return nil
}

// Reuse the list's authorization/filter query and the UI's workflow projection.
// Only aggregate cells cross the database boundary; no requirement bodies are loaded.
func (l *AgentMCPLogic) agentRequirementStatistics(n *normalizedAgentRequirementListRequest) (*types.AgentListSummary, error) {
	if !l.directAgentRequirementListEligible(n) {
		return nil, fmt.Errorf("requirement statistics database or permission scope is unavailable")
	}
	query, err := l.directAgentRequirementListQuery(n, l.svcCtx.DefaultDB)
	if err != nil {
		return nil, err
	}
	ql := NewSearchQueryLogic(l.ctx, l.svcCtx)
	resource, _ := getQueryResource("requirement")
	if n.Filter != nil {
		state := newQueryBuildState(resource)
		request := &QuerySearchRequest{Entity: "requirement", Filter: *n.Filter, SpaceID: n.SpaceID, SpaceIDs: n.SpaceIDs}
		state.request = request
		if e := ql.validateRequestKeys(request, state); e != nil {
			return nil, fmt.Errorf("%w: %v", ErrAgentValidation, e)
		}
		condition, args, e := ql.buildFilterSQL(n.Filter, state)
		if e != nil {
			return nil, fmt.Errorf("%w: %v", ErrAgentValidation, e)
		}
		sub := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements r").Select("r.id")
		for _, j := range state.joinList() {
			sub = sub.Joins(j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On)
		}
		if condition != "" {
			sub = sub.Where(condition, args...)
		}
		query = query.Where("r.id IN (?)", sub)
	}

	expressions := map[string]string{"complexity": "COALESCE(NULLIF(r.info_review_complexity, ''), '')", "entered_workflow_status": "stats_entry.stage"}
	needed := map[string]bool{}
	for _, key := range n.GroupBy {
		needed[key] = true
	}
	if len(n.WorkflowStatuses) > 0 {
		needed["workflow_status"] = true
	}
	if len(n.LeadBusinessIDs) > 0 {
		needed["lead_business"] = true
	}
	if len(n.InitiatorBusinessIDs) > 0 {
		needed["initiator_business"] = true
	}
	if needed["workflow_status"] {
		resolved, err := (reqsource.CurrentVisibleNodeResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
		if err != nil {
			return nil, err
		}
		for _, j := range resolved.Joins {
			query = query.Joins(j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On)
		}
		expressions["workflow_status"] = "COALESCE(" + resolved.Expression + ", '')"
	}
	labels := map[string]string{}
	for _, f := range []struct{ key, column, role string }{
		{"lead_business", "r.lead_business_id", model.RequirementBusinessTypeLead},
		{"initiator_business", "r.business_id", model.RequirementBusinessTypeInitiator},
	} {
		if !needed[f.key] {
			continue
		}
		expr := f.column
		if l.svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable() {
			expr = reqsource.RequirementBusinessLineScalar("r", f.role)
		}
		expressions[f.key] = "COALESCE((" + expr + ")::text, '')"
		alias := "stats_" + f.key
		query = query.Joins("LEFT JOIN business " + alias + " ON " + alias + ".id::text = (" + expr + ")::text AND " + alias + ".deleted_at IS NULL")
		labels[f.key] = "COALESCE(NULLIF(" + alias + ".name, ''), NULLIF((" + expr + ")::text, ''), '未归属')"
	}
	if len(n.Complexities) > 0 {
		query = query.Where(expressions["complexity"]+" IN ?", n.Complexities)
	}
	if len(n.WorkflowStatuses) > 0 {
		query = query.Where(expressions["workflow_status"]+" IN ?", n.WorkflowStatuses)
	}
	if len(n.LeadBusinessIDs) > 0 {
		query = query.Where(expressions["lead_business"]+" IN ?", n.LeadBusinessIDs)
	}
	if len(n.InitiatorBusinessIDs) > 0 {
		query = query.Where(expressions["initiator_business"]+" IN ?", n.InitiatorBusinessIDs)
	}

	columns := []string{}
	group := []string{}
	selectArgs := []any{}
	generic := map[string]bool{}
	for i, key := range n.GroupBy {
		expr, ok := expressions[key]
		if !ok {
			var args []any
			expr, args, err = ql.viewGroupExpression(&QuerySearchRequest{Entity: "requirement", SpaceID: n.SpaceID, SpaceIDs: n.SpaceIDs}, resource, key)
			if err != nil {
				return nil, fmt.Errorf("%w: %v", ErrAgentValidation, err)
			}
			selectArgs = append(selectArgs, args...)
			generic[key] = true
		}
		columns = append(columns, expr+" AS g"+strconv.Itoa(i))
		group = append(group, strconv.Itoa(len(columns)))
		if label, ok := labels[key]; ok {
			columns = append(columns, label+" AS label"+strconv.Itoa(i))
			group = append(group, strconv.Itoa(len(columns)))
		}
	}
	var statusCells []agentStatusPriorityCount
	var cells []map[string]any
	if n.EnteredStages != nil {
		statusCells, cells, err = agentHistoricalStatistics(query, n, columns, selectArgs)
		if err != nil {
			return nil, err
		}
	} else {
		if err := query.Session(&gorm.Session{}).Select("r.status AS status, r.priority AS priority, COUNT(DISTINCT r.id) AS count").Group("r.status, r.priority").Scan(&statusCells).Error; err != nil {
			return nil, err
		}
		if len(n.GroupBy) > 0 {
			columns = append(columns, "COUNT(DISTINCT r.id) AS count")
			groupColumns := []clause.Column{}
			for _, v := range group {
				groupColumns = append(groupColumns, clause.Column{Name: v, Raw: true})
			}
			if err := query.Session(&gorm.Session{}).Select(strings.Join(columns, ", "), selectArgs...).Clauses(clause.GroupBy{Columns: groupColumns}).Limit(1001).Scan(&cells).Error; err != nil {
				return nil, err
			}
		}
	}
	result := agentRequirementListSummary(statusCells)
	result.GroupBy = n.GroupBy
	result.CountBasis = "当前字段筛选；每个分组按需求ID去重；多值字段按值集合组合归组；total为全部匹配需求的去重数。"
	if n.EnteredStages != nil {
		result.CountBasis = "按持久化状态流转事件发生时间筛选，日期含首尾日（UTC+8）；同需求重复进入同阶段只计一次，不要求目前仍在该阶段。分组中的业务线、复杂度等为当前值。各历史阶段可重复包含同一需求，阶段数不可相加作为总数；total为跨阶段去重需求数。历史事件未留存或没有明确状态快照的记录不推测补算。"
	}
	if len(n.GroupBy) == 0 {
		return result, nil
	}
	if len(cells) > 1000 {
		return nil, fmt.Errorf("%w: more than 1000 aggregate groups; narrow dates or grouping dimensions", ErrAgentValidation)
	}
	dicts := map[string]map[string]string{}
	for i, key := range n.GroupBy {
		if generic[key] {
			nodes := []QueryGroupNode{}
			for _, c := range cells {
				values := []string{}
				if err := json.Unmarshal([]byte(fmt.Sprint(c["g"+strconv.Itoa(i)])), &values); err != nil {
					return nil, err
				}
				nodes = append(nodes, QueryGroupNode{Key: key, Value: values})
			}
			_, labels, e := ql.finishViewGroups(resource, []string{key}, nodes)
			if e != nil {
				return nil, e
			}
			dicts[key] = labels[key]
		}
	}
	for _, c := range cells {
		count, e := strconv.Atoi(fmt.Sprint(c["count"]))
		if e != nil {
			return nil, e
		}
		row := types.AgentSummaryGroup{Count: count, Dimensions: map[string]types.AgentSummaryDimension{}}
		for i, key := range n.GroupBy {
			v := fmt.Sprint(c["g"+strconv.Itoa(i)])
			label := v
			if labelValue, ok := c["label"+strconv.Itoa(i)]; ok {
				label = fmt.Sprint(labelValue)
			}
			if generic[key] {
				values := []string{}
				if err := json.Unmarshal([]byte(v), &values); err != nil {
					return nil, err
				}
				names := []string{}
				for _, value := range values {
					name := dicts[key][value]
					if name == "" {
						name = value
					}
					names = append(names, name)
				}
				label = strings.Join(names, " / ")
				if len(values) == 1 {
					v = values[0]
				}
				if len(values) == 0 {
					v = ""
				}
			}
			if v == "" {
				label = "未归属"
			}
			if key == "workflow_status" || key == "entered_workflow_status" {
				if v == "completed" {
					label = "已完成"
				}
				if v == "terminated" {
					label = "已终止"
				}
			}
			row.Dimensions[key] = types.AgentSummaryDimension{Key: v, Label: label}
		}
		result.Groups = append(result.Groups, row)
	}
	sort.Slice(result.Groups, func(i, j int) bool {
		a, _ := json.Marshal(result.Groups[i].Dimensions)
		b, _ := json.Marshal(result.Groups[j].Dimensions)
		return string(a) < string(b)
	})
	return result, nil
}
