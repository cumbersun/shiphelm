package logic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 集成测试（CASE_POSTGRES_TEST_DSN 门控）：对本地库验证提交引擎的
// 创建/合并/冲突回滚/发布/互斥语义。不触碰共享测试库。
// 本地准备：brew 的 postgresql@14 + case_mgmt_test 库（迁移已应用）。
// 运行：CASE_POSTGRES_TEST_DSN='host=127.0.0.1 port=5432 dbname=case_mgmt_test sslmode=disable' go test ./internal/logic/ -run TestCaseCommit

func caseTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("CASE_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("CASE_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return db
}

// newCaseFixture 建一条（空间、业务线、模块、集合）链，返回 setID。
func newCaseFixture(t *testing.T, db *gorm.DB) string {
	t.Helper()
	spaceID, bizID := uuid.NewString(), uuid.NewString()
	if err := db.Exec(`insert into spaces(id, name) values (?, 'ts')`, spaceID).Error; err != nil {
		t.Fatalf("space: %v", err)
	}
	if err := db.Exec(`insert into business(id, name) values (?, 'tb')`, bizID).Error; err != nil {
		t.Fatalf("business: %v", err)
	}
	modules := repo.NewCaseModuleRepository(db)
	mod, err := modules.EnsureSystemDefault(context.Background(), spaceID, bizID, "REQUIREMENT", "")
	if err != nil {
		t.Fatalf("module: %v", err)
	}
	set := &repo.CaseSetRow{
		SpaceID: spaceID, BusinessID: bizID, ModuleID: mod.ID,
		CatalogType: "REQUIREMENT", Name: "集合-" + uuid.NewString()[:8],
		Status: "DRAFT", EffectiveReviewStatus: "NONE", Version: 1, NextDisplayNo: 1,
	}
	if err := repo.NewCaseSetRepository(db).Create(context.Background(), set); err != nil {
		t.Fatalf("set: %v", err)
	}
	return set.ID
}

func sampleData(title string) casemerge.CaseData {
	return casemerge.CaseData{
		Title: title, Precondition: "已登录",
		Steps: []casemerge.Step{
			{SID: "s1", Step: "打开页面", Expected: "加载完成"},
			{SID: "s2", Step: "读取标题", Expected: "等于 GT闪兑"},
		},
		Level: "P1", TestObject: "UI", TestType: "正常流程",
		CustomFields: map[string]string{"用例来源": "PRD方向性"},
	}
}

func TestCaseCommitCreateAndInvariant(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}

	res, err := eng.Commit(context.Background(), CommitInput{
		SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: sampleData("用例A")}, {Op: CaseOpCreate, Data: sampleData("用例B")}},
	})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if len(res.Created) != 2 || res.CommitSeq != 1 {
		t.Fatalf("result: %+v", res)
	}
	// display_no 原子分配且不重号。
	if res.DisplayNo[res.Created[0]] == res.DisplayNo[res.Created[1]] {
		t.Fatal("display_no must be unique")
	}
	// 版本 1:1 不变式：每条 version=1 且有对应版本行。
	cases := repo.NewCaseRepository(db)
	for _, id := range res.Created {
		row, err := cases.Get(context.Background(), id)
		if err != nil || row.Version != 1 {
			t.Fatalf("case row: %+v err=%v", row, err)
		}
		if _, err := cases.GetVersion(context.Background(), id, 1); err != nil {
			t.Fatalf("version row missing: %v", err)
		}
		if row.ContentHash == "" || row.Lifecycle != "ACTIVE" {
			t.Fatalf("hash/lifecycle: %+v", row)
		}
	}
	// active 计数。
	set, _ := repo.NewCaseSetRepository(db).Get(context.Background(), setID)
	if set.ActiveCaseCount != 2 || set.CommitSeq != 1 {
		t.Fatalf("set counters: %+v", set)
	}
}

func TestCaseCommitMergeOnStaleBase(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}
	ctx := context.Background()

	res, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: sampleData("合并对象")}}})
	if err != nil {
		t.Fatal(err)
	}
	caseID := res.Created[0]

	// theirs：他人改前置（基于 v1）。
	d1 := sampleData("合并对象")
	d1.Precondition = "他人改的前置"
	if _, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: 1, Data: d1}}}); err != nil {
		t.Fatalf("theirs commit: %v", err)
	}

	// mine：基于 v1 改标题（基准落后 → 元素级合并，非重叠应自动合并）。
	d2 := sampleData("合并对象-新标题")
	out, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: 1, Data: d2}}})
	if err != nil {
		t.Fatalf("mine commit should auto-merge: %v", err)
	}
	if len(out.Merged) != 1 {
		t.Fatalf("merge detail expected: %+v", out)
	}
	row, _ := repo.NewCaseRepository(db).Get(ctx, caseID)
	if row.Title != "合并对象-新标题" || row.Precondition != "他人改的前置" || row.Version != 3 {
		t.Fatalf("merged row: title=%q pre=%q v=%d", row.Title, row.Precondition, row.Version)
	}
}

func TestCaseCommitConflictRollsBackWhole(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}
	ctx := context.Background()

	res, _ := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: sampleData("冲突对象")}}})
	caseID := res.Created[0]

	// theirs 改标题（v1→v2）。
	dT := sampleData("他的标题")
	if _, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: 1, Data: dT}}}); err != nil {
		t.Fatal(err)
	}

	// mine 基于 v1 也改标题（重叠 → 冲突）；同批还带一个 CREATE，必须一起回滚（FR09.6）。
	dM := sampleData("我的标题")
	_, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{
			{Op: CaseOpUpdate, CaseID: caseID, BaseVersion: 1, Data: dM},
			{Op: CaseOpCreate, Data: sampleData("随批新建-不应存在")},
		}})
	var cErr *ErrCommitConflicts
	if err == nil || !asCommitConflicts(err, &cErr) || len(cErr.Conflicts) != 1 {
		t.Fatalf("expected conflict error, got %v", err)
	}
	// 整体回滚：新建不存在、commit_seq 未前进、被冲突用例停留在 v2。
	var cnt int64
	db.Model(&repo.CaseRow{}).Where("set_id = ? and title = ?", setID, "随批新建-不应存在").Count(&cnt)
	if cnt != 0 {
		t.Fatal("create in conflicted commit must roll back")
	}
	set, _ := repo.NewCaseSetRepository(db).Get(ctx, setID)
	if set.CommitSeq != 2 {
		t.Fatalf("commit_seq must stay 2, got %d", set.CommitSeq)
	}
	row, _ := repo.NewCaseRepository(db).Get(ctx, caseID)
	if row.Version != 2 || row.Title != "他的标题" {
		t.Fatalf("conflicted case must stay at v2: %+v", row)
	}
}

func TestCasePublishAndNoChanges(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}
	ctx := context.Background()

	draft := sampleData("草稿条目")
	draft.Steps = nil // 无步骤 → DRAFT，发布默认排除（#97）
	if _, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: sampleData("正式条目")}, {Op: CaseOpCreate, Data: draft}}}); err != nil {
		t.Fatal(err)
	}
	head, err := eng.Publish(ctx, setID, nil, false)
	if err != nil || head != 1 {
		t.Fatalf("publish: head=%d err=%v", head, err)
	}
	var sv repo.CaseSetVersionRow
	if err := db.Where("set_id = ? and version = 1", setID).First(&sv).Error; err != nil {
		t.Fatalf("snapshot row: %v", err)
	}
	var snap setSnapshot
	if err := json.Unmarshal(sv.Snapshot, &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Cases) != 1 {
		t.Fatalf("published snapshot must exclude DRAFT cases, got %d", len(snap.Cases))
	}
	// 无新提交再发布 → 明确拒绝。
	if _, err := eng.Publish(ctx, setID, nil, false); err != ErrPublishNoChanges {
		t.Fatalf("expected ErrPublishNoChanges, got %v", err)
	}
	// 集合状态 DRAFT → ACTIVE。
	set, _ := repo.NewCaseSetRepository(db).Get(ctx, setID)
	if set.HeadVersion != 1 || set.Status != "ACTIVE" || set.LastPublishedCommitSeq != set.CommitSeq {
		t.Fatalf("set after publish: %+v", set)
	}
}

func TestCaseCommitBlockedSet(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	sets := repo.NewCaseSetRepository(db)
	ctx := context.Background()
	if err := sets.AcquireBlocking(ctx, setID, "IMPORTING", "task-1"); err != nil {
		t.Fatal(err)
	}
	// 二次抢占必须失败（原子互斥）。
	if err := sets.AcquireBlocking(ctx, setID, "REVIEW_ACTIVATING", "task-2"); err != repo.ErrCaseSetBlockingConflict {
		t.Fatalf("expected blocking conflict, got %v", err)
	}
	eng := &CaseCommitEngine{DB: db}
	if _, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: sampleData("x")}}}); err != repo.ErrCaseSetBlocked {
		t.Fatalf("commit on blocked set must fail, got %v", err)
	}
	if err := sets.ReleaseBlocking(ctx, setID, "task-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Commit(ctx, CommitInput{SetID: setID, Source: "MANUAL",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: sampleData("解除后可写")}}}); err != nil {
		t.Fatalf("commit after release: %v", err)
	}
}

func asCommitConflicts(err error, target **ErrCommitConflicts) bool {
	for err != nil {
		if e, ok := err.(*ErrCommitConflicts); ok {
			*target = e
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// TestCaseCommitNewGroupsClosure 验证依赖闭包：提交同时创建分组并把临时 id 替换为真实 id（§5.3）。
func TestCaseCommitNewGroupsClosure(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	eng := &CaseCommitEngine{DB: db}

	parentTemp, childTemp := "tmp-g1", "tmp-g2"
	res, err := eng.Commit(context.Background(), CommitInput{
		SetID: setID, Source: "MANUAL",
		NewGroups: []CommitNewGroup{
			{TempID: parentTemp, Name: "登录"},
			{TempID: childTemp, Name: "密码登录", ParentID: &parentTemp},
		},
		Ops: []CaseWriteOp{{Op: CaseOpCreate, GroupID: &childTemp, Data: sampleData("新组内用例")}},
	})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if len(res.Created) != 1 {
		t.Fatalf("created = %v", res.Created)
	}
	groups, err := repo.NewCaseRepository(db).ListGroups(context.Background(), setID)
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups = %d, err=%v", len(groups), err)
	}
	byName := map[string]repo.CaseGroupRow{}
	for _, g := range groups {
		byName[g.Name] = g
	}
	child, ok := byName["密码登录"]
	if !ok || child.ParentID == nil || *child.ParentID != byName["登录"].ID {
		t.Fatalf("child group parent not remapped: %+v", child)
	}
	caseRow, err := repo.NewCaseRepository(db).Get(context.Background(), res.Created[0])
	if err != nil {
		t.Fatalf("case: %v", err)
	}
	if caseRow.GroupID == nil || *caseRow.GroupID != child.ID {
		t.Fatalf("case group_id = %v, want %s", caseRow.GroupID, child.ID)
	}
	var logCount int64
	if err := db.Table("case_set_structure_log").Where("set_id = ?", setID).Count(&logCount).Error; err != nil || logCount != 1 {
		t.Fatalf("structure log = %d, err=%v", logCount, err)
	}
}

// TestCaseCommitTagsPolicy 标签解析（#99）：缺省 PENDING_REVIEW 下未知标签以 PENDING 新建并绑定；
// REJECT 策略下未知标签转冲突整体回滚。
func TestCaseCommitTagsPolicy(t *testing.T) {
	db := caseTestDB(t)
	setID := newCaseFixture(t, db)
	var set repo.CaseSetRow
	if err := db.Where("id = ?", setID).First(&set).Error; err != nil {
		t.Fatalf("set: %v", err)
	}
	eng := &CaseCommitEngine{DB: db}

	data := sampleData("带标签用例")
	data.Tags = []string{"闪兑", "回归"}
	res, err := eng.Commit(context.Background(), CommitInput{
		SetID: setID, Source: "MANUAL", BusinessID: set.BusinessID,
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: data}},
	})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	caseID := res.Created[0]
	if got := len(res.PendingTags[caseID]); got != 2 {
		t.Fatalf("pending tags = %v", res.PendingTags)
	}
	names, err := loadCaseTagNames(db, []string{caseID})
	if err != nil || len(names[caseID]) != 2 {
		t.Fatalf("bindings = %v, err=%v", names, err)
	}
	var pendingCount int64
	if err := db.Model(&repo.CaseTagRow{}).
		Where("business_id = ? and status = 'PENDING'", set.BusinessID).Count(&pendingCount).Error; err != nil || pendingCount != 2 {
		t.Fatalf("pending tag rows = %d, err=%v", pendingCount, err)
	}

	// REJECT：新未知标签 → TAG_UNKNOWN 冲突，整体回滚。
	data2 := sampleData("拒绝标签用例")
	data2.Tags = []string{"不存在的标签"}
	_, err = eng.Commit(context.Background(), CommitInput{
		SetID: setID, Source: "MANUAL", BusinessID: set.BusinessID, UnknownTagPolicy: "REJECT",
		Ops: []CaseWriteOp{{Op: CaseOpCreate, Data: data2}},
	})
	var conflictErr *ErrCommitConflicts
	if !errors.As(err, &conflictErr) || conflictErr.Conflicts[0].Kind != ConflictTagUnknown {
		t.Fatalf("want TAG_UNKNOWN conflict, got %v", err)
	}
}
