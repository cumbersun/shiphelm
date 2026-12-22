package logic

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// newDateFilterLogic 复用本包既有的 stub 仓储，走的是内存过滤那条路径
// （非直连 SQL），也就是 2026-09-20 之前 completed_at / released_at 静默失效的那条。
func newDateFilterLogic(rows []*model.Requirements) *AgentMCPLogic {
	byID := make(map[string]*model.Requirements, len(rows))
	for _, row := range rows {
		byID[row.Id] = row
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-viewer")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	return NewAgentMCPLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            &requirementListRequirementsModel{rows: rows, byID: byID},
		RequirementParticipantsModel: &requirementListParticipantsModel{},
		UsersModel:                   &requirementListUsersModel{rowsByID: map[string]*model.Users{}},
		ProjectsModel:                &requirementListProjectsModel{rowsByID: map[string]*model.Projects{}},
	}})
}

func matchedIDs(t *testing.T, result *types.AgentRequirementListResponse) map[string]bool {
	t.Helper()
	got := make(map[string]bool, len(result.Requirements))
	for _, item := range result.Requirements {
		got[item.ID] = true
	}
	return got
}

// TestSearchRequirementsFiltersReleasedDateInclusive 覆盖需求管理页那个「发布时间」列。
// 它对应 requirements.released_date，是 date 而不是 timestamptz，所以区间两端都是闭的，
// 并且必须按年月日比较：一旦按 UTC 时刻比，东八区当天会掉到前一天。
func TestSearchRequirementsFiltersReleasedDateInclusive(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	day := func(y int, m time.Month, d int, loc *time.Location) sql.NullTime {
		return sql.NullTime{Time: time.Date(y, m, d, 0, 0, 0, 0, loc), Valid: true}
	}
	rows := []*model.Requirements{
		{Id: "before", Title: "区间前一天", Status: "OPEN", Priority: "P1", ReleasedDate: day(2026, 9, 21, time.UTC)},
		// 下限当天，但时刻是东八区零点。按年月日比就是 09-22，落在区间内；
		// 一旦先转 UTC 再比，它会变成 09-21T16:00 掉出下限——这正是 date 列不能套用时间戳写法的原因。
		{Id: "lowerCST", Title: "下限当天(东八区零点)", Status: "OPEN", Priority: "P1", ReleasedDate: day(2026, 9, 22, shanghai)},
		{Id: "middle", Title: "区间中间", Status: "OPEN", Priority: "P1", ReleasedDate: day(2026, 9, 25, time.UTC)},
		{Id: "upper", Title: "上限当天", Status: "OPEN", Priority: "P1", ReleasedDate: day(2026, 9, 28, time.UTC)},
		{Id: "after", Title: "区间后一天", Status: "OPEN", Priority: "P1", ReleasedDate: day(2026, 9, 29, time.UTC)},
		{Id: "missing", Title: "没有发布时间", Status: "OPEN", Priority: "P1"},
	}
	result, err := newDateFilterLogic(rows).SearchRequirements(&types.AgentRequirementListRequest{
		ReleasedDateFrom: agentRequirementListString("2026-09-22"),
		ReleasedDateTo:   agentRequirementListString("2026-09-28"),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := matchedIDs(t, result)
	if result.Total != 3 || len(got) != 3 {
		t.Fatalf("期望命中 3 条，实得 total=%d matched=%v", result.Total, got)
	}
	for _, id := range []string{"lowerCST", "middle", "upper"} {
		if !got[id] {
			t.Fatalf("%s 应当命中，matched=%v", id, got)
		}
	}
	for _, id := range []string{"before", "after", "missing"} {
		if got[id] {
			t.Fatalf("%s 不应命中，matched=%v", id, got)
		}
	}
}

// TestSearchRequirementsFiltersCompletedAndReleasedOnMemoryPath 是回归测试：
// completed_at_* 与 released_at_* 此前只在直连 SQL 路径生效，退回内存路径时条件被整个忽略，
// 传了区间也会把区间外的需求一起返回。
func TestSearchRequirementsFiltersCompletedAndReleasedOnMemoryPath(t *testing.T) {
	at := func(d int) sql.NullTime {
		return sql.NullTime{Time: time.Date(2026, 7, d, 3, 0, 0, 0, time.UTC), Valid: true}
	}
	for _, tc := range []struct {
		name    string
		request *types.AgentRequirementListRequest
		rows    []*model.Requirements
	}{
		{
			name: "completed_at",
			request: &types.AgentRequirementListRequest{
				CompletedAtFrom: agentRequirementListString("2026-07-10"),
				CompletedAtTo:   agentRequirementListString("2026-07-20"),
			},
			rows: []*model.Requirements{
				{Id: "before", Title: "早于下限", Status: "OPEN", Priority: "P1", CompletedAt: at(9)},
				{Id: "lower", Title: "下限当天", Status: "OPEN", Priority: "P1", CompletedAt: at(10)},
				{Id: "upper", Title: "上限当天", Status: "OPEN", Priority: "P1", CompletedAt: at(20)},
				{Id: "after", Title: "晚于上限", Status: "OPEN", Priority: "P1", CompletedAt: at(21)},
				{Id: "missing", Title: "没有完成时间", Status: "OPEN", Priority: "P1"},
			},
		},
		{
			name: "released_at",
			request: &types.AgentRequirementListRequest{
				ReleasedAtFrom: agentRequirementListString("2026-07-10"),
				ReleasedAtTo:   agentRequirementListString("2026-07-20"),
			},
			rows: []*model.Requirements{
				{Id: "before", Title: "早于下限", Status: "OPEN", Priority: "P1", ReleasedAt: at(9)},
				{Id: "lower", Title: "下限当天", Status: "OPEN", Priority: "P1", ReleasedAt: at(10)},
				{Id: "upper", Title: "上限当天", Status: "OPEN", Priority: "P1", ReleasedAt: at(20)},
				{Id: "after", Title: "晚于上限", Status: "OPEN", Priority: "P1", ReleasedAt: at(21)},
				{Id: "missing", Title: "没有上线时间", Status: "OPEN", Priority: "P1"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := newDateFilterLogic(tc.rows).SearchRequirements(tc.request)
			if err != nil {
				t.Fatal(err)
			}
			got := matchedIDs(t, result)
			if result.Total != 2 || len(got) != 2 {
				t.Fatalf("期望命中 2 条（上下限各一），实得 total=%d matched=%v", result.Total, got)
			}
			if !got["lower"] || !got["upper"] {
				t.Fatalf("上下限当天都应命中，matched=%v", got)
			}
			if got["before"] || got["after"] || got["missing"] {
				t.Fatalf("区间外与空值不应命中，matched=%v", got)
			}
		})
	}
}

// TestRequirementBusinessScopeSQLIncludesLeadBusiness 守住"四份手抄的业务线可见性 SQL"。
// 需求管理页的口径是 business_id / lead_business_id / requirement_business 三者取或，
// Agent MCP 那三处一度只抄了其中两个，导致「只有 lead_business_id」的需求在 MCP 侧整批查不到。
// 这类问题的特征是加字段的人只改了自己看到的那一处，所以这里按文件逐个钉死。
func TestRequirementBusinessScopeSQLIncludesLeadBusiness(t *testing.T) {
	for _, tc := range []struct {
		file   string
		anchor string
	}{
		{"agent_mcp_requirement_list_logic.go", "r.business_id IN ?"},
		{"agent_mcp_read_logic.go", "r.business_id IN ?"},
		{"query_search_logic.go", "r.business_id = ANY(?)"},
		{"../model/requirements_model.go", "r.business_id = ANY($%d)"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			// 只认承载 SQL 的那一行：整份文件里搜 lead_business_id 没有意义，
			// 随便哪条注释提一句就能让这个守卫永远变绿。
			var carriers []string
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.Contains(line, tc.anchor) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
					carriers = append(carriers, line)
				}
			}
			if len(carriers) == 0 {
				t.Fatalf("%s 里找不到业务线可见性条件 %q，SQL 可能被改写过，请同步更新本测试", tc.file, tc.anchor)
			}
			for _, line := range carriers {
				if !strings.Contains(line, "lead_business_id") {
					t.Fatalf("%s 的业务线可见性条件漏了 lead_business_id，"+
						"只有主导业务线的需求会在这条路径上整批消失：\n  %s", tc.file, strings.TrimSpace(line))
				}
			}
		})
	}
}
