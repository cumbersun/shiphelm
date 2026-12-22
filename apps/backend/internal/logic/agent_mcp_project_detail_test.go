package logic

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// 编号解析错了，模型就会对着错对象读写。这条路径本身要打库，所以把规则抽成纯函数单独钉。
func TestParseAgentProjectNo(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"PRJ-0846", "846", true},
		{"prj-846", "846", true},   // 大小写不敏感
		{"846", "846", true},       // 只给数字
		{"0846", "846", true},      // 用户复述时前导零常丢/常加，按数值比
		{" PRJ-846 ", "846", true}, // 两头空白
		{"REQ-846", "", false},     // 别的实体编号不能当项目编号
		{"BUG-846", "", false},
		{"WI-846", "", false},
		{"PRJ-", "", false},
		{"", "", false},
		{"11111111-1111-4111-8111-111111111111", "", false}, // uuid 不走这条
	}
	for _, tc := range cases {
		got, ok := parseAgentProjectNo(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("parseAgentProjectNo(%q) = (%q,%v), want (%q,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// 传 uuid 不打库（与 Bug / 需求侧同一不变量）：svcCtx 为空也必须原样返回，
// 证明这条分支根本没走到数据库。
func TestResolveAgentProjectRefKeepsUUIDUntouched(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	l := &AgentMCPLogic{}

	got, err := l.resolveAgentProjectRef(id)
	if err != nil || got != id {
		t.Fatalf("got=(%q,%v), want (%q,nil)", got, err, id)
	}
}

// 既不是 uuid 也不是编号时，要在打库之前就报干净的校验错——
// 透传给下游会拿它去比 uuid 列，炸成 500 而不是"没找到这个项目"。
func TestResolveAgentProjectRefRejectsGarbageBeforeDB(t *testing.T) {
	l := &AgentMCPLogic{}

	if _, err := l.resolveAgentProjectRef("abc"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err = %v, want ErrAgentValidation", err)
	}
	if _, err := l.resolveAgentProjectRef("  "); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("空串 err = %v, want ErrAgentValidation", err)
	}
}

// include_sections 不认识的一律拒绝。静默忽略会让调用方以为自己拿到了那一段，
// 然后据此回答"这个项目没有关联项目"——那是编的。
func TestAgentProjectDetailSections(t *testing.T) {
	if !ValidAgentProjectDetailSections("") {
		t.Fatal("不传分段应放行")
	}
	if !ValidAgentProjectDetailSections("related_projects") {
		t.Fatal("已知分段被拒了")
	}
	if ValidAgentProjectDetailSections("members") {
		t.Fatal("不认识的分段必须拒绝")
	}
	if ValidAgentProjectDetailSections("related_projects,members") {
		t.Fatal("混进一个不认识的也必须拒绝")
	}
	got := SplitAgentProjectDetailSections(" related_projects , ")
	if len(got) != 1 || got[0] != "related_projects" {
		t.Fatalf("Split = %v，两头空白与空段要被清掉", got)
	}
	if len(SplitAgentProjectDetailSections("")) != 0 {
		t.Fatal("空串应切出零段")
	}
}

// 分段没点名就不该去查关联项目——那是一次额外的库查询，
// 而且不点名时返回体里根本不该出现 related_projects 这个键。
func TestAgentProjectSectionRequested(t *testing.T) {
	if agentProjectSectionRequested(nil, "related_projects") {
		t.Fatal("没点名却判成要查")
	}
	if !agentProjectSectionRequested([]string{"related_projects"}, "related_projects") {
		t.Fatal("点名了却判成不用查")
	}
}

// related_projects 要分得出「没点名」和「点名了但一条都没有」。
//
// 切片配 omitempty 时两者都让键消失，模型据此会回答"没有关联项目"——它其实没查到答案。
// 2026-09-22 test e2e 撞上：点名了分段，返回体里却没有这个键。
func TestRelatedProjectsDistinguishesNotAskedFromEmpty(t *testing.T) {
	notAsked, err := json.Marshal(types.AgentProjectDetail{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(notAsked), "related_projects") {
		t.Fatalf("没点名时不该出现这个键: %s", notAsked)
	}

	empty := []types.AgentProjectRelated{}
	asked, err := json.Marshal(types.AgentProjectDetail{RelatedProjects: &empty})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(asked), `"related_projects":[]`) {
		t.Fatalf("点名但为空时必须是 []，而不是键消失: %s", asked)
	}
}

// 写侧解析与路径比对：uuid 组合不打库，能纯函数式地把「先解析后比对」这条纪律钉住。
// 反过来的「PRJ-0853 与稳定 ID 指同一个项目」要打库，留给 test 环境 e2e。
func TestResolveAgentProjectWriteRefRejectsMismatchedPath(t *testing.T) {
	l := &AgentMCPLogic{}
	const a = "11111111-1111-4111-8111-111111111111"
	const b = "22222222-2222-4222-8222-222222222222"

	got, err := l.resolveAgentProjectWriteRef(a, a)
	if err != nil || got != a {
		t.Fatalf("同一个稳定 ID 应通过: got=%q err=%v", got, err)
	}
	if _, err := l.resolveAgentProjectWriteRef(a, b); err == nil {
		t.Fatal("路径 id 与 arguments.project_id 指向不同项目时必须拒绝")
	}
	if _, err := l.resolveAgentProjectWriteRef("", a); err == nil {
		t.Fatal("路径 id 为空时必须拒绝")
	}
	if _, err := l.resolveAgentProjectWriteRef(a, ""); err == nil {
		t.Fatal("arguments.project_id 为空时必须拒绝")
	}
	// 形如别家编号的输入不得被当成项目编号放行（REQ-/BUG-/WI- 都不匹配项目的正则）。
	if _, err := l.resolveAgentProjectWriteRef("REQ-853", "REQ-853"); err == nil {
		t.Fatal("REQ-853 不是项目编号，必须拒绝")
	}
}

// ---- REQ-9603：最新进展与成员投影 ----

func agentProjectProgressFallback(description string) func(string) (*types.AgentProjectLatestProgress, string) {
	return func(status string) (*types.AgentProjectLatestProgress, string) {
		if description != "" {
			return &types.AgentProjectLatestProgress{Source: "progress_description", Content: description}, "ok"
		}
		return nil, status
	}
}

// 挑选规则与项目详情页一致：话题里最新一条 subType=progress；已删除的、普通话题都不算。
func TestAgentProjectLatestProgressPicksNewestLiveProgressTopic(t *testing.T) {
	deletedAt := int64(1764400000000)
	items := []types.ActivityTimelineItem{
		{ID: "meeting", ItemType: types.ActivityItemTypeTopic, SubType: "meeting", Content: &types.ActivityRichTextContent{Raw: "周会纪要"}},
		{ID: "deleted", ItemType: types.ActivityItemTypeTopic, SubType: types.ActivityTopicSubTypeProgress, DeletedAt: &deletedAt,
			Content: &types.ActivityRichTextContent{Raw: "已删除的进展"}},
		{ID: "latest", ItemType: types.ActivityItemTypeTopic, SubType: types.ActivityTopicSubTypeProgress, CreatedAt: 1764300000000,
			Content: &types.ActivityRichTextContent{Format: types.ActivityContentFormatHTML, Raw: "<p>联调延期<strong>两天</strong></p>"},
			Detail:  map[string]any{"riskType": "AT_RISK"},
			Author:  &types.ActivityActor{ID: "user-1", Name: "项目负责人"}},
		{ID: "older", ItemType: types.ActivityItemTypeTopic, SubType: types.ActivityTopicSubTypeProgress,
			Content: &types.ActivityRichTextContent{Raw: "更早的进展"}},
	}
	progress, status := agentProjectLatestProgressFromTimeline(items, agentProjectProgressFallback("列里的旧说明"))
	if status != "ok" || progress == nil {
		t.Fatalf("status=%q progress=%+v", status, progress)
	}
	if progress.Source != "progress_topic" || progress.HealthStatus != "at_risk" || progress.AuthorUserID != "user-1" || progress.AuthorName != "项目负责人" {
		t.Fatalf("progress=%+v", progress)
	}
	if strings.Contains(progress.Content, "<") || !strings.Contains(progress.Content, "联调延期") || !strings.Contains(progress.Content, "两天") {
		t.Fatalf("content=%q", progress.Content)
	}
	if progress.OccurredAt == "" {
		t.Fatal("occurred_at is empty")
	}
}

// 「没有进展」与「回落到进展说明列」必须分得开；没有进展时 latest_progress 是 JSON null 而不是缺键。
func TestAgentProjectLatestProgressFallbackAndNone(t *testing.T) {
	onlyOrdinary := []types.ActivityTimelineItem{{ID: "topic", ItemType: types.ActivityItemTypeTopic, Content: &types.ActivityRichTextContent{Raw: "普通话题"}}}

	progress, status := agentProjectLatestProgressFromTimeline(onlyOrdinary, agentProjectProgressFallback("本周完成方案评审"))
	if status != "ok" || progress == nil || progress.Source != "progress_description" || progress.Content != "本周完成方案评审" || progress.OccurredAt != "" {
		t.Fatalf("fallback status=%q progress=%+v", status, progress)
	}

	progress, status = agentProjectLatestProgressFromTimeline(nil, agentProjectProgressFallback(""))
	if status != "none" || progress != nil {
		t.Fatalf("none status=%q progress=%+v", status, progress)
	}
	raw, err := json.Marshal(types.AgentProjectDetail{LatestProgressStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"latest_progress":null`) || !strings.Contains(string(raw), `"latest_progress_status":"none"`) {
		t.Fatalf("json=%s", raw)
	}
}

func TestAgentProjectMemberGroupsDropsEmptyGroupsAndDisplayFields(t *testing.T) {
	groups := agentProjectMemberGroups([]types.LifecycleProjectRoleGroup{
		{RoleKey: "PMO", RoleName: "项目统筹", MemberType: "owner", Users: []types.LifecycleProjectRoleUser{
			{ID: "member-row-1", UserID: "user-1", Username: "负责人甲", AvatarURL: "https://example.invalid/a.png"},
			{ID: "", UserID: "", Username: "没有 ID 的脏数据"},
		}},
		{RoleKey: "QCO", RoleName: "测试负责人", MemberType: "OWNER", Users: nil},
		{RoleKey: "FE", RoleName: "前端", MemberType: "PARTICIPANT", Users: []types.LifecycleProjectRoleUser{{ID: "user-2", Username: "参与人乙"}}},
	})
	if len(groups) != 2 {
		t.Fatalf("groups=%+v", groups)
	}
	if groups[0].RoleKey != "PMO" || groups[0].MemberType != "OWNER" || len(groups[0].Users) != 1 || groups[0].Users[0].ID != "user-1" || groups[0].Users[0].Name != "负责人甲" {
		t.Fatalf("owner group=%+v", groups[0])
	}
	if groups[1].MemberType != "PARTICIPANT" || groups[1].Users[0].ID != "user-2" {
		t.Fatalf("participant group=%+v", groups[1])
	}
	raw, err := json.Marshal(groups)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "avatar") {
		t.Fatalf("display fields leaked: %s", raw)
	}
	// 没有成员时是 []，不是 null。
	if raw, _ := json.Marshal(agentProjectMemberGroups(nil)); string(raw) != "[]" {
		t.Fatalf("empty members json=%s", raw)
	}
}
