package logic

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	"gateai_aicp/apps/backend/internal/types"
)

// ===== T43：Bug 解决结果（resolution.reason）同义词映射兼容层 =====
//
// 设计立场（Jory 拍板）：目标模型包括便宜国产模型，指望它们严格遵守 describe 的英文枚举
// 不现实——重点不是让模型失败，而是让它传中文也能落对。三层从宽到严：
// 先映射 → 映射不中再校验拒绝 → 拒绝时回可行动的枚举清单。
// 枚举真源是 enum_configs（entity_type=bug, field_key=resolveResult），本文件不维护第二份枚举清单；
// 唯一代码内置的是"同义词基线表"，且同义词命中的目标 key 必须仍在 enum_configs 的 active 集合内。

// bugResolutionEnumFieldKey 是 enum_configs 里 Bug 解决结果的 field_key。
const bugResolutionEnumFieldKey = "resolveResult"

// baselineBugResolutionSynonyms 同义词基线表：item_key → 中文/口语/臆造英文说法（可读原文）。
// 命中判定统一走 normalizeBugResolutionSynonym 归一化后的完全相等匹配——不做模糊/包含匹配，
// 避免"无法复现但已修复"这类句子被误判；匹配不中宁可落到拒绝分支让模型重传。
var baselineBugResolutionSynonyms = map[string][]string{
	"fixed": {
		"已修复", "修复了", "修好了", "已解决", "解决了", "改好了", "修复完成", "已修复完成",
		"fix", "fixed", "resolved", "done",
	},
	"delayed": {
		"延迟修复", "延期修复", "推迟修复", "延后修复", "下个版本修", "下个版本修复", "以后再修", "以后再说",
		"delay", "delayed", "postpone", "postponed", "later",
	},
	"unreproduce": {
		"无法复现", "复现不了", "重现不了", "不能复现", "没法复现", "没复现出来", "复现不出来",
		"cannot reproduce", "can't reproduce", "cant reproduce", "not reproducible", "unreproducible",
	},
	"no_fix": {
		"无需修复", "不用修", "不修了", "不用改", "不打算修", "不予修复", "不需要修复", "不修",
		"wontfix", "won't fix", "wont fix", "no fix", "not fix",
	},
	"duplicate": {
		"重复Bug", "重复了", "重复提交", "跟别的重复", "和已有重复", "重复单", "重复",
		"dup", "duplicated", "duplicate",
	},
	"by_design": {
		"设计如此", "按设计", "设计就是这样", "符合设计", "产品设计如此", "这是预期行为", "预期行为", "设计使然", "符合预期",
		"works as designed", "by design", "as designed", "expected", "as expected",
	},
	"invalid": {
		"无效Bug", "无效", "非Bug", "不是bug", "提错了", "误报", "无效单", "不是缺陷",
		"not a bug", "invalid bug", "invalid",
	},
}

// bugWordPattern 匹配任意大小写的 "bug" 字样，归一化时剔除（"重复Bug"/"bug无效" 等混排写法）。
var bugWordPattern = regexp.MustCompile(`(?i)bug`)

var (
	baselineBugResolutionLookupOnce sync.Once
	baselineBugResolutionLookup     map[string]string
)

// normalizeBugResolutionSynonym 归一化（映射前统一处理，避免同义词表爆炸）：
// 去首尾空白；去掉 "bug" 字样（任意大小写、中英文混排，如"重复Bug"/"bug无效"）；
// 中英文标点/符号/空白一律去掉（"won't fix"/"no_fix"/"no fix" 归一到同一形态）；
// 去中文虚词"的"；大小写统一为小写（ToLower 对中文无副作用）。
func normalizeBugResolutionSynonym(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = bugWordPattern.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsPunct(r), unicode.IsSymbol(r), unicode.IsSpace(r):
			return -1
		}
		return unicode.ToLower(r)
	}, s)
	s = strings.ReplaceAll(s, "的", "")
	return s
}

// baselineLookup 构建"归一化同义词 → item_key"基线查找表；item_key 自身归一化后也入表，
// 保证 "no_fix"/"nofix"/"NO FIX" 这类写法直接命中本键。
func baselineLookup() map[string]string {
	baselineBugResolutionLookupOnce.Do(func() {
		lookup := make(map[string]string, 64)
		for key, synonyms := range baselineBugResolutionSynonyms {
			if normalized := normalizeBugResolutionSynonym(key); normalized != "" {
				lookup[normalized] = key
			}
			for _, synonym := range synonyms {
				if normalized := normalizeBugResolutionSynonym(synonym); normalized != "" {
					lookup[normalized] = key
				}
			}
		}
		baselineBugResolutionLookup = lookup
	})
	return baselineBugResolutionLookup
}

// mergedBugResolutionLookup 基线 + Nacos 覆盖合并：覆盖表只接受当前 enum_configs 合法集合内的
// item_key（防指向已下线枚举），同义词按"追加/纠正个别映射"合并——不允许删除基线映射。
func mergedBugResolutionLookup(overlay map[string][]string, allowed map[string]string) map[string]string {
	lookup := make(map[string]string, len(baselineLookup())+len(overlay)*4)
	for normalized, key := range baselineLookup() {
		lookup[normalized] = key
	}
	for key, synonyms := range overlay {
		if _, ok := allowed[key]; !ok {
			continue
		}
		for _, synonym := range synonyms {
			if normalized := normalizeBugResolutionSynonym(synonym); normalized != "" {
				lookup[normalized] = key
			}
		}
	}
	return lookup
}

// resolveAgentBugResolutionReason 三层从宽到严的前两层：
// 已是合法 item_key → 原样放行；同义词命中且目标 key 仍在合法集合 → 改写为 item_key；否则 false。
func resolveAgentBugResolutionReason(raw string, allowed map[string]string, overlay map[string][]string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if _, ok := allowed[trimmed]; ok {
		return trimmed, true
	}
	key, ok := mergedBugResolutionLookup(overlay, allowed)[normalizeBugResolutionSynonym(trimmed)]
	if !ok {
		return "", false
	}
	if _, ok := allowed[key]; !ok {
		return "", false
	}
	return key, true
}

// bugResolutionAllowedValuesDescription 生成可行动的合法值清单（item_key + 中文释义）：
// 该消息会被 Abee 原样转述给用户，也是模型自我纠正的依据，措辞必须可直接执行。
func bugResolutionAllowedValuesDescription(allowed map[string]string) string {
	keys := make([]string, 0, len(allowed))
	for key := range allowed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if cn := strings.TrimSpace(allowed[key]); cn != "" {
			parts = append(parts, fmt.Sprintf("%s(%s)", key, cn))
		} else {
			parts = append(parts, key)
		}
	}
	return strings.Join(parts, ", ")
}

// agentBugResolutionAllowedValues 从 enum_configs 读 Bug 解决结果当前启用的 item_key → 中文释义。
func (l *AgentMCPLogic) agentBugResolutionAllowedValues() (map[string]string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.EnumConfigsModel == nil {
		return nil, fmt.Errorf("bug enum config model is not configured")
	}
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, "bug", []string{bugResolutionEnumFieldKey}, false)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]string, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		allowed[row.ItemKey] = row.CnValue
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("%w: active Bug options are unavailable for resolution.reason", ErrAgentValidation)
	}
	return allowed, nil
}

// normalizeAgentBugResolutionReason UpdateBug 入口的映射+校验挂点：
// reason 非空则先同义词映射，映射不中才拒绝并回可行动枚举清单；
// reason 为空时先尝试把 note 里的标准说法提升为 reason（见 promoteAgentBugResolutionNoteToReason），
// 纯自由文本场景维持既有行为放行。
func (l *AgentMCPLogic) normalizeAgentBugResolutionReason(arguments *types.AgentBugUpdateArguments) error {
	resolution := arguments.Patch.Resolution
	if resolution == nil {
		return nil
	}
	if strings.TrimSpace(resolution.Reason) == "" {
		// T43-bis（D2 实测 BUG-1496/BUG-1505）：T43 管严 reason 之后，便宜模型把中文解决结果
		// 改道塞进 note 绕过整个翻译层。在这里把它接回来。
		return l.promoteAgentBugResolutionNoteToReason(arguments)
	}
	allowed, err := l.agentBugResolutionAllowedValues()
	if err != nil {
		return err
	}
	mapped, ok := resolveAgentBugResolutionReason(resolution.Reason, allowed, l.svcCtx.Conf().BugResolutionSynonyms)
	if !ok {
		return fmt.Errorf(
			"%w: unsupported resolution.reason %q; supported values: %s。请原样使用英文 item_key 重传",
			ErrAgentValidation,
			resolution.Reason,
			bugResolutionAllowedValuesDescription(allowed),
		)
	}
	resolution.Reason = mapped
	return nil
}

// promoteAgentBugResolutionNoteToReason 处理"reason 空、解决结果被写进 note"的绕过。
//
// 行为（与验收标准逐条对应）：
//   - 仅当本次目标状态是 resolved/closed 时才提升——校验层已保证 resolution 必随状态迁移出现，
//     非解决态根本不执行到这里；不把普通备注改判为解决结果（AC3 不误伤）；
//   - note 归一化后与同义词表**完全相等**命中才提升为 reason，命中后 **note 原文保留**
//     （Jory 拍板 2026-08-21：不丢用户原话）；
//   - 不命中（如"无法复现，但重启后偶现"这类真·自由文本）原样放行，不报错、不改判。
//
// 评估过但没采用的更激进方案：resolved/closed 时强制 reason 必填、缺失即报错——会误伤
// 合法的自由文本备注场景（AC3），且 D2 扫描显示存量 535 条里就有 1 条无 reason，说明
// 产品上允许无 reason 的解决态；模型"哪里不堵走哪里"的担心对 version 字段不成立（数值语义）。
func (l *AgentMCPLogic) promoteAgentBugResolutionNoteToReason(arguments *types.AgentBugUpdateArguments) error {
	resolution := arguments.Patch.Resolution
	note := strings.TrimSpace(resolution.Note)
	if note == "" {
		return nil
	}
	if status := arguments.Patch.Status; status != types.BugStatusResolved && status != types.BugStatusClosed {
		return nil
	}
	allowed, err := l.agentBugResolutionAllowedValues()
	if err != nil {
		return err
	}
	mapped, ok := resolveAgentBugResolutionReason(note, allowed, l.svcCtx.Conf().BugResolutionSynonyms)
	if !ok {
		return nil
	}
	resolution.Reason = mapped
	return nil
}
