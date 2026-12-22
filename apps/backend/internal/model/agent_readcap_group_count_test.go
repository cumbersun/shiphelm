package model

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// REQ-3774 G-2 R8 的分组计数。
//
// 这一组测试全部盯着**拼出来的 SQL 本身**，不是纯函数的输入输出：
// 2026-09-11 test 实测炸在 "operator does not exist: uuid = character varying"——
// 当时统计逻辑的单测全绿，因为它们只覆盖了聚合构造函数，碰不到 SQL 拼接这一层。

// requirements.id 是 uuid，work_items.requirement_id 是 varchar，
// join 少了 ::text 就是运行时 42883。三处 priority join 共用同一份写法。
func TestWorkItemsPriorityJoinCastsRequirementUUIDToText(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewWorkItemsModel(sqlx.NewSqlConnFromDB(db))
	filter := WorkItemsFilter{RequirementID: "req-1", AgentPriority: "P1"}

	mock.ExpectQuery(regexp.QuoteMeta("join requirements r on r.id::text = wi.requirement_id")).
		WithArgs("req-1", "P1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	if _, err := model.Count(context.Background(), filter); err != nil {
		t.Fatalf("Count: %v", err)
	}

	mock.ExpectQuery(regexp.QuoteMeta("join requirements r on r.id::text = wi.requirement_id")).
		WithArgs("req-1", "P1").WillReturnRows(sqlmock.NewRows([]string{"status", "priority", "count"}).AddRow("pending", "P1", 3))
	rows, err := model.CountGrouped(context.Background(), filter)
	if err != nil {
		t.Fatalf("CountGrouped: %v", err)
	}
	if len(rows) != 1 || rows[0].Status != "pending" || rows[0].Count != 3 {
		t.Fatalf("rows=%+v", rows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 分组计数与列表用同一份 where，且优先级口径与 AgentPriority 过滤一致——
// 两边不一致，summary 的 total 就会和列表的 total 对不上。
func TestWorkItemsCountGroupedSharesWhereAndPriorityExpression(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewWorkItemsModel(sqlx.NewSqlConnFromDB(db))

	mock.ExpectQuery(`(?is)select wi\.status as status,.*agent_fields,priority.*count\(\*\) as count.*group by wi\.status,.*agent_fields,priority`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"status", "priority", "count"}).AddRow("completed", "P0", 2))
	rows, err := model.CountGrouped(context.Background(), WorkItemsFilter{AssigneeUserID: "user-1"})
	if err != nil {
		t.Fatalf("CountGrouped: %v", err)
	}
	if len(rows) != 1 || rows[0].Priority != "P0" {
		t.Fatalf("rows=%+v", rows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// Bug 的分组计数走 SQL GROUP BY，不再把命中的全部行拉回内存数——
// test 上「我创建的 Bug」命中 891 条，内存分组等于为了数个数传回 891 条完整记录。
func TestBugsCountGroupedUsesDatabaseGroupBy(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	model := NewBugsModel(sqlx.NewSqlConnFromDB(db))

	mock.ExpectQuery(`(?is)select b\.status as status, b\.severity as severity, count\(\*\) as count from .*group by b\.status, b\.severity`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"status", "severity", "count"}).
			AddRow("new", "major", 2).AddRow("closed", "minor", 1))
	rows, err := model.CountGrouped(context.Background(), BugsFilter{RequirementId: "req-1"})
	if err != nil {
		t.Fatalf("CountGrouped: %v", err)
	}
	if len(rows) != 2 || rows[0].Count != 2 || rows[1].Severity != "minor" {
		t.Fatalf("rows=%+v", rows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 需要业务线 JOIN 时按 DISTINCT 计数，与 FindList 的 total 口径一致，
// 否则一条 Bug 挂多条业务线会被数成多条。
func TestBugsCountGroupedCountsDistinctWhenBusinessJoined(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// buildCountGroupedQuery 要用到 m.table，得走真正的构造函数，不能用零值实例。
	model := NewBugsModel(sqlx.NewSqlConnFromDB(db)).(*customBugsModel)

	filter := BugsFilter{BusinessIDs: []string{"biz-1"}, CurrentUserID: "user-1"}
	if _, _, needBusinessJoin := model.buildWhere(filter); !needBusinessJoin {
		t.Fatal("前置：这组过滤条件应当触发业务线 JOIN")
	}
	query, _ := model.buildCountGroupedQuery(filter)

	for _, fragment := range []string{
		"count(DISTINCT b.id) as count",
		"LEFT JOIN bug_business bb ON b.id = bb.bug_id",
		"group by b.status, b.severity",
	} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("query=%s missing %q", query, fragment)
		}
	}

	// 不触发业务线 JOIN 时退回普通计数，不做多余的 DISTINCT。
	plain, _ := model.buildCountGroupedQuery(BugsFilter{RequirementId: "req-1"})
	if strings.Contains(plain, "DISTINCT") || strings.Contains(plain, "bug_business") {
		t.Fatalf("plain=%s", plain)
	}
	if !strings.Contains(plain, "count(*) as count") {
		t.Fatalf("plain=%s", plain)
	}
}
