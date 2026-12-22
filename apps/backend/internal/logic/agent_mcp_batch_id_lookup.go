package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"

	"github.com/google/uuid"
)

// T28：批次号前缀召回。
//
// 批次号本身只存在于审计快照（audit_logs.resource_id），不写入 Bug/需求的描述正文
// （T64/T99 已分别从 Bug、需求两条批量创建路径删掉过"导入批次：<uuid>"这行正文标记——
// 那是纯噪音，从不参与召回）；但界面上（如批量创建确认卡/Toast）展示批次号时常被截断成
// 前 8 位，用户手里往往只有这一小段。原先 GetBugBatch 直接 uuid.Parse 硬闸，8 位前缀必然
// 报错，而工具描述又没给降级指引，模型只能退化去 bug.search 按关键词重构批次——正是 4-10
// 里把别的批次的 Bug 混进来、还编造"创建时间相同"的成因。
const (
	// agentBatchIDMinPrefixLen 前缀召回的最短长度。界面截断到 8 位，短于此撞车概率明显上升，
	// 没有实用价值，宁可让用户补全也不做模糊猜测。
	agentBatchIDMinPrefixLen = 8
	// agentBatchIDPrefixProbeLimit 探测歧义时最多取几条。只需要知道"是否不止一条"以及列出候选，
	// 取满 5 条足够给用户判断，不必扫全表。
	agentBatchIDPrefixProbeLimit = 5
)

// agentBatchIDLookup 描述一次批次号查询该走精确匹配还是前缀匹配。
type agentBatchIDLookup struct {
	Exact  string
	Prefix string
}

// isHexOrDash 前缀只允许 UUID 本身可能出现的字符。这既挡住了 LIKE 通配符（% _）导致的
// 意外全表匹配，也避免把明显不是批次号的输入当前缀查。
func isHexOrDash(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		case r == '-':
		default:
			return false
		}
	}
	return true
}

// parseAgentBatchIDLookup 把用户/模型给的批次号解析成精确或前缀查询。
// 完整 UUID 走精确；≥8 位的 hex 前缀走前缀；其余一律拒绝并说清要求。
func parseAgentBatchIDLookup(raw string) (agentBatchIDLookup, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return agentBatchIDLookup{}, fmt.Errorf("%w: import_batch_id is required", ErrAgentValidation)
	}
	if _, err := uuid.Parse(value); err == nil {
		return agentBatchIDLookup{Exact: value}, nil
	}
	if len(value) >= agentBatchIDMinPrefixLen && isHexOrDash(value) {
		return agentBatchIDLookup{Prefix: strings.ToLower(value)}, nil
	}
	return agentBatchIDLookup{}, fmt.Errorf(
		"%w: import_batch_id must be a full UUID or a hex prefix of at least %d characters (got %q)",
		ErrAgentValidation, agentBatchIDMinPrefixLen, value)
}

// findAgentBatchAuditRowByLookup 按精确值或前缀查那条批次审计记录。
// 前缀命中多条时不猜，返回歧义错误并列出候选批次号，交回用户选。
func (l *AgentMCPLogic) findAgentBatchAuditRowByLookup(
	lookup agentBatchIDLookup, resourceType, actionType string,
) (*model.AuditLogs, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return nil, nil
	}
	filter := model.AuditLogsFilter{ResourceType: resourceType, ActionType: actionType}
	limit := 1
	if lookup.Exact != "" {
		filter.ResourceID = lookup.Exact
	} else {
		filter.ResourceIDPrefix = lookup.Prefix
		limit = agentBatchIDPrefixProbeLimit
	}
	rows, err := l.svcCtx.AuditLogsModel.FindList(l.ctx, filter, 0, limit)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0] == nil {
		return nil, nil
	}
	if lookup.Prefix != "" && len(rows) > 1 {
		candidates := make([]string, 0, len(rows))
		for _, row := range rows {
			if row != nil && row.ResourceId.Valid {
				candidates = append(candidates, row.ResourceId.String)
			}
		}
		return nil, ambiguousPrefixError(lookup.Prefix, candidates)
	}
	return rows[0], nil
}

// ambiguousPrefixError 前缀撞多条时的报错：带上候选批次号，让调用方回去问用户选哪个，
// 而不是自己挑一条——挑错了就是把别的批次的成员当成本批次汇报出去。
func ambiguousPrefixError(prefix string, candidates []string) error {
	return fmt.Errorf(
		"%w: import_batch_id prefix %q matches %d batches (%s); ask the user which one",
		ErrAgentValidation, prefix, len(candidates), strings.Join(candidates, ", "))
}
