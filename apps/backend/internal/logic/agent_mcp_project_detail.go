package logic

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/types"
	contextsearch "gateai_aicp/packages/context-search"
)

// agentProjectNoPattern 认 PRJ-846 / PRJ-0846，也认只给数字。
// 页面上的展示形式是零填充四位（见 lark_chat_logic.go 的 formatProjectNo），
// 但用户复述时经常把前导零丢掉，所以这里按数值比对而不是按字符串。
var agentProjectNoPattern = regexp.MustCompile(`^(?i:prj-)?0*([0-9]{1,9})$`)

// parseAgentProjectNo 从展示编号里取出数值部分。抽成纯函数是为了能单独测：
// 解析规则错了（比如把 REQ-1 也当成项目编号）会让模型对着错对象写入，
// 而这条路径本身要打库，测起来最贵。
func parseAgentProjectNo(value string) (string, bool) {
	match := agentProjectNoPattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return "", false
	}
	return match[1], true
}

// resolveAgentProjectRef 把「稳定 ID 或 PRJ-XXXX 编号」解析成稳定 ID。
//
// 与 Bug / 需求侧同一口径：传 uuid **不打库**直接返回；形如编号但查不到时明确报错，
// 不透传——projects.id 是 uuid 列，把 "PRJ-99999" 丢给下游会炸成 SQLSTATE 22P02（500），
// 而不是一句干净的"没找到这个项目"。
func (l *AgentMCPLogic) resolveAgentProjectRef(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("%w: project is required", ErrAgentValidation)
	}
	if _, err := uuid.Parse(value); err == nil {
		return value, nil
	}
	projectNo, ok := parseAgentProjectNo(value)
	if !ok {
		return "", fmt.Errorf("%w: project %q is neither a stable id nor a PRJ-XXXX number", ErrAgentValidation, value)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", fmt.Errorf("database not configured")
	}
	var ids []string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("projects").
		Where("project_no = ? AND deleted_at IS NULL", projectNo).
		Limit(2).
		Pluck("id", &ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", fmt.Errorf("%w: project %q not found", ErrAgentValidation, value)
	}
	return ids[0], nil
}

// resolveAgentProjectWriteRef 把写入口的「路径 id」与「arguments.project_id」各自解析成稳定 ID
// 后再比对。与 Bug / 需求 / 工作项写侧同一口径，三条纪律照抄，别图省事简化：
//
//  1. **先各自解析、再比对**。比对若排在解析之前，「PRJ-0853 + 稳定 ID」这种指向同一个项目的
//     合法组合会被判成对不上。
//  2. 调用点必须排在审计 meta 之前——ResourceID 那一列存的是稳定 ID，不是 PRJ-0853。
//  3. 后端解析了、契约不跟，就是「写成功却报失败」那一族的又一例（project 是第 6 例，
//     2026-09-22 test e2e 实测：给 PRJ-0853 打标签，两次确认、库里 0 条标签）。
//     配套改动在 agent-mcp 的 write-result-contract.ts。
func (l *AgentMCPLogic) resolveAgentProjectWriteRef(pathID, argProjectID string) (string, error) {
	resolvedArgID, err := l.resolveAgentProjectRef(argProjectID)
	if err != nil {
		return "", err
	}
	resolvedPathID, err := l.resolveAgentProjectRef(pathID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(resolvedPathID) != strings.TrimSpace(resolvedArgID) {
		return "", fmt.Errorf("%w: project_id must match path id", ErrAgentValidation)
	}
	return strings.TrimSpace(resolvedArgID), nil
}

// GetProjectDetail 读单个项目的完整内容。
//
// **可见性走 SearchProjects 这条既有路径，不另起 SQL。** 项目的可见性由
// ctx 里的业务线 scope 与当前用户共同决定（见 SearchProjects），在这里手抄一份
// WHERE 条件，迟早与列表那条漂开——需求侧就因为业务线可见性 SQL 手抄了四份、
// 其中三份漏了 lead_business_id，MCP 可见需求从 411 条掉到 9 条。
// 查不到既可能是不存在、也可能是当前用户看不到，对调用方是同一句"没找到"。
func (l *AgentMCPLogic) GetProjectDetail(ref string, sections []string, options ...AgentProjectSectionOptions) (*types.AgentProjectDetail, error) {
	projectID, err := l.resolveAgentProjectRef(ref)
	if err != nil {
		return nil, err
	}
	list, err := l.SearchProjects(&types.AgentProjectListRequest{ProjectID: &projectID})
	if err != nil {
		return nil, err
	}
	if list == nil || len(list.Projects) == 0 {
		return nil, fmt.Errorf("%w: project %q not found", ErrAgentValidation, ref)
	}
	detail := &types.AgentProjectDetail{
		AgentProjectListItem: list.Projects[0],
		Tags:                 agentTagsOf(l.loadAgentProjectTags(projectID)),
		Members:              []types.AgentProjectMemberGroup{},
	}
	progressDescription := ""
	// 正文块只在 lifecycle 那份记录里有；取不到就保持空，不让整条 get 失败。
	if l.lifecycle != nil {
		if project, err := l.lifecycle.GetProject(projectID); err == nil && project != nil {
			detail.ProjectNo = project.ProjectNo
			detail.Description = project.Description
			detail.Background = project.Background
			detail.IncludeScope = project.IncludeScope
			detail.ExcludeScope = project.ExcludeScope
			detail.BusinessGoal = project.BusinessGoal
			detail.Positioning = project.Positioning
			detail.Members = agentProjectMemberGroups(project.Members)
			progressDescription = project.ProgressDescription
		}
	}
	detail.LatestProgress, detail.LatestProgressStatus = l.loadAgentProjectLatestProgress(projectID, progressDescription)
	if agentProjectSectionRequested(sections, "related_projects") {
		related, err := l.loadAgentRelatedProjects(projectID)
		if err != nil {
			return nil, err
		}
		detail.RelatedProjects = &related
	}

	if agentProjectSectionRequested(sections, "schedule") || agentProjectSectionRequested(sections, "materials") {
		actor, e := GetUserIDFromCtx(l.ctx)
		if e != nil {
			return nil, e
		}
		o := AgentProjectSectionOptions{}
		if len(options) > 0 {
			o = options[0]
		}
		o, e = normalizeAgentProjectSectionOptions(projectID, actor, o)
		if e != nil {
			return nil, e
		}
		if detail.Space == nil {
			return nil, ErrAgentArtifactNotFound
		}
		visible, e := l.projectVisibleRequirements(projectID, detail.Space.ID)
		if e != nil {
			return nil, e
		}
		if agentProjectSectionRequested(sections, "schedule") {
			detail.Schedule, e = l.loadAgentProjectSchedule(visible, o)
			if e != nil {
				return nil, e
			}
		}
		if agentProjectSectionRequested(sections, "materials") {
			detail.Materials, e = l.loadAgentProjectMaterials(projectID, visible, o)
			if e != nil {
				return nil, e
			}
		}
	}
	return detail, nil
}

// agentProjectMemberGroups 把项目成员投影成 Agent 可读的角色分组，丢掉头像等展示字段。
func agentProjectMemberGroups(groups []types.LifecycleProjectRoleGroup) []types.AgentProjectMemberGroup {
	out := make([]types.AgentProjectMemberGroup, 0, len(groups))
	for _, group := range groups {
		users := make([]types.AgentProjectMemberUser, 0, len(group.Users))
		for _, user := range group.Users {
			id := strings.TrimSpace(user.UserID)
			if id == "" {
				id = strings.TrimSpace(user.ID)
			}
			if id == "" {
				continue
			}
			users = append(users, types.AgentProjectMemberUser{ID: id, Name: strings.TrimSpace(user.Username)})
		}
		if len(users) == 0 {
			continue
		}
		out = append(out, types.AgentProjectMemberGroup{
			RoleKey: strings.TrimSpace(group.RoleKey), RoleName: strings.TrimSpace(group.RoleName),
			MemberType: strings.ToUpper(strings.TrimSpace(group.MemberType)), Users: users,
		})
	}
	return out
}

// agentProjectProgressScanPageSize 是找最新进展帖时扫描的话题条数，
// 与 syncProjectHealthStatusFromProgress 同一个量级：进展帖之间夹着的普通话题不会超过它。
const agentProjectProgressScanPageSize = 50

// loadAgentProjectLatestProgress 取项目最新进展，与项目详情页「最新进展」同源：
// 动态区话题里最新一条 subType=progress 的帖子（页面是 items.find(subType==='progress')）。
//
// 返回的状态必须把「没有进展」和「没读到」分开：动态区在 Mongo，它挂了时
// 如果只返回 null，模型会如实复述成"该项目暂无进展"——那是编的。
func (l *AgentMCPLogic) loadAgentProjectLatestProgress(projectID, progressDescription string) (*types.AgentProjectLatestProgress, string) {
	fallback := func(status string) (*types.AgentProjectLatestProgress, string) {
		if text := strings.TrimSpace(progressDescription); text != "" {
			return &types.AgentProjectLatestProgress{Source: "progress_description", Content: text}, "ok"
		}
		return nil, status
	}
	if l == nil || l.svcCtx == nil {
		return fallback("unavailable")
	}
	response, err := NewActivityLogic(l.ctx, l.svcCtx).ListTimeline(&types.ActivityTimelineQuery{
		ObjectType: string(types.ActivityObjectTypeProject), ObjectID: projectID,
		ItemTypes:           types.ActivityItemTypeTopic,
		IncludeSystemEvents: "false", IncludeReplyPreview: "false",
		PageSize: agentProjectProgressScanPageSize,
	})
	if err != nil || response == nil {
		return fallback("unavailable")
	}
	return agentProjectLatestProgressFromTimeline(response.Items, fallback)
}

// agentProjectLatestProgressFromTimeline 抽成纯函数以便单测：挑选规则错了
// （比如把已删除的进展帖、或普通话题当成最新进展）是这条路径最容易出的错。
func agentProjectLatestProgressFromTimeline(items []types.ActivityTimelineItem, fallback func(string) (*types.AgentProjectLatestProgress, string)) (*types.AgentProjectLatestProgress, string) {
	for _, item := range items {
		if item.ItemType != types.ActivityItemTypeTopic || item.SubType != types.ActivityTopicSubTypeProgress || item.DeletedAt != nil {
			continue
		}
		progress := &types.AgentProjectLatestProgress{Source: "progress_topic", OccurredAt: agentActivityTime(item.CreatedAt)}
		if item.Content != nil {
			progress.Content = strings.TrimSpace(item.Content.Raw)
			if item.Content.Format == types.ActivityContentFormatHTML {
				progress.Content = strings.TrimSpace(contextsearch.HTMLText(item.Content.Raw))
			}
		}
		if detail, ok := item.Detail.(map[string]any); ok {
			if riskType, ok := detail["riskType"].(string); ok {
				progress.HealthStatus = strings.ToLower(strings.TrimSpace(riskType))
			}
		}
		actor := item.Author
		if actor == nil {
			actor = item.Actor
		}
		if actor != nil {
			progress.AuthorUserID = actor.ID
			progress.AuthorName = actor.Name
		}
		return progress, "ok"
	}
	return fallback("none")
}

// loadAgentProjectTags 读项目当前挂着的标签；读不到返回空——
// 标签是附属信息，它挂了不该让整条 project.get 失败（与 bug.get 同口径）。
func (l *AgentMCPLogic) loadAgentProjectTags(projectID string) []types.Tag {
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectTagRepo == nil {
		return nil
	}
	rows, err := l.svcCtx.ProjectTagRepo.ListByProjectID(l.ctx, projectID)
	if err != nil {
		return nil
	}
	return tagsOrEmpty(rows)
}

// loadAgentRelatedProjects 复用人工链的 ListRelatedProjects。
//
// **不额外做可见性过滤**：人在项目详情页上看到的就是这一整份清单，人工接口
// 也没有再筛一道。Agent 是以本人身份读的，两条路给出不同答案才是问题
// （AI 路径与手动路径同源，见 T65 的拍板）。
func (l *AgentMCPLogic) loadAgentRelatedProjects(projectID string) ([]types.AgentProjectRelated, error) {
	if l == nil || l.lifecycle == nil {
		return []types.AgentProjectRelated{}, nil
	}
	response, err := l.lifecycle.ListRelatedProjects(projectID)
	if err != nil {
		return nil, err
	}
	out := make([]types.AgentProjectRelated, 0, len(response.List))
	for _, project := range response.List {
		out = append(out, types.AgentProjectRelated{
			ID: project.ID, ProjectNo: project.ProjectNo, ProjectCode: project.ProjectCode,
			Name: project.Name, Status: project.Status,
		})
	}
	return out, nil
}

// agentProjectDetailSections 是 include_sections 认得的全部分段。
var agentProjectDetailSections = map[string]struct{}{"related_projects": {}, "schedule": {}, "materials": {}}

// ValidAgentProjectDetailSections 校验 include_sections；不认识的一律拒绝，
// 不静默忽略——静默忽略会让调用方以为自己拿到了那一段。
func ValidAgentProjectDetailSections(raw string) bool {
	for _, section := range SplitAgentProjectDetailSections(raw) {
		if _, ok := agentProjectDetailSections[section]; !ok {
			return false
		}
	}
	return true
}

func SplitAgentProjectDetailSections(raw string) []string {
	out := make([]string, 0, 2)
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func agentProjectSectionRequested(sections []string, want string) bool {
	for _, section := range sections {
		if section == want {
			return true
		}
	}
	return false
}
