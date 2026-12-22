package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"testing"
)

type accessTaskStore struct{ model.WorkItemsModel }

func (accessTaskStore) FindOne(context.Context, string) (*model.WorkItems, error) {
	return &model.WorkItems{Id: "task", RequirementId: "req", WorkItemType: "requirement", AssigneeUserId: sql.NullString{String: "other", Valid: true}}, nil
}

type accessRequirementStore struct{ model.RequirementsModel }

func (accessRequirementStore) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: "req", Status: "IN_PROGRESS", CreatedBy: sql.NullString{String: "user", Valid: true}, Extra: "{}"}, nil
}
func TestWorkflowTaskAccessHTTPContract(t *testing.T) {
	for _, linked := range []bool{true, false} {
		t.Run(map[bool]string{true: "denied", false: "ordinary"}[linked], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			orm, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			sc := &svc.ServiceContext{DefaultDB: orm}
			sc.WorkItemsModel = accessTaskStore{}
			sc.RequirementsModel = accessRequirementStore{}
			id := "11111111-1111-4111-8111-111111111111"
			pub := ""
			if linked {
				pub = "pub"
			}
			mock.ExpectQuery("SELECT COALESCE.*workflow_publication_id.*FROM work_items").WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"publication_id"}).AddRow(pub))
			r := httptest.NewRequest("GET", "/api/work-items/"+id+"/workflow", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "user"))
			r = pathvar.WithVars(r, map[string]string{"id": id})
			w := httptest.NewRecorder()
			WorkflowExecutionHandler(sc, "task")(w, r)
			var body struct {
				Data struct {
					Access struct {
						HasWorkflow bool `json:"hasWorkflow"`
						Allowed     bool `json:"allowed"`
					} `json:"access"`
					Publication any `json:"publication"`
					Instance    any `json:"instance"`
				} `json:"data"`
			}
			if err = json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || body.Data.Access.HasWorkflow != linked || body.Data.Access.Allowed == linked || body.Data.Publication != nil || body.Data.Instance != nil {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
