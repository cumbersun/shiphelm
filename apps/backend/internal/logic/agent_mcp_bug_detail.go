package logic

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

// agentBugNoPattern 只认 BUG-<数字>，收紧理由同 agentRequirementNoPattern：
// 历史短 ID 与标题都可能长得像编号，凡非 UUID 皆按编号解析会误伤它们。
// 前缀可省，理由同 agentRequirementNoPattern：用户常常只报数字。
var agentBugNoPattern = regexp.MustCompile(`^(?i)(?:BUG-)?\d+$`)

// agentBugRefResolveLimit 解析编号时最多取几条候选。编号在 SQL 里参与精确打分并排在最前，
// 取一小撮足够挑出精确命中，不必扫更多行。
const agentBugRefResolveLimit = 5

// resolveAgentBugRef 把 BUG-XXXX 编号换成稳定 Bug ID，其余输入原样透传。
// 不变量与 resolveAgentRequirementRef 一致：UUID 原样放行不打库；非编号形状不猜；
// 形如 BUG-<数字> 但查不到时明确报错——透传会让下游拿它去查 uuid 列，
// 触发 SQLSTATE 22P02 变成 500，而不是一句干净的"没找到这条 Bug"。
func (l *AgentMCPLogic) resolveAgentBugRef(raw string) (string, error) {
	id, _, err := l.resolveAgentBugRefWithNo(raw)
	return id, err
}

// resolveAgentBugRefWithNo 与上面同一条路径，额外带回 BUG-XXXX 编号。
//
// **为什么写路径需要编号**：写结果契约要确认"这条响应确实是本次请求的"。请求侧给编号、
// 返回侧给 uuid 时，硬比必然不等，一次已经落库的写入会被判成不匹配、回
// DELIVERY_STATUS_UNKNOWN（需求侧同族缺陷已犯过五次）。把编号一并带回去，契约就能按
// "稳定 ID 或编号"任一命中判定，不必放弃校验。
//
// 传 uuid 时**不打库**（与 resolveAgentBugRef 同一不变量），编号返回空串——
// 那种情况契约按 id 逐字比对本来就成立，不需要编号。
func (l *AgentMCPLogic) resolveAgentBugRefWithNo(raw string) (string, string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return raw, "", nil
	}
	if _, err := uuid.Parse(value); err == nil {
		return value, "", nil
	}
	if !agentBugNoPattern.MatchString(value) {
		// 同 resolveAgentRequirementRef：bugs.id 也是 uuid 列，任意字符串会炸成 500。
		return "", "", fmt.Errorf("%w: bug %q is neither a stable id nor a BUG-XXXX number", ErrAgentValidation, value)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.BugsModel == nil {
		return raw, "", nil
	}
	// 只给数字时补上前缀再查，与需求侧口径一致。
	query := value
	if !strings.ContainsRune(query, '-') {
		query = "BUG-" + query
	}
	// 复用 entity.resolve 同一条 ResolveQuery 路径（含业务线 scope），不另写一份查询。
	filter := model.BugsFilter{ResolveQuery: query}
	if scope, hasScope := ctxkey.GetListScope(l.ctx); hasScope && !ctxkey.AgentBugReadAll(l.ctx) {
		filter.BusinessIDs = scope.BusinessIDs
		filter.CurrentUserID, _ = l.ctx.Value(ctxkey.UserIDKey).(string)
	}
	rows, _, err := l.svcCtx.BugsModel.FindList(l.ctx, filter, 0, agentBugRefResolveLimit)
	if err != nil {
		return raw, "", nil
	}
	// ResolveQuery 是模糊匹配，必须自己挑出编号精确相等的那条，不能顺手取第一行。
	for _, row := range rows {
		if row == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(row.BugNo), query) {
			return row.Id, strings.TrimSpace(row.BugNo), nil
		}
	}
	return "", "", fmt.Errorf("%w: bug %q not found", ErrAgentValidation, query)
}

// resolveAgentBugWriteRef 是**写路径**统一的入口：把 URL 上的 id 与 arguments.bug_id
// 各自解析成稳定 ID，比对一致后把解析结果交回去。
//
// 抽出来是因为顺序本身就是这里唯一容易做错的事，而它在 UpdateBug / RemindBug
// 两处一模一样：
//   - 解析必须排在**路径比对**之前。两侧装的是同一个原值（模型照着 bug.get 的口径
//     给 BUG-101 很自然），比对跑在解析前会拿编号比编号、看着能过，随后编号进
//     WHERE id = ? 查不到行。
//   - 解析也必须排在**审计 meta** 之前，否则 BUG-101 会写进 ResourceID——那一列存稳定 ID。
//
// 内联在两个长函数里时，这个顺序没有任何一条测试守得住；收在这里就守得住了。
func (l *AgentMCPLogic) resolveAgentBugWriteRef(pathID, argBugID string) (string, string, error) {
	resolvedArgID, bugNo, err := l.resolveAgentBugRefWithNo(argBugID)
	if err != nil {
		return "", "", err
	}
	resolvedPathID, _, err := l.resolveAgentBugRefWithNo(pathID)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(resolvedPathID) != strings.TrimSpace(resolvedArgID) {
		return "", "", fmt.Errorf("%w: bug_id must match path", ErrAgentValidation)
	}
	return strings.TrimSpace(resolvedArgID), bugNo, nil
}

// GetBugDetail 读取单条 Bug 的完整内容，接受稳定 ID 或 BUG-XXXX 编号。
// 可见性复用 EnsureBugReadable——人用与 Agent 两条路径共用同一份校验。
func (l *AgentMCPLogic) GetBugDetail(bugRef string) (*types.AgentBugDetail, error) {
	bugID, err := l.resolveAgentBugRef(bugRef)
	if err != nil {
		return nil, err
	}
	var data *types.BugData
	if !ctxkey.AgentBugReadAll(l.ctx) {
		if err := l.lifecycle.EnsureBugReadable(bugID); err != nil {
			return nil, err
		}
		data, err = NewBugLogic(l.ctx, l.svcCtx).Get(bugID)
	} else {
		bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
		if err != nil {
			return nil, err
		}
		if bug == nil || bug.DeletedAt.Valid {
			return nil, model.ErrNotFound
		}
		data, err = NewBugLogic(l.ctx, l.svcCtx).fillBugData(bug, nil)
		if err != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, err
	}
	if data == nil {
		return nil, model.ErrNotFound
	}
	detail := &types.AgentBugDetail{
		AgentBugListItem: types.AgentBugListItem{
			ID: data.Id, BugNo: data.BugNo, Title: data.Title,
			Severity: data.Severity, SeverityLabel: agentBugSeverityLabel(data.Severity),
			BugType: data.BugType, BugTypeLabel: agentBugTypeLabel(data.BugType),
			Status: data.Status, StatusLabel: agentBugStatusLabel(data.Status),
			Assignees:     data.Assignees,
			RequirementID: data.RequirementId, RequirementNo: data.RequirementNo,
			RequirementTitle: data.RequirementTitle,
			ProjectName:      data.ProjectName, PrimaryBusiness: data.PrimaryBusinessName,
			CreatedAt: data.CreatedAt, UpdatedAt: data.UpdatedAt,
		},
		Description:     data.Description,
		ExpectedResult:  data.ExpectedResult,
		ActualResult:    data.ActualResult,
		Reproducible:    data.Reproducible,
		DiscoveryMethod: data.DiscoveryMethod,
		DiscoveryPhase:  data.DiscoveryPhase,
		ClientType:      data.ClientType,
		DiscovererName:  data.DiscovererName,
		CreatedByName:   data.CreatedByName,
		Note:            data.Note,
		Tags:            agentTagsOf(l.loadAgentBugTags(bugID)),
		Attachments:     make([]types.AgentBugAttachment, 0, len(data.Attachments)),
	}
	// 数组字段一律给空切片而不是 nil：nil 会序列化成 null，让调用方的数组校验直接失败。
	if detail.ClientType == nil {
		detail.ClientType = []string{}
	}
	if data.Resolution != nil {
		detail.ResolutionReason = data.Resolution.Reason
	}
	if data.IterationId != nil {
		detail.IterationID = strings.TrimSpace(*data.IterationId)
	}
	if data.ResolvedAt != nil {
		detail.ResolvedAt = strings.TrimSpace(*data.ResolvedAt)
	}
	if data.ClosedAt != nil {
		detail.ClosedAt = strings.TrimSpace(*data.ClosedAt)
	}
	for _, attachment := range data.Attachments {
		detail.Attachments = append(detail.Attachments, types.AgentBugAttachment{
			ID: attachment.Id, FileName: firstNonEmpty(attachment.FileName, agentAttachmentFileName(attachment.FileUrl)), CreatedAt: attachment.CreatedAt,
		})
	}
	return detail, nil
}

// agentAttachmentFileName 从存储 URL 里取出可读文件名。取不出就留空，
// 不把整条 URL 当文件名塞给模型——那既没有可读性，也等于变相下发了存储地址。
func agentAttachmentFileName(fileURL string) string {
	trimmed := strings.TrimSpace(fileURL)
	if trimmed == "" {
		return ""
	}
	// 只看 URL 的 path 段：直接 path.Base 整条 URL 会在没有路径时把主机名当成文件名
	// （https://cdn.test/ → "cdn.test"）。
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	segment := parsed.Path
	if segment == "" {
		segment = parsed.Opaque
	}
	if segment == "" {
		return ""
	}
	name := path.Base(segment)
	if name == "." || name == "/" {
		return ""
	}
	return name
}

// loadAgentBugTags 读这条 Bug 当前挂着的标签。读不到就返回空——
// 标签是附属信息，它挂了不该让整条 bug.get 失败。
func (l *AgentMCPLogic) loadAgentBugTags(bugID string) []types.Tag {
	if l == nil || l.svcCtx == nil || l.svcCtx.BugTagRepo == nil {
		return nil
	}
	rows, err := l.svcCtx.BugTagRepo.ListByBugID(l.ctx, bugID)
	if err != nil {
		return nil
	}
	return tagsOrEmpty(rows)
}
