package logic

import (
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/types"
)

const (
	agentViewDefaultLimit = 50
	agentViewMaxLimit     = 100
	// agentViewMaxRowBytes 单行序列化后的上限。视图的列是用户自己配的，
	// 一行里塞进需求正文这种字段完全可能——一次 50 行就能把上下文吃光。
	// 超了就截断并打标，而不是整份拒掉：模型至少还能看到这一行是谁。
	agentViewMaxRowBytes = 2048
)

// SearchAgentViews 列出当前用户可见的保存视图（REQ-3774 F）。
//
// 复用人工侧 QueryViewLogic.List 的可见性逻辑，一行权限判断都不另写。
func (l *AgentMCPLogic) SearchAgentViews(request *types.AgentViewSearchRequest) (*types.AgentViewSearchResponse, error) {
	if request == nil {
		return nil, ErrAgentValidation
	}
	page := request.Page
	if page <= 0 {
		page = 1
	}
	pageSize := agentPageSize(request.PageSize, agentViewDefaultLimit, agentViewMaxLimit)
	result, err := NewQueryViewLogic(l.ctx, l.svcCtx).List(&ListQueryViewsRequest{
		Entity:   strings.TrimSpace(request.Entity),
		Keyword:  strings.TrimSpace(request.Keyword),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, err
	}
	pinned := make(map[string]struct{}, len(result.PinnedViews))
	for _, view := range result.PinnedViews {
		pinned[strings.TrimSpace(view.ID)] = struct{}{}
	}
	response := &types.AgentViewSearchResponse{
		Items:    make([]types.AgentViewSummary, 0, len(result.List)),
		Page:     result.Page,
		PageSize: result.PageSize,
		Total:    result.Total,
	}
	for _, view := range result.List {
		viewID := strings.TrimSpace(view.ID)
		_, isPinned := pinned[viewID]
		response.Items = append(response.Items, types.AgentViewSummary{
			ViewID:     viewID,
			Name:       view.Name,
			Entity:     view.Entity,
			Visibility: view.Visibility,
			Owner:      agentUserRef(view.Creator.ID, view.Creator.Username),
			Pinned:     isPinned,
		})
	}
	return response, nil
}

// RunAgentView 跑一个保存视图，返回它当前的结果（REQ-3774 F）。
//
// 默认按保存定义执行；页面快照共享原生查询鉴权与固定对象范围。
func (l *AgentMCPLogic) RunAgentView(viewID string, request *types.AgentViewRunRequest) (*types.AgentViewRunResult, error) {
	viewID = strings.TrimSpace(viewID)
	if viewID == "" || request == nil {
		return nil, ErrAgentValidation
	}
	// Get 内部做可见性校验：看不见的视图返回错误，不会在这里被静默跑掉。
	view, err := NewQueryViewLogic(l.ctx, l.svcCtx).Get(viewID)
	if err != nil {
		return nil, err
	}
	page := request.Page
	if page <= 0 {
		page = 1
	}
	limit := agentPageSize(request.Limit, agentViewDefaultLimit, agentViewMaxLimit)

	searchRequest := &QuerySearchRequest{
		Entity:   strings.TrimSpace(view.Entity),
		Page:     page,
		PageSize: limit,
		SpaceID:  strings.TrimSpace(view.SpaceID),
	}
	if len(view.Filter) > 0 {
		if err := json.Unmarshal(view.Filter, &searchRequest.Filter); err != nil {
			return nil, fmt.Errorf("%w: view filter is not readable", ErrAgentValidation)
		}
	}
	if len(view.Sort) > 0 {
		// 排序坏掉不该让整个视图跑不出来——它只影响顺序，不影响集合。
		_ = json.Unmarshal(view.Sort, &searchRequest.Sort)
	}
	if err := applyAgentViewSnapshot(searchRequest, view, request.Effective); err != nil {
		return nil, err
	}
	searched, err := NewSearchQueryLogic(l.ctx, l.svcCtx).Search(searchRequest)
	if err != nil {
		return nil, err
	}

	groupKeys := agentViewGroupKeys(view.GroupBy)
	if request.Effective != nil {
		groupKeys = request.Effective.GroupBy
	}
	result := &types.AgentViewRunResult{
		View: types.AgentViewSummary{
			ViewID: strings.TrimSpace(view.ID),
			Name:   view.Name,
			Entity: view.Entity,
			Owner:  agentUserRef(view.Creator.ID, view.Creator.Username),
		},
		Columns:    append([]string(nil), view.Columns...),
		GroupBy:    groupKeys,
		Rows:       make([]map[string]any, 0, len(searched.Items)),
		Page:       searched.Pagination.Page,
		PageSize:   searched.Pagination.PageSize,
		Total:      searched.Pagination.Total,
		NextCursor: searched.Pagination.NextCursor,
	}
	for _, item := range searched.Items {
		result.Rows = append(result.Rows, shapeAgentViewRow(item, view.Columns, groupKeys))
	}
	return result, nil
}

func applyAgentViewSnapshot(req *QuerySearchRequest, view *QueryViewEntity, effective *types.AgentEffectiveView) error {
	spaces := view.SpaceIDs
	if view.Management != nil {
		spaces = queryviews.SourceSpaces(*view.Management, spaces)
	}
	if len(spaces) > 0 {
		req.SpaceIDs = spaces
		req.SpaceID = ""
	}
	if effective != nil {
		var filter QueryFilterNode
		var sort []QuerySort
		if json.Unmarshal(effective.Filter, &filter) != nil || json.Unmarshal(effective.Sort, &sort) != nil {
			return fmt.Errorf("%w: invalid effective filter or sort", ErrAgentValidation)
		}
		req.Filter = filter
		req.Sort = sort
	}
	if view.Management != nil && view.Management.ViewType == "fixed" {
		ids := view.Management.ItemIDs
		if len(ids) == 0 {
			ids = []string{"00000000-0000-0000-0000-000000000000"}
		}
		req.Filter = QueryFilterNode{Logic: "AND", Children: []QueryFilterNode{req.Filter, {Field: "id", Operator: "in", Value: ids}}}
	}
	return nil
}

// agentViewGroupKeys 取出视图的分组键。存的形状是 [{"key":"project"},…]。
func agentViewGroupKeys(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var entries []struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		if key := strings.TrimSpace(entry.Key); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

// shapeAgentViewRow 把一行裁到视图配置的可见列，并附上分组键。
//
// 分组视图在页面上是"分组 → 行"的两层结构；这里摊平成行 + group_key，
// 与工作台看板同一条整形规则：UI 的渲染树不直接外泄给模型。
// agentViewIdentityKeys 是"能认出这是哪一行"的字段。
//
// 只有一份，投影和截断共用：两处各写一份迟早漂，而漂了之后的症状
// （行里没有 id）在返回体上看起来完全正常，不会有任何报错。
var agentViewIdentityKeys = []string{
	"id", "mission_no", "missionNo", "feedback_no", "feedbackNo", "space_id", "spaceId", "requirement_no", "requirementNo", "bug_no", "bugNo", "title", "name",
}

func shapeAgentViewRow(item map[string]any, columns, groupKeys []string) map[string]any {
	row := make(map[string]any, len(columns)+2)
	if len(columns) == 0 {
		// 视图没配可见列时给全量——这是视图自己的语义，不是这里替它做减法。
		for key, value := range item {
			row[key] = value
		}
	} else {
		for _, column := range columns {
			if value, ok := item[column]; ok {
				row[column] = value
				continue
			}
			// 角色列（PM/PD/DEV/QC…）在实体行里没有同名键——页面是从 members 里按角色
			// 现算出来的。2026-09-11 test 实测：视图声明了 PM/PD 两列，50 行里一行都没有这两个键。
			// 这里照页面同一套规则算：声明了的列必须出现，哪怕是空数组。
			if names, ok := agentViewRoleColumnValue(item, column); ok {
				row[column] = names
			}
		}
		// 标识类字段无条件补回来，**不受视图可见列限制**。
		//
		// 视图的 columns 是给 UI 用的可见列，里面从来没有 id——页面自己另有行 key，
		// 不需要把 id 显示给人看。照搬 columns 做投影就把 id 一起滤掉了，
		// 于是模型跑完视图拿到一堆行却没有任何稳定标识，对其中任何一条都做不了
		// 后续动作（读详情、改状态）——而"从晨会看板挑一条继续处理"正是这个工具的用途。
		// 2026-09-10 在 test 上实测踩到：跑「安全验收」视图，23 列里一个 id 都没有。
		for _, key := range agentViewIdentityKeys {
			if _, already := row[key]; already {
				continue
			}
			if value, ok := item[key]; ok {
				row[key] = value
			}
		}
	}
	if key := agentViewGroupKeyValue(item, groupKeys); key != "" {
		row["group_key"] = key
	}
	// 单行超限就截断并打标。宁可给一行残缺但标注过的数据，
	// 也不要让一个字段把整页上下文吃光——模型看到 truncated 会知道该去读详情。
	if encoded, err := json.Marshal(row); err == nil && len(encoded) > agentViewMaxRowBytes {
		return truncateAgentViewRow(row, columns, groupKeys)
	}
	return row
}

func agentViewGroupKeyValue(item map[string]any, groupKeys []string) string {
	if len(groupKeys) == 0 {
		return ""
	}
	parts := make([]string, 0, len(groupKeys))
	for _, key := range groupKeys {
		parts = append(parts, strings.TrimSpace(fmt.Sprintf("%v", item[key])))
	}
	return strings.Join(parts, " / ")
}

// truncateAgentViewRow 把超长行压成"能认出这是哪一行"的最小集合。
func truncateAgentViewRow(row map[string]any, columns, groupKeys []string) map[string]any {
	shrunk := make(map[string]any, 6)
	// 标识类字段永远保留：截断后至少还能顺着 id 去读详情。
	for _, key := range agentViewIdentityKeys {
		if value, ok := row[key]; ok {
			shrunk[key] = value
		}
	}
	if key, ok := row["group_key"]; ok {
		shrunk["group_key"] = key
	}
	shrunk["truncated"] = true
	_ = columns
	_ = groupKeys
	return shrunk
}

// agentViewRoleKeyAliases 视图列名 → 成员角色键。页面把 PM 列当 PMO/PM 两种角色看（roleConfig.ts），
// QC 列兼容旧的 QCO。列名与角色键都按大小写不敏感比。
var agentViewRoleKeyAliases = map[string][]string{
	"PM":  {"PMO", "PM"},
	"PMO": {"PMO", "PM"},
	"PD":  {"PD"},
	"DEV": {"DEV"},
	"QC":  {"QC", "QCO"},
	"UI":  {"UI"},
	"OPS": {"OPS"},
	"TS":  {"TS"},
}

// agentViewRoleColumnValue 从实体行的 members 里按角色抽人名，返回是否命中"这是一个角色列"。
// 只有列名是已知角色时才算命中；命中但没人时返回空数组，让声明了的列始终出现。
func agentViewRoleColumnValue(item map[string]any, column string) ([]string, bool) {
	roleKeys, ok := agentViewRoleKeyAliases[strings.ToUpper(strings.TrimSpace(column))]
	if !ok {
		return nil, false
	}
	names := make([]string, 0)
	seen := map[string]struct{}{}
	members, _ := item["members"].([]any)
	for _, rawMember := range members {
		member, ok := rawMember.(map[string]any)
		if !ok {
			continue
		}
		memberRole := strings.ToUpper(strings.TrimSpace(agentViewString(member, "roleKey", "role_key")))
		if !agentViewRoleMatches(memberRole, roleKeys) {
			continue
		}
		users, _ := member["users"].([]any)
		for _, rawUser := range users {
			user, ok := rawUser.(map[string]any)
			if !ok {
				continue
			}
			name := agentViewString(user, "username", "userName", "user_name", "userKey", "user_key", "userId", "user_id", "id")
			if name == "" {
				continue
			}
			identity := agentViewString(user, "userId", "user_id", "id", "userKey", "user_key", "username")
			if _, dup := seen[identity]; dup {
				continue
			}
			seen[identity] = struct{}{}
			names = append(names, name)
		}
	}
	return names, true
}

func agentViewRoleMatches(memberRole string, roleKeys []string) bool {
	for _, key := range roleKeys {
		if memberRole == key {
			return true
		}
	}
	return false
}

func agentViewString(source map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := source[key]; ok && value != nil {
			if text := strings.TrimSpace(fmt.Sprintf("%v", value)); text != "" {
				return text
			}
		}
	}
	return ""
}
