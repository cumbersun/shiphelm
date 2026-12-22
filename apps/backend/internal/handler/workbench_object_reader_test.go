package handler

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReadBatchOnlyFetchesMissingIDsAndDoesNotRememberFailure(t *testing.T) {
	type row struct{ id string }
	var cache readBatch[*row]
	calls := [][]string{}
	fail := true
	fetch := func(ids []string) ([]*row, error) {
		calls = append(calls, append([]string{}, ids...))
		if fail {
			return nil, errors.New("unavailable")
		}
		out := []*row{nil}
		for _, id := range ids {
			if id != "deleted" {
				out = append(out, &row{id: id})
			}
		}
		return out, nil
	}
	key := func(r *row) string {
		if r == nil {
			return ""
		}
		return r.id
	}
	if _, err := cache.load([]string{"a", "deleted"}, fetch, key); err == nil {
		t.Fatal("error swallowed")
	}
	fail = false
	got, err := cache.load([]string{"a", "deleted", "a", ""}, fetch, key)
	if err != nil || len(got) != 1 || got[0].id != "a" {
		t.Fatal(got, err)
	}
	got, err = cache.load([]string{"deleted", "b", "a"}, fetch, key)
	if err != nil || len(got) != 2 || got[0].id != "b" || got[1].id != "a" {
		t.Fatal(got, err)
	}
	got, err = cache.load([]string{"b"}, fetch, key)
	if err != nil || len(got) != 1 || got[0].id != "b" {
		t.Fatal("leaked other cached rows", got, err)
	}
	if !reflect.DeepEqual(calls, [][]string{{"a", "deleted"}, {"a", "deleted"}, {"b"}}) {
		t.Fatal(calls)
	}
}

func TestNotificationListPermissionsAndPresentationRefreshEachRequest(t *testing.T) {
	null := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
	reqs := &batchRequirementsModel{rows: map[string]*model.Requirements{
		"allowed": {Id: "allowed", Title: "可见需求", BusinessId: null("biz")}, "denied": {Id: "denied", Title: "关联需求"},
	}}
	tasks := &batchWorkItemsModel{rows: map[string]*model.WorkItems{
		"assigned":  {Id: "assigned", Title: "我的任务", RequirementId: "denied", AssigneeUserId: null("me")},
		"created":   {Id: "created", Title: "我创建的任务", RequirementId: "denied", CreatedBy: null("me")},
		"inherited": {Id: "inherited", Title: "业务线任务", RequirementId: "allowed"},
		"hidden":    {Id: "hidden", Title: "隐藏", RequirementId: "denied"},
	}}
	bugs := &batchBugsModel{rows: map[string]*model.Bugs{"business": {Id: "business", Title: "业务线 Bug", PrimaryBusinessId: "biz"}, "related": {Id: "related", Title: "关联 Bug", RequirementId: null("allowed")}, "hidden": {Id: "hidden"}}}
	projects := &batchProjectsModel{rows: map[string]*model.Projects{"owned": {Id: "owned", Name: "我的项目", OwnerUserId: null("me")}, "hidden": {Id: "hidden"}}}
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: reqs, WorkItemsModel: tasks, BugsModel: bugs, ProjectsModel: projects}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "me")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_business_ids": []string{"biz"}})
	groups := []notifications.Group{}
	for typ, ids := range map[string][]string{"requirement": {"allowed", "denied", "deleted"}, "task": {"assigned", "created", "inherited", "hidden", "deleted"}, "bug": {"business", "related", "hidden", "deleted"}, "project": {"owned", "hidden", "deleted"}} {
		for _, id := range ids {
			groups = append(groups, notifications.Group{ID: typ + "/" + id, ObjectType: typ, ObjectID: id})
		}
	}
	full, err := notificationVisible(ctx, service, groups)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, g := range full {
		got[g.ID] = true
	}
	want := map[string]bool{"requirement/allowed": true, "task/assigned": true, "task/created": true, "task/inherited": true, "bug/business": true, "bug/related": true, "project/owned": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("permissions changed: %v", got)
	}
	if reqs.findByIDsCalls != 1 || tasks.findByIDsCalls != 1 || bugs.findByIDsCalls != 1 || projects.findByIDsCalls != 1 {
		t.Fatal("repeated reads")
	}
	// A new request must observe both changed content and revoked assignments.
	tasks.rows["assigned"].AssigneeUserId = null("other")
	reqs.rows["allowed"].Title = "新标题"
	delete(bugs.rows, "related")
	full, err = notificationVisible(ctx, service, groups)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range full {
		if g.ID == "task/assigned" || g.ID == "bug/related" {
			t.Fatal("stale permission or deletion", g.ID)
		}
		if g.ID == "requirement/allowed" && g.ObjectTitle != "新标题" {
			t.Fatal("stale title")
		}
	}
	if reqs.findByIDsCalls != 2 || tasks.findByIDsCalls != 2 || bugs.findByIDsCalls != 2 || projects.findByIDsCalls != 2 {
		t.Fatal("reader reused across requests")
	}

	ctx = context.WithValue(ctx, ctxkey.UserIDKey, "outsider")
	full, err = notificationVisible(ctx, service, groups)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range full {
		if g.ID == "task/created" || g.ID == "project/owned" || g.ID == "task/assigned" {
			t.Fatal("permission crossed users", g.ID)
		}
	}
}

func TestNotificationProjectSpaceSharedBetweenPermissionAndExclusion(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pg, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	projects := &batchProjectsModel{rows: map[string]*model.Projects{"p": {Id: "p", Name: "项目"}}}
	service := &svc.ServiceContext{DefaultDB: pg, Config: config.Config{Workbench: config.WorkbenchConf{ExcludedSpaceIDs: []string{"excluded"}}}, ModelStores: svc.ModelStores{ProjectsModel: projects}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "me")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"visible"}})
	mock.ExpectQuery(`SELECT id, space_id FROM "projects"`).WithArgs("p").WillReturnRows(sqlmock.NewRows([]string{"id", "space_id"}).AddRow("p", "visible"))
	full, err := notificationVisible(ctx, service, []notifications.Group{{ID: "g", ObjectType: "project", ObjectID: "p"}})
	if err != nil || len(full) != 1 || full[0].ObjectTitle != "项目" {
		t.Fatal(full, err)
	}
	if projects.findByIDsCalls != 1 {
		t.Fatal("repeated project query")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type failedNotificationTasks struct{ model.WorkItemsModel }

func (*failedNotificationTasks) FindByIDs(context.Context, []string) ([]*model.WorkItems, error) {
	return nil, sql.ErrConnDone
}
func TestNotificationSharedReadsReturnDatabaseFailure(t *testing.T) {
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{WorkItemsModel: &failedNotificationTasks{}}}
	groups, err := notificationVisible(context.Background(), service, []notifications.Group{{ID: "g", ObjectType: "task", ObjectID: "t"}})
	if !errors.Is(err, sql.ErrConnDone) || groups != nil {
		t.Fatal("database failure concealed", groups, err)
	}
}
