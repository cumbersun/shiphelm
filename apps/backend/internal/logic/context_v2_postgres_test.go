package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const contextV2PostgresRequirementID = "11111111-1111-4111-8111-111111111111"

func TestContextV2PostgresRowRendererIsStableAndSearchesBody(t *testing.T) {
	updatedAt := time.Date(2026, 8, 24, 9, 30, 0, 123, time.UTC)
	row := contextV2PostgresRow{
		ObjectType: "requirement", ObjectID: contextV2PostgresRequirementID,
		Title: "Payment rollout", Code: "REQ-42", Status: "active", Priority: "P1",
		Body: "ordinary business body", UpdatedAt: updatedAt,
	}
	content, ok := row.render()
	if !ok {
		t.Fatal("requirement renderer rejected an allow-listed body")
	}
	want := "# Payment rollout\n\n- Code: REQ-42\n\n- Status: active\n\n- Priority: P1\n\n## Description\n\nordinary business body"
	if content != want {
		t.Fatalf("rendered content = %q, want %q", content, want)
	}
	if row.revision() != updatedAt.Format(time.RFC3339Nano) {
		t.Fatalf("revision = %q", row.revision())
	}
	if score := contextV2LocalRelevance(0, row.Title, "", content, "business body"); score <= 0 {
		t.Fatalf("body match score = %v, want positive", score)
	}
}

func TestContextV2PostgresRendererRejectsTitleOnlyAndDocumentSummaryFallback(t *testing.T) {
	for _, row := range []contextV2PostgresRow{
		{ObjectType: "project", Title: "title only"},
		{ObjectType: "requirement", Title: "title only"},
		{ObjectType: "bug", Title: "title only"},
		{ObjectType: "document", Title: "summary only", Format: "PDF", Body3: "preview is not evidence"},
	} {
		if content, ok := row.render(); ok || content != "" {
			t.Fatalf("%s title/summary-only renderer content=%q ok=%v", row.ObjectType, content, ok)
		}
	}
}

func TestContextV2PostgresRendererCoversOrdinaryObjectBodies(t *testing.T) {
	tests := []contextV2PostgresRow{
		{ObjectType: "project", Title: "P", Body: "project body"},
		{ObjectType: "requirement", Title: "R", Body: "requirement body"},
		{ObjectType: "bug", Title: "B", Body: "bug body"},
		{ObjectType: "phase", Title: "Phase", Body: "phase body"},
		{ObjectType: "node", Title: "Node", Body: "node body"},
		{ObjectType: "work_item", Title: "Work", Body: "work body"},
		{ObjectType: "requirement_task", Title: "Task", Body: "task prompt", Body2: "task result"},
		{ObjectType: "document", Title: "Doc", Format: "MARKDOWN", Body: "document body"},
		{ObjectType: "comment", Title: "Comment", Body: "comment body"},
	}
	for _, row := range tests {
		content, ok := row.render()
		if !ok || !strings.Contains(content, "body") && !strings.Contains(content, "prompt") {
			t.Fatalf("%s renderer content=%q ok=%v", row.ObjectType, content, ok)
		}
	}
}

func TestContextV2PostgresBugSearchCastsJSONResolutionToText(t *testing.T) {
	if !strings.Contains(contextV2PostgresBugSearchExpr, "b.resolution::text") {
		t.Fatalf("bug search expression must cast JSONB resolution to text: %s", contextV2PostgresBugSearchExpr)
	}
}

func TestContextV2PostgresWorkItemJoinUsesTextRequirementID(t *testing.T) {
	if got := contextV2PostgresRequirementJoinExpr(contextV2PostgresWorkItemSpec); got != "r.id::text = child.requirement_id" {
		t.Fatalf("work item requirement join = %q, want text-safe UUID/varchar join", got)
	}
	if got := contextV2PostgresRequirementJoinExpr(contextV2PostgresNodeSpec); got != "r.id = child.requirement_id" {
		t.Fatalf("UUID child requirement join = %q, want native UUID join", got)
	}
}

func TestContextV2PostgresShortQueryOnlyUsesIDCodeOrTitlePrefix(t *testing.T) {
	db, _, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()

	query := db.Session(&gorm.Session{DryRun: true}).Table("requirements AS r")
	result := contextV2ApplyPostgresLookup(query, "支付", "", "r.id::text", "r.requirement_no", "r.title", "coalesce(r.description, '')", false).Find(&[]contextV2PostgresRow{})
	sql := result.Statement.SQL.String()
	if strings.Contains(sql, "r.description") || !strings.Contains(sql, "r.title ILIKE") || !strings.Contains(sql, "r.requirement_no") {
		t.Fatalf("short-query SQL must avoid body scans and keep id/code/title matching: %s", sql)
	}
}

func TestContextV2PostgresSourceFilterIsPushedIntoSQL(t *testing.T) {
	db, _, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	plan := &contextV2SearchPlan{Request: &normalizedContextV2SearchRequest{Sources: []types.ContextV2Ref{
		{ObjectType: "requirement", ObjectID: contextV2PostgresRequirementID},
	}}, RequirementSet: map[string]struct{}{contextV2PostgresRequirementID: {}}}
	query, allowed := contextV2ApplyPostgresSources(db.Session(&gorm.Session{DryRun: true}).Table("requirements AS r"), plan, "requirement", "r.id::text", "")
	if !allowed {
		t.Fatal("matching source unexpectedly rejected")
	}
	result := query.Find(&[]contextV2PostgresRow{})
	if sql := result.Statement.SQL.String(); !strings.Contains(sql, "r.id::text IN") {
		t.Fatalf("source restriction was not pushed into SQL: %s", sql)
	}
	if _, allowed = contextV2ApplyPostgresSources(query, plan, "project", "p.id::text", ""); allowed {
		t.Fatal("a lane without an explicitly requested source must not scan")
	}
	childQuery, allowed := contextV2ApplyPostgresSources(db.Session(&gorm.Session{DryRun: true}).Table("requirement_nodes AS child"), plan, "node", "child.id::text", "child.requirement_id::text")
	if !allowed {
		t.Fatal("a requirement source must allow its scoped child objects")
	}
	result = childQuery.Find(&[]contextV2PostgresRow{})
	if sql := result.Statement.SQL.String(); !strings.Contains(sql, "child.requirement_id::text IN") {
		t.Fatalf("requirement source restriction was not pushed into child SQL: %s", sql)
	}
	plan.RequirementSet = map[string]struct{}{}
	if _, allowed = contextV2ApplyPostgresSources(childQuery, plan, "node", "child.id::text", "child.requirement_id::text"); allowed {
		t.Fatal("an unreadable requirement source must not become a relationship oracle")
	}
}

func TestContextV2PostgresCandidateUsesObjectSpecificScopeGuard(t *testing.T) {
	plan := &contextV2SearchPlan{
		Request:        &normalizedContextV2SearchRequest{Scope: types.ContextV2Ref{ObjectType: "workspace", ObjectID: "current"}, ObjectTypes: []string{"bug"}},
		RequirementSet: map[string]struct{}{},
	}
	candidate := contextV2Candidate{Lane: "postgres", PublicObjectType: "bug", PublicObjectID: "bug-1", RequirementID: "unreadable-parent"}
	if !contextV2CandidateMatchesPlan(candidate, plan) {
		t.Fatal("a PostgreSQL Bug that passed its own scope and ACL query must not require parent Requirement access")
	}
	candidate.Lane = "mongo-file"
	if contextV2CandidateMatchesPlan(candidate, plan) {
		t.Fatal("a Mongo candidate must retain the shared Requirement scope guard")
	}
}

func TestContextV2PostgresDocumentVisibilityKeepsParentACLsInsideSQL(t *testing.T) {
	logicSvc := NewContextV2Logic(contextV1ACLContext(false), &svc.ServiceContext{})
	plan := &contextV2SearchPlan{Request: &normalizedContextV2SearchRequest{
		Scope: types.ContextV2Ref{ObjectType: "workspace", ObjectID: "current"},
	}}
	condition, args, err := logicSvc.contextV2DocumentVisibility(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		"p_doc.created_by = ?",
		"p_doc.owner_user_id = ?",
		"pm.project_id = p_doc.id",
		"b_doc.assignee_user_id = ?",
		"bw_auth.bug_id = b_doc.id",
		"b_doc.watchers @> to_jsonb",
	} {
		if !strings.Contains(condition, fragment) {
			t.Fatalf("document visibility lost parent ACL fragment %q: %s", fragment, condition)
		}
	}
	if strings.Contains(condition, "bwi_filter") {
		t.Fatalf("document ACL accidentally reused a search-filter alias: %s", condition)
	}
	if len(args) == 0 || !contextV1ACLArgsContain(args, contextV1ACLUserID) {
		t.Fatalf("document visibility ACL args = %#v", args)
	}
}

func TestContextV2PostgresSearchRejectsAmbiguousAssigneeBeforeScopeQuery(t *testing.T) {
	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	logicSvc := NewContextV2Logic(contextV2PostgresAdminContext(), &svc.ServiceContext{
		DefaultDB: db,
		Config: config.Config{ContextMCP: config.ContextMCPConf{
			V2Enabled: true, PostgresLaneEnabled: true, CursorKey: "context-v2-test-secret",
		}},
	})
	mock.ExpectQuery(`(?is)SELECT u\.id::text FROM users AS u.*u\.id::text = \$1.*lower\(u\.username\).*lower\(u\.user_key\).*LIMIT \$4`).
		WithArgs("alex", "alex", "alex", 2).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("user-1").AddRow("user-2"))

	_, err := logicSvc.Search(&types.ContextV2SearchRequest{
		Query: "body", Scope: types.ContextV2Ref{ObjectType: "workspace", ObjectID: "current"},
		Filters: types.ContextV2SearchFilters{ObjectTypes: []string{"node"}, Assignee: "alex"},
	})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("ambiguous assignee err = %v, want validation error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV2PostgresSearchAndEvidenceReadRequirement(t *testing.T) {
	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	ctx := contextV2PostgresAdminContext()
	now := time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC)
	logicSvc := NewContextV2Logic(ctx, &svc.ServiceContext{
		DefaultDB: db,
		Config: config.Config{ContextMCP: config.ContextMCPConf{
			V2Enabled: true, PostgresLaneEnabled: true, CursorKey: "context-v2-test-secret",
		}},
	})
	logicSvc.now = func() time.Time { return now }

	expectContextV2WorkspaceRequirements(mock, now)
	mock.ExpectQuery(`(?is)SELECT 'requirement' AS object_type.*FROM requirements AS r.*r\.deleted_at IS NULL AND r\.id IN \(\$1\).*ILIKE \$2.*ORDER BY r\.updated_at DESC, r\.id ASC LIMIT \$3`).
		WithArgs(contextV2PostgresRequirementID, "%body%", 50).
		WillReturnRows(contextV2PostgresRequirementRows(now, "ordinary business body"))

	search, err := logicSvc.Search(&types.ContextV2SearchRequest{
		Query: "body", Scope: types.ContextV2Ref{ObjectType: "workspace", ObjectID: "current"},
		Filters: types.ContextV2SearchFilters{ObjectTypes: []string{"requirement"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(search.Hits) != 1 || search.Hits[0].ObjectType != "requirement" || search.Hits[0].ObjectID != contextV2PostgresRequirementID {
		t.Fatalf("search hits = %+v", search.Hits)
	}
	if !strings.Contains(search.Hits[0].Snippet, "ordinary business body") || !strings.HasPrefix(search.Hits[0].EvidenceHandle, contextV2EvidencePrefix) {
		t.Fatalf("search hit = %+v", search.Hits[0])
	}

	expectContextV2WorkspaceRequirements(mock, now)
	mock.ExpectQuery(`(?is)SELECT 'requirement' AS object_type.*FROM requirements AS r.*r\.deleted_at IS NULL AND r\.id IN \(\$1\).*r\.id::text = \$2.*ORDER BY r\.updated_at DESC, r\.id ASC LIMIT \$3`).
		WithArgs(contextV2PostgresRequirementID, contextV2PostgresRequirementID, 1).
		WillReturnRows(contextV2PostgresRequirementRows(now, "ordinary business body"))

	read, err := logicSvc.Read(&types.ContextV2ReadRequest{
		EvidenceHandle: search.Hits[0].EvidenceHandle,
		Range:          types.ContextV2LineRange{StartLine: 1, EndLine: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read.Content, "# Payment rollout") || strings.Contains(read.Content, "ordinary business body") {
		t.Fatalf("range read content = %q", read.Content)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV2PostgresEvidenceReadDetectsChangedBody(t *testing.T) {
	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	ctx := contextV2PostgresAdminContext()
	now := time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC)
	logicSvc := NewContextV2Logic(ctx, &svc.ServiceContext{DefaultDB: db})
	original := contextV2PostgresRow{
		ObjectType: "requirement", ObjectID: contextV2PostgresRequirementID, RequirementID: contextV2PostgresRequirementID,
		Title: "Payment rollout", Code: "REQ-42", Status: "active", Priority: "P1", Body: "old body", UpdatedAt: now,
	}
	content, _ := original.render()
	locator := contextV2EvidenceLocator{
		Reader: "postgres", PublicObjectType: "requirement", PublicObjectID: contextV2PostgresRequirementID,
		SourceType: "requirement", SourceID: contextV2PostgresRequirementID, RequirementID: contextV2PostgresRequirementID,
		ScopeObjectType: "workspace", ScopeObjectID: "current", RendererVersion: contextV2PostgresRendererVersion,
		Revision: original.revision(), ContentHash: contextV2SHA256(content),
	}

	expectContextV2WorkspaceRequirements(mock, now)
	mock.ExpectQuery(`(?is)SELECT 'requirement' AS object_type.*FROM requirements AS r.*r\.id::text = \$2.*LIMIT \$3`).
		WithArgs(contextV2PostgresRequirementID, contextV2PostgresRequirementID, 1).
		WillReturnRows(contextV2PostgresRequirementRows(now.Add(time.Second), "changed body"))

	_, err := (&contextV2PostgresEvidenceReader{logic: logicSvc}).Read(ctx, locator, types.ContextV2LineRange{StartLine: 1, EndLine: 1})
	if !errors.Is(err, ErrContextStaleEvidence) {
		t.Fatalf("changed body err = %v, want stale evidence", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func newContextV2PostgresTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatal(err)
	}
	return db, mock, func() { _ = sqlDB.Close() }
}

func contextV2PostgresAdminContext() context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
}

func expectContextV2WorkspaceRequirements(mock sqlmock.Sqlmock, now time.Time) {
	mock.ExpectQuery(`(?is)SELECT r\.id, r\.title, r\.status.*FROM requirements AS r.*r\.deleted_at IS NULL.*ORDER BY r\.updated_at DESC, r\.id ASC LIMIT \$1`).
		WithArgs(contextV1MaxRequirementsPerScope + 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "title", "status", "parent_requirement_id", "project_id", "project_name",
			"space_id", "space_name", "business_id", "business_name", "updated_at",
		}).AddRow(contextV2PostgresRequirementID, "Payment rollout", "active", nil, nil, nil, nil, nil, nil, nil, now))
}

func contextV2PostgresRequirementRows(updatedAt time.Time, body string) *sqlmock.Rows {
	columns := []string{
		"object_type", "object_id", "requirement_id", "project_id", "title", "path_text", "code", "status",
		"kind", "priority", "assignee_id", "body", "body2", "body3", "body4", "format", "checksum",
		"version_no", "created_at", "updated_at",
	}
	return sqlmock.NewRows(columns).AddRow(
		"requirement", contextV2PostgresRequirementID, contextV2PostgresRequirementID, "", "Payment rollout", "Payment rollout",
		"REQ-42", "active", "feature", "P1", "", body, "", "", "", "", "", int64(0), updatedAt.Add(-time.Hour), updatedAt,
	)
}
