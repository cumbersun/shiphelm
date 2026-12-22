package logic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"gateai_aicp/apps/backend/internal/model"
)

// filterDictResolveKind 资源解析类型；一种 kind 对应一种查库实现。
type filterDictResolveKind string

const (
	filterDictResolveProject     filterDictResolveKind = "project"
	filterDictResolveBusiness    filterDictResolveKind = "business"
	filterDictResolveRequirement filterDictResolveKind = "requirement"
	filterDictResolveSpace       filterDictResolveKind = "space"
)

// queryViewFilterDictRule 视图侧白名单：是否补全由 (entity, key) 决定。
type queryViewFilterDictRule struct {
	Entity        string
	Key           string
	Desc          string
	ResolveKind   filterDictResolveKind
	PersistOnRead bool // 读路径补全后是否回写旧 query_views.filter
}

// 视图自维护白名单，不改动 queryengine fields.go。
var queryViewFilterDictRules = []queryViewFilterDictRule{
	{
		Entity: "requirement", Key: "project", ResolveKind: filterDictResolveProject,
		PersistOnRead: true,
		Desc:          "需求视图，查询项目，填充 project 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "requirement", Key: "lead_business", ResolveKind: filterDictResolveBusiness,
		PersistOnRead: true,
		Desc:          "需求视图，查询主导业务线，填充 lead_business 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "bug", Key: "project", ResolveKind: filterDictResolveProject,
		PersistOnRead: true,
		Desc:          "Bug 视图，查询项目，填充 project 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "bug", Key: "requirement", ResolveKind: filterDictResolveRequirement,
		PersistOnRead: true,
		Desc:          "Bug 视图，查询关联需求，填充 requirement 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "bug", Key: "primary_business", ResolveKind: filterDictResolveBusiness,
		PersistOnRead: true,
		Desc:          "Bug 视图，查询主导业务线，填充 primary_business 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "bug", Key: "collaborator_business", ResolveKind: filterDictResolveBusiness,
		PersistOnRead: true,
		Desc:          "Bug 视图，查询协作业务线，填充 collaborator_business 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "project", Key: "lead_business", ResolveKind: filterDictResolveBusiness,
		PersistOnRead: true,
		Desc:          "项目视图，查询主导业务线，填充 lead_business 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "project", Key: "initiator_business", ResolveKind: filterDictResolveBusiness,
		PersistOnRead: true,
		Desc:          "项目视图，查询发起业务线，填充 initiator_business 标题；读到旧数据时回写 DB",
	},
	{
		Entity: "project", Key: "collaborator_business", ResolveKind: filterDictResolveBusiness,
		PersistOnRead: true,
		Desc:          "项目视图，查询协作业务线，填充 collaborator_business 标题；读到旧数据时回写 DB",
	},
}

type filterDictRuleKey struct {
	Entity string
	Key    string
}

var (
	filterDictRuleIndexOnce sync.Once
	filterDictRuleIndex     map[filterDictRuleKey]queryViewFilterDictRule
)

func lookupQueryViewFilterDictRule(entity, fieldKey string) (queryViewFilterDictRule, bool) {
	filterDictRuleIndexOnce.Do(func() {
		filterDictRuleIndex = make(map[filterDictRuleKey]queryViewFilterDictRule, len(queryViewFilterDictRules))
		for _, rule := range queryViewFilterDictRules {
			k := filterDictRuleKey{
				Entity: strings.TrimSpace(strings.ToLower(rule.Entity)),
				Key:    strings.TrimSpace(rule.Key),
			}
			filterDictRuleIndex[k] = rule
		}
	})
	rule, ok := filterDictRuleIndex[filterDictRuleKey{
		Entity: strings.TrimSpace(strings.ToLower(entity)),
		Key:    strings.TrimSpace(fieldKey),
	}]
	return rule, ok
}

// hasFilterDictRulesForEntity 判断指定 entity 是否有注册任何 dict 规则。
func hasFilterDictRulesForEntity(entity string) bool {
	lowered := strings.TrimSpace(strings.ToLower(entity))
	for _, rule := range queryViewFilterDictRules {
		if strings.TrimSpace(strings.ToLower(rule.Entity)) == lowered {
			return true
		}
	}
	return false
}

type filterDictResolverFunc func(ids []string) (map[string]string, error)

// filterDictResolvers 按 ResolveKind 注册查库实现（无 field if/else）。
func (l *QueryViewLogic) filterDictResolvers() map[filterDictResolveKind]filterDictResolverFunc {
	return map[filterDictResolveKind]filterDictResolverFunc{
		filterDictResolveProject:     l.resolveProjectFilterDictNames,
		filterDictResolveBusiness:    l.resolveBusinessFilterDictNames,
		filterDictResolveRequirement: l.resolveRequirementFilterDictNames,
		filterDictResolveSpace:       l.resolveSpaceFilterDictNames,
	}
}

// enrichQueryViewFilterDicts 按视图 entity + 白名单为 filter 树补全叶子 dicts。
// shouldPersist：本轮是否有 PersistOnRead=true 的规则发生了补全（仅读路径回写用）。
func (l *QueryViewLogic) enrichQueryViewFilterDicts(entity, filterJSON string) (enriched string, changed, shouldPersist bool, err error) {
	raw := strings.TrimSpace(filterJSON)
	if raw == "" || raw == "{}" || raw == "null" {
		return "{}", false, false, nil
	}

	// 如果该 entity 没有任何注册的 dict 规则，直接原样返回，避免
	// QueryFilterNode 的 json.Unmarshal/Marshal round-trip 静默丢弃未知字段。
	if !hasFilterDictRulesForEntity(entity) {
		return raw, false, false, nil
	}

	var root QueryFilterNode
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return "", false, false, fmt.Errorf("invalid filter: %w", err)
	}

	missingByKind := map[filterDictResolveKind]map[string]struct{}{}
	collectMissingFilterDictIDs(entity, &root, missingByKind)
	if len(missingByKind) == 0 {
		out, mErr := json.Marshal(root)
		if mErr != nil {
			return "", false, false, mErr
		}
		return string(out), false, false, nil
	}

	resolvers := l.filterDictResolvers()
	resolved := make(map[filterDictResolveKind]map[string]string, len(missingByKind))
	for kind, idSet := range missingByKind {
		resolve := resolvers[kind]
		if resolve == nil {
			continue
		}
		names, resolveErr := resolve(setToSortedIDs(idSet))
		if resolveErr != nil {
			return "", false, false, resolveErr
		}
		resolved[kind] = names
	}

	changed, shouldPersist = applyFilterDicts(entity, &root, resolved)
	out, err := json.Marshal(root)
	if err != nil {
		return "", false, false, err
	}
	return string(out), changed, shouldPersist, nil
}

// persistQueryViewFilter 将补全后的 filter 回写到指定视图，不更新 updated_at。
func (l *QueryViewLogic) persistQueryViewFilter(viewID, expectedFilterJSON, filterJSON string) (bool, error) {
	if l.svcCtx == nil || l.svcCtx.QueryViewModel == nil {
		return false, fmt.Errorf("query view model not configured")
	}
	viewID = strings.TrimSpace(viewID)
	if viewID == "" {
		return false, fmt.Errorf("view id is required")
	}
	expected, err := normalizeJSONRaw(json.RawMessage(expectedFilterJSON), "{}")
	if err != nil {
		return false, fmt.Errorf("invalid expected filter: %w", err)
	}
	normalized, err := normalizeJSONRaw(json.RawMessage(filterJSON), "{}")
	if err != nil {
		return false, fmt.Errorf("invalid filter: %w", err)
	}
	return l.svcCtx.QueryViewModel.UpdateFilterOnly(l.ctx, viewID, expected, normalized)
}

// ensureQueryViewFilterDicts 读路径：响应始终补全 dicts；仅 PersistOnRead 规则触发时回写 DB。
func (l *QueryViewLogic) ensureQueryViewFilterDicts(row *model.QueryView) (string, error) {
	if row == nil {
		return "{}", nil
	}
	enriched, _, shouldPersist, err := l.enrichQueryViewFilterDicts(row.Entity, row.Filter)
	if err != nil {
		return "", err
	}
	if shouldPersist {
		persisted, persistErr := l.persistQueryViewFilter(row.Id, row.Filter, enriched)
		if persistErr != nil {
			l.Errorf("persist query view filter dicts failed viewId=%s err=%v", row.Id, persistErr)
		} else if persisted {
			row.Filter = enriched
		}
	}
	return enriched, nil
}

func collectMissingFilterDictIDs(entity string, node *QueryFilterNode, out map[filterDictResolveKind]map[string]struct{}) {
	if node == nil {
		return
	}
	if len(node.Children) > 0 {
		for i := range node.Children {
			collectMissingFilterDictIDs(entity, &node.Children[i], out)
		}
		return
	}
	rule, ok := lookupQueryViewFilterDictRule(entity, node.Field)
	if !ok {
		return
	}
	for _, id := range extractFilterValueIDs(node.Value) {
		if node.Dicts != nil {
			if name, exists := node.Dicts[id]; exists && strings.TrimSpace(name) != "" {
				continue
			}
		}
		if out[rule.ResolveKind] == nil {
			out[rule.ResolveKind] = map[string]struct{}{}
		}
		out[rule.ResolveKind][id] = struct{}{}
	}
}

func applyFilterDicts(entity string, node *QueryFilterNode, resolved map[filterDictResolveKind]map[string]string) (changed, shouldPersist bool) {
	if node == nil {
		return false, false
	}
	if len(node.Children) > 0 {
		for i := range node.Children {
			c, p := applyFilterDicts(entity, &node.Children[i], resolved)
			if c {
				changed = true
			}
			if p {
				shouldPersist = true
			}
		}
		return changed, shouldPersist
	}
	rule, ok := lookupQueryViewFilterDictRule(entity, node.Field)
	if !ok {
		return false, false
	}
	return applyFilterDictsWithRule(rule, node, resolved[rule.ResolveKind])
}

// applyFilterDictsWithRule 单叶子补全；供测试直接验证 PersistOnRead。
func applyFilterDictsWithRule(rule queryViewFilterDictRule, node *QueryFilterNode, names map[string]string) (changed, shouldPersist bool) {
	if node == nil {
		return false, false
	}
	ids := extractFilterValueIDs(node.Value)
	if len(ids) == 0 {
		return false, false
	}
	if node.Dicts == nil {
		node.Dicts = map[string]string{}
	}
	for _, id := range ids {
		if existing, exists := node.Dicts[id]; exists && strings.TrimSpace(existing) != "" {
			continue
		}
		if name := strings.TrimSpace(names[id]); name != "" {
			node.Dicts[id] = name
			changed = true
		}
	}
	if len(node.Dicts) == 0 {
		node.Dicts = nil
	}
	if !changed {
		return false, false
	}
	return true, rule.PersistOnRead
}

func extractFilterValueIDs(value any) []string {
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case string:
		id := strings.TrimSpace(v)
		if id == "" {
			return nil
		}
		return []string{id}
	case []any:
		out := make([]string, 0, len(v))
		seen := map[string]struct{}{}
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				continue
			}
			id := strings.TrimSpace(s)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
		return out
	case []string:
		out := make([]string, 0, len(v))
		seen := map[string]struct{}{}
		for _, s := range v {
			id := strings.TrimSpace(s)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
		return out
	default:
		return nil
	}
}

func setToSortedIDs(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (l *QueryViewLogic) resolveProjectFilterDictNames(ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 || l.svcCtx == nil || l.svcCtx.ProjectsModel == nil {
		return out, nil
	}
	rows, err := l.svcCtx.ProjectsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if name := strings.TrimSpace(row.Name); name != "" {
			out[row.Id] = name
		}
	}
	return out, nil
}

func (l *QueryViewLogic) resolveBusinessFilterDictNames(ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	// BusinessRepo.List 强制要求 spaceId（否则会误报 ErrBusinessRepositoryNotConfigured），
	// 视图 filter dicts 只需按 ID 取名称，与 columnresolver.BusinessLineResolver 一致直查 business。
	if len(ids) == 0 || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return out, nil
	}
	var rows []struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("business").
		Select("id, name").
		Where("id IN ? AND deleted_at IS NULL", ids).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if name := strings.TrimSpace(row.Name); name != "" {
			out[row.ID] = name
		}
	}
	return out, nil
}

func (l *QueryViewLogic) resolveRequirementFilterDictNames(ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return out, nil
	}
	rows, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if title := strings.TrimSpace(row.Title); title != "" {
			out[row.Id] = title
		}
	}
	return out, nil
}

func (l *QueryViewLogic) resolveSpaceFilterDictNames(ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	if len(ids) == 0 || l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return out, nil
	}
	for _, id := range ids {
		row, err := l.svcCtx.SpaceRepo.Get(l.ctx, id)
		if err != nil {
			continue
		}
		if name := strings.TrimSpace(row.Name); name != "" {
			out[row.ID] = name
		}
	}
	return out, nil
}

// --- 聚合预解析：跨 view 收集缺失 IDs，一次性批量查询 ---

type viewMissingEntry struct {
	ViewID    string
	Entity    string
	FilterRaw string
}

// collectAllMissingFilterDictIDs 遍历所有 view，按 kind 聚合缺失的 ID 集合，
// 同时返回每个 view 的缺失详情（用于后续精准回填）。
func collectAllMissingFilterDictIDs(views []viewMissingEntry) (
	missingByKind map[filterDictResolveKind]map[string]struct{},
	viewMissing map[string]map[filterDictResolveKind]map[string]struct{},
) {
	missingByKind = make(map[filterDictResolveKind]map[string]struct{})
	viewMissing = make(map[string]map[filterDictResolveKind]map[string]struct{}, len(views))

	for _, v := range views {
		var root QueryFilterNode
		if err := json.Unmarshal([]byte(v.FilterRaw), &root); err != nil {
			continue
		}
		vm := make(map[filterDictResolveKind]map[string]struct{})
		collectMissingFilterDictIDs(v.Entity, &root, vm)
		if len(vm) == 0 {
			continue
		}
		viewMissing[v.ViewID] = vm
		for kind, idSet := range vm {
			if missingByKind[kind] == nil {
				missingByKind[kind] = make(map[string]struct{})
			}
			for id := range idSet {
				missingByKind[kind][id] = struct{}{}
			}
		}
	}
	return missingByKind, viewMissing
}

// resolveFilterDictsBatch 按 kind 批量查询，返回每个 kind 的 ID→Name 映射。
func (l *QueryViewLogic) resolveFilterDictsBatch(missingByKind map[filterDictResolveKind]map[string]struct{}) (
	map[filterDictResolveKind]map[string]string, error,
) {
	resolvers := l.filterDictResolvers()
	resolved := make(map[filterDictResolveKind]map[string]string, len(missingByKind))
	for kind, idSet := range missingByKind {
		resolve := resolvers[kind]
		if resolve == nil {
			continue
		}
		ids := setToSortedIDs(idSet)
		names, err := resolve(ids)
		if err != nil {
			return nil, err
		}
		resolved[kind] = names
	}
	return resolved, nil
}

// applyFilterDictsFromResolved 用预查好的 resolved dicts 对单个 view 做补全，不查库。
func applyFilterDictsFromResolved(
	entity string, filterRaw string,
	viewMissing map[filterDictResolveKind]map[string]struct{},
	resolved map[filterDictResolveKind]map[string]string,
) (enriched string, changed bool) {
	raw := strings.TrimSpace(filterRaw)
	if raw == "" || raw == "{}" || raw == "null" {
		return "{}", false
	}

	var root QueryFilterNode
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return raw, false
	}

	// 直接用预查好的 resolved 数据做回填。
	for kind, idSet := range viewMissing {
		names := resolved[kind]
		if names == nil {
			continue
		}
		// 在 filter 树中找到对应 kind 的字段，注入 dicts。
		applyResolvedDictsToTree(entity, &root, kind, idSet, names)
	}

	out, err := json.Marshal(root)
	if err != nil {
		return raw, false
	}
	return string(out), out != nil && string(out) != raw
}

// applyResolvedDictsToTree 遍历 filter 树，对命中 resolveKind 的叶子注入 dicts。
func applyResolvedDictsToTree(entity string, node *QueryFilterNode, resolveKind filterDictResolveKind, idSet map[string]struct{}, names map[string]string) {
	if node == nil {
		return
	}
	if len(node.Children) > 0 {
		for i := range node.Children {
			applyResolvedDictsToTree(entity, &node.Children[i], resolveKind, idSet, names)
		}
		return
	}
	rule, ok := lookupQueryViewFilterDictRule(entity, node.Field)
	if !ok || rule.ResolveKind != resolveKind {
		return
	}
	if node.Dicts == nil {
		node.Dicts = map[string]string{}
	}
	for _, id := range extractFilterValueIDs(node.Value) {
		if _, missing := idSet[id]; !missing {
			continue
		}
		if existing, exists := node.Dicts[id]; exists && strings.TrimSpace(existing) != "" {
			continue
		}
		if name := strings.TrimSpace(names[id]); name != "" {
			node.Dicts[id] = name
		}
	}
	if len(node.Dicts) == 0 {
		node.Dicts = nil
	}
}
