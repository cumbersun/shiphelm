package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type deleteRequirementTasks struct {
	model.RequirementTasksModel
	running int64
	err     error
}

func (m *deleteRequirementTasks) Count(_ context.Context, filter model.RequirementTasksFilter) (int64, error) {
	if filter.RequirementID != "req-1" || filter.Status != "running" {
		panic("incorrect execution filter")
	}
	return m.running, m.err
}

type deleteRequirements struct{ replacementRequirementsModel }

func (m *deleteRequirements) FindOneForUpdate(ctx context.Context, id string) (*model.Requirements, error) {
	return m.FindOne(ctx, id)
}

func TestRequirementDelete(t *testing.T) {
	for _, tc := range []struct {
		name, actor, status, wantError string
		permissions                    map[string]interface{}
		running                        int64
		deleted                        bool
		countError                     error
	}{
		{name: "system administrator", actor: "admin", permissions: map[string]interface{}{"is_system_admin": true}},
		{name: "space administrator", actor: "admin", permissions: map[string]interface{}{"is_space_admin": true, "managed_space_ids": []string{"space-1"}}},
		{name: "creator denied", actor: "creator", wantError: "permission"},
		{name: "ordinary member denied", actor: "member", wantError: "permission"},
		{name: "other space denied", actor: "admin", permissions: map[string]interface{}{"is_space_admin": true, "managed_space_ids": []string{"space-2"}}, wantError: "permission"},
		{name: "visible space is not managed", actor: "admin", permissions: map[string]interface{}{"is_space_admin": true, "authorized_space_ids": []string{"space-1"}}, wantError: "permission"},
		{name: "completed allowed", actor: "admin", status: "DONE", permissions: map[string]interface{}{"is_system_admin": true}},
		{name: "terminated allowed", actor: "admin", status: "TERMINATED", permissions: map[string]interface{}{"is_system_admin": true}},
		{name: "running execution rejected", actor: "admin", running: 1, permissions: map[string]interface{}{"is_system_admin": true}, wantError: "该需求有正在执行的任务，请先停止执行后再删除"},
		{name: "execution lookup failure", actor: "admin", countError: errors.New("execution lookup failed"), permissions: map[string]interface{}{"is_system_admin": true}, wantError: "execution lookup failed"},
		{name: "already deleted", actor: "admin", deleted: true, permissions: map[string]interface{}{"is_system_admin": true}, wantError: "requirement not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := &deleteRequirements{replacementRequirementsModel{rows: map[string]*model.Requirements{
				"req-1": {Id: "req-1", Title: "Delete test", Status: tc.status, Extra: "{}", CreatedBy: nullableStringFromRaw("creator"), DeletedAt: sql.NullTime{Time: time.Now(), Valid: tc.deleted}},
			}}}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.actor)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, tc.permissions)
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel: rows, RequirementTasksModel: &deleteRequirementTasks{running: tc.running, err: tc.countError},
				RequirementPhasesModel: &replacementPhasesModel{}, RequirementNodesModel: &replacementNodesModel{}, UsersModel: &replacementUsersModel{},
			}}
			logic := NewLifecycleAPILogic(ctx, service)
			callbacks := []func(*LifecycleAPILogic){}
			logic.afterCommit = &callbacks // isolate external notification delivery
			result, err := logic.DeleteRequirement("req-1")
			if tc.wantError != "" {
				if tc.wantError == "permission" {
					if !errors.Is(err, ErrPermRequirementDelete) {
						t.Fatalf("want permission rejection, got %v", err)
					}
				} else if err == nil || err.Error() != tc.wantError {
					t.Fatalf("want %q, got %v", tc.wantError, err)
				}
				if rows.rows["req-1"].DeletedAt.Valid != tc.deleted || len(callbacks) != 0 {
					t.Fatal("rejected delete produced side effects")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.ID != "req-1" || !rows.rows["req-1"].DeletedAt.Valid || rows.rows["req-1"].UpdatedBy.String != tc.actor {
				t.Fatalf("delete was not persisted with actor: %+v", rows.rows["req-1"])
			}
			callbacksBefore := len(callbacks)
			if _, err := logic.DeleteRequirement("req-1"); err == nil || err.Error() != "requirement not found" {
				t.Fatalf("repeat delete must return not found: %v", err)
			}
			if len(callbacks) != callbacksBefore {
				t.Fatal("repeat delete emitted notifications")
			}
		})
	}
}

type deletedRequirementWorkItems struct{ model.WorkItemsModel }

func (*deletedRequirementWorkItems) FindOne(context.Context, string) (*model.WorkItems, error) {
	return &model.WorkItems{Id: "work-1", RequirementId: "req-1"}, nil
}
func TestDeleteRequirementSoftDeletesBusinessLines(t *testing.T) {
	db := openTerminateBusinessLineDB(t, true)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	if err := model.ReplaceRequirementBusinessLines(ctx, db, "req-1", "init-biz", "lead-biz", []string{"collab-biz"}); err != nil {
		t.Fatal(err)
	}
	if err := model.ReplaceRequirementBusinessLines(ctx, db, "req-2", "", "other-lead", nil); err != nil {
		t.Fatal(err)
	}
	rows := &deleteRequirements{replacementRequirementsModel{rows: map[string]*model.Requirements{
		"req-1": {Id: "req-1", Title: "Delete test", Status: "ACTIVE", Extra: "{}", CreatedBy: nullableStringFromRaw("creator")},
	}}}
	service := &svc.ServiceContext{
		DefaultDB: db,
		ModelStores: svc.ModelStores{
			RequirementsModel: rows,
		},
	}
	if _, err := NewLifecycleAPILogic(ctx, service).deleteRequirementInTx("req-1"); err != nil {
		t.Fatal(err)
	}
	if !rows.rows["req-1"].DeletedAt.Valid {
		t.Fatal("requirement was not soft-deleted")
	}
	lines, err := model.LoadRequirementBusinessLines(ctx, db, "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if lines.BusinessID != "" || lines.LeadBusinessID != "" || len(lines.BusinessIDs) != 0 {
		t.Fatalf("deleted requirement still has active business lines: %+v", lines)
	}
	var softDeleted int64
	if err := db.Model(&model.RequirementBusinessLine{}).Where("requirement_id = ? AND deleted_at IS NOT NULL", "req-1").Count(&softDeleted).Error; err != nil {
		t.Fatal(err)
	}
	if softDeleted != 3 {
		t.Fatalf("soft-deleted rows = %d, want 3", softDeleted)
	}
	other, err := model.LoadRequirementBusinessLines(ctx, db, "req-2")
	if err != nil {
		t.Fatal(err)
	}
	if other.LeadBusinessID != "other-lead" {
		t.Fatalf("other requirement lead = %q", other.LeadBusinessID)
	}
}

func TestDeletedRequirementRejectsDetailAndTaskPatch(t *testing.T) {
	for _, missing := range []bool{false, true} {
		rows := &replacementRequirementsModel{rows: map[string]*model.Requirements{}}
		if !missing {
			rows.rows["req-1"] = &model.Requirements{Id: "req-1", Status: "ACTIVE", Extra: "{}", DeletedAt: sql.NullTime{Time: time.Now(), Valid: true}}
		}
		service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: rows, WorkItemsModel: &deletedRequirementWorkItems{}}}
		_, err := NewLifecycleAPILogic(context.Background(), service).GetRequirement("req-1")
		if err == nil || err.Error() != "requirement not found" {
			t.Fatalf("deleted detail available: %v", err)
		}
		_, err = NewWorkItemService(context.Background(), service).patchRow("work-1", &types.PatchWorkItemRequest{})
		if err == nil || err.Error() != "requirement not found" {
			t.Fatalf("deleted task mutable: %v", err)
		}
	}
}

func TestWorkItemListParentDeletedDuringRead(t *testing.T) {
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: &replacementRequirementsModel{rows: map[string]*model.Requirements{}},
	}}
	_, err := NewWorkItemService(context.Background(), service).toListItem(&model.WorkItems{Id: "work-1", RequirementId: "req-1", WorkItemType: "requirement"}, nil)
	if !errors.Is(err, ErrWorkItemRequirementNotFound) {
		t.Fatalf("want domain not-found when parent disappears during enrichment, got %v", err)
	}
}
