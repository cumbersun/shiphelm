package vibecatalog

import (
	"encoding/json"
	"sort"
	"strings"
)

type Row struct {
	ID            string
	SkillKey      string
	Name          string
	DisplayName   string
	Status        string
	ToolType      string
	FunctionGroup string
	StageLabel    string
	Extra         string
}

type Extra struct {
	VibeCatalog       bool   `json:"vibe_catalog"`
	Owner             string `json:"owner"`
	Business          string `json:"business"`
	ProjectExamples   string `json:"project_examples"`
	OneLineCapability string `json:"one_line_capability"`
	Advantages        string `json:"advantages"`
	Disadvantages     string `json:"disadvantages"`
}

type Item struct {
	ID                string `json:"id"`
	SkillKey          string `json:"skillKey"`
	Name              string `json:"name"`
	DisplayName       string `json:"displayName,omitempty"`
	ToolType          string `json:"toolType"`
	FunctionGroup     string `json:"functionGroup"`
	StageLabel        string `json:"stageLabel"`
	Owner             string `json:"owner,omitempty"`
	Business          string `json:"business,omitempty"`
	ProjectExamples   string `json:"projectExamples,omitempty"`
	OneLineCapability string `json:"oneLineCapability,omitempty"`
	Advantages        string `json:"advantages,omitempty"`
	Disadvantages     string `json:"disadvantages,omitempty"`
	Status            string `json:"status"`
}

type Group struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Count       int    `json:"count"`
	Items       []Item `json:"items"`
}

type Summary struct {
	Total                int `json:"total"`
	AgentSkillRuleCount  int `json:"agentSkillRuleCount"`
	ToolPlatformMcpCount int `json:"toolPlatformMcpCount"`
}

type Landscape struct {
	Summary          Summary `json:"summary"`
	GroupsByFunction []Group `json:"groupsByFunction"`
	GroupsByStage    []Group `json:"groupsByStage"`
	GroupsByType     []Group `json:"groupsByType"`
}

type groupConfig struct {
	order []string
	label map[string]string
	desc  map[string]string
}

var functionCfg = groupConfig{
	order: []string{"UI", "FE", "App", "AppQC", "BE", "WBE", "QC", "PD", "ALL", "AI", "Data"},
	label: map[string]string{"UI": "视觉设计 UI", "FE": "前端研发 FE", "App": "移动端 App", "AppQC": "App 质量 AppQC", "BE": "后端研发 BE", "WBE": "Web 后端 WBE", "QC": "质量保障 QC", "PD": "产品设计 PD", "ALL": "全职能 ALL", "AI": "AI 平台 AI", "Data": "数据 Data"},
	desc:  map[string]string{"UI": "设计生成与组件交付", "FE": "研发工具流与规范约束", "App": "移动端全链路研发", "AppQC": "App端自动化测试", "BE": "后端技术栈与工程规范", "WBE": "Web后端研发提效", "QC": "自动化测试与质量门控", "PD": "产品需求与工作流", "ALL": "全业务线通用平台", "AI": "AI基础设施与模型工程", "Data": "大数据开发与测试"},
}

var typeCfg = groupConfig{
	order: []string{"Agent", "Skills", "MCP", "Tool", "Platform", "Rule"},
	label: map[string]string{"Agent": "Agent", "Skills": "Skill", "MCP": "MCP", "Tool": "Tool", "Platform": "Platform", "Rule": "Rule"},
	desc:  map[string]string{"Agent": "多步骤自治编排", "Skills": "Claude Code 原子能力", "MCP": "外部数据源接入", "Tool": "独立工具 / 定制工具 / 通用工具", "Platform": "定制平台 / 系统平台", "Rule": "规范约束文档"},
}

var stageCfg = groupConfig{
	order: []string{"产品设计", "UI设计", "UI设计/研发", "研发", "测试", "发布"},
	label: map[string]string{"产品设计": "产品设计", "UI设计": "UI 设计", "UI设计/研发": "UI & 研发", "研发": "研发", "测试": "测试", "发布": "发布"},
	desc:  map[string]string{"产品设计": "需求分析与产品规划", "UI设计": "视觉稿生成与交付", "UI设计/研发": "设计到代码", "研发": "AI辅助编码与工程规范", "测试": "自动化测试与质量门控", "发布": "部署与翻译发布"},
}

func BuildItems(rows []Row) ([]Item, error) {
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(strings.ToUpper(row.Status)) != "ACTIVE" {
			continue
		}
		extra, err := parseExtra(row.Extra)
		if err != nil {
			return nil, err
		}
		if !extra.VibeCatalog {
			continue
		}
		items = append(items, Item{
			ID:                row.ID,
			SkillKey:          row.SkillKey,
			Name:              row.Name,
			DisplayName:       firstNonEmpty(row.DisplayName, row.Name),
			ToolType:          row.ToolType,
			FunctionGroup:     row.FunctionGroup,
			StageLabel:        row.StageLabel,
			Owner:             extra.Owner,
			Business:          extra.Business,
			ProjectExamples:   extra.ProjectExamples,
			OneLineCapability: extra.OneLineCapability,
			Advantages:        extra.Advantages,
			Disadvantages:     extra.Disadvantages,
			Status:            row.Status,
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func BuildLandscape(items []Item) Landscape {
	return Landscape{
		Summary: Summary{
			Total:                len(items),
			AgentSkillRuleCount:  countByType(items, map[string]struct{}{"Agent": {}, "Skills": {}, "Rule": {}}),
			ToolPlatformMcpCount: countByType(items, map[string]struct{}{"Tool": {}, "Platform": {}, "MCP": {}}),
		},
		GroupsByFunction: buildGroups(items, functionCfg, func(item Item) string { return item.FunctionGroup }),
		GroupsByStage:    buildGroups(items, stageCfg, func(item Item) string { return item.StageLabel }),
		GroupsByType:     buildGroups(items, typeCfg, func(item Item) string { return item.ToolType }),
	}
}

func buildGroups(items []Item, cfg groupConfig, keyFn func(Item) string) []Group {
	buckets := make(map[string][]Item)
	for _, item := range items {
		key := keyFn(item)
		if strings.TrimSpace(key) == "" {
			continue
		}
		buckets[key] = append(buckets[key], item)
	}

	groups := make([]Group, 0, len(buckets))
	for _, key := range cfg.order {
		groupItems := buckets[key]
		if len(groupItems) == 0 {
			continue
		}
		groups = append(groups, Group{
			Key:         key,
			Label:       firstNonEmpty(cfg.label[key], key),
			Description: cfg.desc[key],
			Count:       len(groupItems),
			Items:       groupItems,
		})
		delete(buckets, key)
	}

	var unknownKeys []string
	for key := range buckets {
		unknownKeys = append(unknownKeys, key)
	}
	sort.Strings(unknownKeys)
	for _, key := range unknownKeys {
		groups = append(groups, Group{
			Key:         key,
			Label:       key,
			Description: "",
			Count:       len(buckets[key]),
			Items:       buckets[key],
		})
	}
	return groups
}

func countByType(items []Item, allow map[string]struct{}) int {
	total := 0
	for _, item := range items {
		if _, ok := allow[item.ToolType]; ok {
			total++
		}
	}
	return total
}

func parseExtra(raw string) (Extra, error) {
	extra := Extra{}
	if strings.TrimSpace(raw) == "" {
		return extra, nil
	}
	err := json.Unmarshal([]byte(raw), &extra)
	return extra, err
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
