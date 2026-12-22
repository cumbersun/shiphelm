package handler

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"reflect"
	"testing"
)

func TestNotificationSummaryVisibilityParityWithoutDisplayQueries(t *testing.T) {
	reqs := &batchRequirementsModel{rows: map[string]*model.Requirements{"r": {Id: "r", Title: "需求", BusinessId: sql.NullString{String: "biz", Valid: true}, ProjectId: sql.NullString{String: "p", Valid: true}}}}
	tasks := &batchWorkItemsModel{rows: map[string]*model.WorkItems{"t": {Id: "t", Title: "任务", RequirementId: "r"}}}
	projects := &batchProjectsModel{rows: map[string]*model.Projects{"p": {Id: "p", Name: "项目", OwnerUserId: sql.NullString{String: "me", Valid: true}}}}
	bugs := &batchBugsModel{rows: map[string]*model.Bugs{"b": {Id: "b", Title: "Bug", RequirementId: sql.NullString{String: "r", Valid: true}}}}
	s := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: reqs, WorkItemsModel: tasks, ProjectsModel: projects, BugsModel: bugs}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "me")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
	groups := []notifications.Group{{ID: "g1", ObjectType: "requirement", ObjectID: "r", Version: "4", UnreadVersion: "4"}, {ID: "g2", ObjectType: "task", ObjectID: "t", Version: "3"}, {ID: "g3", ObjectType: "bug", ObjectID: "b", Version: "2"}, {ID: "g4", ObjectType: "project", ObjectID: "p", Version: "1"}, {ID: "hidden", ObjectType: "requirement", ObjectID: "deleted"}}
	full, err := notificationVisible(ctx, s, groups)
	if err != nil {
		t.Fatal(err)
	}
	if reqs.findByIDsCalls != 1 || tasks.findByIDsCalls != 1 || projects.findByIDsCalls != 1 || bugs.findByIDsCalls != 1 {
		t.Fatalf("list repeated permission/display queries: requirements=%d tasks=%d projects=%d bugs=%d", reqs.findByIDsCalls, tasks.findByIDsCalls, projects.findByIDsCalls, bugs.findByIDsCalls)
	}
	reqs.findByIDsCalls = 0
	tasks.findByIDsCalls = 0
	projects.findByIDsCalls = 0
	bugs.findByIDsCalls = 0
	summary, err := notificationVisibleForSummary(ctx, s, groups)
	if err != nil {
		t.Fatal(err)
	}
	ids := func(gs []notifications.Group) []string {
		out := []string{}
		for _, g := range gs {
			out = append(out, g.ID)
		}
		return out
	}
	if len(summary) != 4 || !reflect.DeepEqual(ids(full), ids(summary)) || notificationRevision(full) != notificationRevision(summary) {
		t.Fatalf("visibility/revision changed: %v / %v", ids(full), ids(summary))
	}
	if reqs.findByIDsCalls != 1 || tasks.findByIDsCalls != 1 || projects.findByIDsCalls != 1 || bugs.findByIDsCalls != 1 {
		t.Fatalf("summary repeated display queries: requirements=%d tasks=%d projects=%d bugs=%d", reqs.findByIDsCalls, tasks.findByIDsCalls, projects.findByIDsCalls, bugs.findByIDsCalls)
	}
	for _, g := range summary {
		if g.ObjectTitle != "" {
			t.Fatal("summary hydrated display metadata")
		}
	}
	// Permission revocation is evaluated on every call, never served from cached counts.
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{})
	summary, err = notificationVisibleForSummary(ctx, s, groups)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids(summary), []string{"g4"}) {
		t.Fatal("revoked access leaked into summary", ids(summary))
	}
}

func TestNotificationSummaryRespectsExcludedSpaceAndQueryFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "excluded", true: "database failure"}[fail], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			pg, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			s := &svc.ServiceContext{DefaultDB: pg, Config: config.Config{Workbench: config.WorkbenchConf{ExcludedSpaceIDs: []string{"excluded"}}}, ModelStores: svc.ModelStores{
				RequirementsModel: &batchRequirementsModel{rows: map[string]*model.Requirements{"r": {Id: "r", BusinessId: sql.NullString{String: "biz", Valid: true}, ProjectId: sql.NullString{String: "p", Valid: true}}}},
				ProjectsModel:     &batchProjectsModel{rows: map[string]*model.Projects{"p": {Id: "p"}}},
			}}
			ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
			q := mock.ExpectQuery(`SELECT id, space_id FROM "projects"`).WithArgs("p")
			if fail {
				q.WillReturnError(sql.ErrConnDone)
			} else {
				q.WillReturnRows(sqlmock.NewRows([]string{"id", "space_id"}).AddRow("p", "excluded"))
			}
			groups, err := notificationVisibleForSummary(ctx, s, []notifications.Group{{ID: "g", ObjectType: "requirement", ObjectID: "r"}})
			if (err != nil) != fail || len(groups) != 0 {
				t.Fatalf("groups=%+v err=%v", groups, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
