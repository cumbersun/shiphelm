package logic

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

func TestValidateWorkItemSkillContextRejectsDeletedAndMismatchedWorkItems(t *testing.T) {
	valid := &model.WorkItems{
		RequirementId:     "requirement-1",
		RequirementNodeId: "node-1",
		WorkItemType:      "requirement",
		AssigneeUserId:    sql.NullString{String: "user-1", Valid: true},
	}
	if err := validateWorkItemSkillContext(valid, "requirement-1", "node-1", "user-1"); err != nil {
		t.Fatalf("valid work item error = %v", err)
	}

	cases := map[string]*model.WorkItems{
		"nil": nil,
		"deleted": {
			RequirementId:     "requirement-1",
			RequirementNodeId: "node-1",
			WorkItemType:      "requirement",
			AssigneeUserId:    sql.NullString{String: "user-1", Valid: true},
			DeletedAt:         sql.NullTime{Time: time.Now(), Valid: true},
		},
		"bug": {
			WorkItemType:   "bug",
			AssigneeUserId: sql.NullString{String: "user-1", Valid: true},
		},
		"wrong requirement": {
			RequirementId:     "requirement-2",
			RequirementNodeId: "node-1",
			WorkItemType:      "requirement",
			AssigneeUserId:    sql.NullString{String: "user-1", Valid: true},
		},
		"wrong node": {
			RequirementId:     "requirement-1",
			RequirementNodeId: "node-2",
			WorkItemType:      "requirement",
			AssigneeUserId:    sql.NullString{String: "user-1", Valid: true},
		},
		"wrong assignee": {
			RequirementId:     "requirement-1",
			RequirementNodeId: "node-1",
			WorkItemType:      "requirement",
			AssigneeUserId:    sql.NullString{String: "user-2", Valid: true},
		},
	}
	for name, workItem := range cases {
		t.Run(name, func(t *testing.T) {
			if err := validateWorkItemSkillContext(workItem, "requirement-1", "node-1", "user-1"); !errors.Is(err, errSkillNotFound) {
				t.Fatalf("error = %v, want errSkillNotFound", err)
			}
		})
	}
}

func TestExactWorkItemGrantScopeUsesOnlyCurrentContext(t *testing.T) {
	const spaceID = "6fe15f2e-dd48-4fe4-8ec3-6211b7b3cb26"
	const businessID = "00427249-22a2-4149-a70f-502a1a89469c"
	spaceIDs, businessIDs := exactWorkItemGrantScope(spaceID, businessID)
	if !reflect.DeepEqual(spaceIDs, []string{spaceID}) {
		t.Fatalf("spaceIDs = %#v, want [%s]", spaceIDs, spaceID)
	}
	if !reflect.DeepEqual(businessIDs, []string{businessID}) {
		t.Fatalf("businessIDs = %#v, want [%s]", businessIDs, businessID)
	}
}
