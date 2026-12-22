package model

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestUpdateFilterOnlyUsesCompareAndSwap(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	queryViewModel := NewQueryViewModel(sqlx.NewSqlConnFromDB(db))
	query := `update "public"."query_views" set filter = $3::jsonb where id = $1 and deleted_at is null and filter = $2::jsonb`
	mock.ExpectExec(regexp.QuoteMeta(query)).
		WithArgs("view-1", `{"field":"project","value":["old"]}`, `{"field":"project","value":["old"],"dicts":{"old":"旧项目"}}`).
		WillReturnResult(sqlmock.NewResult(0, 1))

	updated, err := queryViewModel.UpdateFilterOnly(
		context.Background(),
		"view-1",
		`{"field":"project","value":["old"]}`,
		`{"field":"project","value":["old"],"dicts":{"old":"旧项目"}}`,
	)
	if err != nil || !updated {
		t.Fatalf("updated=%v err=%v", updated, err)
	}

	mock.ExpectExec(regexp.QuoteMeta(query)).
		WithArgs("view-1", `{"field":"project","value":["old"]}`, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0))
	updated, err = queryViewModel.UpdateFilterOnly(
		context.Background(),
		"view-1",
		`{"field":"project","value":["old"]}`,
		`{"field":"project","value":["old"],"dicts":{"old":"旧项目"}}`,
	)
	if err != nil || updated {
		t.Fatalf("concurrent update should not be overwritten: updated=%v err=%v", updated, err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBuildQueryViewListWhereCanExcludeResourceCalendarViews(t *testing.T) {
	whereSQL, args := buildQueryViewListWhere(QueryViewListFilter{
		ExcludedEntity: "schedule",
		SpaceID:        "space-1",
		Keyword:        "支付",
	})
	if !regexp.MustCompile(`entity <> \$1`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want excluded entity filter", whereSQL)
	}
	if len(args) != 3 || args[0] != "schedule" || args[1] != "space-1" || args[2] != "%支付%" {
		t.Fatalf("args = %#v", args)
	}
}

func TestBuildQueryViewListWhereWithAliasPrefixesColumns(t *testing.T) {
	whereSQL, args := buildQueryViewListWhereWithAlias(QueryViewListFilter{
		Entity:  "schedule",
		SpaceID: "space-1",
	}, "qv")
	if !regexp.MustCompile(`qv\.entity = \$1`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want aliased entity filter", whereSQL)
	}
	if !regexp.MustCompile(`qv\.space_id = \$2`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want aliased space filter", whereSQL)
	}
	if len(args) != 2 || args[0] != "schedule" || args[1] != "space-1" {
		t.Fatalf("args = %#v", args)
	}
}

func TestQueryViewListOrdersPinnedViewsFirstWhenPinnedByUserIDProvided(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	queryViewModel := NewQueryViewModel(sqlx.NewSqlConnFromDB(db))
	listQuery := `(?s)select[\s\S]*left join "public"\."user_view_pins" uvp[\s\S]*order by \(uvp\.pinned_at is not null\) desc, uvp\.pinned_at desc nulls last, qv\.updated_at desc[\s\S]*limit 10 offset 0`
	countQuery := `select count\(\*\) from "public"\."query_views"`

	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery(listQuery).
		WithArgs("schedule", "space-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "entity", "scope", "visibility", "space_id",
			"filter", "group_by", "sort", "columns", "fixed_left", "page_size",
			"created_by", "created_at", "updated_at", "deleted_at",
		}).AddRow(
			"view-1", "Pinned", "schedule", "space", "all", "space-1",
			"{}", "{}", "{}", "{}", "null", 20,
			"user-1", now, now, nil,
		))
	mock.ExpectQuery(countQuery).
		WithArgs("schedule", "space-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	rows, total, err := queryViewModel.List(context.Background(), QueryViewListFilter{
		Entity:         "schedule",
		SpaceID:        "space-1",
		PinnedByUserID: "user-1",
		Page:           1,
		PageSize:       10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0].Id != "view-1" {
		t.Fatalf("rows=%#v total=%d err=%v", rows, total, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// REQ-5209 / 安全扫描（低危）：可读视图集合为**空**时整段可见性条件被跳过，退化成无过滤。
//
// 根因链：普通用户走 query_view_logic.go 的 resolveReadableViewIDs，它只返回
// query_view_members 里**显式授权**过的视图 ID；一个从没被授权过任何视图的普通用户
// 拿到的是空切片，于是这里 `len(filter.ReadableViewIDs) > 0` 为 false，
// `created_by = me OR visibility = 'all'` 这段**一起**被跳过，SQL 里只剩 space/entity 过滤——
// 该空间下所有人的私有视图全部可见。渗透测试正是用一个零授权账号无参调用拿到全量列表的。
//
// 修法：分支键改用 ReadableOwnerID 是否为空。可读 ID 集合为空只该少拼 `id in (...)` 这一段，
// 不该把「自己创建的 OR 公开的」也一并丢掉。
//
// 这四个用例断言的是**拼出来的 SQL 形状与占位符编号**，不是函数返回值是否非空——
// 纯函数「跑通了」挡不住 SQL 少一段条件。
func TestBuildQueryViewListWhereKeepsVisibilityWhenReadableViewIDsEmpty(t *testing.T) {
	whereSQL, args := buildQueryViewListWhere(QueryViewListFilter{
		SpaceID:         "space-1",
		ReadableOwnerID: "user-1",
		ReadableViewIDs: nil, // 零授权用户：一条显式授权都没有
	})
	if !regexp.MustCompile(`\(created_by = \$2 OR visibility = 'all'\)`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want owner-or-public visibility clause even with empty readable set", whereSQL)
	}
	if regexp.MustCompile(`id in \(`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want no empty `id in ()` fragment", whereSQL)
	}
	if len(args) != 2 || args[0] != "space-1" || args[1] != "user-1" {
		t.Fatalf("args = %#v", args)
	}
}

func TestBuildQueryViewListWhereKeepsAllThreeBranchesWhenReadableViewIDsPresent(t *testing.T) {
	whereSQL, args := buildQueryViewListWhere(QueryViewListFilter{
		SpaceID:         "space-1",
		ReadableOwnerID: "user-1",
		ReadableViewIDs: []string{"view-a", "view-b"},
	})
	want := regexp.MustCompile(`\(created_by = \$2 OR visibility = 'all' OR id in \(\$3,\$4\)\)`)
	if !want.MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want all three visibility branches with contiguous placeholders", whereSQL)
	}
	if len(args) != 4 || args[1] != "user-1" || args[2] != "view-a" || args[3] != "view-b" {
		t.Fatalf("args = %#v", args)
	}
}

func TestBuildQueryViewListWhereMineTabIgnoresVisibilityClause(t *testing.T) {
	// tab=mine 严格只查自己创建的，不该混入公开视图。
	whereSQL, args := buildQueryViewListWhere(QueryViewListFilter{
		SpaceID:         "space-1",
		CreatedBy:       "user-1",
		ReadableOwnerID: "user-1",
		ReadableViewIDs: []string{"view-a"},
	})
	if !regexp.MustCompile(`created_by = \$2`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want created_by filter", whereSQL)
	}
	if regexp.MustCompile(`visibility = 'all'`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want no visibility clause on tab=mine", whereSQL)
	}
	if len(args) != 2 || args[1] != "user-1" {
		t.Fatalf("args = %#v", args)
	}
}

func TestBuildQueryViewListWhereSystemAdminHasNoVisibilityClause(t *testing.T) {
	// 系统管理员：调用方两个字段都不设，SQL 里不该出现任何可见性收敛。
	whereSQL, args := buildQueryViewListWhere(QueryViewListFilter{SpaceID: "space-1"})
	if regexp.MustCompile(`visibility = 'all'|created_by = |id in \(`).MatchString(whereSQL) {
		t.Fatalf("whereSQL = %q, want no visibility clause for system admin", whereSQL)
	}
	if len(args) != 1 || args[0] != "space-1" {
		t.Fatalf("args = %#v", args)
	}
}
