package logic

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/queryengine/enums"
)

// changes 块（对标 GitLab 的 changes，但按字段性质分类，不一刀切）。
//
// GitLab 对每个字段都给 previous/current 全文。我们不这么做：描述改一个字就把几千字贴两遍，
// 收件方根本不看；人员字段给两份数组让人自己比。所以按性质分四类：
//
//	value  短值（状态、标题、优先级……）   → from / to（枚举带中文标签）
//	text   长文（描述、预期/实际结果……）   → 只说"有修改"，给字数增减，不给内容
//	person 单人（经办人、负责人、发现人）   → from / to 各是 {id, name}
//	people 人员集合（关注人、成员按角色）  → added / removed 各是 [{id, name}]
//
// 其余字段（id、时间戳、头像、卡片数组、版本号……）一律不进 changes——那是噪音。
// 字段的中文名与动态区（activity）同一套，页面上怎么叫这里就怎么叫。

// webhookChange 一条字段变更。Kind 决定收件方该怎么读它。
type webhookChange struct {
	Kind      string      `json:"kind"`
	Label     string      `json:"label"`
	From      any         `json:"from,omitempty"`
	To        any         `json:"to,omitempty"`
	FromLabel string      `json:"from_label,omitempty"`
	ToLabel   string      `json:"to_label,omitempty"`
	Changed   bool        `json:"changed,omitempty"`
	Delta     int         `json:"delta,omitempty"`
	Added     []personRef `json:"added,omitempty"`
	Removed   []personRef `json:"removed,omitempty"`
	// AddedValues / RemovedValues 值集合（如所属端）的增删，带中文标签。
	AddedValues   []labeledValue `json:"added_values,omitempty"`
	RemovedValues []labeledValue `json:"removed_values,omitempty"`
}

type labeledValue struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

type personRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// 字段目录（2026-09-15 按 36 个事件近 30 天的真实快照键逐个核过）。
//
// value  短值：枚举带中文（registryKey 指向 queryengine/enums 的静态枚举）；布尔/数字直接从→到
// date   日期：ISO 时间戳只留 年-月-日（"2026-09-18T00:00:00Z" → "2026-09-18"）
// text   长文：只说"有修改"和字数增减
// touched 只知道变了、说不出从到（哈希类）：只说"有更新"
//
// **两个快照都有这个键才比。** 不同拓扑规则给同一对象发的键集不一样
// （2026-09-15 实测 node.created 带 priority、node.status_changed 不带），
// 缺键当成"清空"会编出"优先级：P2 → "这种假变更。
// person 单人：{id,name}；people 集合：added/removed
//
// 没列进来的键（各种 *Id/*At/*Url、cards、phases、snapshot、哈希、版本号……）一律不进 changes。
//
// 哪些事件**没有** changes（快照里没有可比的前后）：*.created / *.deleted、
// *.comment_changed（说的是评论，不是对象字段）、requirement.relation_changed /
// material_link_changed（快照只有 relationType/status）。这些事件 changes 缺席是对的，不是漏。
type webhookFieldRule struct {
	label       string
	kind        string // value / text
	registryKey string // 枚举字段在 enums.StaticFieldOptions 里的键；空 = 不是枚举
	set         bool   // value 且是数组（如所属端）：按集合增删
}

var webhookFieldRules = map[string]webhookFieldRule{
	// 通用
	"status":      {label: "状态", kind: "value", registryKey: "status"},
	"priority":    {label: "优先级", kind: "value", registryKey: "priority"},
	"title":       {label: "标题", kind: "value"},
	"name":        {label: "名称", kind: "value"},
	"description": {label: "描述", kind: "text"},
	// bug
	"severity":        {label: "严重级别", kind: "value", registryKey: "severity"},
	"bugType":         {label: "缺陷类型", kind: "value", registryKey: "bug_type"},
	"discoveryMethod": {label: "发现方式", kind: "value", registryKey: "discovery_method"},
	"discoveryPhase":  {label: "发现阶段", kind: "value", registryKey: "discovery_phase"},
	"reproducible":    {label: "是否必现", kind: "value", registryKey: "reproducible"},
	"clientType":      {label: "所属端", kind: "value", registryKey: "client_type", set: true},
	"expectedResult":  {label: "预期结果", kind: "text"},
	"actualResult":    {label: "实际结果", kind: "text"},
	// requirement
	"expectedGoLive": {label: "预计上线", kind: "date"},
	"isUrgent":       {label: "是否紧急", kind: "value"},
	// project
	"plannedDeliveryDate": {label: "计划交付时间", kind: "date"},
	"plannedClosedDate":   {label: "计划结项时间", kind: "date"},
	"endDate":             {label: "结束日期", kind: "date"},
	// work_item / node
	"estimateDays":   {label: "预估天数", kind: "value"},
	"outputSummary":  {label: "输出摘要", kind: "text"},
	"plannedStartAt": {label: "计划开始", kind: "date"}, // 2026-09-15 实测：工作项改排期只改这两个键，之前一条都不进 changes
	"plannedEndAt":   {label: "计划结束", kind: "date"},
	// artifact：内容重传只变哈希/大小，没有可读的"从→到"，只说"有更新"
	"contentVersionHash": {label: "内容", kind: "touched"},
	// task
	"resultSummary": {label: "结果摘要", kind: "text"},
	"statusNote":    {label: "状态说明", kind: "text"},
	"errorMessage":  {label: "错误信息", kind: "text"},
	"note":          {label: "备注", kind: "text"},
}

// 单人字段：{id 键, 名字键} → 标签
var webhookPersonFields = map[string]struct{ idKey, nameKey, label string }{
	"assignee":   {"assigneeUserId", "assigneeName", "经办人"},
	"owner":      {"ownerUserId", "ownerName", "负责人"},
	"discoverer": {"discovererId", "discovererName", "发现人"},
}

// 人员集合字段 → 标签（members 按角色分组另算）
var webhookPeopleFields = map[string]string{"watchers": "关注人", "owners": "负责人"}

// dateText 日期字段只留 年-月-日；不是 ISO 时间戳的原样返回（有的规则给的就是 "2026-09-18"）。
func dateText(v any) string {
	// 有的规则给 ISO 字符串、有的给秒级/毫秒级时间戳（2026-09-15 实测 work_item 两条快照一边一种），
	// 统一成 UTC 日期，两边才比得起来。
	if n, ok := v.(float64); ok && n > 0 {
		seconds := int64(n)
		if seconds > 1e12 {
			seconds /= 1000
		}
		return time.Unix(seconds, 0).UTC().Format("2006-01-02")
	}
	s := scalarText(v)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' && (len(s) == 10 || s[10] == 'T' || s[10] == ' ') {
		return s[:10]
	}
	return s
}

// scalarText 把 string / bool / 数字统一成可比较、可显示的字符串；其它类型视为空。
func scalarText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case bool:
		if x {
			return "是"
		}
		return "否"
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	default:
		return ""
	}
}

func stringSet(raw any) []string {
	items, ok := raw.([]any)
	if !ok {
		if s, ok := raw.(string); ok && s != "" {
			return strings.Split(s, ",")
		}
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if s := scalarText(it); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// buildWebhookChanges 比较前后两份快照，产出分类后的 changes。空 map 表示没变化（调用方不写）。
func buildWebhookChanges(objectType string, before, after map[string]any) map[string]webhookChange {
	out := map[string]webhookChange{}
	if before == nil || after == nil {
		return out
	}

	// ① / ② 按目录：短值从→到（枚举带中文、集合按增删），长文只说有修改
	for field, rule := range webhookFieldRules {
		bv, okBefore := before[field]
		av, okAfter := after[field]
		if !okBefore || !okAfter {
			continue
		}
		switch {
		case rule.kind == "touched":
			if scalarText(bv) == scalarText(av) {
				continue
			}
			out[field] = webhookChange{Kind: "touched", Label: rule.label, Changed: true}
		case rule.kind == "date":
			from, to := dateText(bv), dateText(av)
			if from == to {
				continue
			}
			out[field] = webhookChange{Kind: "value", Label: rule.label, From: from, To: to}
		case rule.kind == "text":
			from, to := scalarText(bv), scalarText(av)
			if from == to {
				continue
			}
			out[field] = webhookChange{Kind: "text", Label: rule.label, Changed: true, Delta: len([]rune(to)) - len([]rune(from))}
		case rule.set:
			added, removed := diffStrings(stringSet(bv), stringSet(av))
			if len(added)+len(removed) == 0 {
				continue
			}
			out[field] = webhookChange{Kind: "values", Label: rule.label,
				AddedValues: labelValues(objectType, rule.registryKey, added), RemovedValues: labelValues(objectType, rule.registryKey, removed)}
		default:
			from, to := scalarText(bv), scalarText(av)
			if from == to || (from == "" && to == "") {
				continue
			}
			change := webhookChange{Kind: "value", Label: rule.label, From: truncateRunes(from, 80), To: truncateRunes(to, 80)}
			if rule.registryKey != "" {
				change.FromLabel = webhookEnumLabel(objectType, rule.registryKey, from)
				change.ToLabel = webhookEnumLabel(objectType, rule.registryKey, to)
			}
			out[field] = change
		}
	}
	// title / name 同一个概念，两个都变了只留一条（需求/项目用 name，其余用 title）
	if _, hasTitle := out["title"]; hasTitle {
		delete(out, "name")
	}

	// ③ 单人
	for field, keys := range webhookPersonFields {
		beforeRaw, okBefore := before[keys.idKey]
		afterRaw, okAfter := after[keys.idKey]
		if !okBefore || !okAfter {
			continue
		}
		fromID, toID := scalarText(beforeRaw), scalarText(afterRaw)
		if fromID == toID {
			continue
		}
		change := webhookChange{Kind: "person", Label: keys.label}
		if fromID != "" {
			change.From = personRef{ID: fromID, Name: scalarText(before[keys.nameKey])}
		}
		if toID != "" {
			change.To = personRef{ID: toID, Name: scalarText(after[keys.nameKey])}
		}
		out[field] = change
	}

	// ④ 人员集合
	for field, label := range webhookPeopleFields {
		beforeRaw, okBefore := before[field]
		afterRaw, okAfter := after[field]
		if !okBefore || !okAfter {
			continue
		}
		added, removed := diffPeople(flatPeople(beforeRaw), flatPeople(afterRaw))
		if len(added)+len(removed) > 0 {
			out[field] = webhookChange{Kind: "people", Label: label, Added: added, Removed: removed}
		}
	}
	// 成员按角色分组：每个角色一条，标签用角色名（PD / 开发 / 测试……）
	if _, ok := before["members"]; !ok {
		return out
	}
	if _, ok := after["members"]; !ok {
		return out
	}
	beforeRoles, afterRoles := membersByRole(before["members"]), membersByRole(after["members"])
	for roleKey, group := range afterRoles {
		added, removed := diffPeople(beforeRoles[roleKey].users, group.users)
		if len(added)+len(removed) > 0 {
			out["members."+roleKey] = webhookChange{Kind: "people", Label: firstNonEmpty(group.name, roleKey), Added: added, Removed: removed}
		}
	}
	for roleKey, group := range beforeRoles {
		if _, still := afterRoles[roleKey]; still || len(group.users) == 0 {
			continue
		}
		out["members."+roleKey] = webhookChange{Kind: "people", Label: firstNonEmpty(group.name, roleKey), Removed: group.users}
	}
	return out
}

func diffStrings(before, after []string) (added, removed []string) {
	b := map[string]struct{}{}
	for _, v := range before {
		b[v] = struct{}{}
	}
	a := map[string]struct{}{}
	for _, v := range after {
		a[v] = struct{}{}
		if _, ok := b[v]; !ok {
			added = append(added, v)
		}
	}
	for _, v := range before {
		if _, ok := a[v]; !ok {
			removed = append(removed, v)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	return added, removed
}

// labelValues 集合里的每个值带上中文（认不出就原值）。
func labelValues(objectType, registryKey string, values []string) []labeledValue {
	out := make([]labeledValue, 0, len(values))
	for _, v := range values {
		out = append(out, labeledValue{Value: v, Label: webhookEnumLabel(objectType, registryKey, v)})
	}
	return out
}

func webhookEnumLabel(objectType, registryKey, value string) string {
	if registryKey == "status" {
		return webhookStatusLabel(objectType, value)
	}
	if fields, ok := enums.StaticFieldOptions[strings.TrimSpace(objectType)]; ok {
		if options, ok := fields[registryKey]; ok {
			for _, option := range options {
				if strings.EqualFold(option.Value, strings.TrimSpace(value)) {
					return option.DisplayName
				}
			}
		}
	}
	return ""
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// flatPeople 把 [{id,name}] / [{userId,username}] / ["uuid"] 三种形状统一成 personRef。
func flatPeople(raw any) []personRef {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]personRef, 0, len(items))
	for _, item := range items {
		switch v := item.(type) {
		case string:
			if id := strings.TrimSpace(v); id != "" {
				out = append(out, personRef{ID: id})
			}
		case map[string]any:
			id, _ := v["userId"].(string)
			if id == "" {
				id, _ = v["id"].(string)
			}
			name, _ := v["username"].(string)
			if name == "" {
				name, _ = v["name"].(string)
			}
			if id = strings.TrimSpace(id); id != "" {
				out = append(out, personRef{ID: id, Name: strings.TrimSpace(name)})
			}
		}
	}
	return out
}

type roleGroup struct {
	name  string
	users []personRef
}

// membersByRole 需求/项目的 members 是按角色分组的：[{roleKey, roleName, users:[...]}]。
func membersByRole(raw any) map[string]roleGroup {
	out := map[string]roleGroup{}
	items, ok := raw.([]any)
	if !ok {
		return out
	}
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		key, _ := m["roleKey"].(string)
		if key == "" {
			key, _ = m["roleId"].(string)
		}
		if key = strings.TrimSpace(key); key == "" {
			continue
		}
		name, _ := m["roleName"].(string)
		out[key] = roleGroup{name: strings.TrimSpace(name), users: flatPeople(m["users"])}
	}
	return out
}

func diffPeople(before, after []personRef) (added, removed []personRef) {
	beforeSet := map[string]personRef{}
	for _, p := range before {
		beforeSet[p.ID] = p
	}
	afterSet := map[string]personRef{}
	for _, p := range after {
		afterSet[p.ID] = p
		if _, ok := beforeSet[p.ID]; !ok {
			added = append(added, p)
		}
	}
	for _, p := range before {
		if _, ok := afterSet[p.ID]; !ok {
			removed = append(removed, p)
		}
	}
	sort.Slice(added, func(i, j int) bool { return added[i].ID < added[j].ID })
	sort.Slice(removed, func(i, j int) bool { return removed[i].ID < removed[j].ID })
	return added, removed
}

// renderWebhookChangeLines 把 changes 变成给人看的行。Lark 消息与投递记录共用同一份措辞，
// 群里看到的和页面上看到的是同一句话。
//
//	状态：重新打开 → 已挂起
//	标题：旧标题 → 新标题
//	描述：有修改（+120 字）
//	经办人：张三 → 李四
//	关注人：+王五、赵六 −钱七
//	PD：+张三
func renderWebhookChangeLines(changes map[string]webhookChange) []string {
	if len(changes) == 0 {
		return nil
	}
	// 状态永远排第一，其余按标签稳定排序
	keys := make([]string, 0, len(changes))
	for k := range changes {
		if k != "status" {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return changes[keys[i]].Label < changes[keys[j]].Label })
	if _, ok := changes["status"]; ok {
		keys = append([]string{"status"}, keys...)
	}
	names := func(ps []personRef) string {
		parts := make([]string, 0, len(ps))
		for _, p := range ps {
			if p.Name != "" {
				parts = append(parts, p.Name)
			} else {
				parts = append(parts, p.ID)
			}
		}
		return strings.Join(parts, "、")
	}
	person := func(v any) string {
		p, ok := v.(personRef)
		if !ok || (p.ID == "" && p.Name == "") {
			return "（空）"
		}
		if p.Name != "" {
			return p.Name
		}
		return p.ID
	}
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		c := changes[k]
		switch c.Kind {
		case "value":
			from := c.FromLabel
			if from == "" {
				from = fmt.Sprint(c.From)
			}
			to := c.ToLabel
			if to == "" {
				to = fmt.Sprint(c.To)
			}
			if from == "" || from == "<nil>" {
				from = "（空）"
			}
			if to == "" || to == "<nil>" {
				to = "（空）"
			}
			lines = append(lines, c.Label+"："+from+" → "+to)
		case "touched":
			lines = append(lines, c.Label+"：有更新")
		case "text":
			delta := ""
			if c.Delta > 0 {
				delta = fmt.Sprintf("（+%d 字）", c.Delta)
			} else if c.Delta < 0 {
				delta = fmt.Sprintf("（%d 字）", c.Delta)
			}
			lines = append(lines, c.Label+"：有修改"+delta)
		case "person":
			lines = append(lines, c.Label+"："+person(c.From)+" → "+person(c.To))
		case "people":
			parts := []string{}
			if len(c.Added) > 0 {
				parts = append(parts, "+"+names(c.Added))
			}
			if len(c.Removed) > 0 {
				parts = append(parts, "−"+names(c.Removed))
			}
			lines = append(lines, c.Label+"："+strings.Join(parts, " "))
		case "values":
			show := func(vs []labeledValue) string {
				parts := make([]string, 0, len(vs))
				for _, v := range vs {
					if v.Label != "" {
						parts = append(parts, v.Label)
					} else {
						parts = append(parts, v.Value)
					}
				}
				return strings.Join(parts, "、")
			}
			parts := []string{}
			if len(c.AddedValues) > 0 {
				parts = append(parts, "+"+show(c.AddedValues))
			}
			if len(c.RemovedValues) > 0 {
				parts = append(parts, "−"+show(c.RemovedValues))
			}
			lines = append(lines, c.Label+"："+strings.Join(parts, " "))
		}
	}
	return lines
}

// webhookAuxiliaryChangeLines 评论 / 关联关系 / 素材关联这类"附属对象"事件的一行说明。
//
// 它们没有前后快照可比（快照就是那条评论本身），但接收方要知道的是"发生了什么"：
// 新增了一条评论、解除了一个关联。2026-09-15 前 Lark 里这类消息只有一行"状态：active"，
// 等于什么都没说；bug.comment_changed 评论被删时更是显示"状态：deleted"，像 Bug 被删了。
func webhookAuxiliaryChangeLines(eventType string, payload map[string]any) []string {
	if payload == nil {
		return nil
	}
	str := func(key string) string {
		v, _ := payload[key].(string)
		return strings.TrimSpace(v)
	}
	status := strings.ToLower(str("status"))
	switch {
	case strings.HasSuffix(eventType, ".comment_changed"):
		action := map[string]string{"created": "新增", "updated": "修改", "deleted": "删除"}[strings.ToLower(str("action"))]
		if action == "" {
			if status == "deleted" {
				action = "删除"
			} else {
				action = "新增"
			}
		}
		line := "评论：" + action
		if body := firstNonEmpty(str("body"), str("content")); body != "" {
			flat := strings.Join(strings.Fields(body), " ")
			line += "「" + truncateRunes(flat, 40) + "」"
		}
		return []string{line}
	case eventType == "requirement.relation_changed":
		verb := "已建立"
		if status == "deleted" {
			verb = "已解除"
		}
		relation := strings.ToLower(str("relationType"))
		if relation == "" {
			// 关系 id 形如 "<a>:<b>:replaces"，最后一段是关系类型
			if id := str("id"); strings.Count(id, ":") >= 2 {
				relation = id[strings.LastIndex(id, ":")+1:]
			}
		}
		if label, ok := map[string]string{"replaces": "替代", "depends_on": "依赖", "blocks": "阻塞", "related": "关联", "duplicates": "重复", "parent": "父需求", "child": "子需求"}[relation]; ok {
			relation = label
		}
		if relation != "" {
			return []string{"关联关系：" + verb + "（" + relation + "）"}
		}
		return []string{"关联关系：" + verb}
	case eventType == "requirement.material_link_changed":
		if status == "deleted" {
			return []string{"素材关联：已解除"}
		}
		return []string{"素材关联：已建立"}
	}
	return nil
}
