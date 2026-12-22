package logic

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

// ErrAgentRefNotFound：编号形状对、种类也对，但库里没有这条。
// 单独留一层是给"防探测"的调用方用的——产物直传对"不存在"与"越权"
// 一律回同一句 OBJECT_NOT_FOUND（设计 16.1），不能因为换了编号入口就多出一条
// 能区分两者的旁路。其余读路径直接把它当参数错误报，信息更有用。
var ErrAgentRefNotFound = errors.New("reference not found")

// 可读编号的双接受解析（REQ-3774 子需求 A）。
//
// 真正要防的不是"抄错字符"，是**拿错种类**。
// 把 REQ-1234 传给工作项参数，此前只会换来一句 OBJECT_NOT_FOUND——看起来像
// "这条不存在"，于是模型换个 id 再试一次，而真正的问题是它传错了对象类型。
// 所以这里在查库**之前**就按前缀判种类，不符就直接说清期望的是哪一种。
var (
	agentWorkItemNoPattern = regexp.MustCompile(`^(?i:WI-)?\d+$`)
	agentArtifactNoPattern = regexp.MustCompile(`^(?i:ART-)?\d+$`)
	// agentKnownNoPrefixes 是平台上全部对外编号前缀。
	// 判"种类不符"要拿它当全集：只认识自己那一种的话，
	// 遇到别的前缀只会说"格式不对"，说不出"你把 Bug 编号传给工作项了"。
	agentKnownNoPrefixes = map[string]string{
		"REQ": "requirement", "BUG": "bug", "WI": "work item", "ART": "artifact",
	}
)

// agentRefPrefix 取出引用的编号前缀（大写）。没有前缀返回空串。
func agentRefPrefix(value string) string {
	prefix, _, found := strings.Cut(value, "-")
	if !found {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(prefix))
}

// agentWrongKindError 组装"你传错种类了"的错误。
// 消息里必须同时说清：期望什么、收到了什么——只说其中一半，模型仍然只能猜。
func agentWrongKindError(paramName, expectedPrefix, value string) error {
	prefix := agentRefPrefix(value)
	if kind, known := agentKnownNoPrefixes[prefix]; known {
		return fmt.Errorf("%w: expected a %s reference (%s-… or uuid) for %q, got a %s number %q",
			ErrAgentValidation, agentKnownNoPrefixes[expectedPrefix], expectedPrefix, paramName, kind, value)
	}
	return fmt.Errorf("%w: expected a %s reference (%s-… or uuid) for %q, got %q",
		ErrAgentValidation, agentKnownNoPrefixes[expectedPrefix], expectedPrefix, paramName, value)
}

// resolveAgentWorkItemRef 把工作项引用解析成稳定 ID。
// 接受 uuid、WI-123、纯数字 123。其它一律当场拒，不送进下游——
// work_items.id 是 uuid 列，任意字符串到那里会触发 SQLSTATE 22P02 变成 500，
// 还把原始输入回显在错误里（与 requirement 解析器同一条教训）。
func (l *AgentMCPLogic) resolveAgentWorkItemRef(raw string) (string, error) {
	return l.resolveAgentNumberedRef(raw, "work_item", "WI", agentWorkItemNoPattern,
		"work_items", "work_item_no")
}

// resolveAgentArtifactRef 把产物引用解析成稳定 ID。接受 uuid、ART-123、纯数字。
func (l *AgentMCPLogic) resolveAgentArtifactRef(raw string) (string, error) {
	return l.resolveAgentNumberedRef(raw, "artifact", "ART", agentArtifactNoPattern,
		"task_artifacts", "artifact_no")
}

func (l *AgentMCPLogic) resolveAgentNumberedRef(
	raw, paramName, prefix string,
	pattern *regexp.Regexp,
	table, column string,
) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return raw, nil
	}
	if _, err := uuid.Parse(value); err == nil {
		return value, nil
	}
	if !pattern.MatchString(value) {
		return "", agentWrongKindError(paramName, prefix, value)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return raw, nil
	}
	// 编号列存的是大写带前缀的完整串（WI-123）；模型可能给小写，也可能只给数字。
	candidate := strings.ToUpper(value)
	if !strings.ContainsRune(candidate, '-') {
		candidate = prefix + "-" + candidate
	}
	var id string
	// 软删的对象不能被编号召回，否则等于绕开删除。编号唯一，命中即定案。
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).
		Select("id").Where(column+" = ? AND deleted_at IS NULL", candidate).
		Limit(1).Scan(&id).Error; err != nil {
		return "", err
	}
	if strings.TrimSpace(id) == "" {
		return "", fmt.Errorf("%w: %s %q not found: %w", ErrAgentValidation, paramName, value, ErrAgentRefNotFound)
	}
	return id, nil
}

// agentObjectNo 读回某个对象的可读编号。查不到就给空串——
// 编号列在回填完成前允许为空（技术方案 §3.4 的兜底），这时返回体里只有 uuid，
// 能力自然降级，不该因此让整个读取失败。
func (l *AgentMCPLogic) agentObjectNo(table, column, id string) string {
	id = strings.TrimSpace(id)
	if id == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return ""
	}
	var no string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).
		Select("COALESCE("+column+", '')").Where("id = ?", id).Limit(1).Scan(&no).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(no)
}

// agentObjectNos 批量读回一组对象的可读编号。
// 逐条查会变成 N+1——产物列表一页几十条，那就是几十个往返。
// 查不到的 id 直接不出现在返回的表里，调用方按"没有编号"处理（与单条同一口径）。
func (l *AgentMCPLogic) agentObjectNos(table, column string, ids []string) map[string]string {
	result := make(map[string]string, len(ids))
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return result
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		// 非 uuid 的 id 不往下送：产物 id 在不同来源下可能是文档号一类的非 uuid 串，
		// 直接拼进 uuid 列的 IN 条件会让整条查询报 22P02，把一次列表读变成 500。
		if id == "" || seen[id] {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result
	}
	var rows []struct {
		ID string
		No string
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).
		Select("id, COALESCE("+column+", '') AS no").Where("id IN ?", unique).
		Scan(&rows).Error; err != nil {
		return result
	}
	for _, row := range rows {
		if no := strings.TrimSpace(row.No); no != "" {
			result[strings.TrimSpace(row.ID)] = no
		}
	}
	return result
}

func (l *AgentMCPLogic) agentArtifactNos(ids []string) map[string]string {
	return l.agentObjectNos("task_artifacts", "artifact_no", ids)
}

func (l *AgentMCPLogic) agentWorkItemNo(id string) string {
	return l.agentObjectNo("work_items", "work_item_no", id)
}

// agentWorkItemNos 批量读回一组工作项的可读编号。列表整形专用——
// 逐条查就是 N+1，一页 50 行等于 50 个往返。
func (l *AgentMCPLogic) agentWorkItemNos(ids []string) map[string]string {
	return l.agentObjectNos("work_items", "work_item_no", ids)
}

// fillAgentWorkItemSearchNos 给一页工作项搜索结果补上各自的可读编号。
// 一次查询搞定，取不到的行留空——编号列允许为空是子需求 A 的兜底（技术方案 §3.4），
// 查不到不该让整页列表失败。
func (l *AgentMCPLogic) fillAgentWorkItemSearchNos(items []types.AgentWorkItemSearchItem) {
	if len(items) == 0 {
		return
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	nos := l.agentWorkItemNos(ids)
	for i := range items {
		items[i].No = nos[strings.TrimSpace(items[i].ID)]
	}
}

// fillAgentWorkItemSummaryNos 同上，用于需求上下文里的工作项摘要。
func (l *AgentMCPLogic) fillAgentWorkItemSummaryNos(items []types.AgentWorkItemSummary) {
	if len(items) == 0 {
		return
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	nos := l.agentWorkItemNos(ids)
	for i := range items {
		items[i].No = nos[strings.TrimSpace(items[i].ID)]
	}
}

// fillAgentWorkbenchBoardNos 给工作台看板每一列的行补编号。
// Bug 卡的 BugNo 由上游看板 DTO 直接带出来，这里只补工作项卡。
func (l *AgentMCPLogic) fillAgentWorkbenchBoardNos(columns []types.AgentWorkbenchColumn) {
	ids := make([]string, 0, 64)
	for _, column := range columns {
		for _, row := range column.Rows {
			if strings.TrimSpace(row.BugID) == "" {
				ids = append(ids, row.WorkItemID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	nos := l.agentWorkItemNos(ids)
	for ci := range columns {
		for ri := range columns[ci].Rows {
			row := &columns[ci].Rows[ri]
			if strings.TrimSpace(row.BugID) != "" {
				continue
			}
			row.WorkItemNo = nos[strings.TrimSpace(row.WorkItemID)]
		}
	}
}

func (l *AgentMCPLogic) agentArtifactNo(id string) string {
	return l.agentObjectNo("task_artifacts", "artifact_no", id)
}

// withAgentWorkItemNo 往工作项写结果里补一份可读编号。
//
// 不补会出事：MCP 侧的写结果关联校验拿"请求里的 work_item_id"跟返回体比，
// 模型给的是 WI-123、返回的是 uuid，比必然不等，于是一次**已经落库**的更新
// 被判成响应不匹配，回 DELIVERY_STATUS_UNKNOWN（requirement.create 的 project_id
// 已经踩过这个坑）。把编号一并返回，校验就能按"稳定 ID 或编号"两条任一命中。
//
// 键名同时给 no 与 work_item_no，是照抄同一张结果表里 id / work_item_id 的既有写法，
// 不在这里另起一套命名。
func (l *AgentMCPLogic) withAgentWorkItemNo(result map[string]any, id string) map[string]any {
	if result == nil {
		return result
	}
	if no := l.agentWorkItemNo(id); no != "" {
		result["no"] = no
		result["work_item_no"] = no
	}
	return result
}

// agentNonNilStrings 保证切片序列化成 [] 而不是 null。
// Agent 返回体里的数组字段一律要有这个保证：契约把它们声明成数组，
// 而 null 与 [] 在模型看来是两种东西——前者容易被读成"这个字段不适用"。
func agentNonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
