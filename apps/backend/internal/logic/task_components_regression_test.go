package logic

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTaskExtraPreservesSelections(t *testing.T) {
	for _, selection := range []struct{ skills, agents []string }{{[]string{"s1"}, nil}, {nil, []string{"a1"}}, {[]string{"s1"}, []string{"a1"}}} {
		for _, legacy := range []bool{true, false} {
			raw, err := buildGenericTaskExtra("w1", selection.skills, selection.agents, "codex-cli")
			if legacy {
				data, _ := json.Marshal(map[string]any{"skillIds": selection.skills, "agentIds": selection.agents})
				raw = string(data)
			}
			if err != nil {
				t.Fatal(err)
			}
			var extra lifecycleTaskExtra
			if _, err := parseExtraBucket(raw, &extra); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(extra.SkillIDs, selection.skills) || !reflect.DeepEqual(extra.AgentIDs, selection.agents) {
				t.Fatalf("selection lost: %+v", extra)
			}
		}
	}
	var extra lifecycleTaskExtra
	_, err := parseExtraBucket(`{"agentIds":["old"],"lifecycle":{"agentIds":["new"]}}`, &extra)
	if err != nil || extra.AgentIDs[0] != "new" {
		t.Fatalf("canonical precedence: %+v %v", extra, err)
	}
}

func TestAgentLookupFailureMustNotDowngrade(t *testing.T) {
	for _, failure := range []string{"detail", "bindings", "missing"} {
		t.Run(failure, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			mock.MatchExpectationsInOrder(false)
			info := mock.ExpectQuery(`FROM "agents"`)
			rows := sqlmock.NewRows([]string{"id", "name", "instruction"})
			if failure == "detail" {
				info.WillReturnError(errors.New("database unavailable"))
			} else if failure == "missing" {
				info.WillReturnRows(rows)
			} else {
				info.WillReturnRows(rows.AddRow("a1", "Architect", "Plan first"))
			}
			bindings := mock.ExpectQuery(`FROM "agent_skill_bindings"`)
			if failure == "bindings" {
				bindings.WillReturnError(errors.New("bindings unavailable"))
			} else {
				bindings.WillReturnRows(sqlmock.NewRows([]string{"skill_id", "skill_key", "sort_order"}))
			}
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			l := &InnerTaskComponentsLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: db}}
			result, err := l.queryAgentInfoAndBindings([]string{"a1"})
			if e := mock.ExpectationsWereMet(); e != nil {
				t.Fatal(e)
			}
			if err == nil {
				t.Fatalf("Agent failure swallowed: mode=%s agent=%v", result.executionMode, result.info)
			}
		})
	}
}

func TestTaskComponentsStopsOnReferenceLookupFailure(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	mock.ExpectQuery(`SELECT id, extra FROM "agents"`).WillReturnError(errors.New("reference query failed"))
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{RequirementTasksModel: &agentArtifactRequirementTasksModel{task: &model.RequirementTasks{Extra: `{"lifecycle":{"agentIds":["a1"]}}`}}}}
	result, err := NewInnerTaskComponentsLogic(context.Background(), ctx).GetTaskComponents("t1", "cursor", "", "")
	if err == nil || result != nil || !strings.Contains(err.Error(), "reference query failed") {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentReferenceIncludesSourceBindings(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery(`SELECT id, extra FROM "agents"`).WithArgs("a1").WillReturnRows(sqlmock.NewRows([]string{"id", "extra"}).AddRow("a1", `{"platformAgentId":"source"}`))
	mock.ExpectQuery(`SELECT id, name, instruction FROM "agents"`).WithArgs("a1", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "instruction"}).AddRow("a1", "Agent", "run"))
	mock.ExpectQuery(`FROM "agent_skill_bindings".*disabled = false`).WithArgs("a1", "source").WillReturnRows(sqlmock.NewRows([]string{"skill_id", "skill_key", "sort_order"}).AddRow("s1", "architect", 1))
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	l := NewInnerTaskComponentsLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	ids, err := l.collectAllAgentIDs([]string{"a1"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := l.queryAgentInfoAndBindings(ids)
	if err != nil {
		t.Fatal(err)
	}
	if result.executionMode != "agent" || len(result.bindings) != 1 || result.bindings[0].SkillID != "s1" {
		t.Fatalf("missing source bindings: %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
