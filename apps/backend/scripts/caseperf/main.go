// case-perf 用例管理平台后端性能基线（技术方案 §12，按 2026-10-21 确认规模）：
//
//	1000 条导入（按条数分块 ≤500，≤2 块）≤30s 且单块集合锁 ≤2s；
//	publish 1000 条 ≤3s；changes P95 ≤500ms；graph 读取参考值。
//
// 用法（指向可丢弃的测试库，禁止生产/共享环境）：
//
//	CASE_POSTGRES_TEST_DSN='host=127.0.0.1 port=5432 dbname=case_mgmt_test sslmode=disable' \
//	  go run ./scripts/test/case-perf
package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func main() {
	dsn := os.Getenv("CASE_POSTGRES_TEST_DSN")
	if dsn == "" {
		fmt.Println("CASE_POSTGRES_TEST_DSN 未设置，跳过（仅限可丢弃测试库）")
		return
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Discard})
	must(err)
	ctx := context.Background()

	// 固定夹具。
	space, biz := uuid.NewString(), uuid.NewString()
	must(db.Exec(`insert into spaces(id, name) values (?, 'perf')`, space).Error)
	must(db.Exec(`insert into business(id, name) values (?, 'perf')`, biz).Error)
	modules := repo.NewCaseModuleRepository(db)
	mod, err := modules.EnsureSystemDefault(ctx, space, biz, "REQUIREMENT", "")
	must(err)
	set := &repo.CaseSetRow{SpaceID: space, BusinessID: biz, ModuleID: mod.ID,
		CatalogType: "REQUIREMENT", Name: "perf-" + uuid.NewString()[:8],
		Status: "DRAFT", EffectiveReviewStatus: "NONE", Version: 1, NextDisplayNo: 1}
	must(repo.NewCaseSetRepository(db).Create(ctx, set))
	eng := &logic.CaseCommitEngine{DB: db}

	// 1000 条导入：两块 ×500（模拟导入 confirm 的分块路径）。
	mkOps := func(start, n int) []logic.CaseWriteOp {
		ops := make([]logic.CaseWriteOp, 0, n)
		for i := 0; i < n; i++ {
			ops = append(ops, logic.CaseWriteOp{Op: logic.CaseOpCreate, Data: casemerge.CaseData{
				Title:        fmt.Sprintf("perf 用例 %04d", start+i),
				Precondition: "已登录",
				Steps: []casemerge.Step{
					{SID: "s1", Step: "打开页面并等待首屏", Expected: "页面加载完成"},
					{SID: "s2", Step: "执行目标操作", Expected: "结果与预期一致"},
				},
				Level: "P2", TestObject: "UI", TestType: "正常流程",
				CustomFields: map[string]string{},
			}})
		}
		return ops
	}
	importStart := time.Now()
	var chunkDur []time.Duration
	for chunk := 0; chunk < 2; chunk++ {
		cs := time.Now()
		_, err := eng.Commit(ctx, logic.CommitInput{SetID: set.ID, Source: "IMPORT",
			Ops: mkOps(chunk*500, 500), BusinessID: biz})
		must(err)
		chunkDur = append(chunkDur, time.Since(cs))
	}
	importTotal := time.Since(importStart)

	// publish 1000 条。
	pubStart := time.Now()
	_, err = eng.Publish(ctx, set.ID, nil, false)
	must(err)
	pubDur := time.Since(pubStart)

	// changes P95（50 次）。
	caseRepo := repo.NewCaseRepository(db)
	var changeDur []time.Duration
	for i := 0; i < 50; i++ {
		cs := time.Now()
		_, _, err := caseRepo.ListCommitsSince(ctx, set.ID, 0, 500)
		must(err)
		changeDur = append(changeDur, time.Since(cs))
	}
	sort.Slice(changeDur, func(i, j int) bool { return changeDur[i] < changeDur[j] })
	changesP95 := changeDur[47]

	// graph 全量读取参考值（1000 条 + 标签联查）。
	gs := time.Now()
	rows, err := caseRepo.ListBySet(ctx, set.ID)
	must(err)
	graphDur := time.Since(gs)

	fmt.Printf("规模: %d 条\n", len(rows))
	fmt.Printf("导入 1000 条（2×500 分块）: 总 %v（阈值 30s）; 单块 %v / %v（阈值单块锁 2s）\n",
		importTotal.Round(time.Millisecond), chunkDur[0].Round(time.Millisecond), chunkDur[1].Round(time.Millisecond))
	fmt.Printf("publish 1000 条: %v（阈值 3s）\n", pubDur.Round(time.Millisecond))
	fmt.Printf("changes P95: %v（阈值 500ms）\n", changesP95.Round(time.Millisecond))
	fmt.Printf("graph 全量行读取: %v（参考值）\n", graphDur.Round(time.Millisecond))
	pass := importTotal <= 30*time.Second && chunkDur[0] <= 2*time.Second && chunkDur[1] <= 2*time.Second &&
		pubDur <= 3*time.Second && changesP95 <= 500*time.Millisecond
	if pass {
		fmt.Println("基线: PASS")
	} else {
		fmt.Println("基线: FAIL")
		os.Exit(1)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}
