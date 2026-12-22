package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/caseimport"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// API 层（logic）集成测试：草稿三级保存闭环、MCP save 幂等、提案裁决。
// 门控同引擎测试：CASE_POSTGRES_TEST_DSN。

type caseAPIFixture struct {
	svcCtx *svc.ServiceContext
	ctx    context.Context
	uid    string
	space  string
	biz    string
	module string
}

func newCaseAPIFixture(t *testing.T, db *gorm.DB) *caseAPIFixture {
	t.Helper()
	uid, space, biz := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`insert into users(id, username) values (?, 'case-tester')
			on conflict do nothing`, []any{uid}},
		{`insert into spaces(id, name) values (?, 'ts')`, []any{space}},
		{`insert into business(id, name) values (?, 'tb')`, []any{biz}},
		{`insert into space_business(space_id, business_id) values (?, ?) on conflict do nothing`, []any{space, biz}},
	} {
		if err := db.Exec(stmt.sql, stmt.args...).Error; err != nil {
			t.Fatalf("fixture %q: %v", stmt.sql[:30], err)
		}
	}
	// 灰度开关已下线：空配置即可，可见性仅由 ctx 注入的授权业务线收敛。
	cfg := config.Config{}
	svcCtx := &svc.ServiceContext{Config: cfg, DefaultDB: db}
	svcCtx.CaseModuleRepo = repo.NewCaseModuleRepository(db)
	svcCtx.CaseSetRepo = repo.NewCaseSetRepository(db)
	svcCtx.CaseRepo = repo.NewCaseRepository(db)
	svcCtx.SpaceRepo = repo.NewSpaceRepository(db)

	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, uid)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{biz},
	})
	mod, err := svcCtx.CaseModuleRepo.EnsureSystemDefault(ctx, space, biz, "REQUIREMENT", uid)
	if err != nil {
		t.Fatalf("module: %v", err)
	}
	return &caseAPIFixture{svcCtx: svcCtx, ctx: ctx, uid: uid, space: space, biz: biz, module: mod.ID}
}

func (f *caseAPIFixture) createSet(t *testing.T, name string) *types.CaseSetItem {
	t.Helper()
	set, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{
		SpaceID: f.space, BusinessID: f.biz, Name: name, RequirementID: uuid.NewString(),
	})
	if cerr != nil {
		t.Fatalf("create set: %v", cerr)
	}
	return set
}

func sampleDraftOp(title string) types.CaseDraftOp {
	return types.CaseDraftOp{Op: CaseOpCreate, Data: casemerge.CaseData{
		Title: title, Precondition: "已登录",
		Steps: []casemerge.Step{{SID: "s1", Step: "打开页面", Expected: "加载完成"}},
		Level: "P1", TestObject: "UI", TestType: "正常流程",
		CustomFields: map[string]string{},
	}}
}

// 三级保存闭环：PUT 草稿（If-Match）→ commit（闭包）→ publish。
func TestCaseDraftLifecycleAPI(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "闭环集合")

	parent := "tmp-group-1"
	putResp, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{
		ID: set.ID,
		Patch: types.CaseDraftPatch{
			Ops: map[string]types.CaseDraftOp{
				"tmp-case-1": func() types.CaseDraftOp {
					op := sampleDraftOp("组内用例")
					op.GroupID = &parent
					return op
				}(),
				"tmp-case-2": sampleDraftOp("根用例"),
			},
			NewGroups: []types.CaseDraftNewGroup{{TempID: parent, Name: "登录"}},
		},
	}, 0)
	if cerr != nil {
		t.Fatalf("draft put: %v", cerr)
	}
	if putResp.DraftRev != 1 {
		t.Fatalf("draft rev = %d", putResp.DraftRev)
	}
	// If-Match 失配 → CASE_CONFLICT_DRAFT_REV。
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{}}}, 99); cerr == nil || cerr.Code != "CASE_CONFLICT_DRAFT_REV" {
		t.Fatalf("want draft rev conflict, got %v", cerr)
	}

	commitResp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	if len(commitResp.Created) != 2 || commitResp.CommitSeq == 0 {
		t.Fatalf("commit result: %+v", commitResp)
	}
	if commitResp.DraftRev != 0 {
		t.Fatalf("draft should be cleared, rev=%d", commitResp.DraftRev)
	}
	if _, ok := commitResp.NewIDs["tmp-case-1"]; !ok {
		t.Fatalf("temp key remap missing: %v", commitResp.NewIDs)
	}

	pubResp, cerr := CaseSetPublish(f.ctx, f.svcCtx, &types.CasePublishReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("publish: %v", cerr)
	}
	if pubResp.Version != 1 {
		t.Fatalf("published version = %d", pubResp.Version)
	}
	// 已发布视图回读。
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: set.ID, Version: 1})
	if cerr != nil {
		t.Fatalf("published graph: %v", cerr)
	}
	if len(graph.Cases) != 2 || len(graph.Groups) != 1 {
		t.Fatalf("published graph: %d cases %d groups", len(graph.Cases), len(graph.Groups))
	}
}

// MCP save：新建直写 + 内联摘要 + 幂等重放。
func TestCaseAgentSaveAPI(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)

	req := &types.AgentCaseSaveReq{
		RequestID: "atk-" + uuid.NewString()[:8], BusinessID: f.biz,
		RequirementID: uuid.NewString(), SetName: "MCP 写入集合",
		Cases: []types.AgentCaseInput{
			{ExternalID: "tc-1", GroupPath: []string{"闪兑", "下单"}, Title: "市价单下单",
				Steps: []types.AgentCaseStep{{Step: "提交市价单", Expected: "成交"}},
				Level: "P0", TestObject: "UI", TestType: "正常流程"},
			{ExternalID: "tc-2", Title: "缺步骤的待补全用例"},
		},
	}
	resp, cerr := CaseAgentSave(f.ctx, f.svcCtx, req)
	if cerr != nil {
		t.Fatalf("save: %v", cerr)
	}
	if resp.Status != "DONE" || resp.Set == nil || resp.Summary == nil {
		t.Fatalf("save resp: %+v", resp)
	}
	if resp.Summary.CaseCount != 2 || len(resp.Summary.Incomplete) != 1 {
		t.Fatalf("summary: %+v", resp.Summary)
	}
	if resp.Summary.DisplayNo["tc-1"] == 0 {
		t.Fatalf("display_no missing: %v", resp.Summary.DisplayNo)
	}
	// 幂等：同 request_id 返回原结果，不重复建集合。
	resp2, cerr := CaseAgentSave(f.ctx, f.svcCtx, req)
	if cerr != nil {
		t.Fatalf("replay: %v", cerr)
	}
	if resp2.Set == nil || resp2.Set.ID != resp.Set.ID {
		t.Fatalf("idempotency broken: %+v vs %+v", resp.Set, resp2.Set)
	}
	var setCount int64
	db.Model(&repo.CaseSetRow{}).Where("business_id = ?", f.biz).Count(&setCount)
	if setCount != 1 {
		t.Fatalf("set count = %d", setCount)
	}
	// 创建者 working 读回（DRAFT 例外闭环，#96）。
	graph, cerr := CaseAgentGet(f.ctx, f.svcCtx, &types.AgentCaseGetReq{ID: resp.Set.ID, View: "working"})
	if cerr != nil {
		t.Fatalf("working read: %v", cerr)
	}
	if len(graph.Cases) != 2 {
		t.Fatalf("working cases = %d", len(graph.Cases))
	}
	// dry_run 不落库。
	dryReq := *req
	dryReq.RequestID, dryReq.DryRun, dryReq.SetName = "dry-"+uuid.NewString()[:8], true, "DRY 集合"
	dryResp, cerr := CaseAgentSave(f.ctx, f.svcCtx, &dryReq)
	if cerr != nil || dryResp.Status != "DRY_RUN_OK" {
		t.Fatalf("dry run: %+v %v", dryResp, cerr)
	}
	db.Model(&repo.CaseSetRow{}).Where("business_id = ?", f.biz).Count(&setCount)
	if setCount != 1 {
		t.Fatalf("dry run leaked a set: %d", setCount)
	}
}

// MCP save 更新路径 → 提案 → 接受（元素级合并）。
func TestCaseProposalFlowAPI(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)

	// 底座：直写一个集合。
	base := &types.AgentCaseSaveReq{
		RequestID: "base-" + uuid.NewString()[:8], BusinessID: f.biz,
		RequirementID: uuid.NewString(), SetName: "提案目标集合",
		Cases: []types.AgentCaseInput{{ExternalID: "tc-1", Title: "原始用例",
			Steps: []types.AgentCaseStep{{Step: "步骤A", Expected: "结果A"}},
			Level: "P1", TestObject: "UI", TestType: "正常流程"}},
	}
	baseResp, cerr := CaseAgentSave(f.ctx, f.svcCtx, base)
	if cerr != nil {
		t.Fatalf("base save: %v", cerr)
	}
	setID := baseResp.Set.ID

	// 更新：同 external_id → 提案。
	update := &types.AgentCaseSaveReq{
		RequestID: "upd-" + uuid.NewString()[:8], SetID: setID,
		Cases: []types.AgentCaseInput{{ExternalID: "tc-1", Title: "更新后的用例",
			Steps: []types.AgentCaseStep{{Step: "步骤A", Expected: "结果A"}, {Step: "步骤B", Expected: "结果B"}},
			Level: "P0", TestObject: "UI", TestType: "正常流程"}},
	}
	updResp, cerr := CaseAgentSave(f.ctx, f.svcCtx, update)
	if cerr != nil {
		t.Fatalf("update save: %v", cerr)
	}
	if updResp.Status != "PROPOSAL_PENDING" || updResp.ProposalID == "" {
		t.Fatalf("update resp: %+v", updResp)
	}
	// 写请求状态联动。
	wr, cerr := CaseAgentWriteRequestGet(f.ctx, f.svcCtx, update.RequestID)
	if cerr != nil || wr.Status != "PROPOSAL_PENDING" {
		t.Fatalf("write request: %+v %v", wr, cerr)
	}

	detail, cerr := CaseProposalDetail(f.ctx, f.svcCtx, updResp.ProposalID)
	if cerr != nil || len(detail.Items) != 1 || detail.Items[0].Op != CaseOpUpdate {
		t.Fatalf("proposal detail: %+v %v", detail, cerr)
	}
	accept, cerr := CaseProposalAccept(f.ctx, f.svcCtx, &types.CaseProposalDecideReq{ID: updResp.ProposalID})
	if cerr != nil {
		t.Fatalf("accept: %v", cerr)
	}
	if accept.Status != "ACCEPTED" || accept.CommitSeq == 0 {
		t.Fatalf("accept resp: %+v", accept)
	}
	// 落库校验：标题更新、版本推进。
	caseID := detail.Items[0].CaseID
	row, err := f.svcCtx.CaseRepo.Get(f.ctx, caseID)
	if err != nil || row.Title != "更新后的用例" || row.Version != 2 {
		t.Fatalf("case after accept: %+v err=%v", row, err)
	}
	// MCP 请求联动 DONE。
	wr2, _ := CaseAgentWriteRequestGet(f.ctx, f.svcCtx, update.RequestID)
	if wr2.Status != "DONE" {
		t.Fatalf("write request after accept: %s", wr2.Status)
	}
}

// 评审闭环（§5.4）：发起锚定 → PASS → commit 失效复核 → 重新 PASS → close 落锚点 → effective APPROVED。
func TestCaseReviewFlowAPI(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "评审集合")

	// 两条用例入库。
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{
			"c1": sampleDraftOp("用例一"), "c2": sampleDraftOp("用例二"),
		}}}, 0)
	if cerr != nil {
		t.Fatalf("draft: %v", cerr)
	}
	commitResp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	case1, case2 := commitResp.NewIDs["c1"], commitResp.NewIDs["c2"]

	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("review create: %v", cerr)
	}
	if head.ScopeCount != 2 || head.Status != "OPEN" {
		t.Fatalf("head: %+v", head)
	}
	// OPEN 评审重复发起 → CASE_REVIEW_OPEN_EXISTS。
	if _, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID}); cerr == nil || cerr.Code != "CASE_REVIEW_OPEN_EXISTS" {
		t.Fatalf("want open exists, got %v", cerr)
	}
	// effective → IN_REVIEW。
	setAfter, _ := CaseSetGet(f.ctx, f.svcCtx, set.ID)
	if setAfter.EffectiveReviewStatus != "IN_REVIEW" {
		t.Fatalf("set effective = %s", setAfter.EffectiveReviewStatus)
	}

	// PASS 两条。
	for _, id := range []string{case1, case2} {
		if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: id, Mark: "PASS"}); cerr != nil {
			t.Fatalf("mark: %v", cerr)
		}
	}

	// commit 触及 case1 → 失效复核：PASS 失效。
	row1, _ := f.svcCtx.CaseRepo.Get(f.ctx, case1)
	data1, _ := rowToCaseData(row1)
	data1.Title = "用例一（修改后）"
	_, err := newCaseEngine(f.svcCtx).Commit(f.ctx, CommitInput{
		SetID: set.ID, Source: "MANUAL", Actor: &f.uid,
		Ops:        []CaseWriteOp{{Op: CaseOpUpdate, CaseID: case1, BaseVersion: row1.Version, Data: data1}},
		BusinessID: f.biz,
	})
	if err != nil {
		t.Fatalf("touch commit: %v", err)
	}
	var invalidated int64
	db.Table("case_review_marks").Where("review_id = ? and case_id = ? and invalidated = true", head.ID, case1).Count(&invalidated)
	if invalidated != 1 {
		t.Fatalf("invalidated marks = %d", invalidated)
	}

	// close：case1 无有效 PASS 且无裁决 → KEEP；case2 PASS 有效 → 通过落锚点。
	closeResp, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: head.ID})
	if cerr != nil {
		t.Fatalf("close: %v", cerr)
	}
	if len(closeResp.ApprovedCases) != 1 || closeResp.ApprovedCases[0] != case2 || len(closeResp.KeptCases) != 1 {
		t.Fatalf("close resp: %+v", closeResp)
	}
	row2, _ := f.svcCtx.CaseRepo.Get(f.ctx, case2)
	if row2.ApprovedContentHash == "" || row2.ApprovedContentHash != row2.ContentHash {
		t.Fatalf("anchor not set: %+v", row2)
	}
	if row2.EffectiveReviewState != "APPROVED" {
		t.Fatalf("case2 effective = %s", row2.EffectiveReviewState)
	}
	row1after, _ := f.svcCtx.CaseRepo.Get(f.ctx, case1)
	if row1after.EffectiveReviewState != "UNSUBMITTED" {
		t.Fatalf("case1 effective = %s", row1after.EffectiveReviewState)
	}
	// 裁决 PASS 的逐项路径：再开一轮，case1 无 PASS 但显式裁决通过。
	head2, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID, CaseIDs: []string{case1}})
	if cerr != nil {
		t.Fatalf("review2: %v", cerr)
	}
	closeResp2, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: head2.ID,
		Decisions: map[string]string{case1: "PASS"}})
	if cerr != nil || len(closeResp2.ApprovedCases) != 1 {
		t.Fatalf("close2: %+v %v", closeResp2, cerr)
	}
	// 全部 ACTIVE 已通过 → 集合 APPROVED。
	setFinal, _ := CaseSetGet(f.ctx, f.svcCtx, set.ID)
	if setFinal.EffectiveReviewStatus != "APPROVED" || setFinal.ApprovedEffectiveCount != 2 {
		t.Fatalf("set final: %+v", setFinal)
	}
}

// 导出往返（§12）：MD 导出（UI 方言）→ caseimport 解析 → 条数一致；哈希迁移 V1→V1 空跑锚点不变。
func TestCaseExportRoundTripAndHashMigrate(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)

	save := &types.AgentCaseSaveReq{
		RequestID: "exp-" + uuid.NewString()[:8], BusinessID: f.biz,
		RequirementID: uuid.NewString(), SetName: "导出集合",
		Cases: []types.AgentCaseInput{
			{ExternalID: "tc-1", GroupPath: []string{"闪兑"}, Title: "导出用例一",
				Precondition: "已登录",
				Steps:        []types.AgentCaseStep{{Step: "打开页面", Expected: "加载完成"}, {Step: "点击按钮", Expected: "弹窗出现"}},
				Level:        "P1", TestObject: "UI", TestType: "正常流程"},
			{ExternalID: "tc-2", GroupPath: []string{"闪兑"}, Title: "导出用例二",
				Steps: []types.AgentCaseStep{{Step: "输入金额", Expected: "显示预估"}},
				Level: "P2", TestObject: "UI", TestType: "边界"},
		},
	}
	resp, cerr := CaseAgentSave(f.ctx, f.svcCtx, save)
	if cerr != nil {
		t.Fatalf("save: %v", cerr)
	}
	setID := resp.Set.ID
	var setRow repo.CaseSetRow
	if err := db.Where("id = ?", setID).First(&setRow).Error; err != nil {
		t.Fatalf("set: %v", err)
	}
	md, err := caseExportRenderMD(f.ctx, f.svcCtx, &setRow, "WORKING", 0, true, true)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	kind, ok := caseimport.Detect([]byte(md), "")
	if !ok {
		t.Fatalf("export md not detectable:\n%s", md[:200])
	}
	parsed, err := caseimport.Parse(kind, []byte(md))
	if err != nil {
		t.Fatalf("parse back: %v", err)
	}
	total := 0
	var countCases func(groups []*caseimport.Group)
	countCases = func(groups []*caseimport.Group) {
		for _, g := range groups {
			total += len(g.Cases)
			countCases(g.Children)
		}
	}
	countCases(parsed.Groups)
	if total != 2 {
		t.Fatalf("round trip cases = %d, md:\n%s", total, md)
	}

	// 哈希迁移 V1→V1 空跑：哈希与锚点不变、迁移日志落备份、blocking 已释放。
	rowsBefore, _ := f.svcCtx.CaseRepo.ListBySet(f.ctx, setID)
	hashBefore := map[string]string{}
	for _, r := range rowsBefore {
		hashBefore[r.ID] = r.ContentHash
	}
	migrated, cerr := CaseHashMigrate(f.ctx, f.svcCtx, setID)
	if cerr != nil {
		t.Fatalf("migrate: %v", cerr)
	}
	if migrated != 2 {
		t.Fatalf("migrated = %d", migrated)
	}
	rowsAfter, _ := f.svcCtx.CaseRepo.ListBySet(f.ctx, setID)
	for _, r := range rowsAfter {
		if hashBefore[r.ID] != r.ContentHash {
			t.Fatalf("V1→V1 hash changed for %s", r.ID)
		}
	}
	var logCount int64
	db.Table("case_hash_migration_log").Where("hash_version = ?", 1).Count(&logCount)
	if logCount < 2 {
		t.Fatalf("migration log = %d", logCount)
	}
	setAfter, _ := f.svcCtx.CaseSetRepo.Get(f.ctx, setID)
	if setAfter.BlockingOp != nil {
		t.Fatalf("blocking not released: %v", *setAfter.BlockingOp)
	}
}

// 结构移动（§5.6 CASE_MOVE）：改分组与排序不产生内容版本，记 STRUCTURE 提交。
func TestCaseMoveStructure(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "移动集合")
	grp := "tmp-g"
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{
			Ops: map[string]types.CaseDraftOp{
				"a": sampleDraftOp("甲"), "b": sampleDraftOp("乙"),
				"c": func() types.CaseDraftOp { op := sampleDraftOp("组内"); op.GroupID = &grp; return op }(),
			},
			NewGroups: []types.CaseDraftNewGroup{{TempID: grp, Name: "分组甲"}},
		}}, 0)
	if cerr != nil {
		t.Fatalf("draft: %v", cerr)
	}
	commitResp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	caseA := commitResp.NewIDs["a"]
	groups, _ := f.svcCtx.CaseRepo.ListGroups(f.ctx, set.ID)
	groupID := groups[0].ID
	rowBefore, _ := f.svcCtx.CaseRepo.Get(f.ctx, caseA)
	verBefore := rowBefore.Version

	// 甲 移入分组甲、排在「组内」之后。
	caseC := commitResp.NewIDs["c"]
	if cerr := CaseMove(f.ctx, f.svcCtx, &types.CaseMoveReq{
		ID: caseA, GroupID: &groupID, AfterID: &caseC, BaseVersion: verBefore,
	}); cerr != nil {
		t.Fatalf("move: %v", cerr)
	}
	rowAfter, _ := f.svcCtx.CaseRepo.Get(f.ctx, caseA)
	if rowAfter.GroupID == nil || *rowAfter.GroupID != groupID {
		t.Fatalf("group not moved: %+v", rowAfter.GroupID)
	}
	if rowAfter.Version != verBefore {
		t.Fatalf("structure move must not bump content version: %d → %d", verBefore, rowAfter.Version)
	}
	rowC, _ := f.svcCtx.CaseRepo.Get(f.ctx, caseC)
	if !(rowAfter.SortKey > rowC.SortKey) {
		t.Fatalf("sort order wrong: %q vs %q", rowAfter.SortKey, rowC.SortKey)
	}
	var structCount int64
	db.Table("case_set_structure_log").Where("set_id = ? and ops::text like '%CASE_MOVE%'", set.ID).Count(&structCount)
	if structCount != 1 {
		t.Fatalf("structure log = %d", structCount)
	}
	// 乐观锁失配 → CASE_CONFLICT_VERSION。
	if cerr := CaseMove(f.ctx, f.svcCtx, &types.CaseMoveReq{ID: caseA, BaseVersion: 99}); cerr == nil || cerr.Code != "CASE_CONFLICT_VERSION" {
		t.Fatalf("want version conflict, got %v", cerr)
	}
}

// 导入闭环（§10-3）：建批次 → 解析 → 预览 → confirm（IMPORTING 互斥+分块）→ revert（仅本批 CREATED）。
func TestCaseImportFlowAPI(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "导入集合")

	md := "# 导入测试 - 测试用例\n\n## M01 模块甲\n\n#### TC_M01_001: [正常] 导入用例一\n**用例编号**: TC_M01_001\n**优先级**: P1\n**前置条件**: 已登录\n**测试步骤**:\n1. 打开页面\n2. 点击按钮\n\n**预期结果**:\n1. 页面加载完成\n2. 弹窗出现\n\n---\n\n#### TC_M01_002: [边界] 导入用例二\n**用例编号**: TC_M01_002\n**优先级**: P2\n**测试步骤**:\n1. 输入超长文本\n\n**预期结果**:\n1. 截断并提示\n\n---\n"
	batch, cerr := CaseImportCreate(f.ctx, f.svcCtx, &types.CaseImportCreateReq{
		Source: "MARKDOWN", Content: md, SetID: set.ID,
	})
	if cerr != nil {
		t.Fatalf("create batch: %v", cerr)
	}
	// 等待异步解析收敛（goroutine 简化任务；轮询至 PREVIEW）。
	deadline := time.Now().Add(10 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		st, cerr := CaseImportGet(f.ctx, f.svcCtx, batch.ID)
		if cerr != nil {
			t.Fatalf("get batch: %v", cerr)
		}
		status = st.Status
		if status == "PREVIEW" || status == "FAILED" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status != "PREVIEW" {
		t.Fatalf("batch status = %s", status)
	}
	preview, cerr := CaseImportPreview(f.ctx, f.svcCtx, batch.ID)
	if cerr != nil || len(preview.Items) != 2 {
		t.Fatalf("preview: %+v %v", preview, cerr)
	}
	confirm, cerr := CaseImportConfirm(f.ctx, f.svcCtx, batch.ID)
	if cerr != nil {
		t.Fatalf("confirm: %v", cerr)
	}
	if confirm.Created != 2 || confirm.Status != "DONE" {
		t.Fatalf("confirm: %+v", confirm)
	}
	setAfter, _ := f.svcCtx.CaseSetRepo.Get(f.ctx, set.ID)
	if setAfter.BlockingOp != nil {
		t.Fatalf("IMPORTING 未释放: %v", *setAfter.BlockingOp)
	}
	rows, _ := f.svcCtx.CaseRepo.ListBySet(f.ctx, set.ID)
	if len(rows) != 2 {
		t.Fatalf("cases = %d", len(rows))
	}

	// revert：全部为本批 CREATED（未人工修改）→ 软删 2 条。
	revert, cerr := CaseImportRevert(f.ctx, f.svcCtx, batch.ID)
	if cerr != nil {
		t.Fatalf("revert: %v", cerr)
	}
	if revert.Created != 2 || revert.Status != "CANCELLED" {
		t.Fatalf("revert: %+v", revert)
	}
	rowsAfter, _ := f.svcCtx.CaseRepo.ListBySet(f.ctx, set.ID)
	if len(rowsAfter) != 0 {
		t.Fatalf("cases after revert = %d", len(rowsAfter))
	}
}

// 无放量配置（灰度开关已下线）：建集合与能力位直接按授权业务线（§4.0-4）；
// 未授权业务线仍被拒绝，无开关不等于全放行。
func TestCaseNoRolloutConfigUsesAuthorizedBusinesses(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)

	set, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{
		SpaceID: f.space, BusinessID: f.biz, Name: "无放量配置集合", RequirementID: uuid.NewString(),
	})
	if cerr != nil {
		t.Fatalf("create without rollout config: %v", cerr)
	}
	if _, cerr := CaseSetGet(f.ctx, f.svcCtx, set.ID); cerr != nil {
		t.Fatalf("get without rollout config: %v", cerr)
	}
	caps := CaseAgentCapabilities(f.ctx, f.svcCtx, f.uid)
	if !caps.Enabled || len(caps.AvailableBusinessIDs) != 1 || caps.AvailableBusinessIDs[0] != f.biz {
		t.Fatalf("caps = %+v (want authorized list)", caps)
	}
	if _, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{
		SpaceID: f.space, BusinessID: uuid.NewString(), Name: "越权集合", RequirementID: uuid.NewString(),
	}); cerr == nil || cerr.Code != "CASE_BUSINESS_NOT_ENABLED" {
		t.Fatalf("unauthorized business create = %v, want CASE_BUSINESS_NOT_ENABLED", cerr)
	}
}

// 回归：改已有用例保存不得 500（jsonb 列此前被塞裸 []byte，PG 报 invalid input syntax for type json）。
func TestCaseUpdateExistingCaseNoJSONError(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "改已有集合")
	// 建一条
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{
			"c1": {Op: CaseOpCreate, Data: casemerge.CaseData{Title: "原标题",
				Steps: []casemerge.Step{{Step: "步骤1-1", Expected: "预期1-1"}, {Step: "步骤1-2", Expected: "预期1-2"}},
				Level: "P1", TestObject: "UI", TestType: "正向", CustomFields: map[string]string{"apiq_text": "值1"}}},
		}}}, 0)
	if cerr != nil {
		t.Fatalf("seed draft: %v", cerr)
	}
	first, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("seed commit: %v", cerr)
	}
	caseID := first.NewIDs["c1"]
	row, _ := f.svcCtx.CaseRepo.Get(f.ctx, caseID)

	// 改标题再提交（复刻 TC_M06_007 的 UPDATE 载荷）
	data, _ := rowToCaseData(row)
	data.Title = "原标题-改"
	_, cerr = CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{
			caseID: {Op: CaseOpUpdate, BaseVersion: row.Version, Data: data},
		}}}, 0)
	if cerr != nil {
		t.Fatalf("update draft put: %v", cerr)
	}
	resp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("update commit 500 regression: %v", cerr)
	}
	if len(resp.Updated) != 1 {
		t.Fatalf("updated = %v", resp.Updated)
	}
	after, _ := f.svcCtx.CaseRepo.Get(f.ctx, caseID)
	if after.Title != "原标题-改" || after.Version != row.Version+1 {
		t.Fatalf("after update: title=%q version=%d", after.Title, after.Version)
	}
}

// 回归：参与人留空（无负责范围）发起评审不得因 scope_case_ids NOT NULL 而 500（TC_M07_001/002）。
func TestCaseReviewCreateEmptyScopeParticipant(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "空范围评审集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("待审用例")}}}, 0)
	if cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	if _, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{
		SetID:        set.ID,
		Participants: []types.CaseReviewParticipantInput{{UserID: f.uid, Required: true}}, // ScopeCaseIDs 留空
	})
	if cerr != nil {
		t.Fatalf("review create with empty-scope participant 500 regression: %v", cerr)
	}
	if head.Status != "OPEN" {
		t.Fatalf("status = %s", head.Status)
	}
	detail, cerr := CaseReviewGet(f.ctx, f.svcCtx, head.ID)
	if cerr != nil || len(detail.Participants) != 1 {
		t.Fatalf("participants: %+v %v", detail, cerr)
	}
}

// 回归 TC_M07_009：先 NEED_FIX 再改打 PASS，待修复应解除、effective 不再卡 NEED_FIX。
func TestCaseReviewRemarkClearsNeedFix(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "重打标集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("待评审用例")}}}, 0)
	if cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	commit, _ := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	caseID := commit.NewIDs["c1"]
	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("review: %v", cerr)
	}
	// 先标待修复
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: caseID, Mark: "NEED_FIX"}); cerr != nil {
		t.Fatalf("mark need_fix: %v", cerr)
	}
	setMid, _ := CaseSetGet(f.ctx, f.svcCtx, set.ID)
	if setMid.EffectiveReviewStatus != "NEED_FIX" {
		t.Fatalf("mid status = %s, want NEED_FIX", setMid.EffectiveReviewStatus)
	}
	// 改打通过
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: caseID, Mark: "PASS"}); cerr != nil {
		t.Fatalf("remark pass: %v", cerr)
	}
	detail, cerr := CaseReviewGet(f.ctx, f.svcCtx, head.ID)
	if cerr != nil {
		t.Fatalf("detail: %v", cerr)
	}
	if detail.Head.NeedFixCount != 0 || detail.Head.PassCount != 1 {
		t.Fatalf("after remark: needFix=%d pass=%d", detail.Head.NeedFixCount, detail.Head.PassCount)
	}
	if detail.ScopeItems[0].MarkState != "PASS" {
		t.Fatalf("scope mark state = %s", detail.ScopeItems[0].MarkState)
	}
	// close 应把它落为通过
	closeResp, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: head.ID})
	if cerr != nil || len(closeResp.ApprovedCases) != 1 {
		t.Fatalf("close: %+v %v", closeResp, cerr)
	}
}

// 回归 TC_M04_005：原模块已删，从回收站恢复集合应落到「未分类」，不再挂已删模块。
func TestCaseSetRestoreToDefaultWhenModuleDeleted(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	// 新建一个业务模块并在其下建集合
	mod, err := f.svcCtx.CaseModuleRepo.Get(f.ctx, f.module)
	if err != nil {
		t.Fatalf("base module: %v", err)
	}
	childName := "待删模块-" + uuid.NewString()[:6]
	child := &repo.CaseModuleRow{SpaceID: f.space, BusinessID: f.biz, CatalogType: "REQUIREMENT",
		Name: childName, SortKey: "n", Version: 1}
	if err := f.svcCtx.CaseModuleRepo.Create(f.ctx, child); err != nil {
		t.Fatalf("create child module: %v", err)
	}
	_ = mod
	set, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{
		SpaceID: f.space, BusinessID: f.biz, ModuleID: child.ID, Name: "挂待删模块集合", RequirementID: uuid.NewString(),
	})
	if cerr != nil {
		t.Fatalf("create set: %v", cerr)
	}
	if cerr := CaseSetDelete(f.ctx, f.svcCtx, set.ID); cerr != nil {
		t.Fatalf("delete set: %v", cerr)
	}
	if cerr := CaseModuleDelete(f.ctx, f.svcCtx, child.ID); cerr != nil {
		t.Fatalf("delete module: %v", cerr)
	}
	if cerr := CaseSetRestore(f.ctx, f.svcCtx, set.ID); cerr != nil {
		t.Fatalf("restore: %v", cerr)
	}
	restored, _ := f.svcCtx.CaseSetRepo.Get(f.ctx, set.ID)
	if restored.ModuleID == child.ID {
		t.Fatalf("still on deleted module %s", child.ID)
	}
	fallback, _ := f.svcCtx.CaseModuleRepo.Get(f.ctx, restored.ModuleID)
	if !fallback.IsSystem {
		t.Fatalf("restored module not system default: %+v", fallback)
	}
}

// 系统「未分类」模块：允许改名（所有模块都可改名），仍不可删除；改名后 EnsureSystemDefault 仍命中同一行。
func TestCaseModuleSystemDefaultRenamableNotDeletable(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	before, err := f.svcCtx.CaseModuleRepo.Get(f.ctx, f.module)
	if err != nil {
		t.Fatalf("get system module: %v", err)
	}
	node, cerr := CaseModuleRename(f.ctx, f.svcCtx, &types.CaseModulePatchReq{ID: f.module, Name: "默认模块", BaseVersion: before.Version})
	if cerr != nil {
		t.Fatalf("rename system module: %+v", cerr)
	}
	if node.Name != "默认模块" || !node.IsSystem || node.Version != before.Version+1 {
		t.Fatalf("renamed node: %+v", node)
	}
	again, err := f.svcCtx.CaseModuleRepo.EnsureSystemDefault(f.ctx, f.space, f.biz, "REQUIREMENT", f.uid)
	if err != nil || again.ID != f.module || again.Name != "默认模块" {
		t.Fatalf("system default after rename: %+v err=%v", again, err)
	}
	if cerr := CaseModuleDelete(f.ctx, f.svcCtx, f.module); cerr == nil || cerr.Code != "CASE_MODULE_SYSTEM" {
		t.Fatalf("delete system module should be rejected, got %+v", cerr)
	}
}

// 名称长度：模块名最多 60 字、集合名最多 120 字（与列宽一致），超长返回 400 而不是数据库 500。
func TestCaseNameLengthValidated(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	long61 := strings.Repeat("模", 61)
	if _, cerr := CaseModuleCreate(f.ctx, f.svcCtx, &types.CaseModuleCreateReq{SpaceID: f.space, BusinessID: f.biz, Name: long61}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("module create 61 chars = %+v, want CASE_INVALID_PARAM", cerr)
	}
	mod, cerr := CaseModuleCreate(f.ctx, f.svcCtx, &types.CaseModuleCreateReq{SpaceID: f.space, BusinessID: f.biz, Name: strings.Repeat("模", 60)})
	if cerr != nil {
		t.Fatalf("module create 60 chars: %v", cerr)
	}
	if _, cerr := CaseModuleRename(f.ctx, f.svcCtx, &types.CaseModulePatchReq{ID: mod.ID, Name: long61, BaseVersion: mod.Version}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("module rename 61 chars = %+v, want CASE_INVALID_PARAM", cerr)
	}
	long121 := strings.Repeat("集", 121)
	if _, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{SpaceID: f.space, BusinessID: f.biz, Name: long121, RequirementID: uuid.NewString()}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("set create 121 chars = %+v, want CASE_INVALID_PARAM", cerr)
	}
	set := f.createSet(t, strings.Repeat("集", 120))
	name := long121
	if cerr := CaseSetPatch(f.ctx, f.svcCtx, &types.CaseSetPatchReq{ID: set.ID, Name: &name, BaseVersion: set.Version}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("set rename 121 chars = %+v, want CASE_INVALID_PARAM", cerr)
	}
}

// 回归 TC_M01_033：搜索关键字含 LIKE 元字符按字面匹配，不当通配符。
func TestCaseSetSearchEscapesWildcard(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	for _, name := range []string{"百分之%集合", "普通集合A", "下划_线集合"} {
		if _, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{
			SpaceID: f.space, BusinessID: f.biz, Name: name, RequirementID: uuid.NewString(),
		}); cerr != nil {
			t.Fatalf("create %s: %v", name, cerr)
		}
	}
	resp, cerr := CaseSetList(f.ctx, f.svcCtx, &types.CaseSetListReq{SpaceID: f.space, Keyword: "%", Page: 1, PageSize: 50})
	if cerr != nil {
		t.Fatalf("search: %v", cerr)
	}
	if resp.Total != 1 {
		t.Fatalf("搜 '%%' 命中 %d 条，应仅字面含 %% 的 1 条", resp.Total)
	}
}

// 核 API 报告 tag approve MERGE：p2 合并到 t 后，用例上的 p2 绑定应替换为 t（TC case-tags approve）。
func TestCaseTagApproveMergeReplacesBinding(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "标签合并集合")
	// 建带 PENDING 标签 p2 的用例（UnknownTagPolicy 缺省 PENDING_REVIEW）
	data := sampleDraftOp("带标签用例")
	data.Data.Tags = []string{"p2标签"}
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": data}}}, 0)
	if cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	commit, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	caseID := commit.NewIDs["c1"]
	// 目标 ACTIVE 标签 t
	target, cerr := CaseTagCreate(f.ctx, f.svcCtx, &types.CaseTagCreateReq{BusinessID: f.biz, Name: "目标标签t"})
	if cerr != nil {
		t.Fatalf("create target tag: %v", cerr)
	}
	// 找到 p2 的 PENDING 标签 id
	var p2 repo.CaseTagRow
	if err := db.Where("business_id = ? and name = ? and deleted_at is null", f.biz, "p2标签").First(&p2).Error; err != nil {
		t.Fatalf("find p2: %v", err)
	}
	if cerr := CaseTagApprove(f.ctx, f.svcCtx, &types.CaseTagApproveReq{ID: p2.ID, Action: "MERGE", TargetID: target.ID}); cerr != nil {
		t.Fatalf("approve merge: %v", cerr)
	}
	// 用例当前标签应为 t，不含 p2
	names, _ := loadCaseTagNames(db, []string{caseID})
	got := names[caseID]
	if len(got) != 1 || got[0] != "目标标签t" {
		t.Fatalf("after merge case tags = %v, want [目标标签t]", got)
	}
	var p2after repo.CaseTagRow
	db.Where("id = ?", p2.ID).First(&p2after)
	if p2after.Status != "DISABLED" || p2after.MergedInto == nil || *p2after.MergedInto != target.ID {
		t.Fatalf("p2 after merge: status=%s merged=%v", p2after.Status, p2after.MergedInto)
	}
}

// 回归 TC_M05_010：只含新分组、无用例操作的草稿提交应成功，不再 409「草稿为空」。
func TestCaseDraftCommitGroupsOnly(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "仅分组提交集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{
			Ops:       map[string]types.CaseDraftOp{},
			NewGroups: []types.CaseDraftNewGroup{{TempID: "g1", Name: "新分组甲"}},
		}}, 0)
	if cerr != nil {
		t.Fatalf("draft put: %v", cerr)
	}
	resp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("groups-only commit 409 regression: %v", cerr)
	}
	if resp.CommitSeq == 0 {
		t.Fatalf("no commit seq: %+v", resp)
	}
	groups, _ := f.svcCtx.CaseRepo.ListGroups(f.ctx, set.ID)
	if len(groups) != 1 || groups[0].Name != "新分组甲" {
		t.Fatalf("groups = %+v", groups)
	}
	// 草稿应清空
	draft, _ := CaseDraftGet(f.ctx, f.svcCtx, set.ID)
	if draft.DraftRev != 0 || len(draft.Patch.NewGroups) != 0 {
		t.Fatalf("draft not cleared: %+v", draft)
	}
}

// 回归：同 external_id 重复导入——预览判冲突、确认不 500（external_source 解析/确认一致）。
func TestCaseImportDuplicateExternalID(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "重复导入集合")
	md := "# 重复导入 - 测试用例\n\n## M01 模块\n\n#### TC_DUP_001: [正常] 用例A\n**用例编号**: TC_DUP_001\n**优先级**: P1\n**测试步骤**:\n1. 打开\n\n**预期结果**:\n1. 成功\n\n---\n"
	runImport := func() (*types.CaseImportConfirmResp, *CaseError) {
		batch, cerr := CaseImportCreate(f.ctx, f.svcCtx, &types.CaseImportCreateReq{Source: "MARKDOWN", Content: md, SetID: set.ID})
		if cerr != nil {
			return nil, cerr
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st, _ := CaseImportGet(f.ctx, f.svcCtx, batch.ID)
			if st.Status == "PREVIEW" || st.Status == "FAILED" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		return CaseImportConfirm(f.ctx, f.svcCtx, batch.ID)
	}
	// 首次导入成功
	first, cerr := runImport()
	if cerr != nil || first.Created != 1 {
		t.Fatalf("first import: %+v %v", first, cerr)
	}
	// 二次同 external_id：预览应标 CONFLICT，确认不 500、不新建
	batch2, cerr := CaseImportCreate(f.ctx, f.svcCtx, &types.CaseImportCreateReq{Source: "MARKDOWN", Content: md, SetID: set.ID})
	if cerr != nil {
		t.Fatalf("second create: %v", cerr)
	}
	deadline := time.Now().Add(10 * time.Second)
	var st *types.CaseImportStatusResp
	for time.Now().Before(deadline) {
		st, _ = CaseImportGet(f.ctx, f.svcCtx, batch2.ID)
		if st.Status == "PREVIEW" || st.Status == "FAILED" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if st.Status != "PREVIEW" {
		t.Fatalf("second parse status = %s", st.Status)
	}
	preview, cerr := CaseImportPreview(f.ctx, f.svcCtx, batch2.ID)
	if cerr != nil {
		t.Fatalf("preview: %v", cerr)
	}
	conflicts := 0
	for _, it := range preview.Items {
		if it.Result == "CONFLICT" {
			conflicts++
		}
	}
	if conflicts != 1 {
		t.Fatalf("expected 1 conflict in preview, got %d", conflicts)
	}
	// 确认：全冲突时无可导条目，应返回 409 CASE_STATE_INVALID（可接受），绝不 500。
	_, cerr = CaseImportConfirm(f.ctx, f.svcCtx, batch2.ID)
	if cerr != nil && cerr.Status == 500 {
		t.Fatalf("second confirm 500 regression: %v", cerr)
	}
	if cerr != nil && cerr.Code != "CASE_STATE_INVALID" {
		t.Fatalf("unexpected confirm error: %v", cerr)
	}
}

// 回归：部分冲突（新+旧混合）确认——新条目入库、旧条目跳过，不 500。
func TestCaseImportPartialConflict(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "部分冲突集合")
	mk := func(ids ...string) string {
		b := "# 导入 - 测试用例\n\n## M01 模块\n\n"
		for _, id := range ids {
			b += "#### " + id + ": [正常] 用例\n**用例编号**: " + id + "\n**优先级**: P1\n**测试步骤**:\n1. 打开\n\n**预期结果**:\n1. 成功\n\n---\n"
		}
		return b
	}
	run := func(md string) *types.CaseImportConfirmResp {
		batch, cerr := CaseImportCreate(f.ctx, f.svcCtx, &types.CaseImportCreateReq{Source: "MARKDOWN", Content: md, SetID: set.ID})
		if cerr != nil {
			t.Fatalf("create: %v", cerr)
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st, _ := CaseImportGet(f.ctx, f.svcCtx, batch.ID)
			if st.Status == "PREVIEW" || st.Status == "FAILED" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		r, cerr := CaseImportConfirm(f.ctx, f.svcCtx, batch.ID)
		if cerr != nil {
			t.Fatalf("confirm: %v", cerr)
		}
		return r
	}
	run(mk("TC_P_001", "TC_P_002"))
	second := run(mk("TC_P_001", "TC_P_003"))
	if second.Created != 1 || second.Conflicts != 1 {
		t.Fatalf("partial: created=%d conflicts=%d, want 1/1", second.Created, second.Conflicts)
	}
}

// 回归：缺 title 的草稿提交不 500（DRAFT 放宽 + title 占位兜底），入库为 DRAFT。
func TestCaseCommitMissingTitleDraft(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "缺标题集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{
			"c1": {Op: CaseOpCreate, Data: casemerge.CaseData{Title: "", CustomFields: map[string]string{}}},
		}}}, 0)
	if cerr != nil {
		t.Fatalf("draft: %v", cerr)
	}
	resp, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if cerr != nil {
		t.Fatalf("missing-title commit 500 regression: %v", cerr)
	}
	if len(resp.Created) != 1 {
		t.Fatalf("created = %v", resp.Created)
	}
	row, _ := f.svcCtx.CaseRepo.Get(f.ctx, resp.Created[0])
	if row.Lifecycle != "DRAFT" || strings.TrimSpace(row.Title) == "" {
		t.Fatalf("stored: lifecycle=%s title=%q", row.Lifecycle, row.Title)
	}
}

// 回归：draft/merge 是预览性的，不得落库（TC 草稿合并结果直接存库）。
func TestCaseDraftMergeNoPersist(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "合并不落库集合")
	// 存一版草稿
	put, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("甲")}}}, 0)
	if cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	revBefore := put.DraftRev
	// merge 另一会话 patch
	mergeResp, cerr := CaseDraftMerge(f.ctx, f.svcCtx, &types.CaseDraftMergeReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c2": sampleDraftOp("乙")}}})
	if cerr != nil {
		t.Fatalf("merge: %v", cerr)
	}
	if len(mergeResp.Patch.Ops) != 2 {
		t.Fatalf("merge result should contain both ops: %d", len(mergeResp.Patch.Ops))
	}
	// 存储草稿不应被 merge 改动：rev 与 ops 数都不变
	stored, cerr := CaseDraftGet(f.ctx, f.svcCtx, set.ID)
	if cerr != nil {
		t.Fatalf("get: %v", cerr)
	}
	if stored.DraftRev != revBefore {
		t.Fatalf("merge persisted: draft_rev %d → %d", revBefore, stored.DraftRev)
	}
	if len(stored.Patch.Ops) != 1 {
		t.Fatalf("merge persisted ops: stored has %d, want 1", len(stored.Patch.Ops))
	}
}

// 回归：PASS 失效后复核重打通过——已失效清零、关闭时该用例通过（TC 复核通过后已失效不清）。
// 截止时间不能早于当前时间：昨天 400，明天放行（前端按所选日期 23:59:59 发送，选今天仍可发起）。
func TestCaseReviewCreateRejectsPastDueAt(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "截止时间集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("用例")}}}, 0)
	if cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	if _, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	yesterday := time.Now().Add(-24 * time.Hour).Format(time.RFC3339)
	if _, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID, DueAt: yesterday}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("past due_at should be rejected with CASE_INVALID_PARAM, got %v", cerr)
	}
	tomorrow := time.Now().Add(24 * time.Hour).Format(time.RFC3339)
	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID, DueAt: tomorrow})
	if cerr != nil {
		t.Fatalf("future due_at should pass: %v", cerr)
	}
	if head.DueAt == "" {
		t.Fatalf("due_at not persisted: %+v", head)
	}
}

// 收尾「保留」且本轮仍有未解决待修复的用例：撤掉上一轮留下的通过锚点（2026-11-16 决议），
// 否则关闭后按旧锚点推导又算回已通过，集合显示「已通过」与刚标的待修复矛盾。
func TestCaseReviewCloseKeepClearsStaleApproval(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "保留撤锚点集合")
	if _, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("用例一"), "c2": sampleDraftOp("用例二")}}}, 0); cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	commit, _ := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	c1, c2 := commit.NewIDs["c1"], commit.NewIDs["c2"]
	stateOf := func(id string) string {
		var s string
		db.Raw(`select effective_review_state from cases where id = ?`, id).Scan(&s)
		return s
	}
	// 第一轮：两条都通过并关闭
	r1, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("r1: %v", cerr)
	}
	for _, id := range []string{c1, c2} {
		if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: r1.ID, CaseID: id, Mark: "PASS"}); cerr != nil {
			t.Fatalf("r1 pass: %v", cerr)
		}
	}
	if _, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: r1.ID}); cerr != nil {
		t.Fatalf("r1 close: %v", cerr)
	}
	if s1, _ := CaseSetGet(f.ctx, f.svcCtx, set.ID); s1.EffectiveReviewStatus != "APPROVED" {
		t.Fatalf("after r1: set=%s, want APPROVED", s1.EffectiveReviewStatus)
	}
	// 第二轮：c1 待修复、c2 通过，默认裁决关闭（c1 → 保留）
	r2, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("r2: %v", cerr)
	}
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: r2.ID, CaseID: c1, Mark: "NEED_FIX"}); cerr != nil {
		t.Fatalf("r2 need_fix: %v", cerr)
	}
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: r2.ID, CaseID: c2, Mark: "PASS"}); cerr != nil {
		t.Fatalf("r2 pass: %v", cerr)
	}
	closeResp, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: r2.ID})
	if cerr != nil {
		t.Fatalf("r2 close: %v", cerr)
	}
	if len(closeResp.KeptCases) != 1 || closeResp.KeptCases[0] != c1 || len(closeResp.ApprovedCases) != 1 {
		t.Fatalf("close resp: %+v", closeResp)
	}
	if got := stateOf(c1); got != "UNSUBMITTED" {
		t.Fatalf("c1 state after keep with open NEED_FIX = %s, want UNSUBMITTED（旧通过锚点应被撤掉）", got)
	}
	if got := stateOf(c2); got != "APPROVED" {
		t.Fatalf("c2 state = %s, want APPROVED", got)
	}
	s3, _ := CaseSetGet(f.ctx, f.svcCtx, set.ID)
	if s3.EffectiveReviewStatus != "NEED_FIX" {
		t.Fatalf("after r2 close: set=%s, want NEED_FIX（部分通过、其余保留）", s3.EffectiveReviewStatus)
	}
}

// 「疑问」标记要进评审统计：未解决且未失效的 QUESTION 计入 question_count，改打通过后退出。
func TestCaseReviewQuestionCounted(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "疑问计数集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("存疑用例"), "c2": sampleDraftOp("另一条")}}}, 0)
	if cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	commit, _ := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	caseID := commit.NewIDs["c1"]
	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("review: %v", cerr)
	}
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: caseID, Mark: "QUESTION"}); cerr != nil {
		t.Fatalf("mark question: %v", cerr)
	}
	detail, cerr := CaseReviewGet(f.ctx, f.svcCtx, head.ID)
	if cerr != nil {
		t.Fatalf("detail: %v", cerr)
	}
	if detail.Head.QuestionCount != 1 || detail.Head.PassCount != 0 || detail.Head.NeedFixCount != 0 || detail.Head.ScopeCount != 2 {
		t.Fatalf("after question: question=%d pass=%d needFix=%d scope=%d", detail.Head.QuestionCount, detail.Head.PassCount, detail.Head.NeedFixCount, detail.Head.ScopeCount)
	}
	// 改打通过：疑问收尾，不再计入
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: caseID, Mark: "PASS"}); cerr != nil {
		t.Fatalf("remark pass: %v", cerr)
	}
	detail, cerr = CaseReviewGet(f.ctx, f.svcCtx, head.ID)
	if cerr != nil {
		t.Fatalf("detail2: %v", cerr)
	}
	if detail.Head.QuestionCount != 0 || detail.Head.PassCount != 1 {
		t.Fatalf("after remark: question=%d pass=%d", detail.Head.QuestionCount, detail.Head.PassCount)
	}
	// 历史列表同一口径
	list, cerr := CaseReviewListBySet(f.ctx, f.svcCtx, set.ID)
	if cerr != nil || len(list) == 0 {
		t.Fatalf("list: %+v %v", list, cerr)
	}
	if list[0].QuestionCount != 0 || list[0].PassCount != 1 {
		t.Fatalf("list head: question=%d pass=%d", list[0].QuestionCount, list[0].PassCount)
	}
}

func TestCaseReviewRevalidateAfterInvalidation(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "失效复核集合")
	_, cerr := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("待审用例")}}}, 0)
	if cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	commit, _ := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	caseID := commit.NewIDs["c1"]
	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("review: %v", cerr)
	}
	// 打通过
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: caseID, Mark: "PASS"}); cerr != nil {
		t.Fatalf("mark pass: %v", cerr)
	}
	// 改用例内容（触发 PASS 失效）
	row, _ := f.svcCtx.CaseRepo.Get(f.ctx, caseID)
	data, _ := rowToCaseData(row)
	data.Title = "待审用例-改"
	_, err := newCaseEngine(f.svcCtx).Commit(f.ctx, CommitInput{SetID: set.ID, Source: "MANUAL", Actor: &f.uid,
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: row.Version, Data: data}}, BusinessID: f.biz})
	if err != nil {
		t.Fatalf("touch: %v", err)
	}
	d1, _ := CaseReviewGet(f.ctx, f.svcCtx, head.ID)
	if d1.Head.InvalidatedCount == 0 {
		t.Fatalf("expected invalidated>0 after content change")
	}
	// 复核重新打通过 → 失效清零
	if cerr := CaseReviewMark(f.ctx, f.svcCtx, &types.CaseReviewMarkReq{ID: head.ID, CaseID: caseID, Mark: "PASS"}); cerr != nil {
		t.Fatalf("remark pass: %v", cerr)
	}
	d2, _ := CaseReviewGet(f.ctx, f.svcCtx, head.ID)
	if d2.Head.InvalidatedCount != 0 {
		t.Fatalf("invalidated not cleared after revalidation: %d", d2.Head.InvalidatedCount)
	}
	if d2.Head.PassCount != 1 {
		t.Fatalf("pass count = %d, want 1", d2.Head.PassCount)
	}
	// 关闭：该用例应通过
	closeResp, cerr := CaseReviewClose(f.ctx, f.svcCtx, &types.CaseReviewCloseReq{ID: head.ID})
	if cerr != nil || len(closeResp.ApprovedCases) != 1 {
		t.Fatalf("close: %+v %v", closeResp, cerr)
	}
}

// 回归 TC_M01_038：删除含 OPEN 评审的集合，评审应被撤回。
func TestCaseSetDeleteWithdrawsReview(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "删除撤评审集合")
	_, _ = CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID,
		Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("用例")}}}, 0)
	if _, cerr := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	head, cerr := CaseReviewCreate(f.ctx, f.svcCtx, &types.CaseReviewCreateReq{SetID: set.ID})
	if cerr != nil {
		t.Fatalf("review: %v", cerr)
	}
	if cerr := CaseSetDelete(f.ctx, f.svcCtx, set.ID); cerr != nil {
		t.Fatalf("delete: %v", cerr)
	}
	var status string
	db.Raw(`select status from case_reviews where id = ?`, head.ID).Scan(&status)
	if status != "WITHDRAWN" {
		t.Fatalf("review status after set delete = %s, want WITHDRAWN", status)
	}
}

// 回归 TC_M01_031：点父模块含子模块下的集合。
func TestCaseSetListIncludesSubtree(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	parent := &repo.CaseModuleRow{SpaceID: f.space, BusinessID: f.biz, CatalogType: "REQUIREMENT", Name: "父模块-" + uuid.NewString()[:6], SortKey: "n", Version: 1}
	if err := f.svcCtx.CaseModuleRepo.Create(f.ctx, parent); err != nil {
		t.Fatalf("parent: %v", err)
	}
	child := &repo.CaseModuleRow{SpaceID: f.space, BusinessID: f.biz, CatalogType: "REQUIREMENT", Name: "子模块", SortKey: "n", Version: 1, ParentID: &parent.ID}
	if err := f.svcCtx.CaseModuleRepo.Create(f.ctx, child); err != nil {
		t.Fatalf("child: %v", err)
	}
	if _, cerr := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{SpaceID: f.space, BusinessID: f.biz, ModuleID: child.ID, Name: "子模块集合", RequirementID: uuid.NewString()}); cerr != nil {
		t.Fatalf("create set under child: %v", cerr)
	}
	// 点父模块：应含子模块下的集合
	resp, cerr := CaseSetList(f.ctx, f.svcCtx, &types.CaseSetListReq{SpaceID: f.space, ModuleID: parent.ID, Page: 1, PageSize: 20})
	if cerr != nil {
		t.Fatalf("list: %v", cerr)
	}
	if resp.Total != 1 {
		t.Fatalf("parent module list total = %d, want 1 (含子树)", resp.Total)
	}
}

// 回归 TC_M04_005：原模块删、上级仍在时恢复落最近存活上级（非未分类）。
func TestCaseSetRestoreToNearestLivingAncestor(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	parent := &repo.CaseModuleRow{SpaceID: f.space, BusinessID: f.biz, CatalogType: "REQUIREMENT", Name: "存活父-" + uuid.NewString()[:6], SortKey: "n", Version: 1}
	if err := f.svcCtx.CaseModuleRepo.Create(f.ctx, parent); err != nil {
		t.Fatalf("parent: %v", err)
	}
	child := &repo.CaseModuleRow{SpaceID: f.space, BusinessID: f.biz, CatalogType: "REQUIREMENT", Name: "待删子", SortKey: "n", Version: 1, ParentID: &parent.ID}
	if err := f.svcCtx.CaseModuleRepo.Create(f.ctx, child); err != nil {
		t.Fatalf("child: %v", err)
	}
	set, _ := CaseSetCreate(f.ctx, f.svcCtx, &types.CaseSetCreateReq{SpaceID: f.space, BusinessID: f.biz, ModuleID: child.ID, Name: "落上级集合", RequirementID: uuid.NewString()})
	if cerr := CaseSetDelete(f.ctx, f.svcCtx, set.ID); cerr != nil {
		t.Fatalf("delete set: %v", cerr)
	}
	if cerr := CaseModuleDelete(f.ctx, f.svcCtx, child.ID); cerr != nil {
		t.Fatalf("delete child module: %v", cerr)
	}
	if cerr := CaseSetRestore(f.ctx, f.svcCtx, set.ID); cerr != nil {
		t.Fatalf("restore: %v", cerr)
	}
	restored, _ := f.svcCtx.CaseSetRepo.Get(f.ctx, set.ID)
	if restored.ModuleID != parent.ID {
		t.Fatalf("restored to %s, want nearest living ancestor %s", restored.ModuleID, parent.ID)
	}
}
