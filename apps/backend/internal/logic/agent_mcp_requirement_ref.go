package logic

import (
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// agentRequirementNoPattern 只认 REQ-<数字> 这一种人类可读编号。
// 收得这么紧是有意的：既有调用方传的是 UUID，测试与历史数据里还存在 "req-1"
// 这类短 ID，把"凡非 UUID 皆按编号解析"当规则会误伤它们。
// 前缀可省：用户口语里常常只报数字（"那 2256 呢"），模型会原样把 "2256" 填进来。
// entity.resolve 早就认纯数字了，读取入口不认就成了同一个编号时灵时不灵。
var agentRequirementNoPattern = regexp.MustCompile(`^(?i)(?:REQ-)?\d+$`)

// resolveAgentRequirementRef 把 REQ-XXXX 编号换成稳定需求 ID，其余输入原样透传。
//
// 背景：后端 requirements_model.buildWhere 早就支持按 requirement_no 匹配，
// 但 Agent 侧读取入口只吃 UUID，工具描述里还写着 "stable internal ID only"，
// 于是模型拿到 REQ-XXXX 只能先绕一次 codrive.entity.resolve 换 UUID。
// Linear 的 get 类工具（get_document by ID or slug、get_milestone by ID or name）
// 都直接接受人类可读标识，这里对齐同一规范。
//
// 三条不变量：
//   - UUID 原样放行，不多打一次库，既有路径零行为变化；
//   - 非 REQ-<数字> 的输入一律原样透传，不做任何猜测；
//   - 形如 REQ-<数字> 但查不到（或指向软删行）时**明确报错**，不再透传。
//
// 最后一条是 2026-09-02 真机实测改回来的：原先"查不到就原样透传，交给下游报
// not found"在真实环境里不成立——下游 requirements.id 是 Postgres uuid 列，
// 拿 "REQ-2847" 去查直接触发 SQLSTATE 22P02，返回 500 PLATFORM_5XX 并把 SQL
// 错误文本透给调用方，而不是一句干净的"没找到这条需求"。
func (l *AgentMCPLogic) resolveAgentRequirementRef(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return raw, nil
	}
	if _, err := uuid.Parse(value); err == nil {
		return value, nil
	}
	if !agentRequirementNoPattern.MatchString(value) {
		// 既不是 UUID 也不是编号：直接拒，别把它送进下游。requirements.id 是 uuid 列，
		// 任意字符串到那里都会触发 SQLSTATE 22P02 变成 500，还把原始输入回显在错误里。
		return "", fmt.Errorf("%w: requirement %q is neither a stable id nor a REQ-XXXX number", ErrAgentValidation, value)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return raw, nil
	}
	// 编号列存的是大写 REQ-XXXX：模型可能给小写，也可能只给数字，两种都补齐再试。
	candidates := []string{value}
	if upper := strings.ToUpper(value); upper != value {
		candidates = append(candidates, upper)
	}
	if !strings.ContainsRune(value, '-') {
		candidates = append(candidates, "REQ-"+value)
	}
	for _, candidate := range candidates {
		row, err := l.svcCtx.RequirementsModel.FindOneByRequirementNo(l.ctx, candidate)
		if err != nil && !errors.Is(err, model.ErrNotFound) {
			return "", err
		}
		if row == nil || err != nil {
			continue
		}
		// 软删的需求不能被编号召回，否则等于绕开删除。编号唯一，命中即定案。
		if row.DeletedAt.Valid {
			break
		}
		return row.Id, nil
	}
	return "", fmt.Errorf("%w: %s", ErrRequirementNotFound, value)
}

// agentBareNumberPattern 匹配用户只报数字的情形，例如"那 2256 呢"。
var agentBareNumberPattern = regexp.MustCompile(`^\d+$`)

// agentBareNumberMatchesEntityNo 判断纯数字查询是否命中 REQ-2256 / BUG-101 这类编号。
//
// 现场反馈（REQ-2847）：用户随口问"那 2256 呢"，Agent 答查不到，但 REQ-2256 确实存在。
// 根因是两层判据不一致——SQL 层 requirement_no ILIKE '%2256%' 已经把该行捞了上来，
// 内存打分层却只做编号全等（"req-2256" != "2256"）又把它扔掉；而标题走的是子串匹配，
// 于是"只报数字"这种最自然的说法正好掉进裂缝里。
//
// 只认整段数字相等：2256 命中 REQ-2256，但不命中 REQ-22560——
// 允许前缀会把精确解析退化成猜测，而歧义本该交给 resolve 的 ambiguous 分支列候选。
func agentBareNumberMatchesEntityNo(normalizedQuery, entityNo string) bool {
	if !agentBareNumberPattern.MatchString(normalizedQuery) {
		return false
	}
	trimmed := strings.TrimSpace(entityNo)
	index := strings.LastIndex(trimmed, "-")
	if index < 0 {
		return false
	}
	return trimmed[index+1:] == normalizedQuery
}
