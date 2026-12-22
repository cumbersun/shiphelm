package logic

import (
	"database/sql"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRequirementPatchPreservesHistoricalIteration(t *testing.T) {
	for _, tc := range []struct {
		name, patch, title, summary, iteration string
	}{
		{"title only", `{"title":"New title"}`, "New title", "Old summary", "old-iteration"},
		{"summary only", `{"summary":"New summary"}`, "Old title", "New summary", "old-iteration"},
		{"clear summary", `{"summary":""}`, "Old title", "", "old-iteration"},
		{"same lead business", `{"title":"New title","leadBusinessId":"business"}`, "New title", "Old summary", "old-iteration"},
		{"clear iteration", `{"title":"New title","iterationId":""}`, "New title", "Old summary", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := iterationPatchRequirementStore()
			sc := &svc.ServiceContext{}
			sc.RequirementsModel = store
			sc.BusinessRepo = &reviewConfirmationBusinessRepo{businesses: map[string]repo.BusinessRecord{
				"business": {ID: "business", Name: "Business", IterationMode: "none"},
			}}
			// Ordinary edits must not depend on querying the historical iteration.
			l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
			var patch types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(tc.patch), &patch); err != nil {
				t.Fatal(err)
			}
			out, err := l.PatchRequirement("req", &patch)
			if err != nil {
				t.Fatal(err)
			}
			if store.updates != 1 || store.row.Title != tc.title || store.row.Summary.String != tc.summary || nullableStringOrEmpty(store.row.IterationId) != tc.iteration {
				t.Fatalf("unexpected persisted requirement: %+v (updates=%d)", store.row, store.updates)
			}
			body := sidebarJSON(t, out)
			if body["title"] != tc.title || body["summary"] != tc.summary {
				t.Fatalf("response does not reflect saved fields: %#v", body)
			}
		})
	}
}

func TestRequirementPatchIterationBindingStillValidated(t *testing.T) {
	for _, tc := range []struct {
		name, patch, mode, iteration, want string
	}{
		{"set iteration while disabled", `{"iterationId":"new-iteration"}`, "none", "new-iteration", "当前业务线未启用迭代，不能绑定迭代"},
		{"explicitly rebind same iteration", `{"iterationId":"old-iteration"}`, "none", "old-iteration", "当前业务线未启用迭代，不能绑定迭代"},
		{"change lead business", `{"leadBusinessId":"other-business"}`, "none", "old-iteration", "当前业务线未启用迭代，不能绑定迭代"},
		{"mixed edit cannot bypass validation", `{"title":"New title","summary":"New summary","iterationId":"new-iteration"}`, "none", "new-iteration", "当前业务线未启用迭代，不能绑定迭代"},
		{"iteration type mismatch", `{"iterationId":"new-iteration"}`, "biweek", "new-iteration", "业务线迭代模式为 biweek，与所选迭代类型 week 不一致，请重新选择"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			store := iterationPatchRequirementStore()
			sc := &svc.ServiceContext{DefaultDB: db, BusinessRepo: &reviewConfirmationBusinessRepo{businesses: map[string]repo.BusinessRecord{
				"business":       {ID: "business", IterationMode: tc.mode},
				"other-business": {ID: "other-business", IterationMode: tc.mode},
			}}}
			sc.RequirementsModel = store
			// Projection refresh is unrelated to iteration validation and has no data in this fixture.
			for i := 0; i < 2; i++ {
				mock.ExpectQuery("SELECT extra, current_visible_node_id FROM requirements").WithArgs("req").WillReturnError(sql.ErrNoRows)
			}
			mock.ExpectQuery(`(?is)select .* from "iterations".*id = \$1.*deleted_at is null`).WithArgs(tc.iteration, 1).
				WillReturnRows(sqlmock.NewRows([]string{"id", "iteration_type"}).AddRow(tc.iteration, "week"))
			l := NewLifecycleAPILogic(ctxWithUserAndPermission("admin", map[string]interface{}{"is_system_admin": true}), sc)
			var patch types.LifecyclePatchRequirementRequest
			if err := json.Unmarshal([]byte(tc.patch), &patch); err != nil {
				t.Fatal(err)
			}
			_, err = l.patchRequirementInTx("req", &patch)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error=%v, want %s", err, tc.want)
			}
			if store.updates != 0 || store.row.Title != "Old title" || store.row.Summary.String != "Old summary" {
				t.Fatalf("rejected edit persisted: %+v", store.row)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func iterationPatchRequirementStore() *sitesRequirementStore {
	return &sitesRequirementStore{row: &model.Requirements{
		Id: "req", Title: "Old title", Status: "ACTIVE", Extra: "{}",
		Summary:        sql.NullString{String: "Old summary", Valid: true},
		LeadBusinessId: sql.NullString{String: "business", Valid: true},
		IterationId:    sql.NullString{String: "old-iteration", Valid: true},
	}}
}
