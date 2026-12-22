package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

const (
	contextV1ACLUserID      = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	contextV1ACLBusinessID  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	contextV1ACLSharedSpace = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	contextV1ACLProjectID   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	contextV1ACLRequirement = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
)

func TestContextV1NormalUserSameSpaceCrossBusinessDoesNotGrantAccess(t *testing.T) {
	logicSvc := NewContextV1Logic(contextV1ACLContext(false), &svc.ServiceContext{})

	projectCondition, projectArgs, err := logicSvc.contextV1ProjectReadableCondition()
	if err != nil {
		t.Fatal(err)
	}
	requirementCondition, requirementArgs, err := logicSvc.agent.directReadableRequirementConditionWithoutSpaceScope("r")
	if err != nil {
		t.Fatal(err)
	}

	for name, condition := range map[string]string{
		"project":     projectCondition,
		"requirement": requirementCondition,
	} {
		if strings.Contains(condition, "space_id") {
			t.Fatalf("%s ACL must not grant access through authorized_space_ids: %s", name, condition)
		}
		if !strings.Contains(condition, "business_id") {
			t.Fatalf("%s ACL must retain business-line scope: %s", name, condition)
		}
	}
	if !strings.Contains(requirementCondition, "r.lead_business_id IN ?") {
		t.Fatalf("requirement ACL must match /api/query lead-business visibility: %s", requirementCondition)
	}
	for name, args := range map[string][]any{"project": projectArgs, "requirement": requirementArgs} {
		if contextV1ACLArgsContain(args, contextV1ACLSharedSpace) {
			t.Fatalf("%s ACL unexpectedly contains shared space %s: %#v", name, contextV1ACLSharedSpace, args)
		}
		if !contextV1ACLArgsContain(args, contextV1ACLBusinessID) {
			t.Fatalf("%s ACL lost authorized business %s: %#v", name, contextV1ACLBusinessID, args)
		}
	}
}

func TestContextV1NormalUserDirectRelationshipsRemainVisible(t *testing.T) {
	logicSvc := NewContextV1Logic(contextV1ACLContext(false), &svc.ServiceContext{})
	projectCondition, projectArgs, err := logicSvc.contextV1ProjectReadableCondition()
	if err != nil {
		t.Fatal(err)
	}
	requirementCondition, requirementArgs, err := logicSvc.agent.directReadableRequirementConditionWithoutSpaceScope("r")
	if err != nil {
		t.Fatal(err)
	}

	for _, fragment := range []string{"p.created_by = ?", "p.owner_user_id = ?", "project_members"} {
		if !strings.Contains(projectCondition, fragment) {
			t.Fatalf("project ACL lost direct relationship %q: %s", fragment, projectCondition)
		}
	}
	for _, fragment := range []string{"r.created_by = ?", "r.pm_user_id = ?", "r.proposer_user_id = ?", "requirement_participants", "work_items", "requirement_node_members"} {
		if !strings.Contains(requirementCondition, fragment) {
			t.Fatalf("requirement ACL lost direct relationship %q: %s", fragment, requirementCondition)
		}
	}
	if !contextV1ACLArgsContain(projectArgs, contextV1ACLUserID) || !contextV1ACLArgsContain(requirementArgs, contextV1ACLUserID) {
		t.Fatalf("direct relationship ACL must bind authenticated user: project=%#v requirement=%#v", projectArgs, requirementArgs)
	}
}

func TestContextV1BugACLMatchesQueryListVisibility(t *testing.T) {
	logicSvc := NewContextV1Logic(contextV1ACLContext(false), &svc.ServiceContext{})
	condition, args, err := logicSvc.contextV1BugReadableCondition()
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(condition, "project_members") {
		t.Fatalf("generic project membership must not grant Bug access: %s", condition)
	}
	for _, fragment := range []string{
		"b.assignee_user_id = ?",
		"bug_work_items bw_auth",
		"wi_auth.assignee_user_id = ?",
		"wi_auth.deleted_at IS NULL",
		"b.discoverer_id = ?",
		"b.created_by = ?",
		"b.watchers @> to_jsonb(CAST(? AS text))",
		"b.primary_business_id IN ?",
		"bug_business bb_auth",
		"requirements r_auth",
		"r_auth.business_id IN ?",
		"requirement_business rb_auth",
	} {
		if !strings.Contains(condition, fragment) {
			t.Fatalf("Bug ACL lost Query/List visibility fragment %q: %s", fragment, condition)
		}
	}
	if !contextV1ACLArgsContain(args, contextV1ACLUserID) || !contextV1ACLArgsContain(args, contextV1ACLBusinessID) {
		t.Fatalf("Bug ACL must bind authenticated user and business scope: %#v", args)
	}
	for _, forbidden := range []string{
		"r_auth.created_by",
		"r_auth.pm_user_id",
		"requirement_participants",
		"requirement_node_members",
	} {
		if strings.Contains(condition, forbidden) {
			t.Fatalf("parent Requirement relationship must not grant Bug access via %q: %s", forbidden, condition)
		}
	}
}

func TestContextV1BugACLDoesNotGrantGenericProjectMember(t *testing.T) {
	db, mock, closeDB := newContextV1RegressionDB(t)
	defer closeDB()

	// A generic project member has no matching Query/List relationship. The
	// resulting count remains zero because project_members is not an ACL arm.
	mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM bugs AS b.*b\.id = \$1.*b\.deleted_at IS NULL.*b\.assignee_user_id = \$2.*bug_work_items bw_auth.*JOIN work_items wi_auth.*wi_auth\.assignee_user_id = \$3.*b\.discoverer_id = \$4.*b\.created_by = \$5.*b\.watchers @> to_jsonb\(CAST\(\$6 AS text\)\).*b\.primary_business_id IN.*bug_business bb_auth.*requirements r_auth.*r_auth\.business_id IN.*requirement_business rb_auth`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	logicSvc := NewContextV1Logic(contextV1ACLContext(false), &svc.ServiceContext{DefaultDB: db})
	allowed, err := logicSvc.contextV1BugReadable("ffffffff-ffff-4fff-8fff-ffffffffffff")
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		t.Fatal("generic project membership must not make the Bug readable")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV1SystemAdminSemanticsRemainUnrestricted(t *testing.T) {
	logicSvc := NewContextV1Logic(contextV1ACLContext(true), &svc.ServiceContext{})
	condition, args, err := logicSvc.agent.directReadableRequirementConditionWithoutSpaceScope("r")
	if err != nil {
		t.Fatal(err)
	}
	if condition != "1 = 1" || len(args) != 0 {
		t.Fatalf("system admin requirement ACL=%q args=%#v", condition, args)
	}
	allowed, err := logicSvc.contextV1ProjectReadable(contextV1ACLProjectID)
	if err != nil || !allowed {
		t.Fatalf("system admin project allowed=%v err=%v", allowed, err)
	}
}

func TestContextV1RejectsInvalidUUIDsBeforeDatabaseAccess(t *testing.T) {
	if _, err := normalizeContextV1BrowseRequest(&types.ContextV1BrowseRequest{
		Scope: types.ContextV1InputRef{ObjectType: "requirement", ObjectID: "not-a-uuid"},
	}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("browse invalid UUID err=%v", err)
	}

	for _, target := range []types.ContextV1InputRef{
		{ObjectType: "project", ObjectID: "project-1"},
		{ObjectType: "external_file", ObjectID: "requirement_asset:asset-1"},
		{ObjectType: "artifact", ObjectID: "artifact:artifact-1"},
		{ObjectType: "comment", ObjectID: "comment:comment-1"},
	} {
		if _, err := normalizeContextV1ReadRequest(&types.ContextV1ReadRequest{Target: &target}); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("target=%+v invalid UUID err=%v", target, err)
		}
	}

	document := types.ContextV1InputRef{ObjectType: "document", ObjectID: "document:payment-prd"}
	if normalized, err := normalizeContextV1ReadRequest(&types.ContextV1ReadRequest{Target: &document}); err != nil || normalized.Target.ObjectID != document.ObjectID {
		t.Fatalf("document doc_key normalized=%+v err=%v", normalized, err)
	}
	for _, invalidID := range []string{"document:bad\ndoc", "document:" + strings.Repeat("x", 257)} {
		target := types.ContextV1InputRef{ObjectType: "document", ObjectID: invalidID}
		if _, err := normalizeContextV1ReadRequest(&types.ContextV1ReadRequest{Target: &target}); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("invalid document ID %q err=%v", invalidID, err)
		}
	}

	if normalized, err := normalizeContextV1ObjectID("work_item", " legacy-work-item-42 "); err != nil || normalized != "legacy-work-item-42" {
		t.Fatalf("opaque read work item normalized=%q err=%v", normalized, err)
	}

	workItem, err := normalizeContextV1BrowseRequest(&types.ContextV1BrowseRequest{
		Scope: types.ContextV1InputRef{ObjectType: "work_item", ObjectID: " legacy-work-item-42 "},
	})
	if err != nil || workItem.Scope.ObjectID != "legacy-work-item-42" {
		t.Fatalf("opaque work item normalized=%+v err=%v", workItem, err)
	}
	for _, invalidID := range []string{"work\nitem", strings.Repeat("x", 257)} {
		if _, err := normalizeContextV1BrowseRequest(&types.ContextV1BrowseRequest{
			Scope: types.ContextV1InputRef{ObjectType: "work_item", ObjectID: invalidID},
		}); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("invalid opaque work item %q err=%v", invalidID, err)
		}
	}
}

func TestContextV1NonAdminScopeChecksFailClosedWhenPermissionScopeIsMissing(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, contextV1ACLUserID)
	logicSvc := NewContextV1Logic(ctx, &svc.ServiceContext{})
	if logicSvc.contextV1BusinessAllowed(contextV1ACLBusinessID) {
		t.Fatal("non-admin business access must fail closed without permission scope")
	}
	if logicSvc.contextV1SpaceAllowed(contextV1ACLSharedSpace) {
		t.Fatal("non-admin space access must fail closed without permission scope")
	}
}

func TestContextV1RequirementTreeGuardsCyclesAndDepth(t *testing.T) {
	for _, fragment := range []string{
		"context_req_tree(id, path, depth)",
		"parent.depth < ?",
		"NOT (child.id = ANY(parent.path))",
	} {
		if !strings.Contains(contextV1RequirementTreeCondition, fragment) {
			t.Fatalf("recursive requirement condition missing %q: %s", fragment, contextV1RequirementTreeCondition)
		}
	}

	rows := make([]contextV1RequirementRow, 0, contextV1MaxRequirementTreeDepth+1)
	for index := 0; index <= contextV1MaxRequirementTreeDepth; index++ {
		id := fmt.Sprintf("requirement-%d", index)
		row := contextV1RequirementRow{ID: id, Title: id}
		if index > 0 {
			row.ParentRequirementID = contextV1TestNullString(fmt.Sprintf("requirement-%d", index-1))
		}
		rows = append(rows, row)
	}
	tree := &contextV1ScopeTree{Requirements: rows}
	tree.index()
	if path := tree.contextV1RequirementPath(fmt.Sprintf("requirement-%d", contextV1MaxRequirementTreeDepth)); path != nil {
		t.Fatalf("over-depth requirement path must be rejected, got %d elements", len(path))
	}
}

func TestContextV1CommentOnlyScopeSkipsUnrelatedChildHierarchy(t *testing.T) {
	db, mock, closeDB := newContextV1RegressionDB(t)
	defer closeDB()

	now := time.Date(2026, 8, 11, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)SELECT r\.id, r\.title, r\.status.*FROM requirements AS r.*ORDER BY r\.updated_at DESC, r\.id ASC LIMIT \$1`).
		WithArgs(contextV1MaxRequirementsPerScope + 1).
		WillReturnRows(newContextV1RequirementRows().AddRow(
			contextV1ACLRequirement, "Requirement", "ACTIVE", nil,
			contextV1ACLProjectID, "Project", contextV1ACLSharedSpace, "Space",
			contextV1ACLBusinessID, "Business", now,
		))

	logicSvc := NewContextV1Logic(contextV1RegressionAdminContext(), &svc.ServiceContext{DefaultDB: db})
	tree, err := logicSvc.loadContextV1ScopeTree(types.ContextV1InputRef{ObjectType: "workspace", ObjectID: "current"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Requirements) != 1 || len(tree.Phases) != 0 || len(tree.Nodes) != 0 || len(tree.WorkItems) != 0 || len(tree.Tasks) != 0 {
		t.Fatalf("comment-only tree loaded unrelated hierarchy: %+v", tree)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func newContextV1RequirementRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "title", "status", "parent_requirement_id", "project_id", "project_name",
		"space_id", "space_name", "business_id", "business_name", "updated_at",
	})
}

func contextV1ACLContext(systemAdmin bool) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, contextV1ACLUserID)
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":         systemAdmin,
		"authorized_business_ids": []string{contextV1ACLBusinessID},
		"authorized_space_ids":    []string{contextV1ACLSharedSpace},
	})
}

func contextV1ACLArgsContain(args []any, wanted string) bool {
	for _, arg := range args {
		switch value := arg.(type) {
		case string:
			if value == wanted {
				return true
			}
		case []string:
			for _, item := range value {
				if item == wanted {
					return true
				}
			}
		}
	}
	return false
}
