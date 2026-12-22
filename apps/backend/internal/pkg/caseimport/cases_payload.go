package caseimport

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// /cases 载荷（对齐 qc-infra `GET /api/v1/case-mindmap/{doc_key}/cases` 的 data 形状，键名逐字相同）：
// 习惯读 qc-infra 载荷的脚本可直接切到平台；本包 parseQcInfra 也能把它读回来（往返）。
// 与 qc-infra 的差异：用例 status 恒 untested（平台不解析标题里的历史状态 icon）、
// supportsTimeline 恒 false（无时间线台账）、caseTemplates 取本平台新增用例的骨架。

type CasesPayload struct {
	Cases            []CasesPayloadCase    `json:"cases"`
	Modules          []CasesPayloadModule  `json:"modules"`
	Sections         []CasesPayloadSection `json:"sections"`
	Notes            []any                 `json:"notes"`
	DocTitle         string                `json:"docTitle"`
	TaskName         string                `json:"taskName"`
	DocKey           string                `json:"docKey"`
	DocVersion       int64                 `json:"docVersion"`
	RawEditOnly      bool                  `json:"rawEditOnly"`
	SupportsTimeline bool                  `json:"supportsTimeline"`
	DuplicateIDs     map[string][]int      `json:"duplicateIds"`
	CaseTemplates    map[string]string     `json:"caseTemplates"`
	Dialect          string                `json:"dialect"` // 上游方言名 ui | api（非 case_format）
	Capabilities     []string              `json:"capabilities"`
	Filters          []string              `json:"filters"`
	PageTitle        string                `json:"pageTitle"`
}

type CasesPayloadModule struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	ParentID *string  `json:"parentId"`
	Children []string `json:"children"`
	Line     int      `json:"line"`
}

type CasesPayloadCase struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Content  string            `json:"content"`
	Raw      string            `json:"raw"`
	Status   string            `json:"status"`
	Module   string            `json:"module"`
	ModuleID *string           `json:"moduleId"`
	Meta     map[string]string `json:"meta"`
}

type CasesPayloadSection struct {
	Title string `json:"title"`
	Level int    `json:"level"`
	Line  int    `json:"line"`
}

// CasesPayloadInput 文档身份位（集合层给）。
type CasesPayloadInput struct {
	DocKey     string
	TaskName   string
	DocVersion int64
}

// caseDesignMetaKeys qc-infra CASE_META_KEYS：case_design 的 meta 白名单。
var caseDesignMetaKeys = []string{"用例编号", "优先级", "难度级别", "前置条件", "用例状态", "用例来源", "覆盖维度", "所属旅程", "关联功能点"}

// caseDesignTailMeta content 尾部按序带出的 meta 键。
var caseDesignTailMeta = []string{"用例来源", "覆盖维度", "所属旅程", "关联功能点"}

// BuildCasesPayload 解析结果 + 原文 → /cases 载荷。text 必须是 set 解析时的同一份原文（标题行按行号回读）。
func BuildCasesPayload(set *Set, text string, in CasesPayloadInput) *CasesPayload {
	lines := splitLines([]byte(text))
	out := &CasesPayload{
		Cases: []CasesPayloadCase{}, Modules: []CasesPayloadModule{}, Sections: []CasesPayloadSection{}, Notes: []any{},
		DocTitle: set.Name, TaskName: in.TaskName, DocKey: in.DocKey, DocVersion: in.DocVersion,
		DuplicateIDs: map[string][]int{}, CaseTemplates: map[string]string{}, Capabilities: []string{"xmind"},
	}
	switch set.Kind {
	case KindAacw:
		out.Dialect, out.RawEditOnly, out.PageTitle = "api", true, "接口用例审核"
		out.Filters = []string{"类型", "优先级", "用例状态"}
	default:
		out.Dialect, out.RawEditOnly, out.PageTitle = "ui", false, "用例审核"
		out.Filters = []string{"优先级", "用例状态"}
	}
	for _, s := range set.Sections {
		out.Sections = append(out.Sections, CasesPayloadSection{Title: s.Title, Level: s.Level, Line: s.Line})
	}
	e := &editor{kind: set.Kind, lines: lines}
	tpl := strings.Join(e.skeleton(nil, ""), "\n")
	out.CaseTemplates["case"] = tpl
	if set.Kind == KindAacw {
		out.CaseTemplates["scenario"] = tpl
	}

	// 模块：按文档顺序编 mod-N（DFS 前序 = 标题出现顺序），parentId / children 用 mod id。
	modID := map[string]string{}
	index := map[string]int{}
	type caseAt struct {
		c       *Case
		modID   string
		modName string
	}
	var caseList []caseAt
	WalkIDs(set, func(id, parentID string, g *Group) {
		mid := fmt.Sprintf("mod-%d", len(out.Modules)+1)
		modID[id] = mid
		m := CasesPayloadModule{ID: mid, Title: g.Name, Children: []string{}, Line: g.Line}
		if pid, ok := modID[parentID]; ok && parentID != "" {
			m.ParentID = &pid
			out.Modules[index[parentID]].Children = append(out.Modules[index[parentID]].Children, mid)
		}
		index[id] = len(out.Modules)
		out.Modules = append(out.Modules, m)
	}, func(id, groupID string, c *Case) {
		caseList = append(caseList, caseAt{c: c, modID: modID[groupID]})
	})
	for i := range caseList {
		caseList[i].modName = out.Modules[index[groupOf(set, caseList[i].c)]].Title
	}
	sort.SliceStable(caseList, func(i, j int) bool { return caseList[i].c.Line < caseList[j].c.Line })

	seen := map[string][]int{}
	for _, item := range caseList {
		c := item.c
		seen[c.ExternalID] = append(seen[c.ExternalID], c.Line+1)
		title := c.Title
		if c.Line >= 0 && c.Line < len(lines) {
			if _, text := headingLevel(lines[c.Line]); text != "" {
				if _, t, ok := parseTCHeading(text); ok {
					title = t
				}
			}
		}
		pc := CasesPayloadCase{ID: c.ExternalID, Title: title, Status: "untested", Module: item.modName, Meta: map[string]string{}}
		mid := item.modID
		pc.ModuleID = &mid
		if set.Kind == KindAacw {
			pc.Content, pc.Raw = c.Raw, c.Raw
			for _, key := range []string{"类型", "用例状态", "优先级"} {
				if v := extractField(c.Raw, key); v != "" {
					pc.Meta[key] = v
				}
			}
		} else {
			pc.Meta = caseDesignMeta(c)
			pc.Content = caseDesignContent(c, pc.Meta)
		}
		if grade := normalizePriority(pc.Meta["优先级"]); grade != "" {
			pc.Meta["优先级档"] = grade
		}
		out.Cases = append(out.Cases, pc)
	}
	for id, at := range seen {
		if len(at) > 1 {
			out.DuplicateIDs[id] = at
		}
	}
	return out
}

// groupOf 用例所属分组的图谱 id（WalkIDs 同序）。
func groupOf(set *Set, target *Case) string {
	found := ""
	WalkIDs(set, nil, func(id, groupID string, c *Case) {
		if c == target {
			found = groupID
		}
	})
	return found
}

// caseDesignMeta 结构化解析结果 → qc-infra meta（只收白名单键、值非空）。
func caseDesignMeta(c *Case) map[string]string {
	meta := map[string]string{"用例编号": c.ExternalID}
	if c.Level != "" {
		meta["优先级"] = c.Level
	}
	if c.Precondition != "" {
		meta["前置条件"] = c.Precondition
	}
	for _, key := range caseDesignMetaKeys {
		if v := strings.TrimSpace(c.CustomFields[key]); v != "" {
			meta[key] = v
		}
	}
	return meta
}

// caseDesignContent 照 qc-infra case_to_content：前置条件 + ATK 步骤表 + 测试数据 + 尾部 meta，段间空行。
func caseDesignContent(c *Case, meta map[string]string) string {
	var parts []string
	if pre := meta["前置条件"]; pre != "" {
		parts = append(parts, "- **前置条件**: "+pre)
	}
	if table := atkStepTable(c.Steps); table != "" {
		parts = append(parts, table)
	}
	if data := caseDesignTestData(c.Raw); len(data) > 0 {
		for i := range data {
			data[i] = "  - " + data[i]
		}
		parts = append(parts, "- **测试数据**:\n"+strings.Join(data, "\n"))
	}
	for _, key := range caseDesignTailMeta {
		if v := meta[key]; v != "" {
			parts = append(parts, "- **"+key+"**: "+v)
		}
	}
	return strings.Join(parts, "\n\n")
}

// atkStepTable 步骤/预期 → ai-test-kit 步骤表格（首列连续序号；续行与子项折成 <br>，竖线转义）。
func atkStepTable(steps []Step) string {
	if len(steps) == 0 {
		return ""
	}
	cell := func(s string) string {
		ls := strings.Split(s, "\n")
		for i := 1; i < len(ls); i++ {
			t := strings.TrimSpace(ls[i])
			if strings.HasPrefix(t, "- ") {
				t = "• " + strings.TrimPrefix(t, "- ")
			}
			ls[i] = t
		}
		return strings.ReplaceAll(strings.Join(ls, "<br>"), "|", `\|`)
	}
	out := []string{"- **测试步骤**:", "", "  | # | 操作 | 期望结果 | 步骤结果 |", "  |---|------|----------|----------|"}
	for i, s := range steps {
		out = append(out, fmt.Sprintf("  | %d | %s | %s |  |", i+1, cell(s.Step), cell(s.Expected)))
	}
	out = append(out, "")
	return strings.Join(out, "\n")
}

// caseDesignTestData 原文里「**测试数据**」节下的条目（到下一个粗体字段为止，剥 `- `）。
func caseDesignTestData(raw string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(raw, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "**测试数据**") {
			in = true
			continue
		}
		if !in {
			continue
		}
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "**") {
			break
		}
		out = append(out, strings.TrimPrefix(t, "- "))
	}
	return out
}

var (
	// Go 正则无前瞻：qc-infra 的「横杠式 | 粗体式」一条写成三条，顺序横杠 → 严格粗体 → 宽松粗体（键带注释尾）。
	fieldDashRe    = regexp.MustCompile(`^-\s+(.+?)\s*[:：]\s*(.*)$`)
	fieldBoldRe    = regexp.MustCompile(`^\*\*([^*]+?)\*\*\s*[:：]\s*(.*?)\s*$`)
	fieldBoldLaxRe = regexp.MustCompile(`^\*\*(.+?)\s*[:：]\s*(.*)$`)
	fieldNoteRe    = regexp.MustCompile(`[（(【\[].*$`)
)

// extractField 照 qc-infra 提字段：横杠式 / 粗体式字段行首个命中的值；跳过代码围栏；键剥粗体与注释尾。
func extractField(body, key string) string {
	inFence := false
	for _, raw := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimLeft(raw, " \t"), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		s := strings.TrimRight(raw, " \t")
		for _, re := range []*regexp.Regexp{fieldDashRe, fieldBoldRe, fieldBoldLaxRe} {
			if m := re.FindStringSubmatch(s); m != nil {
				name := strings.TrimSpace(fieldNoteRe.ReplaceAllString(strings.ReplaceAll(m[1], "**", ""), ""))
				if name == key {
					return strings.TrimSpace(m[2])
				}
			}
		}
	}
	return ""
}

// normalizePriority 照 qc-infra 归一优先级：截到首个空白/注释符，全角折半角，PO（字母 O）当 P0，只认 P0~P3。
func normalizePriority(v string) string {
	s := strings.TrimSpace(v)
	for i, ch := range s {
		if ch == ' ' || ch == '\t' || strings.ContainsRune("（(【[、,，:：/|", ch) {
			s = s[:i]
			break
		}
	}
	s = strings.ToUpper(s)
	s = strings.NewReplacer("Ｐ", "P", "O", "O", "０", "0", "１", "1", "２", "2", "３", "3", " ", "").Replace(s)
	if strings.HasPrefix(s, "PO") {
		s = "P0" + s[2:]
	}
	switch s {
	case "P0", "P1", "P2", "P3":
		return s
	}
	return ""
}
