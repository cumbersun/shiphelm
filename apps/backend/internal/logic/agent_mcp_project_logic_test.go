package logic

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func TestDecodeAgentProjectRequirementsLinkArgumentsNormalizesUniqueIDs(t *testing.T) {
	raw := json.RawMessage(`{"project_id":" project-1 ","requirement_ids":[" req-2 ","req-1"],"requirement_versions":{"req-2":" v2 ","req-1":"v1"}}`)

	arguments, err := decodeAgentProjectRequirementsLinkArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if arguments.ProjectID != "project-1" || !reflect.DeepEqual(arguments.RequirementIDs, []string{"req-2", "req-1"}) {
		t.Fatalf("arguments=%+v", arguments)
	}
	if !reflect.DeepEqual(arguments.RequirementVersions, map[string]string{"req-2": "v2", "req-1": "v1"}) {
		t.Fatalf("versions=%+v", arguments.RequirementVersions)
	}
}

func TestDecodeAgentProjectRequirementsLinkArgumentsRejectsInvalidBatches(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "missing project", raw: `{"project_id":" ","requirement_ids":["req-1"]}`, want: "project_id is required"},
		{name: "empty requirements", raw: `{"project_id":"project-1","requirement_ids":[]}`, want: "between 1 and 50"},
		{name: "blank requirement", raw: `{"project_id":"project-1","requirement_ids":[" "]}`, want: "cannot be empty"},
		{name: "duplicate requirement", raw: `{"project_id":"project-1","requirement_ids":["req-1"," req-1 "]}`, want: "must be unique"},
	}
	many := make([]string, 51)
	for index := range many {
		many[index] = "req-" + strings.Repeat("x", index+1)
	}
	raw, err := json.Marshal(map[string]any{"project_id": "project-1", "requirement_ids": many})
	if err != nil {
		t.Fatal(err)
	}
	tests = append(tests, struct {
		name string
		raw  string
		want string
	}{name: "too many requirements", raw: string(raw), want: "between 1 and 50"})

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := decodeAgentProjectRequirementsLinkArguments(json.RawMessage(test.raw))
			if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("err=%v, want Agent validation containing %q", err, test.want)
			}
		})
	}
}

func TestDecodeAgentProjectCreateArguments(t *testing.T) {
	arguments, err := decodeAgentProjectCreateArguments(json.RawMessage(`{
		"name":" Project ","space_id":"space-1","lead_business_id":"business-1",
		"project_type":"BUSINESS","priority":"P1","planned_delivery_date":"2026-08-31",
		"members":[{"role_key":" PM ","member_type":"owner","users":["user-1"]}]
	}`))
	if err != nil {
		t.Fatalf("decode project create: %v", err)
	}
	if arguments.Name != "Project" || arguments.Members[0].RoleKey != "PM" || arguments.Members[0].MemberType != "OWNER" {
		t.Fatalf("unexpected normalization: %+v", arguments)
	}

	forwarded, err := decodeAgentProjectCreateArguments(json.RawMessage(`{
		"name":"","space_id":"space-1","lead_business_id":"business-1",
		"project_type":"业务立项项目","priority":"P9","approval_date":"2026-02-30"
	}`))
	if err != nil || forwarded.ProjectType != "业务立项项目" {
		t.Fatalf("business validation must be delegated to shared project logic: %+v err=%v", forwarded, err)
	}
	if _, err := decodeAgentProjectCreateArguments(json.RawMessage(`{
		"name":"Project","space_id":"space-1","lead_business_id":"business-1",
		"project_type":"BUSINESS","priority":"P1","created_by":"forged"
	}`)); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected strict transport validation error, got %v", err)
	}
}

func TestDecodeAgentProjectUpdateArguments(t *testing.T) {
	const projectID = "project/1"
	arguments, err := decodeAgentProjectUpdateArguments(json.RawMessage(`{
		"project_id":"` + projectID + `","patch":{"priority":"P0","business_id":"","planned_closed_date":""}
	}`))
	if err != nil || arguments.Patch.Priority == nil || *arguments.Patch.Priority != "P0" {
		t.Fatalf("decode project update = %+v, %v", arguments, err)
	}
	for _, raw := range []string{
		`{"project_id":"","patch":{"priority":"P0"}}`,
		`{"project_id":"11111111-1111-4111-8111-111111111111","patch":{"creator_id":"forged"}}`,
		`{"project_id":"11111111-1111-4111-8111-111111111111","patch":{}}`,
		`{"project_id":"11111111-1111-4111-8111-111111111111","patch":{"status":"TODO"}}`,
		`{"project_id":"11111111-1111-4111-8111-111111111111","patch":{"member_changes":[]}}`,
		`{"project_id":"11111111-1111-4111-8111-111111111111","patch":{"member_changes":[{"operation":"add","role_key":"DEV","member_type":"PARTICIPANT"}]}}`,
	} {
		if _, err := decodeAgentProjectUpdateArguments(json.RawMessage(raw)); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("expected validation error for %s, got %v", raw, err)
		}
	}
	memberUpdate, err := decodeAgentProjectUpdateArguments(json.RawMessage(`{
		"project_id":"11111111-1111-4111-8111-111111111111",
		"patch":{"status":"completed","project_type":"TECH","project_source":"TECH_DEBT","priority":"P2",
		"member_changes":[{"operation":" REPLACE ","role_key":" pm ","member_type":"owner","use_current_user":true}]}
	}`))
	if err != nil || memberUpdate.Patch.MemberChanges == nil {
		t.Fatalf("decode member update: %+v err=%v", memberUpdate, err)
	}
	change := (*memberUpdate.Patch.MemberChanges)[0]
	if change.Operation != "replace" || change.RoleKey != "PM" || change.MemberType != "OWNER" {
		t.Fatalf("member change normalization: %+v", change)
	}
}

func TestPlanAgentProjectMemberChangesComposesAddRemoveAndReplace(t *testing.T) {
	existing := []types.LifecycleProjectRoleGroup{
		{RoleKey: "PM", MemberType: "OWNER", Users: []types.LifecycleProjectRoleUser{{UserID: "old-pm"}}},
		{RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []types.LifecycleProjectRoleUser{{UserID: "dev-a"}, {UserID: "dev-b"}}},
		{RoleKey: "QA", MemberType: "WATCHER", Users: []types.LifecycleProjectRoleUser{{UserID: "watcher-a"}}},
	}
	changes := []types.AgentProjectMemberChange{
		{Operation: "replace", RoleKey: "PM", MemberType: "OWNER", UserIDs: []string{"new-pm"}},
		{Operation: "remove", RoleKey: "DEV", MemberType: "PARTICIPANT", UserIDs: []string{"dev-a"}},
		{Operation: "add", RoleKey: "DEV", MemberType: "PARTICIPANT", UseCurrentUser: true},
		{Operation: "add", RoleKey: "QA", MemberType: "WATCHER", UserIDs: []string{"watcher-b"}},
	}

	plan, err := planAgentProjectMemberChanges(existing, changes, "actor")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Removes) != 2 || len(plan.Adds) != 3 {
		t.Fatalf("plan=%+v", plan)
	}
	if plan.Removes[0].UserID != "old-pm" || plan.Adds[0].UserID != "new-pm" {
		t.Fatalf("owner replacement plan=%+v", plan)
	}
	if plan.Adds[1].UserID != "actor" || plan.Adds[2].UserID != "watcher-b" {
		t.Fatalf("incremental plan=%+v", plan)
	}
}

func TestPlanAgentProjectMemberChangesPreservesSequentialOperations(t *testing.T) {
	changes := []types.AgentProjectMemberChange{
		{Operation: "add", RoleKey: "DEV", MemberType: "PARTICIPANT", UserIDs: []string{"user-a"}},
		{Operation: "remove", RoleKey: "DEV", MemberType: "PARTICIPANT", UserIDs: []string{"user-a"}},
	}
	plan, err := planAgentProjectMemberChanges(nil, changes, "actor")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 2 || plan.Steps[0].Operation != "add" || plan.Steps[1].Operation != "remove" {
		t.Fatalf("sequential plan=%+v", plan)
	}
}

func TestPlanAgentProjectMemberChangesRejectsMissingRemoval(t *testing.T) {
	existing := []types.LifecycleProjectRoleGroup{{
		RoleKey: "DEV", MemberType: "PARTICIPANT",
		Users: []types.LifecycleProjectRoleUser{{UserID: "dev-a"}},
	}}
	changes := []types.AgentProjectMemberChange{{
		Operation: "remove", RoleKey: "DEV", MemberType: "PARTICIPANT",
		UserIDs: []string{"missing-dev"},
	}}

	plan, err := planAgentProjectMemberChanges(existing, changes, "actor")
	if !errors.Is(err, ErrProjectNotFound) || err.Error() != "project member not found" {
		t.Fatalf("expected project member not found, got plan=%+v err=%v", plan, err)
	}
	if len(plan.Steps) != 0 || len(plan.Adds) != 0 || len(plan.Removes) != 0 {
		t.Fatalf("missing removal must fail before mutations: %+v", plan)
	}
}

func TestBuildAgentProjectChangeRecordsIncludesDerivedFields(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	closedDate := time.Date(2026, 8, 31, 0, 0, 0, 0, zone).Unix()
	before := &types.LifecycleProject{ID: "project-1", Status: "in_progress", BusinessIDs: []string{"business-2", "business-1"}}
	after := &types.LifecycleProject{ID: "project-1", Status: "completed", ProjectClosed: true, ClosedDate: &closedDate, BusinessIDs: []string{"business-1", "business-2"}}
	records := buildAgentProjectChangeRecords(types.AgentProjectPatch{}, before, after)
	if len(records) != 3 || records[0].Field != "status" || records[1].Field != "project_closed" || records[2].Field != "closed_date" {
		t.Fatalf("change records = %+v", records)
	}
	if records[2].After != "2026-08-31" {
		t.Fatalf("closed_date=%v", records[2].After)
	}
}

func TestBuildAgentProjectChangeRecordsIncludesMemberGroups(t *testing.T) {
	changes := []types.AgentProjectMemberChange{{Operation: "replace", RoleKey: "PM", MemberType: "OWNER", UserIDs: []string{"new-pm"}}}
	before := &types.LifecycleProject{Members: []types.LifecycleProjectRoleGroup{{
		RoleKey: "PM", MemberType: "OWNER", Users: []types.LifecycleProjectRoleUser{{UserID: "old-pm"}},
	}}}
	after := &types.LifecycleProject{Members: []types.LifecycleProjectRoleGroup{{
		RoleKey: "PM", MemberType: "OWNER", Users: []types.LifecycleProjectRoleUser{{UserID: "new-pm"}},
	}}}

	records := buildAgentProjectChangeRecords(types.AgentProjectPatch{MemberChanges: &changes}, before, after)
	if len(records) != 1 || records[0].Field != "members" {
		t.Fatalf("member change records=%+v", records)
	}
}

func TestFormatAgentProjectDateUsesProjectCalendarTimezone(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	value := time.Date(2026, 8, 31, 0, 0, 0, 0, zone).Unix()
	if got := formatAgentProjectDate(&value); got != "2026-08-31" {
		t.Fatalf("formatAgentProjectDate=%v", got)
	}
}

func TestProjectLogicErrorsPreserveMessageAndClassification(t *testing.T) {
	tests := []struct {
		err     error
		kind    error
		message string
	}{
		{projectValidationError("name is required"), ErrProjectValidation, "name is required"},
		{mapProjectRepoLogicError(repo.ErrProjectNotFound), ErrProjectNotFound, "project not found"},
		{mapProjectRepoLogicError(repo.ErrProjectAlreadyExists), ErrProjectConflict, "project already exists"},
	}
	for _, test := range tests {
		if !errors.Is(test.err, test.kind) || test.err.Error() != test.message {
			t.Fatalf("error=%v kind=%v message=%q", test.err, test.kind, test.message)
		}
	}
}

func TestAgentProjectErrorsMapToStableActionCodes(t *testing.T) {
	tests := []struct {
		err  error
		code string
	}{
		{projectValidationError("bad project"), "VALIDATION_FAILED"},
		{wrapProjectLogicError(ErrProjectPermissionDenied, errors.New("denied")), "PERMISSION_DENIED"},
		{wrapProjectLogicError(ErrProjectConflict, errors.New("duplicate")), "BUSINESS_RULE_BLOCKED"},
		{wrapProjectLogicError(ErrProjectNotFound, errors.New("missing")), "OBJECT_NOT_FOUND"},
		{errors.New("database unavailable"), "PLATFORM_5XX"},
		{ErrAgentResponseTooLarge, "RESPONSE_TOO_LARGE"},
	}
	for _, test := range tests {
		if got := agentActionErrorFromError(test.err); got.Code != test.code || got.Message != test.err.Error() {
			t.Fatalf("error=%v mapped=%+v", test.err, got)
		}
	}
}
