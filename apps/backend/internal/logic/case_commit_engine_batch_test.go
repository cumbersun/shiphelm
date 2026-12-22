package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

// 外部编号唯一冲突（uq_cases_external）：CREATE 集中落盘后仍逐条定位、整体回滚（FR09.6），
// 与其他冲突类别一次收齐；重复编号排在前面时后续用例也不得触发"事务已中止"类的 500。
func TestCaseCommitExternalIDConflictBatch(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	var set repo.CaseSetRow
	if err := db.Where("id = ?", setID).First(&set).Error; err != nil {
		t.Fatalf("set: %v", err)
	}
	eng := &CaseCommitEngine{DB: db}
	ctx := context.Background()
	in := func(ops ...CaseWriteOp) CommitInput {
		return CommitInput{SetID: setID, Source: "IMPORT", BusinessID: set.BusinessID, Ops: ops}
	}
	create := func(title, extID string) CaseWriteOp {
		return CaseWriteOp{Op: CaseOpCreate, Data: sampleData(title), ExternalSource: "case_design", ExternalID: extID}
	}
	if _, err := eng.Commit(ctx, in(create("已有", "TC_DUP_001"))); err != nil {
		t.Fatalf("first: %v", err)
	}
	countCases := func() int64 {
		var n int64
		db.Raw(`select count(*) from cases where set_id = ? and deleted_at is null`, setID).Scan(&n)
		return n
	}

	// 重复编号在前、新编号在后：定位到重复那条，新编号也不落库，display_no 回滚。
	_, err := eng.Commit(ctx, in(create("重复编号", "TC_DUP_001"), create("新编号", "TC_NEW_001")))
	var cerr *ErrCommitConflicts
	if !errors.As(err, &cerr) {
		t.Fatalf("want ErrCommitConflicts, got %v", err)
	}
	if len(cerr.Conflicts) != 1 || cerr.Conflicts[0].Kind != ConflictExternalID || cerr.Conflicts[0].CaseID == "" {
		t.Fatalf("conflicts = %+v", cerr.Conflicts)
	}
	if n := countCases(); n != 1 {
		t.Fatalf("cases after rejected commit = %d, want 1", n)
	}
	var after repo.CaseSetRow
	db.Where("id = ?", setID).First(&after)
	if after.NextDisplayNo != 2 {
		t.Fatalf("next_display_no = %d, want 2 (rolled back)", after.NextDisplayNo)
	}

	// 与未知标签冲突同轮收齐：REJECT 策略下未知标签 + 重复编号 → 两类冲突一次返回。
	tagged := sampleData("未知标签")
	tagged.Tags = []string{"不存在的标签"}
	mixed := in(CaseWriteOp{Op: CaseOpCreate, Data: tagged}, create("重复编号", "TC_DUP_001"))
	mixed.UnknownTagPolicy = "REJECT"
	_, err = eng.Commit(ctx, mixed)
	if !errors.As(err, &cerr) {
		t.Fatalf("want ErrCommitConflicts, got %v", err)
	}
	kinds := map[string]bool{}
	for _, c := range cerr.Conflicts {
		kinds[c.Kind] = true
	}
	if !kinds[ConflictTagUnknown] || !kinds[ConflictExternalID] {
		t.Fatalf("conflict kinds = %v, want TAG_UNKNOWN + EXTERNAL_ID", kinds)
	}
	if n := countCases(); n != 1 {
		t.Fatalf("cases after mixed commit = %d, want 1", n)
	}
}
