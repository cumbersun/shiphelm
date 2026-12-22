// Package caseimport 将多种用例文档方言解析为统一中间表示。
package caseimport

// Kind 用例来源方言类型。
type Kind string

// 支持的方言类型。
const (
	KindCaseDesign Kind = "case_design"   // A 族 tradeui UI 方言 MD
	KindAacw       Kind = "aacw"          // B 族 tradeui API 方言 MD
	KindSevenLevel Kind = "seven_level"   // C 族七级标题 MD（chat/Meegle MD 化）
	KindMultica    Kind = "multica"       // D 族 Multica 导出用例集 MD（### 编号 标题 + - 键：值 + #### 小节）
	KindAtk        Kind = "atk"           // E 族 ai-test-kit（ATK）原生产物 MD（### 编号 标题 + - **键**: 值 + 步骤表格）
	KindMeegleTree Kind = "meegle_tree"   // Meegle 脑图树 JSON
	KindQcInfra    Kind = "qcinfra_cases" // qc-infra {docKey}/cases JSON
	// KindPlain 纯文档：认不出用例格式的 md 原文照存、按文档展示，不出用例。Detect 不会返回它，由调用方兜底时指定。
	KindPlain Kind = "plain"
)

// Step 单个测试步骤及其预期结果。
type Step struct {
	Step     string
	Expected string
}

// Case 统一中间表示的单条测试用例。
type Case struct {
	ExternalID   string
	Title        string
	Precondition string
	Level        string
	TestObject   string
	TestType     string
	Steps        []Step
	CustomFields map[string]string
	Incomplete   bool // 缺标题/步骤/预期 → 入库为 DRAFT
	Warnings     []string
	// Raw 用例标题之下、到下一标题/分隔线为止的原文块（去首尾空行），供用例文档脑图抽屉展示；
	// 结构化字段解析丢弃的内容（如 aacw 的自定义段落）靠它保真。
	Raw string
	// Line 标题行号、End 用例块结束行号（不含；块含收尾 ---），均按 Parse 输入拆行后 0 起计。
	// 仅 md 方言填充，供编辑引擎（edit.go）定位；JSON 来源恒为 0。
	Line, End int
}

// Group 用例分组，可嵌套。
type Group struct {
	Name        string
	Description string // 承载 aacw「接口前提」块等分组级交接上下文
	Children    []*Group
	Cases       []Case
	// Line 分组标题行号（0 起，仅 md 方言填充；JSON 来源恒为 0）。
	Line int
}

// Section 被剪除的结构大节（aacw 按 <!-- 结构大节 --> 标记识别）：只登记，不进分组树。
type Section struct {
	Title string
	Level int
	Line  int
}

// Set 一次导入解析得到的完整用例集。
type Set struct {
	Name     string
	Kind     Kind
	Groups   []*Group
	Sections []Section // 仅 aacw 填充，供 /cases 载荷对齐 qc-infra
	Warnings []string
}
