package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type assignmentProjectStore struct {
	model.ProjectsModel
	project *model.Projects
	err     error
}

func (s *assignmentProjectStore) FindOne(context.Context, string) (*model.Projects, error) {
	return s.project, s.err
}

func TestLegacyRequirementRejectsUnavailableProject(t *testing.T) {
	for _, status := range []string{"closed", "cancelled", "terminated", "completed", "DONE", "deleted"} {
		t.Run(status, func(t *testing.T) {
			project := &model.Projects{Id: "project-1", Status: status}
			if status == "deleted" {
				project.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
			}
			store := &priorityCreateStore{}
			l := NewCreateRequirementLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel: store, ProjectsModel: &assignmentProjectStore{project: project},
			}})
			_, err := l.CreateRequirement(&types.CreateRequirementRequest{ProjectID: project.Id, Title: "Title", Description: "Description"})
			if err == nil || !strings.Contains(err.Error(), "项目") || store.inserted != nil {
				t.Fatalf("unavailable project must reject before insert: err=%v inserted=%v", err, store.inserted)
			}
		})
	}
}

type assignmentRequirementStore struct {
	*lifecycleFormRequirementsModel
}

func (s *assignmentRequirementStore) FindOneForUpdate(ctx context.Context, id string) (*model.Requirements, error) {
	return s.FindOne(ctx, id)
}

func TestRequirementProjectAssignmentPatch(t *testing.T) {
	for _, status := range []string{"closed", "cancelled", "terminated", "completed", "done", "deleted", "executing"} {
		for _, unchanged := range []bool{true, false} {
			name := fmt.Sprintf("%s/unchanged=%v", status, unchanged)
			t.Run(name, func(t *testing.T) {
				l, store := lifecycleFormTestLogic()
				l.svcCtx.RequirementsModel = &assignmentRequirementStore{store}
				project := &model.Projects{Id: "target", Status: status}
				if status == "deleted" {
					project.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
				}
				l.svcCtx.ProjectsModel = &assignmentProjectStore{project: project}
				store.row.ProjectId = sql.NullString{String: "old", Valid: true}
				if unchanged {
					store.row.ProjectId.String = "target"
				}
				target, title := "target", "编辑标题"
				_, err := l.PatchRequirement(store.row.Id, &types.LifecyclePatchRequirementRequest{ProjectID: &target, Title: &title})
				blocked := !unchanged && status != "executing"
				if blocked {
					if err == nil || store.updates != 0 {
						t.Fatalf("must reject reassignment: err=%v updates=%d", err, store.updates)
					}
				} else if err != nil || store.updates != 1 || store.row.Title != title || store.row.ProjectId.String != target {
					t.Fatalf("must preserve history/edit or allow active project: err=%v updates=%d row=%+v", err, store.updates, store.row)
				}
			})
		}
	}
}

func TestRequirementProjectAssignmentSQLContract(t *testing.T) {
	for _, tc := range []struct {
		name, status                    string
		deleted, missing, fail, wantErr bool
	}{
		{name: "active", status: "executing"},
		{name: "pending closure", status: "pending_closure"},
		{name: "closed", status: "closed", wantErr: true},
		{name: "cancelled", status: "cancelled", wantErr: true},
		{name: "terminated", status: "terminated", wantErr: true},
		{name: "deleted", status: "executing", deleted: true, wantErr: true},
		{name: "missing", missing: true, wantErr: true},
		{name: "database failure", fail: true, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, cleanup := newPlaceholderGuardDB(t)
			defer cleanup()
			rows := sqlmock.NewRows([]string{"status", "deleted"})
			if !tc.missing {
				rows.AddRow(tc.status, tc.deleted)
			}
			query := mock.ExpectQuery(`SELECT status, deleted_at IS NOT NULL AS deleted FROM projects WHERE id = \$1 FOR SHARE`).WithArgs("target")
			if tc.fail {
				query.WillReturnError(errors.New("storage unavailable"))
			} else {
				query.WillReturnRows(rows)
			}
			l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
			err := l.validateRequirementProjectAssignment("old", "target")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
			if err := l.validateRequirementProjectAssignment("target", "target"); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRequirementProjectAssignmentReplacementRejectsBeforeTerminating(t *testing.T) {
	for _, status := range []string{"closed", "cancelled", "terminated", "deleted"} {
		t.Run(status, func(t *testing.T) {
			l, store := lifecycleFormTestLogic()
			ctx := context.WithValue(l.ctx, ctxkey.UserIDKey, "actor")
			store.row.ProjectId = sql.NullString{String: "target", Valid: true}
			project := &model.Projects{Id: "target", Status: status}
			if status == "deleted" {
				project.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
			}
			l.svcCtx.ProjectsModel = &assignmentProjectStore{project: project}
			_, _, _, err := NewTerminateAndCreateLogic(ctx, l.svcCtx).TerminateAndCreate(store.row.Id, "替换需求")
			if err == nil || !strings.Contains(err.Error(), "项目") || store.updates != 0 || store.row.Status != "ACTIVE" {
				t.Fatalf("replacement must reject without terminating history: err=%v updates=%d", err, store.updates)
			}
		})
	}
}

type assignmentTemplateRepo struct {
	repo.RequirementTemplateRepository
}

func (*assignmentTemplateRepo) FindDefaultPublished(context.Context) (*repo.RequirementTemplate, error) {
	return &repo.RequirementTemplate{RequirementTemplateSummary: repo.RequirementTemplateSummary{ID: "template", TemplateKey: "STANDARD", Status: "PUBLISHED"}}, nil
}

func TestRequirementProjectAssignmentLifecycleCreate(t *testing.T) {
	for _, status := range []string{"closed", "cancelled", "terminated", "completed", "done", "deleted"} {
		t.Run(status, func(t *testing.T) {
			project := &model.Projects{Id: "target", Status: status}
			if status == "deleted" {
				project.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
			}
			store := &priorityCreateStore{}
			l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel: store, ProjectsModel: &assignmentProjectStore{project: project}, RequirementTemplateRepo: &assignmentTemplateRepo{},
			}})
			_, err := l.CreateRequirement(&types.LifecycleCreateRequirementRequest{ProjectID: "target", Title: "新需求"})
			if err == nil || !strings.Contains(err.Error(), "项目") || store.inserted != nil {
				t.Fatalf("must reject lifecycle create: err=%v inserted=%v", err, store.inserted)
			}
		})
	}
}
