// Package casemerge 实现用例的元素级三方合并（技术方案 §5.5）。
// 草稿提交、提案接受、MERGED 撤销（逆向合并）共用同一实现：
//   - 标量字段按字段、steps 按 sid 元素、custom_fields 按键、tags 按增删集合取并；
//   - 非重叠元素自动合并，重叠元素产出冲突（由调用方决定整体不落库或转人工）；
//   - 双方同位置新增步骤按「theirs（工作副本）先、mine（草稿/提案）后」定序；
//   - Detail 记录逐元素来源（mine/theirs/both），落库进 case_versions.merge_detail。
package casemerge

// Step 带稳定步骤标识的一条步骤（sid 仅作合并单位与评论锚点，不入内容哈希）。
type Step struct {
	SID      string `json:"sid,optional"`
	Step     string `json:"step,optional"`
	Expected string `json:"expected,optional"`
}

// CaseData 参与合并的用例数据（分组归属/排序属结构桶，不在此合并）。
type CaseData struct {
	// 本结构直接复用为 HTTP 请求载荷（草稿/提案），go-zero 把无 optional 的字段视为必填，
	// 故全部标 optional；内容完整性校验由 casefield/lifecycle 负责，不在解析层。
	Title        string            `json:"title,optional"`
	Precondition string            `json:"precondition,optional"`
	TestObject   string            `json:"test_object,optional"`
	TestType     string            `json:"test_type,optional"`
	Level        string            `json:"level,optional"`
	Steps        []Step            `json:"steps,optional"`
	CustomFields map[string]string `json:"custom_fields,optional"`
	Tags         []string          `json:"tags,optional"`
}

// Element 合并单元类型。
type Element string

const (
	ElementField       Element = "field"
	ElementStep        Element = "step"
	ElementStepOrder   Element = "step_order"
	ElementCustomField Element = "custom_field"
	ElementTags        Element = "tags"
)

// Origin 自动合并元素的来源。
type Origin string

const (
	OriginMine   Origin = "mine"
	OriginTheirs Origin = "theirs"
	OriginBoth   Origin = "both"
)

// Conflict 一处元素级冲突（三方值供人工对比）。
type Conflict struct {
	Element Element `json:"element"`
	Key     string  `json:"key"` // 字段名 / 步骤 sid / 自定义字段键
	Base    string  `json:"base"`
	Mine    string  `json:"mine"`
	Theirs  string  `json:"theirs"`
}

// DetailEntry 自动合并明细（审计归因）。
type DetailEntry struct {
	Element Element `json:"element"`
	Key     string  `json:"key"`
	Origin  Origin  `json:"origin"`
}

// Result 合并结果。Clean=false 时 Merged 不应直接落库（含冲突元素的 base 占位）。
type Result struct {
	Merged    CaseData      `json:"merged"`
	Conflicts []Conflict    `json:"conflicts"`
	Detail    []DetailEntry `json:"detail"`
	Clean     bool          `json:"clean"`
}

// Merge 对 base/mine/theirs 做元素级三方合并。
// 调用方语义约定：草稿提交时 mine=本人草稿、theirs=当前工作副本；
// 提案接受时 mine=提案内容、theirs=当前工作副本；
// MERGED 撤销（逆向合并）时 base=接受后版本、mine=接受前版本、theirs=当前工作副本。
func Merge(base, mine, theirs CaseData) Result {
	r := Result{Merged: CaseData{CustomFields: map[string]string{}}}

	mergeScalar := func(key, b, m, t string) string {
		switch {
		case m == b && t == b:
			return b
		case m == b: // 仅 theirs 改
			r.Detail = append(r.Detail, DetailEntry{ElementField, key, OriginTheirs})
			return t
		case t == b: // 仅 mine 改
			r.Detail = append(r.Detail, DetailEntry{ElementField, key, OriginMine})
			return m
		case m == t: // 双方改成同值
			r.Detail = append(r.Detail, DetailEntry{ElementField, key, OriginBoth})
			return m
		default:
			r.Conflicts = append(r.Conflicts, Conflict{ElementField, key, b, m, t})
			return b
		}
	}
	r.Merged.Title = mergeScalar("title", base.Title, mine.Title, theirs.Title)
	r.Merged.Precondition = mergeScalar("precondition", base.Precondition, mine.Precondition, theirs.Precondition)
	r.Merged.TestObject = mergeScalar("test_object", base.TestObject, mine.TestObject, theirs.TestObject)
	r.Merged.TestType = mergeScalar("test_type", base.TestType, mine.TestType, theirs.TestType)
	r.Merged.Level = mergeScalar("level", base.Level, mine.Level, theirs.Level)

	r.Merged.Steps = mergeSteps(base.Steps, mine.Steps, theirs.Steps, &r)
	r.Merged.CustomFields = mergeCustomFields(base.CustomFields, mine.CustomFields, theirs.CustomFields, &r)
	r.Merged.Tags = mergeTags(base.Tags, mine.Tags, theirs.Tags, &r)

	r.Clean = len(r.Conflicts) == 0
	return r
}

func stepText(s Step) string { return s.Step + "\x1f" + s.Expected }

func mergeSteps(base, mine, theirs []Step, r *Result) []Step {
	baseBy := indexSteps(base)
	mineBy := indexSteps(mine)
	theirsBy := indexSteps(theirs)

	// 1. 逐 base sid 决定存活与内容。
	content := map[string]Step{}
	survivors := map[string]bool{}
	for _, b := range base {
		m, inM := mineBy[b.SID]
		t, inT := theirsBy[b.SID]
		editedM := inM && stepText(m) != stepText(b)
		editedT := inT && stepText(t) != stepText(b)
		switch {
		case !inM && !inT: // 双删
		case !inM && !editedT: // mine 删、theirs 未动 → 删
			r.Detail = append(r.Detail, DetailEntry{ElementStep, b.SID, OriginMine})
		case !inT && !editedM: // theirs 删、mine 未动 → 删
			r.Detail = append(r.Detail, DetailEntry{ElementStep, b.SID, OriginTheirs})
		case !inM && editedT: // 一删一改 → 冲突（保留 base 占位）
			r.Conflicts = append(r.Conflicts, Conflict{ElementStep, b.SID, stepText(b), "(已删除)", stepText(t)})
			survivors[b.SID] = true
			content[b.SID] = b
		case !inT && editedM:
			r.Conflicts = append(r.Conflicts, Conflict{ElementStep, b.SID, stepText(b), stepText(m), "(已删除)"})
			survivors[b.SID] = true
			content[b.SID] = b
		case editedM && editedT && stepText(m) != stepText(t):
			r.Conflicts = append(r.Conflicts, Conflict{ElementStep, b.SID, stepText(b), stepText(m), stepText(t)})
			survivors[b.SID] = true
			content[b.SID] = b
		case editedM && editedT: // 改成同值
			r.Detail = append(r.Detail, DetailEntry{ElementStep, b.SID, OriginBoth})
			survivors[b.SID] = true
			content[b.SID] = m
		case editedM:
			r.Detail = append(r.Detail, DetailEntry{ElementStep, b.SID, OriginMine})
			survivors[b.SID] = true
			content[b.SID] = m
		case editedT:
			r.Detail = append(r.Detail, DetailEntry{ElementStep, b.SID, OriginTheirs})
			survivors[b.SID] = true
			content[b.SID] = t
		default:
			survivors[b.SID] = true
			content[b.SID] = b
		}
	}

	// 2. 存活 sid 的顺序：共同存活投影三方对比。
	project := func(list []Step) []string {
		var out []string
		for _, s := range list {
			if survivors[s.SID] {
				if _, isBase := baseBy[s.SID]; isBase {
					out = append(out, s.SID)
				}
			}
		}
		return out
	}
	orderBase, orderMine, orderTheirs := project(base), project(mine), project(theirs)
	// 投影到三方共同可见的 sid 集（删除导致的差异不算重排）。
	common := map[string]bool{}
	for _, sid := range orderBase {
		if _, inM := mineBy[sid]; !inM {
			continue
		}
		if _, inT := theirsBy[sid]; !inT {
			continue
		}
		common[sid] = true
	}
	filt := func(in []string) []string {
		var out []string
		for _, sid := range in {
			if common[sid] {
				out = append(out, sid)
			}
		}
		return out
	}
	fb, fm, ft := filt(orderBase), filt(orderMine), filt(orderTheirs)
	var chosen []string
	switch {
	case eq(fm, ft):
		chosen = orderFromProjection(orderBase, fm, survivors, common)
	case eq(fm, fb):
		chosen = orderFromProjection(orderBase, ft, survivors, common)
		if !eq(ft, fb) {
			r.Detail = append(r.Detail, DetailEntry{ElementStepOrder, "", OriginTheirs})
		}
	case eq(ft, fb):
		chosen = orderFromProjection(orderBase, fm, survivors, common)
		r.Detail = append(r.Detail, DetailEntry{ElementStepOrder, "", OriginMine})
	default:
		r.Conflicts = append(r.Conflicts, Conflict{ElementStepOrder, "", join(fb), join(fm), join(ft)})
		chosen = orderFromProjection(orderBase, fb, survivors, common)
	}

	// 3. 新增步骤按各自列表中的前驱存活锚点插入；同锚点 theirs 先、mine 后。
	anchored := func(list []Step, by map[string]Step) map[string][]Step {
		out := map[string][]Step{}
		last := ""
		for _, s := range list {
			if _, isBase := baseBy[s.SID]; isBase {
				if survivors[s.SID] {
					last = s.SID
				}
				continue
			}
			out[last] = append(out[last], s)
		}
		return out
	}
	newTheirs := anchored(theirs, theirsBy)
	newMine := anchored(mine, mineBy)
	emitNew := func(dst []Step, anchor string) []Step {
		for _, s := range newTheirs[anchor] {
			dst = append(dst, s)
			r.Detail = append(r.Detail, DetailEntry{ElementStep, s.SID, OriginTheirs})
		}
		for _, s := range newMine[anchor] {
			dst = append(dst, s)
			r.Detail = append(r.Detail, DetailEntry{ElementStep, s.SID, OriginMine})
		}
		return dst
	}
	var merged []Step
	merged = emitNew(merged, "")
	for _, sid := range chosen {
		merged = append(merged, content[sid])
		merged = emitNew(merged, sid)
	}
	if merged == nil {
		merged = []Step{}
	}
	return merged
}

// orderFromProjection 以 preferred（共同存活投影序）为骨架，把只在单侧存活的 sid
// 按 base 相对位置回插，得到全部存活 sid 的最终顺序。
func orderFromProjection(orderBase, preferred []string, survivors, common map[string]bool) []string {
	pos := map[string]int{}
	for i, sid := range preferred {
		pos[sid] = i
	}
	var out []string
	emitted := map[string]bool{}
	// 按 preferred 顺序输出共同 sid，并在每个共同 sid 前带上 base 中紧随其前的单侧存活 sid。
	pending := map[string][]string{}
	lastCommon := ""
	for _, sid := range orderBase {
		if !survivors[sid] {
			continue
		}
		if common[sid] {
			lastCommon = sid
			continue
		}
		pending[lastCommon] = append(pending[lastCommon], sid)
	}
	_ = pos
	out = append(out, pending[""]...)
	for _, sid := range preferred {
		if !emitted[sid] {
			out = append(out, sid)
			emitted[sid] = true
		}
		out = append(out, pending[sid]...)
	}
	return out
}

func mergeCustomFields(base, mine, theirs map[string]string, r *Result) map[string]string {
	keys := map[string]bool{}
	for k := range base {
		keys[k] = true
	}
	for k := range mine {
		keys[k] = true
	}
	for k := range theirs {
		keys[k] = true
	}
	out := map[string]string{}
	for k := range keys {
		b, m, t := base[k], mine[k], theirs[k]
		switch {
		case m == b && t == b:
			if b != "" {
				out[k] = b
			}
		case m == b:
			if t != "" {
				out[k] = t
			}
			r.Detail = append(r.Detail, DetailEntry{ElementCustomField, k, OriginTheirs})
		case t == b:
			if m != "" {
				out[k] = m
			}
			r.Detail = append(r.Detail, DetailEntry{ElementCustomField, k, OriginMine})
		case m == t:
			if m != "" {
				out[k] = m
			}
			r.Detail = append(r.Detail, DetailEntry{ElementCustomField, k, OriginBoth})
		default:
			r.Conflicts = append(r.Conflicts, Conflict{ElementCustomField, k, b, m, t})
			if b != "" {
				out[k] = b
			}
		}
	}
	return out
}

func mergeTags(base, mine, theirs []string, r *Result) []string {
	bs, ms, ts := toSet(base), toSet(mine), toSet(theirs)
	removed := map[string]bool{}
	for t := range bs {
		if !ms[t] || !ts[t] {
			removed[t] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	add := func(tag string, origin Origin, isAdd bool) {
		if seen[tag] || removed[tag] {
			return
		}
		seen[tag] = true
		out = append(out, tag)
		if isAdd {
			r.Detail = append(r.Detail, DetailEntry{ElementTags, tag, origin})
		}
	}
	for _, tag := range base {
		if removed[tag] {
			r.Detail = append(r.Detail, DetailEntry{ElementTags, tag, originOfRemoval(tag, ms, ts)})
			continue
		}
		add(tag, "", false)
	}
	for _, tag := range theirs {
		if !bs[tag] {
			add(tag, OriginTheirs, true)
		}
	}
	for _, tag := range mine {
		if !bs[tag] {
			add(tag, OriginMine, true)
		}
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func originOfRemoval(tag string, ms, ts map[string]bool) Origin {
	switch {
	case !ms[tag] && !ts[tag]:
		return OriginBoth
	case !ms[tag]:
		return OriginMine
	default:
		return OriginTheirs
	}
}

func indexSteps(in []Step) map[string]Step {
	out := make(map[string]Step, len(in))
	for _, s := range in {
		out[s.SID] = s
	}
	return out
}

func toSet(in []string) map[string]bool {
	out := make(map[string]bool, len(in))
	for _, s := range in {
		out[s] = true
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func join(in []string) string {
	out := ""
	for i, s := range in {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}
