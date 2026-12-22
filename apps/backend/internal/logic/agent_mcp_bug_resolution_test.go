package logic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// stubEnumConfigsModel 是 EnumConfigsModel 的单方法内存桩。
type stubEnumConfigsModel struct {
	rows []*model.EnumConfigs
	err  error
}

func (s stubEnumConfigsModel) FindByEntityTypeAndKeys(_ context.Context, _ string, _ []string, _ bool) ([]*model.EnumConfigs, error) {
	return s.rows, s.err
}

func newAgentBugResolutionTestLogic(t *testing.T, allowed map[string]string) (*AgentMCPLogic, func()) {
	t.Helper()
	rows := make([]*model.EnumConfigs, 0, len(allowed))
	for key, cn := range allowed {
		rows = append(rows, &model.EnumConfigs{
			EntityType: "bug", FieldKey: bugResolutionEnumFieldKey, ItemKey: key, CnValue: cn, Active: true,
		})
	}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{EnumConfigsModel: stubEnumConfigsModel{rows: rows}},
	}
	return NewAgentMCPLogic(context.Background(), svcCtx), func() {}
}

// t43Allowed 与线上 enum_configs（entity_type=bug, field_key=resolveResult）一致，2026-08-20 经
// GET /api/enums?entityType=bug&keys=resolveResult 一手核实。
var t43Allowed = map[string]string{
	"fixed":       "已修复",
	"delayed":     "延迟修复",
	"unreproduce": "无法复现",
	"no_fix":      "无需修复",
	"duplicate":   "重复Bug",
	"by_design":   "设计如此",
	"invalid":     "无效Bug",
}

func TestNormalizeBugResolutionSynonym(t *testing.T) {
	cases := map[string]string{
		" 已修复 ":            "已修复",
		"已修复的":             "已修复",
		"重复Bug":            "重复",
		"bug无效":            "无效",
		"不是BUG":            "不是",
		"no_fix":           "nofix",
		"NO FIX":           "nofix",
		"no-fix":           "nofix",
		"won't fix":        "wontfix",
		"cannot reproduce": "cannotreproduce",
		"Fixed":            "fixed",
		"  ":               "",
		"":                 "",
	}
	for raw, want := range cases {
		if got := normalizeBugResolutionSynonym(raw); got != want {
			t.Errorf("normalize(%q)=%q, want %q", raw, got, want)
		}
	}
}

// 验收 2：每个 item_key 至少 2 个同义词命中（共 14+ 例），含臆造英文兜底至少 3 例。
func TestResolveAgentBugResolutionReasonSynonymCoverage(t *testing.T) {
	cases := map[string]string{
		"已修复": "fixed", "解决了": "fixed", "resolved": "fixed", "done": "fixed",
		"延迟修复": "delayed", "下个版本修": "delayed", "postpone": "delayed",
		"无法复现": "unreproduce", "复现不了": "unreproduce", "cannot reproduce": "unreproduce",
		"无需修复": "no_fix", "不修了": "no_fix", "won't fix": "no_fix", "wontfix": "no_fix",
		"重复Bug": "duplicate", "跟别的重复": "duplicate", "dup": "duplicate",
		"设计如此": "by_design", "这是预期行为": "by_design", "works as designed": "by_design", "as designed": "by_design",
		"无效Bug": "invalid", "误报": "invalid", "not a bug": "invalid",
	}
	if len(cases) < 14 {
		t.Fatalf("覆盖用例数 %d < 14", len(cases))
	}
	for raw, want := range cases {
		got, ok := resolveAgentBugResolutionReason(raw, t43Allowed, nil)
		if !ok || got != want {
			t.Errorf("resolve(%q)=(%q,%v), want (%q,true)", raw, got, ok, want)
		}
	}
}

func TestResolveAgentBugResolutionReasonPassesCanonicalKeys(t *testing.T) {
	for key := range t43Allowed {
		got, ok := resolveAgentBugResolutionReason(key, t43Allowed, nil)
		if !ok || got != key {
			t.Errorf("canonical key %q should pass through, got (%q,%v)", key, got, ok)
		}
	}
	// 手工通道写法兼容：大小写/连字符变体也能归一到 item_key
	for _, variant := range []string{"No_Fix", "no-fix", "BY_DESIGN", "by design"} {
		if _, ok := resolveAgentBugResolutionReason(variant, t43Allowed, nil); !ok {
			t.Errorf("variant %q should resolve", variant)
		}
	}
}

// 验收 3：映射不中才拒绝；且不做模糊匹配——"无法复现但已修复"这类句子必须落到拒绝。
func TestResolveAgentBugResolutionReasonRejectsUnknown(t *testing.T) {
	for _, raw := range []string{"随便写的东西", "无法复现但已修复", "也许修好了吧"} {
		if got, ok := resolveAgentBugResolutionReason(raw, t43Allowed, nil); ok {
			t.Errorf("resolve(%q) should miss, got %q", raw, got)
		}
	}
}

// Nacos 覆盖生效：新增同义词立即可命中；只允许合法 key。
func TestResolveAgentBugResolutionReasonNacosOverlay(t *testing.T) {
	overlay := map[string][]string{
		"fixed":     {"搞定了"},
		"not_a_key": {"无效key的同义词"},
		"by_design": {"就是这么设计的"},
	}
	if got, ok := resolveAgentBugResolutionReason("搞定了", t43Allowed, overlay); !ok || got != "fixed" {
		t.Errorf("overlay synonym should resolve to fixed, got (%q,%v)", got, ok)
	}
	if got, ok := resolveAgentBugResolutionReason("就是这么设计的", t43Allowed, overlay); !ok || got != "by_design" {
		t.Errorf("overlay synonym should resolve to by_design, got (%q,%v)", got, ok)
	}
	if _, ok := resolveAgentBugResolutionReason("无效key的同义词", t43Allowed, overlay); ok {
		t.Error("overlay for unknown item_key must be ignored")
	}
	// 覆盖不删除基线：基线同义词在 overlay 存在时依然命中
	if got, ok := resolveAgentBugResolutionReason("已修复", t43Allowed, overlay); !ok || got != "fixed" {
		t.Errorf("baseline synonym must survive overlay, got (%q,%v)", got, ok)
	}
}

// 脏数据回落基线：loader 返回 nil 时（解析失败）基线照常工作。
func TestResolveAgentBugResolutionReasonDirtyOverlayFallsBack(t *testing.T) {
	if got, ok := resolveAgentBugResolutionReason("已修复", t43Allowed, nil); !ok || got != "fixed" {
		t.Errorf("baseline must work without overlay, got (%q,%v)", got, ok)
	}
}

// 错误消息必须可行动：含全部合法 item_key + 中文释义。
func TestBugResolutionAllowedValuesDescription(t *testing.T) {
	desc := bugResolutionAllowedValuesDescription(t43Allowed)
	for key, cn := range t43Allowed {
		if !strings.Contains(desc, key) || !strings.Contains(desc, cn) {
			t.Errorf("description missing %q(%s): %s", key, cn, desc)
		}
	}
}

// 验收 5：空 reason + 有 note 的自由文本场景放行，且不触碰枚举配置（l 为零值也不报错）。
func TestNormalizeAgentBugResolutionReasonAllowsEmptyReason(t *testing.T) {
	l := &AgentMCPLogic{}
	arguments := &types.AgentBugUpdateArguments{
		Patch: types.AgentBugUpdatePatch{
			Resolution: &types.BugResolution{Note: "稍后处理"},
		},
	}
	if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
		t.Fatalf("empty reason with note must pass: %v", err)
	}
	if arguments.Patch.Resolution.Reason != "" {
		t.Fatal("empty reason must stay empty")
	}
	// Resolution 为 nil 同样放行
	if err := l.normalizeAgentBugResolutionReason(&types.AgentBugUpdateArguments{}); err != nil {
		t.Fatalf("nil resolution must pass: %v", err)
	}
}

// 拒绝分支：错误是参数校验类（ErrAgentValidation），且消息含可行动枚举清单。
func TestNormalizeAgentBugResolutionReasonRejectsWithActionableMessage(t *testing.T) {
	l, closeFn := newAgentBugResolutionTestLogic(t, t43Allowed)
	defer closeFn()
	arguments := &types.AgentBugUpdateArguments{
		Patch: types.AgentBugUpdatePatch{
			Resolution: &types.BugResolution{Reason: "随便写的东西"},
		},
	}
	err := l.normalizeAgentBugResolutionReason(arguments)
	if err == nil {
		t.Fatal("unknown reason must be rejected")
	}
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err must wrap ErrAgentValidation: %v", err)
	}
	for key := range t43Allowed {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error message missing item_key %q: %v", key, err)
		}
	}
	if !strings.Contains(err.Error(), "item_key") {
		t.Errorf("error message must tell the caller to resend an item_key: %v", err)
	}
}

// 映射成功分支：中文"已修复"落库前被改写为 fixed。
func TestNormalizeAgentBugResolutionReasonMapsChineseToItemKey(t *testing.T) {
	l, closeFn := newAgentBugResolutionTestLogic(t, t43Allowed)
	defer closeFn()
	arguments := &types.AgentBugUpdateArguments{
		Patch: types.AgentBugUpdatePatch{
			Resolution: &types.BugResolution{Reason: "已修复"},
		},
	}
	if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
		t.Fatal(err)
	}
	if arguments.Patch.Resolution.Reason != "fixed" {
		t.Fatalf("reason=%q, want fixed", arguments.Patch.Resolution.Reason)
	}
}

// ===== T43-bis：note 绕过修复（D2 实测 BUG-1496/BUG-1505） =====

// AC1/AC2：目标状态 resolved，note 是标准说法的中文（"解决结果：无法复现"话术落库形态），
// 提升为 reason=unreproduce，note 原文保留（Jory 拍板）。
func TestPromoteAgentBugResolutionNoteToReasonOnResolved(t *testing.T) {
	l, closeFn := newAgentBugResolutionTestLogic(t, t43Allowed)
	defer closeFn()
	arguments := &types.AgentBugUpdateArguments{
		Patch: types.AgentBugUpdatePatch{
			Status:     types.BugStatusResolved,
			Resolution: &types.BugResolution{Note: "无法复现"},
		},
	}
	if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
		t.Fatal(err)
	}
	if arguments.Patch.Resolution.Reason != "unreproduce" {
		t.Fatalf("reason=%q, want unreproduce", arguments.Patch.Resolution.Reason)
	}
	if arguments.Patch.Resolution.Note != "无法复现" {
		t.Fatalf("note must be kept verbatim, got %q", arguments.Patch.Resolution.Note)
	}
}

// AC1/AC2 第二形态：closed + "设计如此"（BUG-1496 实测话术），以及归一化后的变体（带句号）。
func TestPromoteAgentBugResolutionNoteToReasonOnClosed(t *testing.T) {
	l, closeFn := newAgentBugResolutionTestLogic(t, t43Allowed)
	defer closeFn()
	for _, note := range []string{"设计如此", "设计如此。"} {
		arguments := &types.AgentBugUpdateArguments{
			Patch: types.AgentBugUpdatePatch{
				Status:     types.BugStatusClosed,
				Resolution: &types.BugResolution{Note: note},
			},
		}
		if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
			t.Fatal(err)
		}
		if arguments.Patch.Resolution.Reason != "by_design" {
			t.Fatalf("note=%q reason=%q, want by_design", note, arguments.Patch.Resolution.Reason)
		}
	}
}

// AC3：真·自由文本备注（不等于任何标准说法）不报错、不被改判、原样保存。
func TestPromoteAgentBugResolutionNoteLeavesFreeTextAlone(t *testing.T) {
	l, closeFn := newAgentBugResolutionTestLogic(t, t43Allowed)
	defer closeFn()
	for _, note := range []string{"无法复现，但重启后偶现", "无法复现但已修复", "稍后处理"} {
		arguments := &types.AgentBugUpdateArguments{
			Patch: types.AgentBugUpdatePatch{
				Status:     types.BugStatusResolved,
				Resolution: &types.BugResolution{Note: note},
			},
		}
		if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
			t.Fatalf("free-text note %q must pass: %v", note, err)
		}
		if arguments.Patch.Resolution.Reason != "" {
			t.Fatalf("free-text note %q must not be reclassified, got reason=%q", note, arguments.Patch.Resolution.Reason)
		}
		if arguments.Patch.Resolution.Note != note {
			t.Fatalf("note %q must stay untouched, got %q", note, arguments.Patch.Resolution.Note)
		}
	}
}

// 非解决态（含未带状态）绝不提升：正常备注不许被当成解决结果。
func TestPromoteAgentBugResolutionNoteRequiresResolvingStatus(t *testing.T) {
	l, closeFn := newAgentBugResolutionTestLogic(t, t43Allowed)
	defer closeFn()
	for _, status := range []string{"", types.BugStatusHandling, types.BugStatusReopened, types.BugStatusSuspended} {
		arguments := &types.AgentBugUpdateArguments{
			Patch: types.AgentBugUpdatePatch{
				Status:     status,
				Resolution: &types.BugResolution{Note: "无法复现"},
			},
		}
		if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
			t.Fatalf("status=%q must pass: %v", status, err)
		}
		if arguments.Patch.Resolution.Reason != "" {
			t.Fatalf("status=%q must not promote note to reason", status)
		}
	}
}

// note 为空（纯 version 场景）直接放行，不读枚举配置（l 零值也不报错）。
func TestPromoteAgentBugResolutionNoteEmptyNotePasses(t *testing.T) {
	l := &AgentMCPLogic{}
	arguments := &types.AgentBugUpdateArguments{
		Patch: types.AgentBugUpdatePatch{
			Status:     types.BugStatusResolved,
			Resolution: &types.BugResolution{Version: "1.2.3"},
		},
	}
	if err := l.normalizeAgentBugResolutionReason(arguments); err != nil {
		t.Fatalf("empty note must pass: %v", err)
	}
	if arguments.Patch.Resolution.Reason != "" {
		t.Fatal("reason must stay empty")
	}
}

// T105（插队bug：流转Bug状态写修复原因，页面"缺陷根因"不显示）：页面所有展示位置读的是
// 顶层 bugs.note 列，不是 resolution.note——组装状态流转请求时必须把 resolution.note
// 同步搬到顶层 Note，否则用户说的话进了 resolution JSON blob 却没人读。

func TestBuildAgentBugUpdateStatusReqCopiesResolutionNoteToTopLevelNote(t *testing.T) {
	patch := types.AgentBugUpdatePatch{
		Status:     types.BugStatusResolved,
		Resolution: &types.BugResolution{Reason: "code_defect", Note: "根因是校验逻辑漏了一个分支，已修复"},
	}

	req := buildAgentBugUpdateStatusReq(patch)

	if req.Note != "根因是校验逻辑漏了一个分支，已修复" {
		t.Fatalf("Note=%q，页面缺陷根因字段将读不到这段话", req.Note)
	}
	if req.Resolution.Note != "根因是校验逻辑漏了一个分支，已修复" {
		t.Fatalf("resolution.Note 不应被清空: %+v", req.Resolution)
	}
}

func TestBuildAgentBugUpdateStatusReqWithoutResolutionLeavesNoteEmpty(t *testing.T) {
	patch := types.AgentBugUpdatePatch{Status: types.BugStatusHandling}

	req := buildAgentBugUpdateStatusReq(patch)

	if req.Note != "" {
		t.Fatalf("没有 resolution 时不应凭空产生 Note，got %q", req.Note)
	}
	if req.Resolution != nil {
		t.Fatalf("没有 resolution 时不应凭空产生 Resolution，got %+v", req.Resolution)
	}
}

func TestBuildAgentBugUpdateStatusReqEmptyResolutionNoteStaysEmpty(t *testing.T) {
	patch := types.AgentBugUpdatePatch{
		Status:     types.BugStatusClosed,
		Resolution: &types.BugResolution{Reason: "wont_fix"},
	}

	req := buildAgentBugUpdateStatusReq(patch)

	if req.Note != "" {
		t.Fatalf("resolution.note 为空时不应生造内容，got %q", req.Note)
	}
}
