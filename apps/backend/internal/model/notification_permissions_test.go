package model

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"testing"
)

func TestNotificationPermissionProjection(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn := sqlx.NewSqlConnFromDB(db)
	ctx := context.Background()
	mock.ExpectQuery(`select id, business_id, lead_business_id, project_id from .*requirements.*id in.*deleted_at is null`).WithArgs("r").WillReturnRows(sqlmock.NewRows([]string{"id", "business_id", "lead_business_id", "project_id"}).AddRow("r", "biz", nil, "p"))
	reqs, err := NewRequirementsModel(conn).(*customRequirementsModel).FindNotificationPermissionRows(ctx, []string{"r"})
	if err != nil || len(reqs) != 1 || reqs[0].BusinessId.String != "biz" || reqs[0].ProjectId.String != "p" || reqs[0].Title != "" {
		t.Fatal(reqs, err)
	}
	mock.ExpectQuery(`select id, requirement_id, assignee_user_id, created_by from .*work_items.*deleted_at is null`).WithArgs("t").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "assignee_user_id", "created_by"}).AddRow("t", "", "me", nil))
	tasks, err := NewWorkItemsModel(conn).(*customWorkItemsModel).FindNotificationPermissionRows(ctx, []string{"t"})
	if err != nil || len(tasks) != 1 || tasks[0].AssigneeUserId.String != "me" || tasks[0].RequirementId != "" {
		t.Fatal(tasks, err)
	}
	mock.ExpectQuery(`select id, requirement_id, project_id, primary_business_id from .*bugs.*deleted_at is null`).WithArgs("b").WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "project_id", "primary_business_id"}).AddRow("b", "r", "p", "biz"))
	bugs, err := NewBugsModel(conn).(*customBugsModel).FindNotificationPermissionRows(ctx, []string{"b"})
	if err != nil || len(bugs) != 1 || bugs[0].PrimaryBusinessId != "biz" {
		t.Fatal(bugs, err)
	}
	mock.ExpectQuery(`select id, owner_user_id from .*projects.*deleted_at is null`).WithArgs("p").WillReturnRows(sqlmock.NewRows([]string{"id", "owner_user_id"}).AddRow("p", "me"))
	projects, err := NewProjectsModel(conn).(*customProjectsModel).FindNotificationPermissionRows(ctx, []string{"p"})
	if err != nil || len(projects) != 1 || projects[0].OwnerUserId.String != "me" {
		t.Fatal(projects, err)
	}
	if _, err := NewProjectsModel(conn).(*customProjectsModel).FindNotificationPermissionRows(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
