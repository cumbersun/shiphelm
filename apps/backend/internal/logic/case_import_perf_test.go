package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// sqlCountLogger 统计经 GORM 执行的 SQL 条数（每条语句回调一次 Trace）。
type sqlCountLogger struct {
	logger.Interface
	n int64
}

func (l *sqlCountLogger) LogMode(logger.LogLevel) logger.Interface { return l }
func (l *sqlCountLogger) Trace(context.Context, time.Time, func() (string, int64), error) {
	atomic.AddInt64(&l.n, 1)
}

// seedImportPreviewBatch 直接落一批 PREVIEW 态导入条目（绕过解析器，便于带标签与两级分组）。
func seedImportPreviewBatch(t *testing.T, db *gorm.DB, f *caseAPIFixture, set *types.CaseSetItem, prefix string, total int) string {
	t.Helper()
	batch := repo.CaseImportBatchRow{
		SetID: &set.ID, Source: "MARKDOWN", Mode: "DRY_RUN", Status: "PREVIEW",
		Stats:  []byte(fmt.Sprintf(`{"kind":"case_design","total":%d,"created":%d,"conflict":0,"pending_fix":0}`, total, total)),
		Target: []byte(`{}`), CreatedBy: &f.uid,
	}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("batch: %v", err)
	}
	items := make([]repo.CaseImportItemRow, 0, total)
	for i := 0; i < total; i++ {
		data := casemerge.CaseData{
			Title: fmt.Sprintf("%s 导入用例 %03d", prefix, i), Precondition: "已登录",
			Steps: []casemerge.Step{{Step: "打开页面", Expected: "加载完成"}, {Step: "点击按钮", Expected: "弹窗出现"}},
			Level: "P1", TestObject: "UI", TestType: "正常流程", CustomFields: map[string]string{},
			Tags: []string{fmt.Sprintf("%s标签%d", prefix, i%5), prefix + "回归"},
		}
		parsed, _ := json.Marshal(map[string]any{
			"group_path": []string{"模块甲", fmt.Sprintf("子模块%d", i%3)},
			"data":       data,
		})
		items = append(items, repo.CaseImportItemRow{BatchID: batch.ID, Idx: i,
			ExternalID: fmt.Sprintf("TC_%s_%03d", prefix, i), Parsed: parsed, Result: "CREATED", Warnings: []byte(`[]`)})
	}
	if err := db.CreateInBatches(items, 200).Error; err != nil {
		t.Fatalf("items: %v", err)
	}
	return batch.ID
}

// 回归（导入性能）：确认导入执行的 SQL 条数必须与用例条数无关。
// 改造前每条用例 6 条语句（insert cases / case_versions / case_commit_cases、update review_state、
// delete case_tag_bindings、update case_import_items），99 条共 630 条，本地到测试库 65ms/往返即 62s。
// 改造后引擎 CREATE 分支集中落盘、评审重算集合化、标签批量解析、条目回填单语句：
// 10 条与 99 条执行的 SQL 条数相等，并设一个粗护栏上限。
func TestCaseImportConfirmStatementCount(t *testing.T) {
	db := caseTestDB(t)
	counter := &sqlCountLogger{Interface: logger.Default.LogMode(logger.Silent)}
	countDB := db.Session(&gorm.Session{Logger: counter})
	f := newCaseAPIFixture(t, countDB)

	run := func(prefix string, total int) int64 {
		set := f.createSet(t, "导入性能集合-"+prefix)
		batchID := seedImportPreviewBatch(t, db, f, set, prefix, total)
		atomic.StoreInt64(&counter.n, 0)
		resp, cerr := CaseImportConfirm(f.ctx, f.svcCtx, batchID)
		stmts := atomic.LoadInt64(&counter.n)
		if cerr != nil {
			t.Fatalf("confirm %s: %v", prefix, cerr)
		}
		if resp.Status != "DONE" || resp.Created != total {
			t.Fatalf("confirm %s = %+v", prefix, resp)
		}
		rows, _ := f.svcCtx.CaseRepo.ListBySet(f.ctx, set.ID)
		if len(rows) != total {
			t.Fatalf("%s cases = %d", prefix, len(rows))
		}
		groups, _ := f.svcCtx.CaseRepo.ListGroups(f.ctx, set.ID)
		if len(groups) != 4 { // 模块甲 + 子模块0/1/2
			t.Fatalf("%s groups = %d", prefix, len(groups))
		}
		var bindings, versions, linked int64
		db.Raw(`select count(*) from case_tag_bindings b join cases c on c.id = b.case_id where c.set_id = ?`, set.ID).Scan(&bindings)
		db.Raw(`select count(*) from case_versions v join cases c on c.id = v.case_id where c.set_id = ?`, set.ID).Scan(&versions)
		db.Model(&repo.CaseImportItemRow{}).Where("batch_id = ? and case_id is not null", batchID).Count(&linked)
		if bindings != int64(total*2) || versions != int64(total) || linked != int64(total) {
			t.Fatalf("%s bindings=%d versions=%d linked=%d, want %d/%d/%d", prefix, bindings, versions, linked, total*2, total, total)
		}
		return stmts
	}
	small := run("S", 10)
	large := run("L", 99)
	t.Logf("confirm SQL statements: 10 cases = %d, 99 cases = %d", small, large)
	if small != large {
		t.Fatalf("SQL statements: 10 cases = %d, 99 cases = %d, want equal (与条数无关)", small, large)
	}
	const maxStatements = 60
	if large > maxStatements {
		t.Fatalf("confirm executed %d SQL statements, want <= %d", large, maxStatements)
	}
}
