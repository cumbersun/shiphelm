package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 评审物化列重算（caseRecomputeEffective）改为集合式单语句（导入性能），本测试固定判定与 touched 过滤语义，
// 重构前后均须通过：OPEN 范围内无未解决 NEED_FIX → IN_REVIEW；范围内有 → NEED_FIX；
// 范围外且锚点等于当前哈希 → APPROVED；其余 → UNSUBMITTED；集合级 OPEN 且存在 NEED_FIX → NEED_FIX。
func TestCaseRecomputeEffectiveStates(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "重算集合")
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{
			"c1": sampleDraftOp("范围内无标记"), "c2": sampleDraftOp("范围内待修复"),
			"c3": sampleDraftOp("范围外已通过"), "c4": sampleDraftOp("范围外未提交"),
		}}}, 0); cerr != nil {
		t.Fatalf("draft: %v", cerr)
	}
	commitResp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	c1, c2, c3, c4 := commitResp.NewIDs["c1"], commitResp.NewIDs["c2"], commitResp.NewIDs["c3"], commitResp.NewIDs["c4"]

	// 第一轮：仅 c3 裁决通过并关闭 → 锚点落位。
	r1, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID, CaseIDs: []string{c3}})
	if cerr != nil {
		t.Fatalf("review1: %v", cerr)
	}
	if _, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: r1.ID,
		Decisions: map[string]string{c3: "PASS"}}); cerr != nil {
		t.Fatalf("close1: %v", cerr)
	}
	// 第二轮 OPEN：范围 c1、c2，c2 标 NEED_FIX。
	r2, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID, CaseIDs: []string{c1, c2}})
	if cerr != nil {
		t.Fatalf("review2: %v", cerr)
	}
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: r2.ID, CaseID: c2, Mark: "NEED_FIX"}); cerr != nil {
		t.Fatalf("mark: %v", cerr)
	}

	states := func() map[string][2]string {
		var rows []struct {
			ID        string `gorm:"column:id"`
			Effective string `gorm:"column:effective_review_state"`
			Review    string `gorm:"column:review_state"`
		}
		if err := db.Raw(`select id, effective_review_state, review_state from cases where set_id = ?`, set.ID).
			Scan(&rows).Error; err != nil {
			t.Fatalf("states: %v", err)
		}
		out := map[string][2]string{}
		for _, r := range rows {
			out[r.ID] = [2]string{r.Effective, r.Review}
		}
		return out
	}
	// 人为污染物化列，验证重算会纠正。
	if err := db.Exec(`update cases set effective_review_state = 'APPROVED', review_state = 'APPROVED' where set_id = ?`, set.ID).Error; err != nil {
		t.Fatalf("pollute: %v", err)
	}
	// touched 过滤：只重算 c2，其余保持污染值。
	if err := db.Transaction(func(tx *gorm.DB) error { return caseRecomputeEffective(tx, set.ID, []string{c2}) }); err != nil {
		t.Fatalf("recompute touched: %v", err)
	}
	s := states()
	if s[c2] != [2]string{"NEED_FIX", "NEED_FIX"} || s[c1] != [2]string{"APPROVED", "APPROVED"} {
		t.Fatalf("touched recompute: c2=%v c1=%v", s[c2], s[c1])
	}
	// 全量重算：四种判定各归其位，review_state 同步写入。
	if err := db.Transaction(func(tx *gorm.DB) error { return caseRecomputeEffective(tx, set.ID, nil) }); err != nil {
		t.Fatalf("recompute all: %v", err)
	}
	s = states()
	want := map[string]string{c1: "IN_REVIEW", c2: "NEED_FIX", c3: "APPROVED", c4: "UNSUBMITTED"}
	for id, w := range want {
		if s[id] != [2]string{w, w} {
			t.Fatalf("case %s = %v, want %s", id, s[id], w)
		}
	}
	setRow, err := f.svcCtx.CaseSetRepo.Get(f.ctx, set.ID)
	if err != nil || setRow.EffectiveReviewStatus != "NEED_FIX" {
		t.Fatalf("set effective = %+v %v", setRow, err)
	}
}
