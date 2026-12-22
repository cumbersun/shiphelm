package model

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestEscapeILIKEPrefix(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"abc", "abc"},
		{"a%b_c", `a~%b~_c`},
		{`a~b`, `a~~b`},
		{`a\b`, `a\b`},
		{"", ""},
	}
	for _, tc := range cases {
		if got := escapeILIKEPrefix(tc.in); got != tc.want {
			t.Fatalf("escapeILIKEPrefix(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildDirectoryWhereSearchesDepartmentByKeyword(t *testing.T) {
	where, args := (&customUsersModel{}).buildDirectoryWhere(DirectoryUsersParams{Keyword: "qc"})

	if !strings.Contains(where, "coalesce(u.department, '') ilike") {
		t.Fatalf("expected keyword search to include department, got %s", where)
	}
	if len(args) != 3 {
		t.Fatalf("args len = %d, want 3", len(args))
	}
	if args[0] != "qc%" {
		t.Fatalf("user prefix arg = %v, want qc%%", args[0])
	}
	if args[1] != "qc%" {
		t.Fatalf("user key prefix arg = %v, want qc%%", args[1])
	}
	if args[2] != "%qc%" {
		t.Fatalf("department contains arg = %v, want %%qc%%", args[2])
	}
}

func TestBuildDirectoryWhereSupportsLiteralSubstringMode(t *testing.T) {
	where, args := (&customUsersModel{}).buildDirectoryWhere(DirectoryUsersParams{
		Keyword:         `Li%_Ming`,
		KeywordContains: true,
	})

	if strings.Count(where, "escape '~'") != 3 {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 3 || args[0] != `%Li~%~_Ming%` || args[1] != `%Li~%~_Ming%` || args[2] != `%Li~%~_Ming%` {
		t.Fatalf("args=%v", args)
	}
}

func TestBuildDirectoryWhereSupportsExactUserMode(t *testing.T) {
	where, args := (&customUsersModel{}).buildDirectoryWhere(DirectoryUsersParams{
		Keyword:      `项目经理-%_PM`,
		KeywordExact: true,
	})

	if strings.Contains(where, "department") || strings.Count(where, "escape '~'") != 2 {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 2 || args[0] != `项目经理-~%~_PM` || args[1] != `项目经理-~%~_PM` {
		t.Fatalf("args=%v", args)
	}
}

func TestBuildDirectoryWhereScopesUsersBySpaceMembership(t *testing.T) {
	where, args := (&customUsersModel{}).buildDirectoryWhere(DirectoryUsersParams{
		SpaceIDs: []string{"space-1", "space-2"},
	})

	if !strings.Contains(where, "user_group_members ugm") || !strings.Contains(where, "ug.space_id in ($1,$2)") {
		t.Fatalf("where=%s", where)
	}
	if len(args) != 2 || args[0] != "space-1" || args[1] != "space-2" {
		t.Fatalf("args=%v", args)
	}
}

func TestDirectoryUsersKeywordQueryExecutesWithStatusAndPagination(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	model := NewUsersModel(sqlx.NewSqlConnFromDB(db))
	params := DirectoryUsersParams{
		Status:  "ACTIVE",
		Keyword: "qc",
		Offset:  0,
		Limit:   50,
	}

	mock.ExpectQuery(regexp.QuoteMeta("select count(*)::bigint from users u")).
		WithArgs("ACTIVE", "qc%", "qc%", "%qc%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	if _, err := model.CountDirectoryUsers(context.Background(), params); err != nil {
		t.Fatalf("CountDirectoryUsers() error = %v", err)
	}

	mock.ExpectQuery(regexp.QuoteMeta("select u.id, u.user_key")).
		WithArgs("ACTIVE", "qc%", "qc%", "%qc%", 50, 0).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_key", "username", "department", "status", "last_login_at",
			"created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra", "roles_json",
		}))
	if _, err := model.FindDirectoryUsers(context.Background(), params); err != nil {
		t.Fatalf("FindDirectoryUsers() error = %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}
