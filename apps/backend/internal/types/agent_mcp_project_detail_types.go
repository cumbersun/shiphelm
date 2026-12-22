package types

// AgentProjectDetail 是 codrive.project.get 的返回体。
//
// 为什么要有这个工具：项目侧此前只有 project.list（摘要投影），读不到项目正文、
// 标签，也读不到「关联项目」——那是 2026-09-21 MCP 周审查第三轮的 P2 缺口
// （人在项目详情页看得到，Agent 看不到）。
//
// 基础字段直接复用 AgentProjectListItem，**不另起一套投影**：同一个对象在两个
// 工具里字段名不一致，模型会以为是两种东西（需求侧 tags 已经踩过这个坑）。
type AgentProjectDetail struct {
	Schedule  *AgentProjectScheduleSection  `json:"schedule,omitempty"`
	Materials *AgentProjectMaterialsSection `json:"materials,omitempty"`
	AgentProjectListItem
	// ProjectNo 是页面上的 PRJ-0846 形式编号；取不到时是空串。
	ProjectNo string `json:"project_no"`
	// Description / Background 等正文块是 list 投影里没有的部分。
	Description  string `json:"description"`
	Background   string `json:"background"`
	IncludeScope string `json:"include_scope"`
	ExcludeScope string `json:"exclude_scope"`
	BusinessGoal string `json:"business_goal"`
	// REQ-9603：以下字段此前在后端已经查出来、只是没映射给 Agent。
	Positioning string `json:"positioning"`
	// Members 按角色分组；member_type=OWNER 的 PMO/PDO/TO/QCO 就是页面上的「核心成员」。
	// 始终是数组：读不到项目正文记录时是 []，不会是 null。
	Members []AgentProjectMemberGroup `json:"members"`
	// LatestProgress 与项目详情页「最新进展」同源：动态区最新一条进展帖；
	// 没有进展帖时回落到 projects.progress_description。两者都没有则为 null。
	LatestProgress *AgentProjectLatestProgress `json:"latest_progress"`
	// LatestProgressStatus 区分三种情况，避免模型把"没读到"说成"没有进展"：
	// ok = latest_progress 有值；none = 确实没有进展；unavailable = 动态区读取失败。
	LatestProgressStatus string `json:"latest_progress_status"`
	// Tags 与 requirement.context / bug.get 的 tags 同形（name/code/kind）。
	// 写侧 project.save 的 tag_changes 改完之后，用户从这里回读确认。
	Tags []AgentRequirementTag `json:"tags"`
	// RelatedProjects 只在 include_sections 点名 related_projects 时出现。
	// **用指针不用切片**：切片配 omitempty 时，"点名了但一条都没有"会和"根本没点名"
	// 一样让键消失，模型据此会说"没有关联项目"——那是编的，它其实没查到答案。
	// nil = 没点名（键不出现）；指向空切片 = 点名了、确实一条都没有（键是 []）。
	// 2026-09-22 test e2e 实测撞上这个区分。
	RelatedProjects *[]AgentProjectRelated `json:"related_projects,omitempty"`
}

// AgentProjectRelated 是关联项目的最小可用投影：够模型复述与继续下钻，不倒一整个项目。
type AgentProjectRelated struct {
	ID          string `json:"id"`
	ProjectNo   string `json:"project_no"`
	ProjectCode string `json:"project_code"`
	Name        string `json:"name"`
	Status      string `json:"status"`
}

type AgentProjectScheduleSection struct {
	Items      []LifecycleProjectScheduleRequirement `json:"items"`
	Limit      int                                   `json:"limit"`
	HasMore    bool                                  `json:"has_more"`
	NextCursor string                                `json:"next_cursor,omitempty"`
	CountBasis string                                `json:"count_basis"`
}
type AgentProjectMaterial struct {
	ID              string                 `json:"id"`
	MaterialKind    string                 `json:"material_kind"`
	ArtifactID      string                 `json:"artifact_id,omitempty"`
	StorageObjectID string                 `json:"storage_object_id,omitempty"`
	Title           string                 `json:"title"`
	FileName        string                 `json:"file_name"`
	ContentType     string                 `json:"content_type"`
	SizeBytes       *int64                 `json:"size_bytes"`
	SourceURL       string                 `json:"source_url,omitempty"`
	Download        *AgentArtifactDownload `json:"download,omitempty" gorm:"-"`
	ReadRef         map[string]any         `json:"read_ref,omitempty" gorm:"-"`
}
type AgentProjectMaterialsSection struct {
	Items      []AgentProjectMaterial `json:"items"`
	Limit      int                    `json:"limit"`
	HasMore    bool                   `json:"has_more"`
	NextCursor string                 `json:"next_cursor,omitempty"`
	CountBasis string                 `json:"count_basis"`
	Export     map[string]string      `json:"export"`
}

// AgentProjectMemberGroup 是项目成员的一个角色分组。
type AgentProjectMemberGroup struct {
	RoleKey  string `json:"role_key"`
	RoleName string `json:"role_name"`
	// MemberType 取 OWNER（负责人，即核心成员）/ PARTICIPANT（参与人）/ WATCHER（关注人）。
	MemberType string                   `json:"member_type"`
	Users      []AgentProjectMemberUser `json:"users"`
}

type AgentProjectMemberUser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AgentProjectLatestProgress 是项目最新一条进展。
type AgentProjectLatestProgress struct {
	// Source 取 progress_topic（动态区进展帖）或 progress_description（项目上的进展说明列）。
	Source string `json:"source"`
	// Content 是纯文本（富文本已去标签）。
	Content string `json:"content"`
	// HealthStatus 是这条进展帖上报的健康度；来源为 progress_description 时为空串。
	HealthStatus string `json:"health_status"`
	AuthorUserID string `json:"author_user_id"`
	AuthorName   string `json:"author_name"`
	// OccurredAt 是 RFC3339；来源为 progress_description 时为空串。
	OccurredAt string `json:"occurred_at"`
}
