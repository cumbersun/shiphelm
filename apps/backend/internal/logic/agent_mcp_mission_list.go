package logic

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gorm.io/gorm"
)

type AgentMissionTrend struct {
	Field  string `json:"field"`
	Bucket string `json:"bucket"`
	From   string `json:"from"`
	To     string `json:"to"`
}
type AgentMissionListRequest struct {
	SpaceID            string             `json:"space_id"`
	SpaceIDs           []string           `json:"space_ids"`
	AllVisibleSpaces   bool               `json:"all_visible_spaces"`
	View               string             `json:"view"`
	Keyword            string             `json:"keyword"`
	Filter             *QueryFilterNode   `json:"filter"`
	Sort               []QuerySort        `json:"sort"`
	Limit              int                `json:"limit"`
	Cursor             string             `json:"cursor"`
	SummaryOnly        bool               `json:"summary_only"`
	DescribeStatistics bool               `json:"describe_statistics"`
	GroupBy            []string           `json:"group_by"`
	Risk               string             `json:"risk"`
	Trend              *AgentMissionTrend `json:"trend"`
}

func missionAnd(nodes ...QueryFilterNode) QueryFilterNode {
	children := []QueryFilterNode{}
	for _, n := range nodes {
		if n.Field != "" || len(n.Children) > 0 {
			children = append(children, n)
		}
	}
	return QueryFilterNode{Logic: "AND", Children: children}
}
func missionLeaf(field, op string, value any) QueryFilterNode {
	return QueryFilterNode{Field: field, Operator: op, Value: value}
}
func missionRiskFilter(risk string, now time.Time) (QueryFilterNode, error) {
	open := missionLeaf("status", "not_equals", "completed")
	today := now.In(missionStatsZone).Format("2006-01-02")
	switch risk {
	case "":
		return QueryFilterNode{}, nil
	case "open":
		return open, nil
	case "overdue":
		return missionAnd(open, missionLeaf("planned_end_at", "lt", today)), nil
	case "due_today":
		return missionAnd(open, missionLeaf("planned_end_at", "equals", today)), nil
	case "due_next_7_days":
		return missionAnd(open, missionLeaf("planned_end_at", "between", []string{today, now.In(missionStatsZone).AddDate(0, 0, 6).Format("2006-01-02")})), nil
	case "unscheduled":
		return missionAnd(open, QueryFilterNode{Logic: "OR", Children: []QueryFilterNode{missionLeaf("planned_start_at", "is_empty", nil), missionLeaf("planned_end_at", "is_empty", nil)}}), nil
	case "unassigned":
		return missionAnd(open, missionLeaf("assignee_user", "is_empty", nil)), nil
	default:
		return QueryFilterNode{}, fmt.Errorf("%w: invalid risk", ErrAgentValidation)
	}
}
func validateMissionFilter(node QueryFilterNode, depth int, count *int) error {
	*count++
	if depth > 6 || *count > 100 {
		return fmt.Errorf("%w: filter exceeds 6 levels or 100 nodes", ErrAgentValidation)
	}
	if len(node.Children) > 0 {
		if node.Field != "" || node.Operator != "" || node.Value != nil || (node.Logic != "AND" && node.Logic != "OR") {
			return fmt.Errorf("%w: invalid filter group", ErrAgentValidation)
		}
		for _, child := range node.Children {
			if err := validateMissionFilter(child, depth+1, count); err != nil {
				return err
			}
		}
	} else if node.Field == "" || node.Operator == "" || node.Logic != "" {
		return fmt.Errorf("%w: filter requires field/operator", ErrAgentValidation)
	}
	return nil
}
func (l *AgentMCPLogic) normalizeMissionList(input *AgentMissionListRequest, now time.Time) (*QuerySearchRequest, error) {
	bad := func(s string) (*QuerySearchRequest, error) { return nil, fmt.Errorf("%w: %s", ErrAgentValidation, s) }
	if input == nil {
		return bad("request is required")
	}
	if input.Limit < 0 || input.Limit > 100 {
		return bad("limit must be 1..100")
	}
	if input.SummaryOnly && input.Cursor != "" {
		return bad("statistics do not accept cursor")
	}
	if !input.SummaryOnly && (len(input.GroupBy) > 0 || input.Trend != nil) {
		return bad("group_by/trend require summary_only")
	}
	if len(input.GroupBy) > 3 {
		return bad("at most 3 group dimensions")
	}
	seen := map[string]bool{}
	for _, key := range input.GroupBy {
		if missionGroupExpressions[key] == "" || seen[key] {
			return bad("unsupported or duplicate group dimension")
		}
		seen[key] = true
	}
	if len(input.SpaceIDs) > 100 {
		return bad("too many spaces")
	}
	if (input.SpaceID != "" && len(input.SpaceIDs) > 0) || (input.AllVisibleSpaces && (input.SpaceID != "" || len(input.SpaceIDs) > 0)) {
		return bad("space scopes are mutually exclusive")
	}
	query := &QuerySearchRequest{Entity: "mission", SpaceID: input.SpaceID, SpaceIDs: append([]string(nil), input.SpaceIDs...), PageSize: input.Limit, Sort: input.Sort}
	if query.PageSize == 0 {
		query.PageSize = 10
	}
	if len(query.Sort) == 0 {
		query.Sort = []QuerySort{{Key: "updated_at", Direction: "desc"}}
	}
	if len(query.Sort) > 3 {
		return bad("at most 3 sorts")
	}
	for _, sort := range query.Sort {
		if sort.Direction != "asc" && sort.Direction != "desc" {
			return bad("sort direction must be asc/desc")
		}
	}
	if query.SpaceID == "" && len(query.SpaceIDs) == 0 && !input.AllVisibleSpaces {
		query.SpaceID = pipedSpaceIDForRead(l.ctx)
		if query.SpaceID == "" {
			return bad("specify a space or use the current page space")
		}
	}
	if input.AllVisibleSpaces && !IsAdminFromCtx(l.ctx) {
		scope, ok := ctxkey.GetListScope(l.ctx)
		if !ok || len(scope.SpaceIDs) == 0 {
			return nil, ErrMissionPermissionDenied
		}
		query.SpaceIDs = append([]string(nil), scope.SpaceIDs...)
	}
	for _, space := range mergeSpaceIDs(query.SpaceID, query.SpaceIDs) {
		if !agentMissionUUID(space) {
			return bad("space IDs must be UUIDs")
		}
	}
	if len(mergeSpaceIDs(query.SpaceID, query.SpaceIDs)) > 0 {
		if err := NewSearchQueryLogic(l.ctx, l.svcCtx).ensureQuerySpacesAuthorized(mergeSpaceIDs(query.SpaceID, query.SpaceIDs)); err != nil {
			return nil, ErrMissionPermissionDenied
		}
	}
	root := QueryFilterNode{}
	if input.Filter != nil {
		count := 0
		if err := validateMissionFilter(*input.Filter, 0, &count); err != nil {
			return nil, err
		}
		root = *input.Filter
	}
	if strings.TrimSpace(input.Keyword) != "" {
		keyword := strings.TrimSpace(input.Keyword)
		match := missionLeaf("title", "contains", keyword)
		if strings.HasPrefix(strings.ToUpper(keyword), "MIS-") && agentMissionNoPattern.MatchString(keyword) {
			id, err := l.resolveAgentMissionRef(keyword)
			if err != nil && !errors.Is(err, model.ErrMissionNotFound) {
				return nil, err
			}
			if id == "" {
				id = "00000000-0000-0000-0000-000000000000"
			}
			match = QueryFilterNode{Logic: "OR", Children: []QueryFilterNode{match, missionLeaf("id", "in", []string{id})}}
		}
		root = missionAnd(root, match)
	}
	relation := ""
	switch input.View {
	case "", "all":
	case "created":
		relation = "mine_created"
	case "participating":
		relation = "mine_participated"
	case "watching":
		relation = "mine_watching"
	default:
		return bad("invalid view")
	}
	if relation != "" {
		root = missionAnd(root, missionLeaf(relation, "equals", true))
	}
	risk, err := missionRiskFilter(input.Risk, now)
	if err != nil {
		return nil, err
	}
	root = missionAnd(root, risk)
	if input.Trend != nil {
		t := input.Trend
		if t.Field != "created_at" && t.Field != "completed_at" && t.Field != "planned_end_at" {
			return bad("unsupported trend time field")
		}
		if t.Bucket != "day" && t.Bucket != "week" && t.Bucket != "month" {
			return bad("invalid trend bucket")
		}
		a, err := time.Parse("2006-01-02", t.From)
		if err != nil {
			return bad("invalid trend from")
		}
		b, err := time.Parse("2006-01-02", t.To)
		if err != nil || b.Before(a) || b.Sub(a) > 3660*24*time.Hour {
			return bad("invalid trend range; maximum 10 years")
		}
		root = missionAnd(root, missionLeaf(t.Field, "between", []string{t.From, t.To}))
	}
	query.Filter = root
	return query, nil
}

func (l *AgentMCPLogic) agentMissionBase(query *QuerySearchRequest) (*gorm.DB, error) {
	ql := NewSearchQueryLogic(l.ctx, l.svcCtx)
	resource, _ := getQueryResource("mission")
	state := newQueryBuildState(resource)
	state.request = query
	if err := ql.validateRequestKeys(query, state); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAgentValidation, err)
	}
	where, args, err := ql.buildFilterSQL(&query.Filter, state)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAgentValidation, err)
	}
	defaults, defaultArgs, err := ql.buildDefaultFilterSQL(query, resource, state)
	if err != nil {
		return nil, err
	}
	where, args = mergeWhereClause(where, args, defaults, defaultArgs)
	sub := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("missions m")
	for _, j := range state.joinList() {
		sub = sub.Joins(j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On)
	}
	if where != "" {
		sub = sub.Where(where, args...)
	}
	// Keep one row per mission before SUM, regardless of multi-value filter joins.
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Table("missions m").Where("m.id IN (?)", sub.Select("m.id")), nil
}

// Emit only valid reusable inputs: omit empty filters/scopes rather than null placeholders.
func missionDrillDown(query *QuerySearchRequest) map[string]any {
	result := map[string]any{}
	if query.SpaceID != "" {
		result["space_id"] = query.SpaceID
	}
	if len(query.SpaceIDs) > 0 {
		result["space_ids"] = query.SpaceIDs
	}
	if query.SpaceID == "" && len(query.SpaceIDs) == 0 {
		result["all_visible_spaces"] = true
	}
	if query.Filter.Field != "" || len(query.Filter.Children) > 0 {
		result["filter"] = query.Filter
	}
	return result
}

func missionStatisticsFields() []map[string]any {
	resource, _ := getQueryResource("mission")
	result := []map[string]any{}
	for _, field := range resource.Fields {
		if !field.Capability.Filterable {
			continue
		}
		ops := []string{}
		for _, op := range field.Capability.Operators {
			ops = append(ops, string(op.Operator))
		}
		result = append(result, map[string]any{"key": field.Key, "label": field.Label, "filterable": true, "groupable": missionGroupExpressions[field.Key] != "", "operators": ops})
	}
	return result
}
func (l *AgentMCPLogic) SearchMissions(input *AgentMissionListRequest) (map[string]any, error) {
	if input == nil {
		return nil, ErrAgentValidation
	}
	if _, err := GetUserIDFromCtx(l.ctx); err != nil {
		return nil, err
	}
	if input.DescribeStatistics {
		copy := *input
		copy.DescribeStatistics = false
		raw, _ := json.Marshal(copy)
		var fields map[string]any
		_ = json.Unmarshal(raw, &fields)
		for key, value := range fields {
			switch v := value.(type) {
			case string:
				if v != "" {
					return nil, fmt.Errorf("%w: describe_statistics must be used alone (%s)", ErrAgentValidation, key)
				}
			case bool:
				if v {
					return nil, ErrAgentValidation
				}
			case float64:
				if v != 0 {
					return nil, ErrAgentValidation
				}
			default:
				if value != nil {
					return nil, ErrAgentValidation
				}
			}
		}
		return map[string]any{"items": []any{}, "statistics_fields": missionStatisticsFields()}, nil
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	query, err := l.normalizeMissionList(input, now)
	if err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	// Build once also validates filter operators for the detail path.
	base, err := l.agentMissionBase(query)
	if err != nil {
		return nil, err
	}
	scope := missionDrillDown(query)
	scope["entity"], scope["view"], scope["risk"], scope["timezone"] = "mission", input.View, input.Risk, "UTC+8"
	result := map[string]any{"items": []any{}, "scope": scope, "as_of": now.UTC().Format(time.RFC3339Nano)}
	if input.SummaryOnly {
		var summary map[string]any
		err := base.Transaction(func(snapshot *gorm.DB) error {
			var e error
			summary, e = l.agentMissionSummary(snapshot, input, now, query)
			return e
		}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
		if err != nil {
			return nil, err
		}
		result["summary"] = summary
		return result, nil
	}

	fingerprintInput := *query
	fingerprintInput.PageSize = 0
	fingerprintInput.Cursor = ""
	encoded, _ := json.Marshal(fingerprintInput)
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(encoded))
	if input.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(input.Cursor)
		if err != nil {
			return nil, ErrContextCursorInvalid
		}
		var cursor struct {
			Cursor      string `json:"cursor"`
			Fingerprint string `json:"fingerprint"`
		}
		if json.Unmarshal(raw, &cursor) != nil || cursor.Cursor == "" || cursor.Fingerprint != fingerprint {
			return nil, ErrContextCursorInvalid
		}
		query.Cursor = cursor.Cursor
	}
	searched, err := NewSearchQueryLogic(l.ctx, l.svcCtx).Search(query)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, item := range searched.Items {
		// Query hydration already supplies display dictionaries; expose only business summary fields.
		row := map[string]any{}
		for _, key := range []string{"id", "spaceId", "missionNo", "title", "status", "priority", "assigneeUserId", "members", "businesses", "iterationId", "estimateDays", "plannedStartAt", "plannedEndAt", "createdBy", "creator", "createdAt", "updatedAt", "completedAt"} {
			if value, ok := item[key]; ok {
				row[key] = value
			}
		}
		if id, ok := item["id"].(string); ok {
			row["url"] = l.svcCtx.ConfPtr().LarkNotify.BoardBaseURL + "/project-space/tasks?spaceId=" + url.QueryEscape(fmt.Sprint(item["spaceId"])) + "&independentTask=" + url.QueryEscape(id)
		}
		items = append(items, row)
	}
	next := ""
	if searched.Pagination.NextCursor != "" {
		raw, _ := json.Marshal(map[string]string{"cursor": searched.Pagination.NextCursor, "fingerprint": fingerprint})
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	result["items"] = items
	result["total"] = searched.Pagination.Total
	result["next_cursor"] = next
	result["has_more"] = searched.Pagination.HasMore
	return result, nil
}
