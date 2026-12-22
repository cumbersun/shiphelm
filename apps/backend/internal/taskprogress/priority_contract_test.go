package taskprogress

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestWorkItemContextPreservesPriority(t *testing.T) {
	for _, priority := range []string{"P0", "P1", "P2", "P3"} {
		t.Run(priority, func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			mock.ExpectQuery(regexp.QuoteMeta("COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority', ''), NULLIF(r.priority, ''), 'P3') AS priority")).
				WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "priority", "assignee_user_id"}).AddRow("work-1", priority, "user-1"))
			result, err := NewService(db, nil).GetWorkItemContext(context.Background(), "work-1", "user-1")
			if err != nil {
				t.Fatal(err)
			}
			if result.Priority != priority {
				t.Fatalf("priority=%s, want %s", result.Priority, priority)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// SQL 合约检查：普通工作项没有 agent_fields.priority 时必须继承需求优先级。
// 覆盖单项上下文、需求候选项、工作台，避免 Mock 返回 P1 掩盖查询固定返回 P3。
func TestPrioritySQLInheritsRequirement(t *testing.T) {
	for _, tc := range []struct {
		path, expression string
		count            int
	}{
		{"service.go", "COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority', ''), NULLIF(r.priority, ''), 'P3') AS priority", 2},
		{"../repo/workbench_board_repo.go", "COALESCE(NULLIF(wi.extra->'agent_fields'->>'priority', ''), NULLIF(r.priority, ''), NULLIF(br.priority, ''), 'P3') AS task_priority", 1},
	} {
		t.Run(tc.path, func(t *testing.T) {
			data, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(data), tc.expression); got != tc.count {
				t.Fatalf("priority fallback occurrences = %d, want %d", got, tc.count)
			}
		})
	}
}
