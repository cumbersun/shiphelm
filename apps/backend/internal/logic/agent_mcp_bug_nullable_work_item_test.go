package logic

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
)

type bugReadAssigneeUsers struct{ model.UsersModel }

func (bugReadAssigneeUsers) FindByIDs(context.Context, []string) ([]*model.Users, error) {
	return []*model.Users{{Id: "user-1", Username: "Bug assignee"}}, nil
}

func (bugReadAssigneeUsers) FindOne(context.Context, string) (*model.Users, error) {
	return &model.Users{Id: "user-1", Username: "Bug assignee"}, nil
}

func nullNodeBugWorkItemRows() *sqlmock.Rows {
	columns := strings.Split("id,requirement_id,requirement_node_id,source_work_item_id,work_item_type,title,description,assignee_user_id,status,release_tag,planned_start_at,planned_end_at,estimate_days,started_at,completed_at,extra,created_at,updated_at,created_by,updated_by,deleted_at,task_kind,task_sub_type,review_result,source_task_rule_key", ",")
	now := time.Now()
	return sqlmock.NewRows(columns).AddRow("work-1", "", nil, nil, "bug", "Fix bug", "", "user-1", "pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil)
}

func TestBugReadSearchKeepsAssigneeWithNullWorkItemNode(t *testing.T) {
	l, mock, cleanup := newAgentNodeSQLTestLogic(t)
	defer cleanup()
	l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
	l.svcCtx.BugsModel = &bugReadPageModel{rows: []*model.Bugs{{Id: "bug-1", BugNo: "BUG-1", Title: "Bug with standalone work item", Status: "new", Severity: "major"}}}
	l.svcCtx.UsersModel = bugReadAssigneeUsers{}
	mock.ExpectQuery(`(?is)select bwi\.bug_id, bwi\.work_item_id from .*bug_work_items.*`).WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "work_item_id"}).AddRow("bug-1", "work-1"))
	mock.ExpectQuery(`(?is)select .* from "public"\."work_items" where id in \(\$1\) and deleted_at is null`).WithArgs("work-1").
		WillReturnRows(nullNodeBugWorkItemRows())
	result, err := l.SearchBugs(&types.AgentBugSearchRequest{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if result.Page != 1 || result.PageSize != 50 || result.Total != 125 || result.OpenCount != 100 || len(result.Items) != 1 {
		t.Fatalf("page lost: %+v", result)
	}
	item := result.Items[0]
	if item.ID != "bug-1" || len(item.Assignees) != 1 || item.Assignees[0].UserId != "user-1" || item.Assignees[0].UserName != "Bug assignee" {
		t.Fatalf("bug or assignee lost: %+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type bugReadAssignedRelations struct{ bugReadRelations }

func TestOrdinaryBugSearchKeepsScopeWithNullWorkItemNode(t *testing.T) {
	for _, paged := range []bool{false, true} {
		name := "unpaged"
		if paged {
			name = "paged"
		}
		t.Run(name, func(t *testing.T) {
			l, mock, cleanup := newAgentNodeSQLTestLogic(t)
			defer cleanup()
			l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"business-own"}})
			m := &bugReadPageModel{rows: []*model.Bugs{{Id: "bug-1", BugNo: "BUG-1", Title: "Bug with standalone work item", Status: "new", Severity: "major"}}}
			l.svcCtx.BugsModel = m
			l.svcCtx.UsersModel = bugReadAssigneeUsers{}
			mock.ExpectQuery(`(?is)select bwi\.bug_id, bwi\.work_item_id from .*bug_work_items.*`).WithArgs("bug-1").
				WillReturnRows(sqlmock.NewRows([]string{"bug_id", "work_item_id"}).AddRow("bug-1", "work-1"))
			mock.ExpectQuery(`(?is)select .* from "public"\."work_items" where id in \(\$1\) and deleted_at is null`).WithArgs("work-1").
				WillReturnRows(nullNodeBugWorkItemRows())
			req := &types.AgentBugSearchRequest{Keyword: "standalone"}
			if paged {
				req.Page, req.PageSize = 1, 50
			}
			result, err := l.SearchBugs(req)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Items) != 1 || len(result.Items[0].Assignees) != 1 || result.Items[0].Assignees[0].UserId != "user-1" {
				t.Fatalf("ordinary result lost bug/assignee: %+v", result)
			}
			for _, filter := range m.filters {
				if len(filter.BusinessIDs) != 1 || filter.BusinessIDs[0] != "business-own" || filter.CurrentUserID != "actor-1" || filter.Keyword != "standalone" {
					t.Fatalf("ordinary visibility or filter changed: %+v", filter)
				}
			}
			if ctxkey.AgentBugReadAll(l.ctx) {
				t.Fatal("ordinary query gained all-BUG capability")
			}
			if paged {
				if m.limit != 50 || result.Page != 1 || result.PageSize != 50 || result.Total != 125 {
					t.Fatalf("ordinary page changed: %+v", result)
				}
			} else if m.limit != math.MaxInt32 || result.Page != 0 || result.Total != 1 || result.OpenCount != 1 {
				t.Fatalf("ordinary unpaged behavior changed: %+v", result)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func (bugReadAssignedRelations) FindWorkItemIDs(context.Context, string) ([]string, error) {
	return []string{"work-1"}, nil
}

func TestBugReadDetailKeepsAssigneeWithNullWorkItemNode(t *testing.T) {
	l, mock, cleanup := newAgentNodeSQLTestLogic(t)
	defer cleanup()
	l.ctx = ctxkey.WithAgentBugReadAll(l.ctx)
	const id = "11111111-1111-4111-8111-111111111111"
	l.svcCtx.BugsModel = &bugReadPageModel{rows: []*model.Bugs{{Id: id, BugNo: "BUG-1", Title: "Bug with standalone work item"}}}
	l.svcCtx.UsersModel = bugReadAssigneeUsers{}
	l.svcCtx.BugWorkItemsModel = bugReadAssignedRelations{}
	l.svcCtx.BugBusinessModel = bugReadRelations{}
	l.svcCtx.AttachmentsModel = nil
	l.svcCtx.BugTagRepo = nil
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs("work-1").WillReturnRows(nullNodeBugWorkItemRows())
	result, err := l.GetBugDetail(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Assignees) != 1 || result.Assignees[0].UserId != "user-1" || result.Assignees[0].UserName != "Bug assignee" {
		t.Fatalf("detail silently lost assignee: %+v", result.Assignees)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
