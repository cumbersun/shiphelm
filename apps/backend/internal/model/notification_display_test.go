package model

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"testing"
)

func TestNotificationDisplayProjection(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn := sqlx.NewSqlConnFromDB(db)
	ctx := context.Background()
	reqs, ok := NewRequirementsModel(conn).(interface {
		FindNotificationDisplayRows(context.Context, []string) ([]*Requirements, error)
	})
	if !ok {
		t.Fatal("missing notification display projection")
	}
	mock.ExpectQuery(`select id, business_id, lead_business_id, project_id, title, requirement_no from .*requirements.*id in.*deleted_at is null`).WithArgs("r").WillReturnRows(sqlmock.NewRows([]string{"id", "business_id", "lead_business_id", "project_id", "title", "requirement_no"}).AddRow("r", nil, "lead", "p", "需求", "REQ-1"))
	rr, err := reqs.FindNotificationDisplayRows(ctx, []string{"r"})
	if err != nil || len(rr) != 1 || rr[0].Title != "需求" || rr[0].RequirementNo != "REQ-1" || rr[0].LeadBusinessId.String != "lead" || rr[0].Description != "" {
		t.Fatal(rr, err)
	}
	tasks, ok := NewWorkItemsModel(conn).(interface {
		FindNotificationTaskRows(context.Context, []string) ([]*WorkItems, map[string]string, error)
	})
	if !ok {
		t.Fatal("missing combined task projection")
	}
	mock.ExpectQuery(`select id, requirement_id, assignee_user_id, created_by, title, work_item_no from .*work_items.*deleted_at is null`).WithArgs("t").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "assignee_user_id", "created_by", "title", "work_item_no"}).AddRow("t", "", "me", nil, "任务", "WI-1"))
	tr, numbers, err := tasks.FindNotificationTaskRows(ctx, []string{"t"})
	if err != nil || len(tr) != 1 || tr[0].Title != "任务" || tr[0].AssigneeUserId.String != "me" || numbers["t"] != "WI-1" {
		t.Fatal(tr, numbers, err)
	}
	mock.ExpectQuery(`select id, requirement_id, assignee_user_id, created_by, title, work_item_no from .*work_items.*deleted_at is null`).WithArgs("nullable").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "assignee_user_id", "created_by", "title", "work_item_no"}).AddRow("nullable", "", nil, nil, "任务", nil))
	_, numbers, err = tasks.FindNotificationTaskRows(ctx, []string{"nullable"})
	if err != nil || numbers["nullable"] != "" {
		t.Fatal(numbers, err)
	}
	bugs, ok := NewBugsModel(conn).(interface {
		FindNotificationDisplayRows(context.Context, []string) ([]*Bugs, error)
	})
	if !ok {
		t.Fatal("missing bug projection")
	}
	mock.ExpectQuery(`select id, requirement_id, project_id, primary_business_id, assignee_user_id, title, bug_no from .*bugs.*deleted_at is null`).WithArgs("b").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "project_id", "primary_business_id", "assignee_user_id", "title", "bug_no"}).AddRow("b", nil, nil, "biz", nil, "bug", "BUG-1"))
	br, err := bugs.FindNotificationDisplayRows(ctx, []string{"b"})
	if err != nil || len(br) != 1 || br[0].BugNo != "BUG-1" || br[0].PrimaryBusinessId != "biz" {
		t.Fatal(br, err)
	}
	projects, ok := NewProjectsModel(conn).(interface {
		FindNotificationDisplayRows(context.Context, []string) ([]*Projects, error)
	})
	if !ok {
		t.Fatal("missing project projection")
	}
	mock.ExpectQuery(`select id, owner_user_id, name, project_key from .*projects.*deleted_at is null`).WithArgs("p").WillReturnRows(sqlmock.NewRows([]string{"id", "owner_user_id", "name", "project_key"}).AddRow("p", "me", "项目", "P-1"))
	pr, err := projects.FindNotificationDisplayRows(ctx, []string{"p"})
	if err != nil || len(pr) != 1 || pr[0].Name != "项目" || pr[0].ProjectKey != "P-1" {
		t.Fatal(pr, err)
	}
	if _, err = projects.FindNotificationDisplayRows(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err = tasks.FindNotificationTaskRows(ctx, nil); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`select id, owner_user_id`).WithArgs("bad").WillReturnError(errors.New("offline"))
	if _, err = projects.FindNotificationDisplayRows(ctx, []string{"bad"}); err == nil {
		t.Fatal("database failure hidden")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
