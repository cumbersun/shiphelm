package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// v3 报告修复的回归（门控同其它集成测试：CASE_POSTGRES_TEST_DSN）。

func storedSteps(t *testing.T, db *gorm.DB, caseID string) []casemerge.Step {
	t.Helper()
	row, err := repo.NewCaseRepository(db).Get(context.Background(), caseID)
	if err != nil {
		t.Fatalf("read case: %v", err)
	}
	var steps []casemerge.Step
	if err := json.Unmarshal(row.Steps, &steps); err != nil {
		t.Fatalf("unmarshal steps: %v", err)
	}
	return steps
}

// 步骤缺 sid 时提交引擎补稳定 sid（回读可见），使再编辑能按步骤三方合并。
func TestCaseStepSIDAssignedOnCreate(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}

	data := casemerge.CaseData{
		Title: "无sid用例", Precondition: "已登录",
		Steps:        []casemerge.Step{{Step: "第一步", Expected: "ok1"}, {Step: "第二步", Expected: "ok2"}},
		Level:        "P1", TestObject: "UI", TestType: "正常流程",
		CustomFields: map[string]string{},
	}
	res, err := eng.Commit(context.Background(), CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: data}}})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	steps := storedSteps(t, db, res.Created[0])
	if len(steps) != 2 {
		t.Fatalf("steps = %d", len(steps))
	}
	if steps[0].SID == "" || steps[1].SID == "" || steps[0].SID == steps[1].SID {
		t.Fatalf("sids must be non-empty and distinct: %q %q", steps[0].SID, steps[1].SID)
	}
}

// 两侧改同一步骤（同 sid、不同内容）判冲突，而非静默自动合并。
func TestCaseSameStepDoubleEditConflicts(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}
	ctx := context.Background()

	// 模拟旧客户端：创建时步骤无 sid；引擎补 sid。
	base := casemerge.CaseData{
		Title: "双改用例", Precondition: "p",
		Steps:        []casemerge.Step{{Step: "A", Expected: "ea"}, {Step: "B", Expected: "eb"}},
		Level:        "P1", TestObject: "UI", TestType: "正常流程", CustomFields: map[string]string{},
	}
	res, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: base}}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	caseID := res.Created[0]
	stored := storedSteps(t, db, caseID) // 带引擎分配的 sid

	// theirs：基于 v1 改 step[0] → v2。
	theirs := base
	theirs.Steps = []casemerge.Step{{SID: stored[0].SID, Step: "A-theirs", Expected: "ea"}, stored[1]}
	if _, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: 1, Data: theirs}}}); err != nil {
		t.Fatalf("theirs: %v", err)
	}

	// mine：仍基于 v1 改同一 step[0] 为不同内容 → 必须冲突。
	mine := base
	mine.Steps = []casemerge.Step{{SID: stored[0].SID, Step: "A-mine", Expected: "ea"}, stored[1]}
	_, err = eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: 1, Data: mine}}})
	var cErr *ErrCommitConflicts
	if err == nil || !asCommitConflicts(err, &cErr) || len(cErr.Conflicts) != 1 {
		t.Fatalf("expected a merge conflict, got %v", err)
	}
	if cErr.Conflicts[0].Kind != ConflictMerge {
		t.Fatalf("expected MERGE conflict, got %s", cErr.Conflicts[0].Kind)
	}
}

// 等级非法（P9）在提交前被拒：400 CASE_INVALID_PARAM 且列出合法值。
func TestCaseDraftCommitRejectsInvalidLevel(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "等级校验集合")

	op := sampleDraftOp("等级非法用例")
	op.Data.Level = "P9"
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"tmp-1": op}}}, 0); cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	_, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr == nil || cerr.Code != "CASE_INVALID_PARAM" || cerr.Status != 400 {
		t.Fatalf("want 400 CASE_INVALID_PARAM, got %v", cerr)
	}
}

// 缺标题但内容完整（本应 ACTIVE）→ 422 CASE_FIELD_VALIDATION。
func TestCaseDraftCommitRejectsMissingTitleWhenActiveShape(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "缺标题集合")

	op := sampleDraftOp("")
	op.Data.Title = ""
	op.Data.Steps = []casemerge.Step{{SID: "s1", Step: "打开", Expected: "完成"}} // 含预期 → 除标题外满足 ACTIVE
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"tmp-1": op}}}, 0); cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	_, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr == nil || cerr.Code != "CASE_FIELD_VALIDATION" || cerr.Status != 422 {
		t.Fatalf("want 422 CASE_FIELD_VALIDATION, got %v", cerr)
	}
}

// 缺标题且内容不完整（草稿形态）→ 放宽允许提交。
func TestCaseDraftCommitAllowsMissingTitleWhenDraftShape(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "缺标题草稿集合")

	op := types.CaseDraftOp{Op: CaseOpCreate, Data: casemerge.CaseData{
		Title: "", Precondition: "仅前置", CustomFields: map[string]string{}}} // 无 steps → DRAFT
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"tmp-1": op}}}, 0); cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	resp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("draft-shape missing title should be allowed, got %v", cerr)
	}
	if len(resp.Created) != 1 {
		t.Fatalf("created = %v", resp.Created)
	}
}

// 合并冲突以 409 CASE_DRAFT_CONFLICT 返回，data.conflicts 非空，整体不落库。
func TestCaseDraftCommitConflictEnvelope(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "冲突信封集合")

	// 建用例（两步，显式 sid）。
	mk := func(s0 string) types.CaseDraftOp {
		return types.CaseDraftOp{Op: CaseOpCreate, Data: casemerge.CaseData{
			Title: "信封用例", Precondition: "p",
			Steps:        []casemerge.Step{{SID: "s1", Step: s0, Expected: "e1"}, {SID: "s2", Step: "B", Expected: "e2"}},
			Level:        "P1", TestObject: "UI", TestType: "正常流程", CustomFields: map[string]string{}}}
	}
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"tmp-1": mk("A")}}}, 0); cerr != nil {
		t.Fatalf("put create: %v", cerr)
	}
	created, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit create: %v", cerr)
	}
	caseID := created.NewIDs["tmp-1"]

	// theirs：改 step[0] → v2。
	upd := func(s0 string) types.CaseDraftOp {
		return types.CaseDraftOp{Op: CaseOpUpdate, BaseVersion: 1, Data: casemerge.CaseData{
			Title: "信封用例", Precondition: "p",
			Steps:        []casemerge.Step{{SID: "s1", Step: s0, Expected: "e1"}, {SID: "s2", Step: "B", Expected: "e2"}},
			Level:        "P1", TestObject: "UI", TestType: "正常流程", CustomFields: map[string]string{}}}
	}
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{caseID: upd("A-theirs")}}}, created.DraftRev); cerr != nil {
		t.Fatalf("put theirs: %v", cerr)
	}
	theirs, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit theirs: %v", cerr)
	}

	// mine：仍基于 v1 改同一 step[0] 为不同内容 → 409 CASE_DRAFT_CONFLICT。
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{caseID: upd("A-mine")}}}, theirs.DraftRev); cerr != nil {
		t.Fatalf("put mine: %v", cerr)
	}
	_, cerr = CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr == nil || cerr.Code != "CASE_DRAFT_CONFLICT" || cerr.Status != 409 {
		t.Fatalf("want 409 CASE_DRAFT_CONFLICT, got %v", cerr)
	}
	if conflicts, ok := cerr.Extra["conflicts"].([]types.CaseCommitConflictItem); !ok || len(conflicts) == 0 {
		t.Fatalf("envelope must carry data.conflicts, got %#v", cerr.Extra["conflicts"])
	}
}

// 回滚到当前版本被拒（409 CASE_STATE_INVALID）且不多生成版本；不存在的版本 404。
func TestCaseRollbackToCurrentRejected(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "回滚集合")

	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"tmp-1": sampleDraftOp("回滚用例")}}}, 0); cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	created, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	caseID := created.NewIDs["tmp-1"]

	// 改一次 → v2。
	upd := sampleDraftOp("回滚用例")
	upd.Op = CaseOpUpdate
	upd.BaseVersion = 1
	upd.Data.Precondition = "改过的前置"
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{caseID: upd}}}, created.DraftRev); cerr != nil {
		t.Fatalf("put upd: %v", cerr)
	}
	if _, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil {
		t.Fatalf("commit upd: %v", cerr)
	}

	countVersions := func() int64 {
		var n int64
		db.Raw(`select count(*) from case_versions where case_id = ?`, caseID).Scan(&n)
		return n
	}
	before := countVersions()

	// 回滚到当前版本 2 → 拒绝。
	if _, cerr := CaseRollback(f.ctx, f.svcCtx, &types.CaseRollbackReq{ID: caseID, ToVersion: 2}); cerr == nil || cerr.Code != "CASE_STATE_INVALID" {
		t.Fatalf("want CASE_STATE_INVALID for current version, got %v", cerr)
	}
	if after := countVersions(); after != before {
		t.Fatalf("rollback-to-current must not add a version: %d -> %d", before, after)
	}
	// 不存在版本 → 404。
	if _, cerr := CaseRollback(f.ctx, f.svcCtx, &types.CaseRollbackReq{ID: caseID, ToVersion: 99}); cerr == nil || cerr.Code != "CASE_VERSION_NOT_FOUND" {
		t.Fatalf("want CASE_VERSION_NOT_FOUND, got %v", cerr)
	}
	// 回滚到旧版本 1 → 成功并新增版本。
	if _, cerr := CaseRollback(f.ctx, f.svcCtx, &types.CaseRollbackReq{ID: caseID, ToVersion: 1}); cerr != nil {
		t.Fatalf("rollback to older version should succeed: %v", cerr)
	}
	if after := countVersions(); after != before+1 {
		t.Fatalf("valid rollback must add one version: %d -> %d", before, after)
	}
}

// 有进行中评审时不可归档（409 CASE_STATE_INVALID，current_state=IN_REVIEW）。
func TestCaseSetArchiveBlockedByOpenReview(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "归档评审互斥集合")

	if err := db.Exec(`insert into case_reviews(set_id, owner_id, status, created_by) values (?, ?, 'OPEN', ?)`,
		set.ID, f.uid, f.uid).Error; err != nil {
		t.Fatalf("insert review: %v", err)
	}
	cerr := CaseSetArchive(f.ctx, f.svcCtx, set.ID, true)
	if cerr == nil || cerr.Code != "CASE_STATE_INVALID" || cerr.CurrentState != "IN_REVIEW" {
		t.Fatalf("want 409 CASE_STATE_INVALID IN_REVIEW, got %v", cerr)
	}
}

// 拒绝待审标签 = 保留并置 DISABLED（不删除）。
func TestCaseTagRejectDisablesNotDelete(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)

	tagID := uuid.NewString()
	if err := db.Exec(`insert into case_tags(id, business_id, name, status, version) values (?, ?, '待审标签', 'PENDING', 1)`,
		tagID, f.biz).Error; err != nil {
		t.Fatalf("insert tag: %v", err)
	}
	if cerr := CaseTagApprove(f.ctx, f.svcCtx, &types.CaseTagApproveReq{ID: tagID, Action: "REJECT"}); cerr != nil {
		t.Fatalf("reject: %v", cerr)
	}
	var row repo.CaseTagRow
	if err := db.Where("id = ?", tagID).First(&row).Error; err != nil {
		t.Fatalf("tag must still exist: %v", err)
	}
	if row.Status != "DISABLED" || row.DeletedAt != nil {
		t.Fatalf("rejected tag must be DISABLED and not deleted: status=%s deleted=%v", row.Status, row.DeletedAt)
	}
}

// 停用标签返回实体（新 status/version），不再是空 data。
func TestCaseTagDisableReturnsEntity(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)

	tagID := uuid.NewString()
	if err := db.Exec(`insert into case_tags(id, business_id, name, status, version) values (?, ?, '启用标签', 'ACTIVE', 1)`,
		tagID, f.biz).Error; err != nil {
		t.Fatalf("insert tag: %v", err)
	}
	item, cerr := CaseTagDisable(f.ctx, f.svcCtx, tagID)
	if cerr != nil {
		t.Fatalf("disable: %v", cerr)
	}
	if item == nil || item.Status != "DISABLED" || item.Version != 2 {
		t.Fatalf("disable must return entity with DISABLED+bumped version, got %#v", item)
	}
}

// 带空分组提交整份草稿：草稿清空（rev=0）且空分组落库。
func TestCaseDraftCommitEmptyGroupClearsDraft(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "空分组集合")

	g1, g2 := "tmp-g1", "tmp-g2-empty"
	op := sampleDraftOp("组内用例")
	op.GroupID = &g1
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{
			Ops:       map[string]types.CaseDraftOp{"tmp-case-1": op},
			NewGroups: []types.CaseDraftNewGroup{{TempID: g1, Name: "有用例组"}, {TempID: g2, Name: "空组"}},
		}}, 0); cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	resp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	if resp.DraftRev != 0 {
		t.Fatalf("draft with empty group must clear (rev=0), got %d", resp.DraftRev)
	}
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("graph: %v", cerr)
	}
	if len(graph.Groups) != 2 {
		t.Fatalf("empty group must persist: want 2 groups, got %d", len(graph.Groups))
	}
}
