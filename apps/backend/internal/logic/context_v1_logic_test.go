package logic

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/mongo"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	contextV1TestRequirementUUID = "11111111-1111-4111-8111-111111111111"
	contextV1TestAssetUUID       = "22222222-2222-4222-8222-222222222222"
	contextV1TestArtifactUUID    = "33333333-3333-4333-8333-333333333333"
	contextV1TestCommentUUID     = "44444444-4444-4444-8444-444444444444"
)

func TestNormalizeContextV1BrowseDefaultsAndSortsFilters(t *testing.T) {
	normalized, err := normalizeContextV1BrowseRequest(&types.ContextV1BrowseRequest{
		Scope:   types.ContextV1InputRef{ObjectType: " REQUIREMENT ", ObjectID: " " + contextV1TestRequirementUUID + " "},
		Filters: types.ContextV1BrowseFilters{ObjectTypes: []string{"artifact", "DOCUMENT", "artifact"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Scope.ObjectType != "requirement" || normalized.Scope.ObjectID != contextV1TestRequirementUUID {
		t.Fatalf("scope=%+v", normalized.Scope)
	}
	if normalized.Limit != contextV1BrowseDefaultLimit || strings.Join(normalized.ObjectTypes, ",") != "artifact,document" {
		t.Fatalf("normalized=%+v", normalized)
	}

	defaults, err := normalizeContextV1BrowseRequest(&types.ContextV1BrowseRequest{
		Scope: types.ContextV1InputRef{ObjectType: "workspace", ObjectID: "current"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(defaults.ObjectTypes, ",") != "artifact,document,external_file" {
		t.Fatalf("default object types=%v", defaults.ObjectTypes)
	}
}

func TestContextV1BrowseLoadsChildHierarchyOnlyWhenInitiallyRequired(t *testing.T) {
	t.Parallel()

	if contextV1BrowseNeedsInitialChildHierarchy([]string{"comment"}) {
		t.Fatal("comment-only Browse must not load the complete child hierarchy before Activity parents are known")
	}
	if !contextV1BrowseNeedsInitialChildHierarchy([]string{"external_file"}) {
		t.Fatal("external files still require the existing hierarchy for requirement assets")
	}
	if !contextV1BrowseNeedsInitialChildHierarchy([]string{"comment", "artifact"}) {
		t.Fatal("artifact Browse requires the child hierarchy")
	}
}

func TestContextV1ActivityBrowseRequiresMongoLaneFlag(t *testing.T) {
	t.Parallel()

	mongoDB := new(mongo.Database)
	logicSvc := NewContextV1Logic(context.Background(), &svc.ServiceContext{MongoDB: mongoDB})
	if logicSvc.contextV1ActivityBrowseEnabled() {
		t.Fatal("Activity Browse must remain disabled until the Mongo Activity lane is enabled")
	}
	logicSvc.svcCtx.Config.ContextMCP.MongoActivityLaneEnabled = true
	if !logicSvc.contextV1ActivityBrowseEnabled() {
		t.Fatal("Activity Browse must be enabled when both the lane and MongoDB are available")
	}
	logicSvc.svcCtx.MongoDB = nil
	if logicSvc.contextV1ActivityBrowseEnabled() {
		t.Fatal("Activity Browse cannot be enabled without MongoDB")
	}
}

func TestContextV1ActivityBrowseLazilyLoadsTaskHierarchy(t *testing.T) {
	t.Parallel()

	if contextV1ActivityDocumentsNeedChildHierarchy([]activityCommentDocument{{ObjectType: "requirement"}, {ObjectType: "bug"}}) {
		t.Fatal("requirement and bug comments can use requirement paths without child rows")
	}
	if !contextV1ActivityDocumentsNeedChildHierarchy([]activityCommentDocument{{ObjectType: "task"}}) {
		t.Fatal("task comments require the child hierarchy for exact scope and path resolution")
	}
}

func TestContextV1ScopeTreeChildrenLoadIsLazyAndIdempotent(t *testing.T) {
	t.Parallel()

	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"requirement_phases", "requirement_nodes", "work_items", "requirement_tasks"} {
		mock.ExpectQuery(`(?is)SELECT .* FROM "` + table + `".*requirement_id IN.*deleted_at IS NULL`).
			WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
	tree := &contextV1ScopeTree{Requirements: []contextV1RequirementRow{{ID: contextV1TestRequirementUUID, Title: "Requirement"}}}
	logicSvc := NewContextV1Logic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	if err := logicSvc.loadContextV1ScopeTreeChildren(tree); err != nil {
		t.Fatal(err)
	}
	if !tree.childHierarchyLoaded {
		t.Fatal("child hierarchy must be marked loaded after all four queries complete")
	}
	if err := logicSvc.loadContextV1ScopeTreeChildren(tree); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV1StandaloneBugDoesNotAdvertiseUnsupportedActivityObjects(t *testing.T) {
	t.Parallel()

	if contextV1BugSupportsActivityContext(&contextV1ScopeTree{BugID: "bug-1"}) {
		t.Fatal("standalone Bug Activity objects cannot be advertised before Search and Read support them")
	}
	if !contextV1BugSupportsActivityContext(&contextV1ScopeTree{BugID: "bug-1", BugRequirementID: "requirement-1"}) {
		t.Fatal("requirement-linked Bug Activity objects must remain available")
	}
}

func TestNormalizeContextV1BrowseRejectsInvalidContracts(t *testing.T) {
	tests := []*types.ContextV1BrowseRequest{
		nil,
		{Scope: types.ContextV1InputRef{ObjectType: "workspace", ObjectID: "all"}},
		{Scope: types.ContextV1InputRef{ObjectType: "unknown", ObjectID: "id"}},
		{Scope: types.ContextV1InputRef{ObjectType: "requirement", ObjectID: ""}},
		{Scope: types.ContextV1InputRef{ObjectType: "requirement", ObjectID: contextV1TestRequirementUUID}, Limit: 51},
		{Scope: types.ContextV1InputRef{ObjectType: "requirement", ObjectID: contextV1TestRequirementUUID}, Filters: types.ContextV1BrowseFilters{ObjectTypes: []string{}}},
		{Scope: types.ContextV1InputRef{ObjectType: "requirement", ObjectID: contextV1TestRequirementUUID}, Filters: types.ContextV1BrowseFilters{ObjectTypes: []string{"pdf"}}},
	}
	for _, request := range tests {
		if _, err := normalizeContextV1BrowseRequest(request); err == nil {
			t.Fatalf("request=%+v expected error", request)
		}
	}
}

func TestNormalizeContextV1ReadRequiresNamespacedLeafIDsAndExclusiveCursor(t *testing.T) {
	valid := []types.ContextV1InputRef{
		{ObjectType: "document", ObjectID: "document:prd"},
		{ObjectType: "external_file", ObjectID: "requirement_asset:" + contextV1TestAssetUUID},
		{ObjectType: "external_file", ObjectID: "activity_attachment:" + contextV1TestAssetUUID},
		{ObjectType: "artifact", ObjectID: "artifact:" + contextV1TestArtifactUUID},
		{ObjectType: "comment", ObjectID: "comment:" + contextV1TestCommentUUID},
	}
	for _, target := range valid {
		if _, err := normalizeContextV1ReadRequest(&types.ContextV1ReadRequest{Target: &target}); err != nil {
			t.Fatalf("target=%+v err=%v", target, err)
		}
	}
	invalid := types.ContextV1InputRef{ObjectType: "document", ObjectID: "prd"}
	if _, err := normalizeContextV1ReadRequest(&types.ContextV1ReadRequest{Target: &invalid}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("invalid prefix err=%v", err)
	}
	if _, err := normalizeContextV1ReadRequest(&types.ContextV1ReadRequest{Target: &valid[0], Cursor: "rcur1_token"}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("target+cursor err=%v", err)
	}
}

func TestContextV1CursorRoundTripTamperAndExpiry(t *testing.T) {
	key, err := contextV1CursorKey("service-secret")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 11, 3, 0, 0, 0, time.UTC)
	payload := contextV1BrowseCursor{
		Purpose: "browse", UserID: "user-1", QueryHash: "hash", LastKey: "last", ExpiresAt: now.Add(time.Minute).Unix(),
	}
	token, err := encodeContextV1Cursor(contextV1BrowseCursorPrefix, payload, key)
	if err != nil {
		t.Fatal(err)
	}
	var decoded contextV1BrowseCursor
	if err := decodeContextV1Cursor(token, contextV1BrowseCursorPrefix, key, &decoded, now); err != nil {
		t.Fatal(err)
	}
	if decoded != payload {
		t.Fatalf("decoded=%+v want=%+v", decoded, payload)
	}
	encoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, contextV1BrowseCursorPrefix))
	if err != nil {
		t.Fatal(err)
	}
	encoded[len(encoded)-1] ^= 0x01
	tampered := contextV1BrowseCursorPrefix + base64.RawURLEncoding.EncodeToString(encoded)
	if err := decodeContextV1Cursor(tampered, contextV1BrowseCursorPrefix, key, &decoded, now); !errors.Is(err, ErrContextCursorInvalid) {
		t.Fatalf("tamper err=%v", err)
	}
	if err := decodeContextV1Cursor(token, contextV1BrowseCursorPrefix, key, &decoded, now.Add(2*time.Minute)); !errors.Is(err, ErrContextCursorExpired) {
		t.Fatalf("expiry err=%v", err)
	}
}

func TestContextV1UTF8PageEndDoesNotSplitRune(t *testing.T) {
	content := []byte("ab你cd")
	end := contextV1UTF8PageEnd(content, 0, 4)
	if got := string(content[:end]); got != "ab" {
		t.Fatalf("first page=%q end=%d", got, end)
	}
	end2 := contextV1UTF8PageEnd(content, end, 4)
	if got := string(content[end:end2]); got != "你c" {
		t.Fatalf("second page=%q end=%d", got, end2)
	}
	if !utf8.Valid(content[:end]) || !utf8.Valid(content[end:end2]) {
		t.Fatal("page split produced invalid utf-8")
	}
}

func TestContextV1RequirementPathIncludesAncestorsAndRejectsCycles(t *testing.T) {
	tree := &contextV1ScopeTree{Requirements: []contextV1RequirementRow{
		{ID: "root", Title: "Root", ProjectID: contextV1TestNullString("project-1"), ProjectName: contextV1TestNullString("Project")},
		{ID: "child", Title: "Child", ParentRequirementID: contextV1TestNullString("root"), ProjectID: contextV1TestNullString("project-1"), ProjectName: contextV1TestNullString("Project")},
	}}
	tree.index()
	path := tree.contextV1RequirementPath("child")
	if len(path) != 3 || path[0].ObjectType != "project" || path[1].ObjectID != "root" || path[2].ObjectID != "child" {
		t.Fatalf("path=%+v", path)
	}
	root := tree.requirementsByID["root"]
	root.ParentRequirementID = contextV1TestNullString("child")
	tree.requirementsByID["root"] = root
	if cycle := tree.contextV1RequirementPath("child"); cycle != nil {
		t.Fatalf("cycle path=%+v", cycle)
	}
}

func TestContextV1ErrorClassification(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{ErrContextCursorInvalid, 400, "CURSOR_INVALID"},
		{ErrContextCursorExpired, 410, "CURSOR_EXPIRED"},
		{ErrContextObjectNotFoundOrForbidden, 404, "OBJECT_NOT_FOUND_OR_FORBIDDEN"},
		{ErrContextStaleEvidence, 409, "STALE_EVIDENCE"},
		{ErrContextContentUnsupported, 422, "CONTENT_UNSUPPORTED"},
		{ErrContextSourceUnavailable, 503, "SOURCE_UNAVAILABLE"},
	}
	for _, tt := range tests {
		classification := ClassifyAgentMCPError(tt.err)
		if classification.Status != tt.status || classification.Code != tt.code {
			t.Fatalf("err=%v classification=%+v", tt.err, classification)
		}
	}
}

func TestContextV1ReadRequirementReturnsPostgresText(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 11, 4, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM requirements AS r.*r\.id = \$1.*r\.deleted_at IS NULL`).
		WithArgs(contextV1TestRequirementUUID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?is)SELECT title, description, summary, status, priority, updated_at FROM "requirements".*id = \$1.*deleted_at IS NULL`).
		WithArgs(contextV1TestRequirementUUID, 1).WillReturnRows(sqlmock.NewRows([]string{"title", "description", "summary", "status", "priority", "updated_at"}).
		AddRow("支付需求", "需求正文", nil, "ACTIVE", "P1", now))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewContextV1Logic(ctx, &svc.ServiceContext{
		DefaultDB: db, Config: config.Config{ContextMCP: config.ContextMCPConf{CursorKey: "context-cursor-secret"}},
	})
	result, err := logicSvc.Read(&types.ContextV1ReadRequest{Target: &types.ContextV1InputRef{ObjectType: "requirement", ObjectID: contextV1TestRequirementUUID}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Target.ObjectID != contextV1TestRequirementUUID || !strings.Contains(result.Content, "需求正文") || result.NextCursor != nil {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV1ReadPaginatesTextBeyondOneMiB(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 8, 11, 4, 0, 0, 0, time.UTC)
	title := "large requirement"
	body := strings.Repeat("X", 1024*1024+1)
	expectedContent := contextV1Markdown(title, [][2]string{{"Status", "ACTIVE"}, {"Priority", "P1"}}, body)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewContextV1Logic(ctx, &svc.ServiceContext{
		DefaultDB: db, Config: config.Config{ContextMCP: config.ContextMCPConf{CursorKey: "context-cursor-secret"}},
	})
	logicSvc.now = func() time.Time { return now }

	request := &types.ContextV1ReadRequest{Target: &types.ContextV1InputRef{
		ObjectType: "requirement", ObjectID: contextV1TestRequirementUUID,
	}}
	var reconstructed strings.Builder
	reconstructed.Grow(len(expectedContent))
	pageCount := 0
	for {
		mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM requirements AS r.*r\.id = \$1.*r\.deleted_at IS NULL`).
			WithArgs(contextV1TestRequirementUUID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		mock.ExpectQuery(`(?is)SELECT title, description, summary, status, priority, updated_at FROM "requirements".*id = \$1.*deleted_at IS NULL`).
			WithArgs(contextV1TestRequirementUUID, 1).WillReturnRows(sqlmock.NewRows([]string{"title", "description", "summary", "status", "priority", "updated_at"}).
			AddRow(title, body, nil, "ACTIVE", "P1", now))

		result, readErr := logicSvc.Read(request)
		if readErr != nil {
			t.Fatal(readErr)
		}
		pageCount++
		if pageBytes := len([]byte(result.Content)); pageBytes > contextV1ReadPageBytes {
			t.Fatalf("page %d contains %d bytes", pageCount, pageBytes)
		}
		if result.NextCursor != nil && len([]byte(result.Content)) != contextV1ReadPageBytes {
			t.Fatalf("non-final page %d contains %d bytes", pageCount, len([]byte(result.Content)))
		}
		reconstructed.WriteString(result.Content)
		if result.NextCursor == nil {
			break
		}
		request = &types.ContextV1ReadRequest{Cursor: *result.NextCursor}
		if pageCount > 100 {
			t.Fatal("read pagination did not terminate")
		}
	}

	expectedPages := (len([]byte(expectedContent)) + contextV1ReadPageBytes - 1) / contextV1ReadPageBytes
	if pageCount != expectedPages || pageCount <= 32 {
		t.Fatalf("page count=%d expected=%d", pageCount, expectedPages)
	}
	if reconstructed.String() != expectedContent {
		t.Fatalf("reconstructed bytes=%d expected=%d", reconstructed.Len(), len(expectedContent))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV1ReadExternalFileChecksParentThenReturnsUnsupported(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?is)SELECT requirement_id FROM "requirement_assets".*id = \$1.*is_latest = true.*document_id IS NULL.*deleted_at IS NULL`).
		WithArgs(contextV1TestAssetUUID, 1).WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow(contextV1TestRequirementUUID))
	mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM requirements AS r.*r\.id = \$1.*r\.deleted_at IS NULL`).
		WithArgs(contextV1TestRequirementUUID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logicSvc := NewContextV1Logic(ctx, &svc.ServiceContext{
		DefaultDB: db, Config: config.Config{AgentMCP: config.AgentMCPConf{ServiceToken: "service-secret"}},
	})
	_, err = logicSvc.Read(&types.ContextV1ReadRequest{Target: &types.ContextV1InputRef{
		ObjectType: "external_file", ObjectID: "requirement_asset:" + contextV1TestAssetUUID,
	}})
	if !errors.Is(err, ErrContextContentUnsupported) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func contextV1TestNullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: strings.TrimSpace(value) != ""}
}
