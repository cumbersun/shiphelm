package competitormonitor

import (
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var ErrCardTooLarge = errors.New("card exceeds display limit")

var domains = map[string]string{"trading_and_market": "交易与市场", "copy_and_automation": "跟单与自动化", "earn_and_wealth": "理财与收益", "assets_and_funding": "资产与资金", "web3_and_onchain": "Web3 与链上", "account_security_compliance": "账户、安全与合规", "growth_social_rewards": "增长、社交与奖励", "ai_and_assistant": "AI 与助手", "api_and_institutional": "API 与机构服务", "platform_infrastructure": "平台基础设施", "unknown": "未归类"}
var larkUserIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func plain(s string) string {
	r := []rune(s)
	if len(r) > 1800 {
		s = string(r[:1800]) + "…"
	}
	s = orUnknown(s)
	return html.EscapeString(strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "`", "\\`", "!", "\\!").Replace(s))
}
func md(s string) map[string]any {
	return map[string]any{"tag": "div", "text": map[string]any{"tag": "lark_md", "content": s}}
}
func card(title string, els []any) (string, error) {
	b, e := json.Marshal(map[string]any{"config": map[string]bool{"wide_screen_mode": true}, "header": map[string]any{"title": map[string]string{"tag": "plain_text", "content": title}, "template": "blue"}, "elements": els})
	if e == nil && len(b) > 28000 {
		return "", ErrCardTooLarge
	}
	return string(b), e
}
func link(title, u string) string {
	return "[" + plain(title) + "](" + strings.NewReplacer("(", "%28", ")", "%29", "<", "%3C", ">", "%3E", "[", "%5B", "]", "%5D", "\"", "%22", " ", "%20").Replace(u) + ")"
}

// RenderSummary follows the product summary template. Only selected items feed
// its summary; the unfiltered Agent report summary is never copied into a card.
func RenderSummary(r Report, id string, items []Item, routes []Routing) (string, error) {
	if len(items) != len(routes) {
		return "", ErrInvalid
	}
	summaries := []string{}
	unknowns := []string{}
	seenUnknown := map[string]bool{}
	type row struct {
		item  Item
		label string
	}
	type group struct {
		label  string
		rows   []row
		owners []Owner
	}
	groups := []group{}
	lookup := map[string]int{}
	for n, item := range items {
		if r.OriginalTitle != "" && item.Original == nil {
			return "", ErrInvalid
		}
		prefix := ""
		confidence := item.displayConfidence()
		label := ""
		domain := ""
		if r.MonitorTask == "release_monitor" {
			var f Feature
			if json.Unmarshal(item.Detail, &f) != nil {
				return "", ErrInvalid
			}
			domain = domains[f.Domain]
			if domain == "" {
				domain = "未归类"
			}
			classification := ""
			if f.FunctionID == nil || *f.FunctionID == "unknown" || *f.FunctionID == "" {
				classification = "（功能点待归类）"
			}
			name := featureName(f, item)
			if item.Original == nil {
				name = short(name, 120)
			} else {
				classification = ""
			}
			label = "-【" + plain(f.Module) + "】" + link(name, item.Source.URL) + classification + "　" + plain(confidence)
			if item.Change == "candidate" {
				prefix = "【待确认】"
			}
		} else {
			var a Activity
			if json.Unmarshal(item.Detail, &a) != nil {
				return "", ErrInvalid
			}
			domain = activitySurfaceLabel(a.Surface)
			name := a.Signal
			if item.Original != nil {
				name = item.Original.Title
			}
			if item.Original == nil {
				confidence = activityConfidenceLabel(item.Confidence)
			}
			label = "-【" + plain(activityTypeLabel(a.Type)) + "】" + link(name, item.Source.URL) + "　" + plain(confidence)
		}
		summary := short(item.Summary, 240)
		if item.Original != nil {
			summary = item.Original.Summary
		}
		summaries = append(summaries, prefix+plain(summary))
		for _, u := range item.Unknowns {
			if !seenUnknown[u] {
				seenUnknown[u] = true
				unknowns = append(unknowns, u)
			}
		}
		key := domain + "|" + routes[n].BusinessID + "|" + routes[n].BusinessName
		g, ok := lookup[key]
		if !ok {
			g = len(groups)
			lookup[key] = g
			groups = append(groups, group{label: domain})
		}
		groups[g].rows = append(groups[g].rows, row{item: item, label: label})
		groups[g].owners = append(groups[g].owners, routes[n].Owners...)
	}
	part := summaryPartPositions(r, items)
	els := []any{}
	if part != "" {
		els = append(els, md("**报告分片**\n报告共 "+strconv.Itoa(len(r.Items))+" 项；本卡展示第 "+part+" 项，共 "+strconv.Itoa(len(items))+" 项。"))
	}
	section := "差异业务及模块"
	if r.MonitorTask == "activity_monitor" {
		section = "活动及产品动态"
	}
	els = append(els, md("**摘要**\n"+strings.Join(summaries, "\n")), md("**"+section+"**"))
	for _, g := range groups {
		mentioned := map[string]bool{}
		owners := []string{}
		seenNames := map[string]bool{}
		for _, o := range g.owners {
			mentionID := mentionableID(o)
			if mentionID != "" {
				if !mentioned[mentionID] {
					owners = append(owners, "<at id="+mentionID+"></at>")
					mentioned[mentionID] = true
				}
				seenNames[o.Name] = true
			} else if !seenNames[o.Name] {
				owners = append(owners, plain(o.Name)+"（无法 @）")
				seenNames[o.Name] = true
			}
		}
		if len(g.owners) == 0 {
			owners = append(owners, "未配置有效 Owner")
		}
		els = append(els, md("**"+plain(g.label)+"**　"+strings.Join(owners, " ")))
		for _, row := range g.rows {
			el := md(row.label)
			el["extra"] = map[string]any{"tag": "button", "type": "default", "text": map[string]string{"tag": "plain_text", "content": "查看详情"}, "value": map[string]string{"action": "competitor_monitor.show_detail", "delivery_id": id, "item_id": row.item.ID}}
			els = append(els, el)
		}
	}
	els = append(els, md("**待确认内容**\n"+plain(short(unknownText(r, unknowns), 1800))))
	kind := "竞品监控"
	if r.MonitorTask == "activity_monitor" {
		kind = "活动监控"
	}
	platform := r.CompetitorName
	if platform == "" {
		platform = r.CompetitorID
	}
	var businesses []string
	for _, route := range routes {
		name := orUnknown(route.BusinessName)
		if !slices.Contains(businesses, name) {
			businesses = append(businesses, name)
		}
	}
	title := "【" + kind + "】【" + platform + "】- " + orUnknown(r.PreviousVersion) + " -> " + orUnknown(r.CurrentVersion) + "  - " + orUnknown(strings.Join(businesses, "、"))
	if part != "" {
		title += "【分片：条目 " + part + "/" + strconv.Itoa(len(r.Items)) + "】"
	}
	return card(title, els)
}

func RenderDetail(r Report, i Item) (string, error) { return renderDetail(r, i, "", "") }
func renderDetail(r Report, i Item, requirementURL, researchURL string) (string, error) {
	els := []any{}
	independence := ""
	if r.MonitorTask == "release_monitor" {
		var f Feature
		if e := json.Unmarshal(i.Detail, &f); e != nil {
			return "", e
		}
		fid := "待归类"
		if f.FunctionID != nil && *f.FunctionID != "unknown" && *f.FunctionID != "" {
			fid = *f.FunctionID
		}
		els = append(els, md("业务线："+plain(domains[f.Domain])+"\n模块："+plain(f.Module)+"\n功能点："+plain(featureName(f, i))+"\n功能点 ID："+plain(fid)))
		change := plain(i.Change)
		if i.Change == "candidate" {
			change += "（待确认）"
		}
		els = append(els, md("变化："+change+"\n结论："+plain(f.Before)+" → "+plain(f.After)+"\n判断层级："+plain(f.Claim)+"\n用户侧表现："+plain(f.Visibility)+"\n功能状态："+plain(f.Activation)))
		independence = orUnknown(strings.Join(f.Independence, "；"))
	} else {
		var a Activity
		if e := json.Unmarshal(i.Detail, &a); e != nil {
			return "", e
		}
		confidenceLine := "推断置信度：" + plain(activityConfidenceLabel(i.Confidence))
		if i.Original != nil {
			confidenceLine = "原文置信度：" + plain(i.displayConfidence())
		}
		els = append(els, md("产品面："+plain(activitySurfaceLabel(a.Surface))+"\n活动类型："+plain(activityTypeLabel(a.Type))+"\n信息性质："+plain(activityClaimLabel(a.Claim))), md("页面事实："+plain(strings.Join(a.Facts, "；"))+"\n参与动作："+plain(a.Action)+"\n参与门槛："+plain(a.Gate)+"\n奖励或权益："+plain(a.Incentive)+"\n官方限制："+plain(a.AntiAbuse)), md("策略信号："+plain(a.Signal)+"\n"+confidenceLine+"\n其他解释："+plain(orUnknown(strings.Join(a.Alternatives, "；")))))
	}
	evidence := []string{}
	for n, e := range i.Evidence {
		if n >= 5 {
			evidence = append(evidence, "更多证据请查看原始记录")
			break
		}
		evidence = append(evidence, link(e.Title, e.URL))
	}
	evidence = append(evidence, link("原始记录", i.Source.URL))
	els = append(els, md("证据："+strings.Join(evidence, "；")))
	if r.MonitorTask == "release_monitor" {
		els = append(els, md("证据独立性："+plain(independence)))
	}
	els = append(els, md("待确认：\n"+plain(unknownText(r, i.Unknowns))))
	requirementButton := map[string]any{"tag": "button", "text": map[string]string{"tag": "plain_text", "content": "创建需求单"}}
	if requirementURL != "" {
		requirementButton["url"] = requirementURL
	} else {
		requirementButton["value"] = map[string]string{"action": "competitor_monitor.requirement_entry_unavailable"}
	}
	researchLabel := "进行调研"
	if researchURL == "" {
		researchLabel, researchURL = "查看原始记录", i.Source.URL
	}
	els = append(els, map[string]any{"tag": "action", "actions": []any{
		map[string]any{"tag": "button", "text": map[string]string{"tag": "plain_text", "content": researchLabel}, "url": researchURL},
		requirementButton,
	}})
	title := "【功能点详情】" + r.RunID
	if r.MonitorTask == "activity_monitor" {
		title = "【活动详情】" + r.RunID
	}
	return card(title, els)
}

// Keep the observed capability readable even when its controlled ID/name is
// unmapped. This is a presentation fallback, never a new classification.
func featureName(f Feature, i Item) string {
	if i.Original != nil {
		return i.Original.Title
	}
	name := strings.TrimSpace(f.Function)
	switch name {
	case "", "unknown", "未知", "未归类", "未知（未映射）":
		return strings.TrimSpace(strings.SplitN(i.Summary, "；", 2)[0])
	default:
		return name
	}
}

func (i Item) displayConfidence() string {
	if i.Original != nil {
		return orUnknown(i.Original.Confidence)
	}
	return i.Confidence
}

func orUnknown(s string) string {
	if s == "" || s == "unknown" {
		return "未知"
	}
	return s
}

func short(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Use positions in the immutable report, not mutable sibling counts. Filtering,
// cross-run deduplication and adaptive size splits may produce sparse subsets.
func summaryPartPositions(r Report, items []Item) string {
	if len(items) == 0 || len(items) >= len(r.Items) {
		return ""
	}
	selected := map[string]bool{}
	for _, item := range items {
		selected[item.ID] = true
	}
	positions := []int{}
	for index, item := range r.Items {
		if selected[item.ID] {
			positions = append(positions, index+1)
		}
	}
	if len(positions) != len(items) {
		return ""
	}
	ranges := []string{}
	for start := 0; start < len(positions); {
		end := start
		for end+1 < len(positions) && positions[end+1] == positions[end]+1 {
			end++
		}
		text := strconv.Itoa(positions[start])
		if end > start {
			text += "–" + strconv.Itoa(positions[end])
		}
		ranges = append(ranges, text)
		start = end + 1
	}
	return strings.Join(ranges, "、")
}
