package repo

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// SQL contract at the actual repository boundary: never use a live database.
func TestWorkbenchBugsSQLContract(t *testing.T) {
	matcher := sqlmock.QueryMatcherFunc(func(_ string, actual string) error {
		sql := strings.ToLower(strings.Join(strings.Fields(actual), " "))
		if !regexp.MustCompile(`from "?bugs"? (as )?b\b`).MatchString(sql) {
			return fmt.Errorf("bugs must be the driving table, query=%s", sql)
		}
		for _, fragment := range []string{"exists (", "bug_work_items", "work_items", "assignee_user_id", "b.assignee_user_id", "b.created_by::text =", "b.watchers @> to_jsonb(", "string_agg", "assignee_user_ids", "b.deleted_at is null", "closed_at", "not in", "b.space_id", "left join", "left join lateral (", "left join users u on u.id::text = selected_assignee.user_id", "order by candidate.priority", "limit 1", "requirements"} {
			if !strings.Contains(sql, fragment) {
				return fmt.Errorf("missing Bug visibility predicate %q: %s", fragment, sql)
			}
		}
		if !regexp.MustCompile(`\b\w+\.deleted_at is null`).MatchString(sql[strings.Index(sql, "exists ("):]) {
			return errors.New("EXISTS must exclude deleted work items")
		}
		if !strings.Contains(sql, " or ") {
			return errors.New("single assignee fallback missing")
		}
		if !strings.Contains(sql, ">=") {
			return errors.New("closed Bug completion window missing")
		}
		if !strings.Contains(sql, "b.status") {
			return errors.New("must filter using Bug status")
		}
		if strings.Contains(sql, "task_artifacts") {
			return errors.New("Bug visibility must not use task artifacts")
		}
		return nil
	})
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repository, ok := NewWorkbenchBoardRepository(db, " hidden-space ", "hidden-space").(WorkbenchBoardBugRepository)
	if !ok {
		t.Fatal("workbench repository does not implement independent FindBoardBugs")
	}
	now := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
	rows := sqlmock.NewRows([]string{"id", "bug_id", "bug_status", "bug_severity", "bug_discovery_phase", "assignee_user_id", "assignee_name", "assignee_avatar_url", "assignee_user_ids", "completed_at", "updated_at"}).AddRow("one", "one", "closed", "trivial", "prod", "assigned-user", "经办人", "https://example.com/assignee.png", "assigned-user,u2", now, now)
	mock.ExpectQuery("bug visibility and identity").WillReturnRows(rows)
	got, err := repository.FindBoardBugs(context.Background(), " u ", now.Add(-7*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "one" || got[0].BugID == nil || *got[0].BugID != "one" || got[0].BugStatus == nil || *got[0].BugStatus != "closed" || got[0].BugSeverity == nil || *got[0].BugSeverity != "trivial" || got[0].AssigneeUserID == nil || *got[0].AssigneeUserID != "assigned-user" || got[0].AssigneeName == nil || *got[0].AssigneeName != "经办人" || got[0].AssigneeAvatarURL == nil || *got[0].AssigneeAvatarURL != "https://example.com/assignee.png" || got[0].AssigneeUserIDs != "assigned-user,u2" || got[0].CompletedAt == nil || !got[0].CompletedAt.Equal(now) {
		t.Fatalf("Bug persisted facts lost: %+v", got)
	}
	failure := errors.New("bug query failed")
	mock.ExpectQuery("bug failure").WillReturnError(failure)
	if _, err = repository.FindBoardBugs(context.Background(), "u", now); !errors.Is(err, failure) {
		t.Fatalf("dependency error hidden: %v", err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
