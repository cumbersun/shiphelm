package handler

import (
	"encoding/json"
	"errors"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestResearchLaunchBindingRequirementName(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(map[bool]string{false: "response contract", true: "lookup failure"}[failed], func(t *testing.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			query := mock.ExpectQuery("SELECT .*work_items").WithArgs("work-1")
			lookupErr := errors.New("lookup unavailable")
			if failed {
				query.WillReturnError(lookupErr)
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"requirement_id", "requirement_name"}).AddRow("req-1", "测试竞品任务名称"))
			}
			value, err := researchLaunchBinding(&we.Runtime{DB: db, TaskID: "work-1"}, we.ResearchLaunch{BindingKey: "key-1", WorkItemID: "work-1", InstanceID: "instance-1", StepID: "research-1", InputRevision: 3}, "issuer-1", "user-1")
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if failed {
				if !errors.Is(err, lookupErr) || value != nil {
					t.Fatalf("lookup failure must propagate: %v %v", value, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				RequirementName string   `json:"requirementName"`
				RequirementID   string   `json:"requirementId"`
				BindingKey      string   `json:"bindingKey"`
				Issuer          string   `json:"issuer"`
				Subject         string   `json:"subject"`
				WorkItemID      string   `json:"workItemId"`
				InstanceID      string   `json:"instanceId"`
				StepID          string   `json:"stepId"`
				Revision        int      `json:"expectedInputRevision"`
				Outputs         []string `json:"outputIds"`
			}
			if err := json.Unmarshal(encoded, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.RequirementName != "测试竞品任务名称" {
				t.Fatalf("requirementName missing from launch response: %s", encoded)
			}
			if wire.RequirementID != "req-1" || wire.BindingKey != "key-1" || wire.Issuer != "issuer-1" || wire.Subject != "user-1" || wire.WorkItemID != "work-1" || wire.InstanceID != "instance-1" || wire.StepID != "research-1" || wire.Revision != 3 || len(wire.Outputs) != 2 || wire.Outputs[0] != "report" || wire.Outputs[1] != "evidence-images" {
				t.Fatalf("binding contract changed: %s", encoded)
			}
		})
	}
}
