package caseimport

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// md 真源集合的编辑引擎（技术方案 §21，照 qc-infra `case_mindmap/apply_ops.py` + `tree_ops.py` 移植）：
// 对 md 全文做行级手术，不重排未触碰的区域。分组/用例一律用本包 WalkIDs 合成的图谱 id 指认
// （解析那一刻钉死的行号句柄，随批内增删行平移），临时 id 由前端给、本批内可被后续 op 指到。
//
// 执行顺序是原实现的核心不变量：分组改名 → 分组新增 → 删用例 → 移动用例 → 删分组（级联）
// → 空行收敛 → 新增用例 → 改用例 → B2 空号重排。改号只在 case_design：跨顶层模块移动取目标模块码下的
// max+1；批内「失去用例」的模块码（删除或移出）按文档顺序重排成 001..n 消除空号（qc-infra B2，两段式临时号防撞）；
// aacw 编号含接口名，一律保号。

// Op 一条结构化操作。id 字段既可是图谱 id（g1-2 / g1-c3），也可是本批 add_* 给出的 temp_id。
type Op struct {
	Op       string `json:"op"`                  // rename_group | add_group | delete_group | add_case | delete_case | move_case | rename_case | edit_case
	GroupID  string `json:"group_id,omitempty"`  // rename/delete_group 的对象；add_case/move_case 的目标分组
	ParentID string `json:"parent_id,omitempty"` // add_group：父分组；空=顶层
	AfterID  string `json:"after_id,omitempty"`  // add_group：插在该分组块之后；add_case/move_case：插在该用例之后
	CaseID   string `json:"case_id,omitempty"`   // delete/move/rename/edit_case 的对象
	TempID   string `json:"temp_id,omitempty"`   // add_group / add_case：前端临时 id
	Name     string `json:"name,omitempty"`      // 分组名
	Title    string `json:"title,omitempty"`     // 用例标题
	Raw      string `json:"raw,omitempty"`       // 用例正文（标题行之下，不含收尾 ---）
}

// EditResult 一次批量操作的结果摘要。
type EditResult struct {
	Added   map[string]string `json:"added"`   // temp_id → 新用例编号
	Deleted []string          `json:"deleted"` // 删除的用例编号（含分组级联）
	Updated []string          `json:"updated"` // 改名/改正文/移动过的用例编号（改号后以新编号计）
	Renamed map[string]string `json:"renamed"` // 旧编号 → 新编号（case_design 跨顶层模块移动按模块码改号）
}

// OpError 某条 op 无法执行（对象不存在、方言不支持等）；调用方按 422 回。
type OpError struct {
	Index int
	Op    string
	Msg   string
}

func (e *OpError) Error() string { return fmt.Sprintf("ops[%d] %s: %s", e.Index, e.Op, e.Msg) }

// WalkIDs 按深度优先为分组与用例合成稳定 id（分组 g1、g1-2…；用例 {分组}-c{n}；分组自身用例先于子分组）。
// 图谱与编辑引擎共用同一套 id：按同一版本正文解析即可互相指认。
func WalkIDs(set *Set, onGroup func(id, parentID string, g *Group), onCase func(id, groupID string, c *Case)) {
	var walk func(parentID string, list []*Group)
	walk = func(parentID string, list []*Group) {
		for i, g := range list {
			id := "g" + strconv.Itoa(i+1)
			if parentID != "" {
				id = parentID + "-" + strconv.Itoa(i+1)
			}
			if onGroup != nil {
				onGroup(id, parentID, g)
			}
			for j := range g.Cases {
				if onCase != nil {
					onCase(id+"-c"+strconv.Itoa(j+1), id, &g.Cases[j])
				}
			}
			walk(id, g.Children)
		}
	}
	walk("", set.Groups)
}

// EditSupported 该方言是否支持编辑（仅 tradeui 两个 md 方言）。
func EditSupported(kind Kind) bool { return kind == KindCaseDesign || kind == KindAacw }

// ApplyOps 批量应用结构化操作，返回新 md 全文与结果摘要。text 必须是该 kind 可解析的 md。
func ApplyOps(kind Kind, text string, ops []Op) (string, *EditResult, error) {
	if !EditSupported(kind) {
		return "", nil, fmt.Errorf("方言 %s 不支持编辑", kind)
	}
	set, err := Parse(kind, []byte(text))
	if err != nil {
		return "", nil, err
	}
	e := &editor{
		kind:      kind,
		lines:     strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n"),
		groupLine: map[string]int{},
		caseExt:   map[string]string{},
		res:       &EditResult{Added: map[string]string{}, Renamed: map[string]string{}},
		lostCodes: map[string]bool{},
	}
	WalkIDs(set, func(id, _ string, g *Group) { e.groupLine[id] = g.Line },
		func(id, _ string, c *Case) { e.caseExt[id] = c.ExternalID })
	for i := range ops {
		if ops[i].Op == "" {
			return "", nil, &OpError{i, "", "缺少 op"}
		}
		switch ops[i].Op {
		case "rename_group", "add_group", "delete_group", "add_case", "delete_case", "move_case", "rename_case", "edit_case":
		default:
			return "", nil, &OpError{i, ops[i].Op, "未知操作"}
		}
		// 标题/分组名落成一行标题，换行会把后半截挤进正文
		ops[i].Title = newlineToSpace.Replace(ops[i].Title)
		ops[i].Name = newlineToSpace.Replace(ops[i].Name)
		if line, bad := bodyStructureLine(ops[i].Raw); bad {
			return "", nil, &OpError{i, ops[i].Op, "正文里不能有 1~4 级标题行（会被当成新的分组或用例）: " + line}
		}
	}
	if err := e.apply(ops); err != nil {
		return "", nil, err
	}
	e.collapseBlankLines()
	return strings.Join(e.lines, "\n"), e.res, nil
}

var newlineToSpace = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// bodyStructureLine 用例正文（add_case / edit_case 的 raw）里的 1~4 级标题行：解析器会把它当成新的分组/用例标题，整篇结构被打乱。
func bodyStructureLine(raw string) (string, bool) {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if lvl, _ := headingLevel(line); lvl >= 1 && lvl <= 4 {
			return line, true
		}
	}
	return "", false
}

type editor struct {
	kind      Kind
	lines     []string
	groupLine map[string]int    // 图谱/临时分组 id → 标题行号（-1 = 已删除）
	caseExt   map[string]string // 图谱/临时用例 id → 用例编号
	res       *EditResult
	lostCodes map[string]bool // 批内失去过用例的模块码（删除 / 移出改号），B2 重排范围
}

func (e *editor) apply(ops []Op) error {
	// ① 分组改名（原地替换，不移行）
	for i, op := range ops {
		if op.Op != "rename_group" {
			continue
		}
		idx := e.groupIdx(op.GroupID)
		if idx < 0 {
			return &OpError{i, op.Op, "分组不存在: " + op.GroupID}
		}
		lvl, _ := headingLevel(e.lines[idx])
		e.lines[idx] = strings.Repeat("#", lvl) + " " + strings.TrimSpace(op.Name)
	}
	// ② 分组新增
	for i, op := range ops {
		if op.Op != "add_group" {
			continue
		}
		if strings.TrimSpace(op.TempID) == "" {
			return &OpError{i, op.Op, "缺少 temp_id"}
		}
		level, insertAt := 2, len(e.lines)
		parentIdx := -1
		if op.ParentID != "" {
			parentIdx = e.groupIdx(op.ParentID)
			if parentIdx < 0 {
				return &OpError{i, op.Op, "父分组不存在: " + op.ParentID}
			}
			plvl, _ := headingLevel(e.lines[parentIdx])
			if plvl >= 3 {
				return &OpError{i, op.Op, "该方言最多两级分组，不能在三级分组下再建子分组"}
			}
			level = plvl + 1
		}
		switch {
		case op.AfterID != "":
			aidx := e.groupIdx(op.AfterID)
			if aidx < 0 {
				return &OpError{i, op.Op, "锚点分组不存在: " + op.AfterID}
			}
			insertAt = e.moduleBlockEnd(aidx)
		case parentIdx >= 0:
			insertAt = e.moduleBlockEnd(parentIdx)
		case e.kind == KindAacw:
			// aacw 文档尾部有「覆盖小结 / 待确认」等结构大节：无锚点时插到最后一个承载用例的同级模块段之后。
			if tail := e.lastCaseBearingModuleEnd(level); tail >= 0 {
				insertAt = tail
			}
		}
		chunk := []string{"", strings.Repeat("#", level) + " " + strings.TrimSpace(op.Name), ""}
		e.insert(insertAt, chunk)
		e.groupLine[op.TempID] = insertAt + 1
	}
	// ③ 删用例
	for i, op := range ops {
		if op.Op != "delete_case" {
			continue
		}
		ext, ok := e.caseExt[op.CaseID]
		if !ok {
			return &OpError{i, op.Op, "用例不存在: " + op.CaseID}
		}
		start, end, found := e.findCaseBlock(ext)
		if !found {
			return &OpError{i, op.Op, "用例块定位失败: " + ext}
		}
		e.remove(start, end)
		e.res.Deleted = append(e.res.Deleted, ext)
		e.markLost(ext)
	}
	// ④ 移动用例（case_design 跨顶层模块按模块码改号）
	for i, op := range ops {
		if op.Op != "move_case" {
			continue
		}
		ext, ok := e.caseExt[op.CaseID]
		if !ok {
			return &OpError{i, op.Op, "用例不存在: " + op.CaseID}
		}
		start, end, found := e.findCaseBlock(ext)
		if !found {
			return &OpError{i, op.Op, "用例块定位失败: " + ext}
		}
		chunk := append([]string(nil), e.lines[start:end]...)
		e.remove(start, end)
		insertAt := -1
		if op.AfterID != "" {
			if aext, ok := e.caseExt[op.AfterID]; ok {
				if _, aend, ok := e.findCaseBlock(aext); ok {
					insertAt = aend
				}
			}
		}
		midx := e.groupIdx(op.GroupID)
		if insertAt < 0 {
			if midx < 0 {
				return &OpError{i, op.Op, "目标分组不存在: " + op.GroupID}
			}
			insertAt = e.moduleCaseAreaEnd(midx)
		}
		e.insert(insertAt, chunk)
		// case_design：跨顶层模块移动按目标模块码改号（TC_{M0x}_{max+1}），标题行与正文「用例编号」行同步。
		if midx < 0 && op.AfterID != "" {
			if aext, ok := e.caseExt[op.AfterID]; ok {
				if astart, _, ok := e.findCaseBlock(aext); ok {
					midx = e.moduleOfLine(astart)
				}
			}
		}
		if newID := e.renumberForModule(ext, midx); newID != "" && newID != ext {
			if start, end, ok := e.findCaseBlock(ext); ok {
				e.renameCaseID(start, end, ext, newID)
				e.caseExt[op.CaseID] = newID
				e.res.Renamed[ext] = newID
				e.markLost(ext)
				ext = newID
			}
		}
		e.res.Updated = appendUnique(e.res.Updated, ext)
	}
	// ⑤ 删分组（级联其下用例）
	for i, op := range ops {
		if op.Op != "delete_group" {
			continue
		}
		idx := e.groupIdx(op.GroupID)
		if idx < 0 {
			return &OpError{i, op.Op, "分组不存在: " + op.GroupID}
		}
		end := e.moduleBlockEnd(idx)
		for k := idx; k < end; k++ {
			if _, id, _, ok := e.recognizeCase(e.lines[k]); ok {
				e.res.Deleted = appendUnique(e.res.Deleted, id)
				e.markLost(id)
			}
		}
		e.remove(idx, end)
	}
	e.collapseBlankLines()
	// ⑥ 新增用例
	for i, op := range ops {
		if op.Op != "add_case" {
			continue
		}
		if strings.TrimSpace(op.TempID) == "" {
			return &OpError{i, op.Op, "缺少 temp_id"}
		}
		midx := -1
		if op.GroupID != "" {
			midx = e.groupIdx(op.GroupID)
			if midx < 0 {
				return &OpError{i, op.Op, "目标分组不存在: " + op.GroupID}
			}
		}
		// 锚点必须直属目标分组，否则弃用改按分组归位。
		anchor := ""
		if op.AfterID != "" {
			if aext, ok := e.caseExt[op.AfterID]; ok {
				if astart, _, ok := e.findCaseBlock(aext); ok && (midx < 0 || e.moduleOfLine(astart) == midx) {
					anchor = aext
				}
			}
		}
		ref := anchor
		if ref == "" && midx >= 0 {
			ref = e.lastCaseInModule(midx, false)
			if ref == "" {
				ref = e.lastCaseInModule(midx, true)
			}
			if ref == "" {
				if pidx := e.parentModuleOf(midx); pidx >= 0 {
					ref = e.lastCaseInModule(pidx, true)
				}
			}
		}
		if ref == "" {
			ref = e.lastCaseInDoc()
		}
		newID := e.nextCaseID(ref)
		title := strings.TrimSpace(op.Title)
		if title == "" {
			title = "新增用例"
		}
		level := 4
		refLine := ""
		var refBody []string
		if ref != "" {
			if rstart, rend, ok := e.findCaseBlock(ref); ok {
				level, _, _, _ = e.recognizeCase(e.lines[rstart])
				refLine = e.lines[rstart]
				refBody = e.lines[rstart+1 : rend]
			}
		}
		var body []string
		if strings.TrimSpace(op.Raw) != "" {
			body = strings.Split(strings.Trim(strings.ReplaceAll(op.Raw, "\r\n", "\n"), "\n"), "\n")
		} else {
			body = e.skeleton(refBody, newID)
		}
		chunk := append([]string{"", e.renderCaseTitle(level, newID, title, refLine)}, body...)
		chunk = append(chunk, "", "---", "")
		insertAt := len(e.lines)
		switch {
		case anchor != "":
			_, aend, _ := e.findCaseBlock(anchor)
			insertAt = aend
		case midx >= 0:
			insertAt = e.moduleCaseAreaEnd(midx)
		default:
			if last := e.lastCaseInDoc(); last != "" {
				if _, lend, ok := e.findCaseBlock(last); ok {
					insertAt = lend
				}
			}
		}
		e.insert(insertAt, chunk)
		e.caseExt[op.TempID] = newID
		e.res.Added[op.TempID] = newID
	}
	// ⑦ 改用例（标题 / 正文）
	for i, op := range ops {
		if op.Op != "rename_case" && op.Op != "edit_case" {
			continue
		}
		ext, ok := e.caseExt[op.CaseID]
		if !ok {
			return &OpError{i, op.Op, "用例不存在: " + op.CaseID}
		}
		start, end, found := e.findCaseBlock(ext)
		if !found {
			return &OpError{i, op.Op, "用例块定位失败: " + ext}
		}
		level, _, oldTitle, _ := e.recognizeCase(e.lines[start])
		title := strings.TrimSpace(op.Title)
		if title == "" {
			title = oldTitle
		}
		title = e.keepTitlePrefix(e.lines[start], title)
		if op.Op == "rename_case" {
			e.lines[start] = e.renderCaseTitle(level, ext, title, e.lines[start])
		} else {
			hadRule := false
			for k := start + 1; k < end; k++ {
				if strings.TrimSpace(e.lines[k]) == "---" {
					hadRule = true
					break
				}
			}
			body := strings.Split(strings.Trim(strings.ReplaceAll(op.Raw, "\r\n", "\n"), "\n"), "\n")
			if len(body) == 1 && body[0] == "" {
				body = nil
			}
			block := append([]string{e.renderCaseTitle(level, ext, title, e.lines[start])}, body...)
			if hadRule {
				block = append(block, "", "---", "")
			} else {
				block = append(block, "")
			}
			e.remove(start, end)
			e.insert(start, block)
		}
		if _, added := e.res.Added[op.CaseID]; !added {
			e.res.Updated = appendUnique(e.res.Updated, ext)
		}
	}
	// ⑧ B2 空号重排：只重排批内失去过用例的模块码
	e.compactLostCodes()
	return nil
}

// markLost 记一笔「该模块码失去了一条用例」（case_design 才有模块码）。
func (e *editor) markLost(ext string) {
	if e.kind != KindCaseDesign {
		return
	}
	if m := caseDesignModuleCodeRe.FindStringSubmatch(ext); m != nil {
		e.lostCodes[m[1]] = true
	}
}

// compactLostCodes qc-infra B2：失去过用例的模块码按文档顺序重排成 TC_{code}_001..n；未失去用例的模块码不动。
// 两段式：先全改成临时号再改终值，避免「新号正是另一条待改的旧号」时撞号。
func (e *editor) compactLostCodes() {
	if e.kind != KindCaseDesign || len(e.lostCodes) == 0 {
		return
	}
	type plan struct{ old, tmp, final string }
	var plans []plan
	seq := map[string]int{}
	k := 0
	for i := range e.lines {
		_, id, _, ok := e.recognizeCase(e.lines[i])
		if !ok {
			continue
		}
		m := caseDesignModuleCodeRe.FindStringSubmatch(id)
		if m == nil || !e.lostCodes[m[1]] {
			continue
		}
		seq[m[1]]++
		final := fmt.Sprintf("TC_%s_%03d", m[1], seq[m[1]])
		if final == id {
			continue
		}
		k++
		plans = append(plans, plan{old: id, tmp: fmt.Sprintf("TC_ZZTMP_%04d", k), final: final})
	}
	if len(plans) == 0 {
		return
	}
	for _, p := range plans {
		if start, end, ok := e.findCaseBlock(p.old); ok {
			e.renameCaseID(start, end, p.old, p.tmp)
		}
	}
	rename := map[string]string{}
	for _, p := range plans {
		if start, end, ok := e.findCaseBlock(p.tmp); ok {
			e.renameCaseID(start, end, p.tmp, p.final)
			rename[p.old] = p.final
		}
	}
	e.applyRename(rename)
}

// applyRename 把一轮改号同步到 id 映射与结果摘要：Added 的新号、Updated、Renamed 的终值可能被再次改号
// （orig→mid 之后 mid→new，登记为 orig→new；mid 不作为新的旧号出现）。
func (e *editor) applyRename(rename map[string]string) {
	chained := map[string]bool{}
	for k, v := range e.res.Renamed {
		if n, ok := rename[v]; ok {
			e.res.Renamed[k] = n
			chained[v] = true
		}
	}
	for old, n := range rename {
		if !chained[old] {
			e.res.Renamed[old] = n
		}
	}
	for k, v := range e.caseExt {
		if n, ok := rename[v]; ok {
			e.caseExt[k] = n
		}
	}
	for k, v := range e.res.Added {
		if n, ok := rename[v]; ok {
			e.res.Added[k] = n
		}
	}
	for i, v := range e.res.Updated {
		if n, ok := rename[v]; ok {
			e.res.Updated[i] = n
		}
	}
}

// ===== 定位 =====

func (e *editor) groupIdx(id string) int {
	if id == "" {
		return -1
	}
	idx, ok := e.groupLine[id]
	if !ok {
		return -1
	}
	return idx
}

// recognizeCase 用例标题行 → (级别, 编号, 标题)。与解析器同一判据（parseTCHeading），只认 4 级。
func (e *editor) recognizeCase(line string) (int, string, string, bool) {
	lvl, text := headingLevel(line)
	if lvl != 4 {
		return 0, "", "", false
	}
	if e.kind == KindAacw && strings.HasPrefix(text, "接口前提") {
		return 0, "", "", false
	}
	id, title, ok := parseTCHeading(text)
	if !ok {
		return 0, "", "", false
	}
	return lvl, id, title, true
}

// isModuleHeading 分组标题：2/3 级且非结构大节（与解析器同口径）。
func (e *editor) isModuleHeading(idx int) (int, bool) {
	lvl, text := headingLevel(e.lines[idx])
	if lvl != 2 && lvl != 3 {
		return 0, false
	}
	switch e.kind {
	case KindCaseDesign:
		if caseDesignSectionRe.MatchString(text) {
			return 0, false
		}
	case KindAacw:
		if aacwIsSection(e.lines, idx) {
			return 0, false
		}
	}
	return lvl, true
}

func (e *editor) renderCaseTitle(level int, id, title, _ string) string {
	if level < 2 {
		level = 4
	}
	return strings.TrimRight(strings.Repeat("#", level)+" "+id+": "+strings.TrimSpace(title), " ")
}

// keepTitlePrefix 重渲同一条用例的标题行时保住「[正常]」类型前缀：解析器把它剥进 TestType、
// 图谱标题不带它，编辑端回传的新标题自然也没有；新标题自带中括号前缀时按新标题走。
func (e *editor) keepTitlePrefix(oldLine, title string) string {
	if e.kind != KindCaseDesign {
		return title
	}
	_, _, oldTitle, ok := e.recognizeCase(oldLine)
	if !ok {
		return title
	}
	if _, prefix := stripBracketPrefix(oldTitle); prefix != "" && !strings.HasPrefix(strings.TrimSpace(title), "[") {
		return "[" + prefix + "] " + strings.TrimSpace(title)
	}
	return title
}

// findCaseBlock 用例块 [start, end)：止于下一标题，或单独一行 ---（含其后空行）。
func (e *editor) findCaseBlock(ext string) (int, int, bool) {
	start := -1
	for i := range e.lines {
		if _, id, _, ok := e.recognizeCase(e.lines[i]); ok && id == ext {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	end := len(e.lines)
	for j := start + 1; j < len(e.lines); j++ {
		ln := strings.TrimRight(e.lines[j], " \t")
		if lvl, _ := headingLevel(ln); lvl > 0 {
			end = j
			break
		}
		if ln == "---" {
			end = j + 1
			for end < len(e.lines) && strings.TrimSpace(e.lines[end]) == "" {
				end++
			}
			break
		}
	}
	return start, end, true
}

// moduleBlockEnd 分组整块（含子树）结束：下一个级别 ≤ 本分组的标题行，否则文末。
func (e *editor) moduleBlockEnd(idx int) int {
	level, _ := headingLevel(e.lines[idx])
	for j := idx + 1; j < len(e.lines); j++ {
		if lvl, _ := headingLevel(e.lines[j]); lvl > 0 && lvl <= level {
			return j
		}
	}
	return len(e.lines)
}

// moduleCaseAreaEnd 分组自身用例区末尾 = 首个子分组标题之前；无子分组时同整块末尾。
func (e *editor) moduleCaseAreaEnd(idx int) int {
	level, _ := headingLevel(e.lines[idx])
	end := e.moduleBlockEnd(idx)
	for j := idx + 1; j < end; j++ {
		if lvl, ok := e.isModuleHeading(j); ok && lvl > level {
			return j
		}
	}
	return end
}

// moduleOfLine 某行往上最近的分组标题行号；找不到 -1。
func (e *editor) moduleOfLine(line int) int {
	for i := line; i >= 0; i-- {
		if _, ok := e.isModuleHeading(i); ok {
			return i
		}
	}
	return -1
}

// lastCaseInModule 分组段内最后一条用例编号；subtree=false 只看自身用例区。
func (e *editor) lastCaseInModule(idx int, subtree bool) string {
	end := e.moduleCaseAreaEnd(idx)
	if subtree {
		end = e.moduleBlockEnd(idx)
	}
	last := ""
	for k := idx; k < end; k++ {
		if _, id, _, ok := e.recognizeCase(e.lines[k]); ok {
			last = id
		}
	}
	return last
}

// parentModuleOf 分组的父分组标题行号（级别更小的最近分组标题）；顶层返回 -1。
func (e *editor) parentModuleOf(idx int) int {
	level, _ := headingLevel(e.lines[idx])
	for i := idx - 1; i >= 0; i-- {
		if lvl, ok := e.isModuleHeading(i); ok && lvl < level {
			return i
		}
	}
	return -1
}

func (e *editor) lastCaseInDoc() string {
	last := ""
	for k := range e.lines {
		if _, id, _, ok := e.recognizeCase(e.lines[k]); ok {
			last = id
		}
	}
	return last
}

// lastCaseBearingModuleEnd 最后一个「段内有用例」的 level 级分组段末尾；没有返回 -1。
func (e *editor) lastCaseBearingModuleEnd(level int) int {
	tail := -1
	for i := range e.lines {
		lvl, ok := e.isModuleHeading(i)
		if !ok || lvl != level {
			continue
		}
		end := e.moduleBlockEnd(i)
		for k := i; k < end; k++ {
			if _, _, _, ok := e.recognizeCase(e.lines[k]); ok {
				tail = end
				break
			}
		}
	}
	return tail
}

// ===== 编号与骨架 =====

var (
	caseDesignModuleCodeRe  = regexp.MustCompile(`^TC_(M\d+)_`)
	caseDesignTitleCodeRe   = regexp.MustCompile(`^(M\d+)\b`)
	caseDesignNumberFieldRe = regexp.MustCompile(`^(\s*(?:[-*]\s+)?\*\*用例编号\*\*\s*[:：]\s*)(\S*)(.*)$`)
	caseIDTailRe            = regexp.MustCompile(`^(.*?)([-_])(\d+)\s*$`)
)

// renumberForModule case_design 用例落到某分组后应有的编号：取该分组所属顶层模块的模块码
// （标题 `## M02 …` 的 M02；标题无码则照该模块下已有用例的编号码），码不变则保号；aacw 一律保号。
func (e *editor) renumberForModule(ext string, moduleIdx int) string {
	if e.kind != KindCaseDesign || moduleIdx < 0 {
		return ""
	}
	cur := caseDesignModuleCodeRe.FindStringSubmatch(ext)
	if cur == nil {
		return ""
	}
	top := moduleIdx
	for {
		p := e.parentModuleOf(top)
		if p < 0 {
			break
		}
		top = p
	}
	_, title := headingLevel(e.lines[top])
	code := ""
	if m := caseDesignTitleCodeRe.FindStringSubmatch(title); m != nil {
		code = m[1]
	} else {
		end := e.moduleBlockEnd(top)
		for k := top; k < end; k++ {
			if _, id, _, ok := e.recognizeCase(e.lines[k]); ok && id != ext {
				if m := caseDesignModuleCodeRe.FindStringSubmatch(id); m != nil {
					code = m[1]
					break
				}
			}
		}
	}
	if code == "" || code == cur[1] {
		return ""
	}
	return fmt.Sprintf("TC_%s_%03d", code, maxSuffix(strings.Join(e.lines, "\n"), "TC_"+code+"_")+1)
}

// renameCaseID 改用例编号：标题行重渲染，case_design 还同步正文的「用例编号」字段行。
func (e *editor) renameCaseID(start, end int, oldID, newID string) {
	level, _, title, _ := e.recognizeCase(e.lines[start])
	e.lines[start] = e.renderCaseTitle(level, newID, e.keepTitlePrefix(e.lines[start], title), e.lines[start])
	for k := start + 1; k < end && k < len(e.lines); k++ {
		if m := caseDesignNumberFieldRe.FindStringSubmatch(e.lines[k]); m != nil && m[2] == oldID {
			e.lines[k] = m[1] + newID + m[3]
			break
		}
	}
}

// nextCaseID 下一个可用编号：case_design 按参照编号的模块码 `TC_{M01}_{nnn}`；
// aacw 按参照编号拆前缀与分隔符 `TC_create_001` → `TC_create_002`。无参照时 `TC_M01_001` / `TC_NEW_001`。
func (e *editor) nextCaseID(ref string) string {
	text := strings.Join(e.lines, "\n")
	if e.kind == KindCaseDesign {
		code := "M01"
		if m := caseDesignModuleCodeRe.FindStringSubmatch(ref); m != nil {
			code = m[1]
		}
		return fmt.Sprintf("TC_%s_%03d", code, maxSuffix(text, "TC_"+code+"_")+1)
	}
	prefix, sep := "TC_NEW", "_"
	if m := caseIDTailRe.FindStringSubmatch(ref); m != nil {
		prefix, sep = m[1], m[2]
	}
	return fmt.Sprintf("%s%s%03d", prefix, sep, maxSuffix(text, prefix+sep)+1)
}

func maxSuffix(text, prefix string) int {
	re := regexp.MustCompile(regexp.QuoteMeta(prefix) + `(\d+)`)
	max := 0
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > max {
			max = n
		}
	}
	return max
}

var (
	skeletonFieldRe = regexp.MustCompile(`^(\s*(?:[-*]\s+)?\*\*[^*]+\*\*\s*[:：])\s*(.*)$`)
	skeletonDashRe  = regexp.MustCompile(`^(\s*-\s+[^:：*]+[:：])\s*(.*)$`)
)

// skeleton 新用例正文骨架：照参照用例的字段标签逐行列出、值留空（编号填新号），
// 步骤/预期节各留一条空条目；没有参照时按方言给最小字段集。
func (e *editor) skeleton(refBody []string, newID string) []string {
	stepKeys, expectKeys := caseDesignStepKeys, caseDesignExpectKeys
	if e.kind == KindAacw {
		stepKeys, expectKeys = aacwStepKeys, aacwExpectKeys
	}
	var out []string
	emit := func(label, value string) {
		out = append(out, strings.TrimRight(label+" "+value, " "))
	}
	for _, line := range refBody {
		var label, key string
		if m := skeletonFieldRe.FindStringSubmatch(line); m != nil {
			label = m[1]
			key = strings.TrimSpace(strings.Trim(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(m[1]), "-* ")), "*:："))
		} else if m := skeletonDashRe.FindStringSubmatch(line); m != nil {
			label = m[1]
			key = strings.TrimSpace(strings.Trim(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(m[1]), "- ")), ":："))
		} else if m := boldHeaderRe.FindStringSubmatch(line); m != nil {
			key = strings.TrimSpace(m[1])
			if stepKeys[key] || expectKeys[key] {
				out = append(out, strings.TrimSpace(line), "1. ")
			}
			continue
		} else {
			continue
		}
		switch {
		case key == "用例编号":
			emit(label, newID)
		case stepKeys[key] || expectKeys[key]:
			out = append(out, strings.TrimSpace(label), "1. ")
		default:
			emit(label, "")
		}
	}
	if len(out) > 0 {
		return out
	}
	if e.kind == KindCaseDesign {
		return []string{"**用例编号**: " + newID, "**优先级**: P2", "**前置条件**: ", "**测试步骤**:", "1. ", "**预期结果**:", "1. "}
	}
	return []string{"**类型**: ", "**优先级**: P2", "**前置条件**: ", "**步骤**:", "1. ", "**预期**:", "1. "}
}

// ===== 行编辑（句柄随之平移） =====

func (e *editor) remove(start, end int) {
	for k, v := range e.groupLine {
		switch {
		case v >= end:
			e.groupLine[k] = v - (end - start)
		case v >= start:
			e.groupLine[k] = -1
		}
	}
	e.lines = append(e.lines[:start], e.lines[end:]...)
}

func (e *editor) insert(at int, chunk []string) {
	for k, v := range e.groupLine {
		if v >= at {
			e.groupLine[k] = v + len(chunk)
		}
	}
	out := make([]string, 0, len(e.lines)+len(chunk))
	out = append(out, e.lines[:at]...)
	out = append(out, chunk...)
	out = append(out, e.lines[at:]...)
	e.lines = out
}

// collapseBlankLines 连续空行压成一行（文首不留空行；文末恰好留一个换行），句柄跟着平移。
func (e *editor) collapseBlankLines() {
	i := 0
	for i < len(e.lines) {
		if strings.TrimSpace(e.lines[i]) != "" {
			i++
			continue
		}
		j := i
		for j < len(e.lines) && strings.TrimSpace(e.lines[j]) == "" {
			j++
		}
		keep := 1
		if i == 0 || j >= len(e.lines) {
			keep = 0
		}
		if j-i > keep {
			e.remove(i+keep, j)
		}
		i += keep + 1
	}
	if n := len(e.lines); n == 0 || e.lines[n-1] != "" {
		e.lines = append(e.lines, "")
	}
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
