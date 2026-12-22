package handler

import (
	"context"
	"database/sql"
	"errors"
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
	"time"
)

type summaryRequirements struct {
	*batchRequirementsModel
	projected int
}

func (m *summaryRequirements) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*model.Requirements, error) {
	m.projected++
	out := []*model.Requirements{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			out = append(out, &model.Requirements{Id: r.Id, BusinessId: r.BusinessId, LeadBusinessId: r.LeadBusinessId, ProjectId: r.ProjectId})
		}
	}
	return out, nil
}

type summaryTasks struct {
	*batchWorkItemsModel
	projected int
	gate      func(context.Context) error
}

func (m *summaryTasks) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*model.WorkItems, error) {
	m.projected++
	if m.gate != nil {
		if err := m.gate(ctx); err != nil {
			return nil, err
		}
	}
	out := []*model.WorkItems{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			out = append(out, &model.WorkItems{Id: r.Id, RequirementId: r.RequirementId, AssigneeUserId: r.AssigneeUserId, CreatedBy: r.CreatedBy})
		}
	}
	return out, nil
}

type summaryBugs struct {
	*batchBugsModel
	projected int
	gate      func(context.Context) error
}

func (m *summaryBugs) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*model.Bugs, error) {
	m.projected++
	if m.gate != nil {
		if err := m.gate(ctx); err != nil {
			return nil, err
		}
	}
	out := []*model.Bugs{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			out = append(out, &model.Bugs{Id: r.Id, RequirementId: r.RequirementId, ProjectId: r.ProjectId, PrimaryBusinessId: r.PrimaryBusinessId})
		}
	}
	return out, nil
}

type summaryProjects struct {
	*batchProjectsModel
	projected int
}

func (m *summaryProjects) FindNotificationPermissionRows(ctx context.Context, ids []string) ([]*model.Projects, error) {
	m.projected++
	out := []*model.Projects{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			out = append(out, &model.Projects{Id: r.Id, OwnerUserId: r.OwnerUserId})
		}
	}
	return out, nil
}

func TestNotificationSummaryProjectionPreservesPermissionsAndExclusion(t *testing.T) {
	for _, excluded := range []bool{false, true} {
		t.Run(map[bool]string{false: "normal", true: "excluded space"}[excluded], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			pg, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			str := func(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
			reqs := &summaryRequirements{batchRequirementsModel: &batchRequirementsModel{rows: map[string]*model.Requirements{"r": {Id: "r", Title: "private title", BusinessId: str("biz"), ProjectId: str("p")}}}}
			tasks := &summaryTasks{batchWorkItemsModel: &batchWorkItemsModel{rows: map[string]*model.WorkItems{"t": {Id: "t", Title: "task", RequirementId: "r"}}}}
			bugs := &summaryBugs{batchBugsModel: &batchBugsModel{rows: map[string]*model.Bugs{"b": {Id: "b", RequirementId: str("r"), ProjectId: str("p")}}}}
			projects := &summaryProjects{batchProjectsModel: &batchProjectsModel{rows: map[string]*model.Projects{"p": {Id: "p", Name: "project", OwnerUserId: str("me")}}}}
			s := &svc.ServiceContext{DefaultDB: pg, ModelStores: svc.ModelStores{RequirementsModel: reqs, WorkItemsModel: tasks, BugsModel: bugs, ProjectsModel: projects}}
			if excluded {
				s.Config = config.Config{Workbench: config.WorkbenchConf{ExcludedSpaceIDs: []string{"excluded"}}}
				for i := 0; i < 2; i++ {
					mock.ExpectQuery(`SELECT id, space_id FROM "projects"`).WithArgs("p").WillReturnRows(sqlmock.NewRows([]string{"id", "space_id"}).AddRow("p", "excluded"))
				}
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "me")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
			groups := []notifications.Group{{ID: "r", ObjectType: "requirement", ObjectID: "r", Version: "1"}, {ID: "t", ObjectType: "task", ObjectID: "t", Version: "2"}, {ID: "b", ObjectType: "bug", ObjectID: "b", Version: "3"}, {ID: "p", ObjectType: "project", ObjectID: "p", Version: "4"}, {ID: "deleted", ObjectType: "requirement", ObjectID: "deleted"}}
			if !excluded {
				mock.ExpectQuery(`SELECT id, work_item_no FROM "work_items"`).WithArgs("t").WillReturnRows(sqlmock.NewRows([]string{"id", "work_item_no"}).AddRow("t", "WI-1"))
			}
			full, err := notificationVisible(ctx, s, groups)
			if err != nil {
				t.Fatal(err)
			}
			light, err := notificationVisibleForSummary(ctx, s, groups)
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
			if !reflect.DeepEqual(ids(full), ids(light)) || notificationRevision(full) != notificationRevision(light) {
				t.Fatal(full, light)
			}
			if reqs.projected != 1 || tasks.projected != 1 || bugs.projected != 1 || projects.projected != 1 {
				t.Fatal("summary did not use projections")
			}
			if reqs.findByIDsCalls != 1 || tasks.findByIDsCalls != 1 || bugs.findByIDsCalls != 1 || projects.findByIDsCalls != 1 {
				t.Fatal("summary read full objects")
			}
			if !excluded {
				// Every new summary owns a new reader; do not retain permission
				// projections across revocation or deletion.
				s.DefaultDB = nil
				revoked := context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{})
				next, err := notificationVisibleForSummary(revoked, s, groups)
				if err != nil || !reflect.DeepEqual(ids(next), []string{"p"}) {
					t.Fatal("revoked permissions retained", next, err)
				}
				delete(reqs.rows, "r")
				next, err = notificationVisibleForSummary(ctx, s, groups)
				if err != nil || !reflect.DeepEqual(ids(next), []string{"p"}) {
					t.Fatal("deleted object retained", next, err)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestNotificationSummaryPrefetchOverlapsAndPropagatesFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	taskStarted, bugStarted := make(chan struct{}), make(chan struct{})
	tasks := &summaryTasks{batchWorkItemsModel: &batchWorkItemsModel{}, gate: func(ctx context.Context) error {
		close(taskStarted)
		select {
		case <-bugStarted:
			return errors.New("task store offline")
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	bugs := &summaryBugs{batchBugsModel: &batchBugsModel{}, gate: func(ctx context.Context) error {
		close(bugStarted)
		select {
		case <-taskStarted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	reader := &workbenchObjectReader{service: &svc.ServiceContext{ModelStores: svc.ModelStores{WorkItemsModel: tasks, BugsModel: bugs}}, permissionOnly: true}
	err := reader.prefetchSummary(ctx, []notifications.Group{{ObjectType: "task", ObjectID: "t"}, {ObjectType: "bug", ObjectID: "b"}})
	if err == nil || err.Error() != "task store offline" {
		t.Fatal("must overlap reads and propagate failure", err)
	}
}
