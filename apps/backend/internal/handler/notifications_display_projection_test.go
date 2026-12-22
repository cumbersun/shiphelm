package handler

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"reflect"
	"testing"
)

type displayRequirements struct {
	*batchRequirementsModel
	calls int
}

func (m *displayRequirements) FindNotificationDisplayRows(_ context.Context, ids []string) ([]*model.Requirements, error) {
	m.calls++
	rows := []*model.Requirements{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			rows = append(rows, &model.Requirements{Id: r.Id, BusinessId: r.BusinessId, LeadBusinessId: r.LeadBusinessId, ProjectId: r.ProjectId, Title: r.Title, RequirementNo: r.RequirementNo})
		}
	}
	return rows, nil
}

type displayTasks struct {
	*batchWorkItemsModel
	calls int
}

func (m *displayTasks) FindNotificationTaskRows(_ context.Context, ids []string) ([]*model.WorkItems, map[string]string, error) {
	m.calls++
	rows := []*model.WorkItems{}
	numbers := map[string]string{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			rows = append(rows, &model.WorkItems{Id: r.Id, RequirementId: r.RequirementId, AssigneeUserId: r.AssigneeUserId, CreatedBy: r.CreatedBy, Title: r.Title})
			numbers[id] = "WI-1"
		}
	}
	return rows, numbers, nil
}

type displayBugs struct {
	*batchBugsModel
	calls int
}

func (m *displayBugs) FindNotificationDisplayRows(_ context.Context, ids []string) ([]*model.Bugs, error) {
	m.calls++
	rows := []*model.Bugs{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			rows = append(rows, &model.Bugs{Id: r.Id, RequirementId: r.RequirementId, ProjectId: r.ProjectId, PrimaryBusinessId: r.PrimaryBusinessId, AssigneeUserId: r.AssigneeUserId, Title: r.Title, BugNo: r.BugNo})
		}
	}
	return rows, nil
}

type displayProjects struct {
	*batchProjectsModel
	calls int
}

func (m *displayProjects) FindNotificationDisplayRows(_ context.Context, ids []string) ([]*model.Projects, error) {
	m.calls++
	rows := []*model.Projects{}
	for _, id := range ids {
		if r := m.rows[id]; r != nil {
			rows = append(rows, &model.Projects{Id: r.Id, OwnerUserId: r.OwnerUserId, Name: r.Name, ProjectKey: r.ProjectKey})
		}
	}
	return rows, nil
}

func TestNotificationDisplayPreservesPermissionsAndHydration(t *testing.T) {
	str := func(v string) sql.NullString { return sql.NullString{String: v, Valid: true} }
	req := &batchRequirementsModel{rows: map[string]*model.Requirements{"r": {Id: "r", BusinessId: str("biz"), ProjectId: str("p"), Title: "需求", RequirementNo: "REQ-1", Description: "large body"}}}
	task := &batchWorkItemsModel{rows: map[string]*model.WorkItems{"t": {Id: "t", RequirementId: "r", Title: "任务"}}}
	bug := &batchBugsModel{rows: map[string]*model.Bugs{"b": {Id: "b", RequirementId: str("r"), Title: "bug", BugNo: "BUG-1"}}}
	project := &batchProjectsModel{rows: map[string]*model.Projects{"p": {Id: "p", OwnerUserId: str("me"), Name: "项目", ProjectKey: "P-1"}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "me")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
	groups := []notifications.Group{{ID: "r", ObjectType: "requirement", ObjectID: "r"}, {ID: "t", ObjectType: "task", ObjectID: "t"}, {ID: "b", ObjectType: "bug", ObjectID: "b"}, {ID: "p", ObjectType: "project", ObjectID: "p"}, {ID: "missing", ObjectType: "requirement", ObjectID: "missing"}}
	s := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: req, WorkItemsModel: task, BugsModel: bug, ProjectsModel: project}}
	full, err := notificationVisible(ctx, s, groups)
	if err != nil {
		t.Fatal(err)
	}
	for i := range full {
		if full[i].ObjectType == "task" {
			full[i].ObjectNo = "WI-1"
		}
	}
	dr, dt, db, dp := &displayRequirements{batchRequirementsModel: req}, &displayTasks{batchWorkItemsModel: task}, &displayBugs{batchBugsModel: bug}, &displayProjects{batchProjectsModel: project}
	s.RequirementsModel = dr
	s.WorkItemsModel = dt
	s.BugsModel = db
	s.ProjectsModel = dp
	light, err := notificationVisible(ctx, s, groups)
	if err != nil || !reflect.DeepEqual(full, light) {
		t.Fatal(full, light, err)
	}
	if dr.calls != 1 || dt.calls != 1 || db.calls != 1 || dp.calls != 1 {
		t.Fatal("duplicate projection reads", dr.calls, dt.calls, db.calls, dp.calls)
	}
	if req.findByIDsCalls != 1 || task.findByIDsCalls != 1 || bug.findByIDsCalls != 1 || project.findByIDsCalls != 1 {
		t.Fatal("display fetched full rows")
	}
	revoked := context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{})
	next, err := notificationVisible(revoked, s, groups)
	if err != nil || len(next) != 1 || next[0].ID != "p" {
		t.Fatal("permission revocation", next, err)
	}
	delete(req.rows, "r")
	next, err = notificationVisible(ctx, s, groups)
	if err != nil || len(next) != 1 || next[0].ID != "p" {
		t.Fatal("deleted object", next, err)
	}
}
