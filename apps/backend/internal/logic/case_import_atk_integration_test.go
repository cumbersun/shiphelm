package logic

import (
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// 导入向导接 ai-test-kit 新版生成的用例（caseimport 的 atk 方言；CASE_POSTGRES_TEST_DSN 门控）：
// 粘贴原生 md → 识别为 atk → 预览 → 确认入库。分组按标题层级建成两级，步骤取自正文里的表格；
// 样本有 7 条用例的步骤没写期望结果，记为待补全，其余正常创建。
func TestCaseImportAtkMarkdown(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "ATK 导入集合")

	batch, cerr := CaseImportCreate(f.ctx, f.svcCtx, &types.CaseImportCreateReq{
		Source: "MARKDOWN", Content: caseMdSample(t, "atk_native.md"), SetID: set.ID,
	})
	if cerr != nil {
		t.Fatalf("create batch: %v", cerr)
	}
	var st *types.CaseImportStatusResp
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st, cerr = CaseImportGet(f.ctx, f.svcCtx, batch.ID)
		if cerr != nil {
			t.Fatalf("get batch: %v", cerr)
		}
		if st.Status == "PREVIEW" || st.Status == "FAILED" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if st.Status != "PREVIEW" {
		t.Fatalf("batch status = %s, stats = %s", st.Status, st.Stats)
	}
	var stats struct {
		Kind       string `json:"kind"`
		Total      int    `json:"total"`
		Created    int    `json:"created"`
		PendingFix int    `json:"pending_fix"`
	}
	if err := json.Unmarshal(st.Stats, &stats); err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Kind != "atk" || stats.Total != 39 || stats.Created != 32 || stats.PendingFix != 7 {
		t.Fatalf("stats = %+v", stats)
	}

	confirm, cerr := CaseImportConfirm(f.ctx, f.svcCtx, batch.ID)
	if cerr != nil {
		t.Fatalf("confirm: %v", cerr)
	}
	if confirm.Status != "DONE" || confirm.Created != 32 || confirm.PendingFix != 7 || confirm.Conflicts != 0 {
		t.Fatalf("confirm = %+v", confirm)
	}

	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("graph: %v", cerr)
	}
	if len(graph.Groups) != 6 || len(graph.Cases) != 39 {
		t.Fatalf("groups = %d cases = %d", len(graph.Groups), len(graph.Cases))
	}
	groupID := map[string]string{}
	parentOf := map[string]string{}
	for _, g := range graph.Groups {
		groupID[g.Name] = g.ID
		parentOf[g.Name] = g.ParentID
	}
	if parentOf["质量与可靠性专项"] != "" || parentOf["性能"] != groupID["质量与可靠性专项"] {
		t.Fatalf("分组层级不对: %+v", graph.Groups)
	}
	var first *types.CaseGraphCase
	for i := range graph.Cases {
		if graph.Cases[i].ExternalID == "TC-001" {
			first = &graph.Cases[i]
		}
	}
	if first == nil {
		t.Fatal("缺少用例 TC-001")
	}
	if first.ExternalSource != "atk" || first.GroupID != groupID["资金划转"] || first.Lifecycle != "ACTIVE" ||
		first.Data.Level != "P0" || first.Data.TestType != "功能测试" || first.Data.Precondition != "用户已登录；现货账户有 USDT 余额" {
		t.Fatalf("TC-001 = %+v", first)
	}
	if steps := first.Data.Steps; len(steps) != 2 || steps[0].Step != "打开资产总览页" ||
		steps[1].Expected != "1. 页面：进入划转页\n2. 转出账户：默认为现货账户\n3. 币种：默认为 USDT" {
		t.Fatalf("TC-001 steps = %+v", first.Data.Steps)
	}
}
