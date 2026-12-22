package logic

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// 看板给模型看的那一份必须**逐列分页**，不能借用页面那条"一次给全部"的路径。
//
// 2026-09-10 在 test 上实测踩到：不带 status 时走的是 BoardService.Query，
// 那是页面用的接口、根本不收 pageSize，于是一个普通账号的看板返回 741 行 / 291KB，
// 直接把工具结果撑爆被 MCP 客户端拒收——而"不带 status 看全部四列"正是 describe
// 里推荐的默认用法，等于默认调用就废。
//
// 判据故意钉在**调了哪个 repo 方法**上，而不是"返回了几行"：
// 行数判据会随排序、分组、测试数据一起漂，而"有没有走分页那条路"是这个缺陷的本体。
// FindBoardItems 是不带 limit 的那个，Agent 侧一次都不该碰它。
type agentBoardPagingRepo struct {
	repo.WorkbenchBoardRepository
	rows                 []repo.WorkbenchBoardRow
	unpaginatedCallCount int
	lastLimit            int
}

func (r *agentBoardPagingRepo) Available() bool { return true }

func (r *agentBoardPagingRepo) FindBoardItems(
	_ context.Context, _ string, _ time.Time, _ ...types.WorkbenchBoardFilter,
) ([]repo.WorkbenchBoardRow, error) {
	r.unpaginatedCallCount++
	return r.rows, nil
}

// 签名跟随 repo.WorkbenchBoardRepository：test 分支上它多了一个可选的看板筛选参数，
// 本守卫不关心筛选，忽略即可。假 repo 没跟上接口变化会让整个 logic 包的测试编译失败。
func (r *agentBoardPagingRepo) FindBoardColumnItems(
	_ context.Context, _ string, _ time.Time, status string,
	_ *repo.WorkbenchBoardCursor, limit int, _ ...types.WorkbenchBoardFilter,
) ([]repo.WorkbenchBoardRow, int, error) {
	r.lastLimit = limit
	rows := make([]repo.WorkbenchBoardRow, 0, limit)
	for _, row := range r.rows {
		if row.Status != status {
			continue
		}
		if len(rows) == limit {
			break
		}
		rows = append(rows, row)
	}
	return rows, len(r.rows), nil
}

func (r *agentBoardPagingRepo) FindBoardRequirementItems(
	_ context.Context, _ string, _ time.Time, _ string, _ []string, _ ...types.WorkbenchBoardFilter,
) ([]repo.WorkbenchBoardRow, error) {
	return nil, nil
}

func newAgentBoardPagingLogic(rowCount int) (*AgentMCPLogic, *agentBoardPagingRepo) {
	rows := make([]repo.WorkbenchBoardRow, 0, rowCount)
	for i := range rowCount {
		requirementID := fmt.Sprintf("req-%d", i)
		title := fmt.Sprintf("需求 %d", i)
		rows = append(rows, repo.WorkbenchBoardRow{
			ID: fmt.Sprintf("wi-%d", i), Title: fmt.Sprintf("活儿 %d", i),
			WorkItemType: "requirement", Status: "in_progress",
			UpdatedAt:     time.Unix(1720000000, 0).UTC(),
			RequirementID: &requirementID, RequirementTitle: &title,
		})
	}
	boardRepo := &agentBoardPagingRepo{rows: rows}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	svcCtx := &svc.ServiceContext{}
	svcCtx.WorkbenchBoardRepo = boardRepo
	return NewAgentMCPLogic(ctx, svcCtx), boardRepo
}

func TestAgentWorkbenchBoardNeverUsesUnpaginatedPath(t *testing.T) {
	logic, boardRepo := newAgentBoardPagingLogic(300)

	// 不带 status：这正是 describe 推荐的默认用法，也正是出事的那条分支。
	resp, err := logic.QueryWorkbenchBoard(&types.AgentWorkbenchBoardRequest{})
	if err != nil {
		t.Fatalf("QueryWorkbenchBoard: %v", err)
	}
	if boardRepo.unpaginatedCallCount != 0 {
		t.Fatalf("Agent 看板走了不分页的 FindBoardItems（%d 次）："+
			"那条路不收 pageSize，会把这个人名下所有卡片一次性吐给模型，撑爆工具结果",
			boardRepo.unpaginatedCallCount)
	}
	if boardRepo.lastLimit == 0 {
		t.Fatal("一次分页取数都没发生，这条断言等于没测")
	}
	// 行数不做上限断言：同一个需求下的卡片会被整组补齐（避免把一个需求的活儿
	// 拦腰截断），所以最终行数**可以**略多于页大小。真正的判据是上面那条——
	// 有没有走分页那条路。拿行数当判据会随分组策略一起漂。
	if len(resp.Columns) == 0 {
		t.Fatal("没有返回任何一列")
	}
}

func TestAgentWorkbenchBoardHonoursRequestedPageSize(t *testing.T) {
	logic, boardRepo := newAgentBoardPagingLogic(300)

	if _, err := logic.QueryWorkbenchBoard(&types.AgentWorkbenchBoardRequest{PageSize: 5}); err != nil {
		t.Fatalf("QueryWorkbenchBoard: %v", err)
	}
	// 取数层多要一条：用来判断"还有没有下一页"，之后会被裁掉。
	// 断言写成 pageSize+1 是照实描述既有实现，不是把 off-by-one 当正确答案。
	if boardRepo.lastLimit != 5+1 {
		t.Fatalf("page_size 没传到取数层：limit=%d，want %d", boardRepo.lastLimit, 5+1)
	}
}

// 上限也要真的封顶，否则"上限 100"这句 describe 是空话。
func TestAgentWorkbenchBoardCapsPageSize(t *testing.T) {
	logic, boardRepo := newAgentBoardPagingLogic(300)

	if _, err := logic.QueryWorkbenchBoard(&types.AgentWorkbenchBoardRequest{PageSize: 10000}); err != nil {
		t.Fatalf("QueryWorkbenchBoard: %v", err)
	}
	if boardRepo.lastLimit != agentWorkbenchMaxPageSize+1 {
		t.Fatalf("page_size 没封顶：limit=%d，want %d",
			boardRepo.lastLimit, agentWorkbenchMaxPageSize+1)
	}
}

// The browser board can load Bug entities, but MCP rows still represent work
// items. Both MCP entry points must preserve that contract and its old cursors.
type agentBoardWithBugsRepo struct {
	*agentBoardPagingRepo
	bugCalls int
}

func (r *agentBoardWithBugsRepo) FindBoardBugs(_ context.Context, _ string, _ time.Time) ([]repo.WorkbenchBoardRow, error) {
	r.bugCalls++
	id, status := "bug-entity", "handling"
	return []repo.WorkbenchBoardRow{{ID: id, BugID: &id, BugStatus: &status, Title: "Browser-only Bug", WorkItemType: "bug"}}, nil
}

func TestAgentWorkbenchBoardRetainsTaskOnlyContractWithAndWithoutStatus(t *testing.T) {
	for _, status := range []string{"", "in_progress"} {
		t.Run("status="+status, func(t *testing.T) {
			logic, base := newAgentBoardPagingLogic(2)
			boardRepo := &agentBoardWithBugsRepo{agentBoardPagingRepo: base}
			logic.svcCtx.WorkbenchBoardRepo = boardRepo
			result, err := logic.QueryWorkbenchBoard(&types.AgentWorkbenchBoardRequest{Status: status, PageSize: 1})
			if err != nil {
				t.Fatal(err)
			}
			if boardRepo.bugCalls != 0 {
				t.Errorf("MCP unexpectedly loaded %d Bug collections", boardRepo.bugCalls)
			}
			for _, column := range result.Columns {
				for _, row := range column.Rows {
					if row.WorkItemID == "bug:bug-entity" {
						t.Fatalf("Bug entity leaked as work item: %+v", row)
					}
				}
				if column.Status == "in_progress" {
					if column.Count != 2 || len(column.Rows) != 1 || column.Rows[0].WorkItemID != "wi-0" {
						t.Fatalf("task result changed: %+v", column)
					}
					if column.NextCursor == "" {
						t.Fatal("missing task continuation cursor")
					}
					if _, err := logic.QueryWorkbenchBoard(&types.AgentWorkbenchBoardRequest{Status: column.Status, Cursor: column.NextCursor, PageSize: 1}); err != nil {
						t.Fatalf("existing task cursor rejected: %v", err)
					}
				}
			}
		})
	}
}
