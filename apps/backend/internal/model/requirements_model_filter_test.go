package model

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequirementsResolveQueryUsesBoundedLiteralDatabaseFilter(t *testing.T) {
	where, args, _ := (&customRequirementsModel{}).buildWhere(RequirementsFilter{
		RequirementID: "requirement-1",
		ResolveQuery:  `Lark%_meeting`,
	})

	for _, clause := range []string{
		"r.id = $1",
		"r.title ILIKE $2 ESCAPE '~'",
		"lower(trim(r.id::text)) = lower(trim($3))",
		"r.requirement_no ILIKE $4 ESCAPE '~'",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("where=%s missing %q", where, clause)
		}
	}
	if len(args) != 4 || args[0] != "requirement-1" || args[1] != `%Lark~%~_meeting%` || args[2] != `Lark%_meeting` || args[3] != `%Lark~%~_meeting%` {
		t.Fatalf("args=%v", args)
	}
}

func TestRequirementsResolveQueryWithoutJoinDoesNotUseDistinct(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(
		func(_ string, actual string) error {
			normalized := strings.ToLower(strings.Join(strings.Fields(actual), " "))
			if strings.HasPrefix(normalized, "select distinct ") {
				return fmt.Errorf("resolve query without join must not use SELECT DISTINCT: %s", actual)
			}
			if !strings.Contains(normalized, "r.requirement_no ilike") {
				return fmt.Errorf("resolve query must rank requirement_no with fuzzy: %s", actual)
			}
			if !strings.Contains(normalized, "order by case when") {
				return fmt.Errorf("resolve query must retain match-tier ordering: %s", actual)
			}
			return nil
		},
	)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	requirementsModel := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	mock.ExpectQuery("resolve requirement by name").
		WithArgs("%狼蛛键盘%", "狼蛛键盘", "%狼蛛键盘%").
		WillReturnRows(sqlmock.NewRows(requirementsFieldNames))

	if _, err := requirementsModel.FindList(context.Background(), RequirementsFilter{
		ResolveQuery: "狼蛛键盘",
	}, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
