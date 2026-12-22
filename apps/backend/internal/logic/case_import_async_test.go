package logic

import (
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// newPreviewImportBatch 建两条用例的 MARKDOWN 批次并等待解析收敛到 PREVIEW，返回批次 id 与状态等待器。
func newPreviewImportBatch(t *testing.T, f *caseAPIFixture, setID string) (string, func(want ...string) *types.CaseImportStatusResp) {
	t.Helper()
	md := "# 导入测试 - 测试用例\n\n## M01 模块甲\n\n#### TC_M01_001: [正常] 导入用例一\n**用例编号**: TC_M01_001\n**优先级**: P1\n**前置条件**: 已登录\n**测试步骤**:\n1. 打开页面\n2. 点击按钮\n\n**预期结果**:\n1. 页面加载完成\n2. 弹窗出现\n\n---\n\n#### TC_M01_002: [边界] 导入用例二\n**用例编号**: TC_M01_002\n**优先级**: P2\n**测试步骤**:\n1. 输入超长文本\n\n**预期结果**:\n1. 截断并提示\n\n---\n"
	batch, cerr := CaseImportCreate(f.ctx, f.svcCtx, &types.CaseImportCreateReq{Source: "MARKDOWN", Content: md, SetID: setID})
	if cerr != nil {
		t.Fatalf("create batch: %v", cerr)
	}
	waitStatus := func(want ...string) *types.CaseImportStatusResp {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st, cerr := CaseImportGet(f.ctx, f.svcCtx, batch.ID)
			if cerr != nil {
				t.Fatalf("get batch: %v", cerr)
			}
			for _, w := range want {
				if st.Status == w {
					return st
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("batch did not reach %v in time", want)
		return nil
	}
	if st := waitStatus("PREVIEW", "FAILED"); st.Status != "PREVIEW" {
		t.Fatalf("parse status = %s", st.Status)
	}
	return batch.ID, waitStatus
}

func setConfirmWait(t *testing.T, d time.Duration) {
	t.Helper()
	prev := caseImportConfirmWait
	caseImportConfirmWait = d
	t.Cleanup(func() { caseImportConfirmWait = prev })
}

// 回归：确认导入在后台提交。关闭短等待时 HTTP 入口立即返回 IMPORTING，提交在后台完成，
// 批次最终收敛到 DONE 且 IMPORTING 互斥释放；不再被 30s 请求超时打断（本地 99 条实测 62s）。
func TestCaseImportConfirmStartRunsInBackground(t *testing.T) {
	setConfirmWait(t, 0)
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "后台导入集合")
	batchID, waitStatus := newPreviewImportBatch(t, f, set.ID)

	resp, cerr := CaseImportConfirmStart(f.ctx, f.svcCtx, batchID)
	if cerr != nil {
		t.Fatalf("confirm start: %v", cerr)
	}
	if resp.Status != "IMPORTING" {
		t.Fatalf("confirm start status = %s, want IMPORTING", resp.Status)
	}

	final := waitStatus("DONE", "AWAITING_RESOLUTION", "FAILED")
	if final.Status != "DONE" {
		t.Fatalf("final status = %s stats=%s", final.Status, string(final.Stats))
	}
	var stats struct {
		Created int `json:"created"`
	}
	if err := json.Unmarshal(final.Stats, &stats); err != nil || stats.Created != 2 {
		t.Fatalf("stats = %s (err %v), want created=2", string(final.Stats), err)
	}
	rows, _ := f.svcCtx.CaseRepo.ListBySet(f.ctx, set.ID)
	if len(rows) != 2 {
		t.Fatalf("cases after background confirm = %d, want 2", len(rows))
	}
	setAfter, _ := f.svcCtx.CaseSetRepo.Get(f.ctx, set.ID)
	if setAfter.BlockingOp != nil {
		t.Fatalf("IMPORTING 未释放: %v", *setAfter.BlockingOp)
	}
	// 已完成的批次不能再次确认。
	if _, cerr := CaseImportConfirmStart(f.ctx, f.svcCtx, batchID); cerr == nil {
		t.Fatal("second confirm start should be rejected")
	}
}

// 快路径：短等待内完成的导入由 HTTP 入口直接返回最终结果，前端不必等下一次轮询
// （同机房 99 条约 100ms）；超过等待时长才回落到 IMPORTING + 轮询。
func TestCaseImportConfirmStartReturnsResultWithinWait(t *testing.T) {
	setConfirmWait(t, 10*time.Second)
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "短等待导入集合")
	batchID, _ := newPreviewImportBatch(t, f, set.ID)

	resp, cerr := CaseImportConfirmStart(f.ctx, f.svcCtx, batchID)
	if cerr != nil {
		t.Fatalf("confirm start: %v", cerr)
	}
	if resp.Status != "DONE" || resp.Created != 2 {
		t.Fatalf("confirm start = %+v, want DONE created=2", resp)
	}
	st, cerr := CaseImportGet(f.ctx, f.svcCtx, batchID)
	if cerr != nil || st.Status != "DONE" {
		t.Fatalf("batch status = %+v %v", st, cerr)
	}
	setAfter, _ := f.svcCtx.CaseSetRepo.Get(f.ctx, set.ID)
	if setAfter.BlockingOp != nil {
		t.Fatalf("IMPORTING 未释放: %v", *setAfter.BlockingOp)
	}
}
