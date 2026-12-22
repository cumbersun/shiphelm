package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/transflow"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDefinitiveTransflowFailureOnlyAcceptsBusiness4xx(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "business 409", err: &transflow.ClientError{Kind: transflow.ErrorBusiness, HTTPStatus: 409}, want: true},
		{name: "missing task 404", err: &transflow.ClientError{Kind: transflow.ErrorBusiness, HTTPStatus: 404, Message: "任务不存在"}, want: true},
		{name: "illegal object id 500", err: &transflow.ClientError{Kind: transflow.ErrorUnavailable, HTTPStatus: 500, Message: "Argument passed in must be a string of 12 bytes or a string of 24 hex characters or an integer"}, want: true},
		{name: "remote 500", err: &transflow.ClientError{Kind: transflow.ErrorUnavailable, HTTPStatus: 500}, want: false},
		{name: "timeout", err: &transflow.ClientError{Kind: transflow.ErrorTimeout}, want: false},
		{name: "network", err: &transflow.ClientError{Kind: transflow.ErrorUnavailable}, want: false},
		{name: "local", err: errors.New("local failure"), want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := definitiveTransflowFailure(test.err); got != test.want {
				t.Fatalf("definitiveTransflowFailure() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestWriteTransflowClientErrorDoesNotExposeDownstreamUnauthorized(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/translation-orders/invalid-order", nil)
	rec := httptest.NewRecorder()

	writeTransflowClientError(rec, req, &transflow.ClientError{
		Kind:       transflow.ErrorBusiness,
		HTTPStatus: http.StatusUnauthorized,
		Code:       "INVALID_TRANSLATION_ORDER",
		Message:    "翻译单链接或 ID 错误，请检查",
	})

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"ORDER_NOT_FOUND"`) ||
		!strings.Contains(rec.Body.String(), "翻译单id错误") {
		t.Fatalf("invalid order id was not normalized: %s", rec.Body.String())
	}
}

func TestWriteTransflowClientErrorMapsInvalidOrderIDToNotFound(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{
			name: "illegal object id 500",
			err: &transflow.ClientError{
				Kind:       transflow.ErrorUnavailable,
				HTTPStatus: http.StatusInternalServerError,
				Message:    "Argument passed in must be a string of 12 bytes or a string of 24 hex characters or an integer",
			},
			wantStatus:  http.StatusNotFound,
			wantCode:    "ORDER_NOT_FOUND",
			wantMessage: "翻译单id错误",
		},
		{
			name: "missing task 404",
			err: &transflow.ClientError{
				Kind:       transflow.ErrorBusiness,
				HTTPStatus: http.StatusNotFound,
				Message:    "任务不存在",
			},
			wantStatus:  http.StatusNotFound,
			wantCode:    "ORDER_NOT_FOUND",
			wantMessage: "翻译单id错误",
		},
		{
			name: "real outage stays unavailable",
			err: &transflow.ClientError{
				Kind:       transflow.ErrorUnavailable,
				HTTPStatus: http.StatusInternalServerError,
				Message:    "upstream panic",
			},
			wantStatus:  http.StatusServiceUnavailable,
			wantCode:    "TRANSFLOW_UNAVAILABLE",
			wantMessage: "Transflow is unavailable",
		},
		{
			name: "token 401 does not look like missing order",
			err: &transflow.ClientError{
				Kind:       transflow.ErrorBusiness,
				HTTPStatus: http.StatusUnauthorized,
				Message:    "Token 验证失败",
			},
			wantStatus:  http.StatusUnprocessableEntity,
			wantCode:    "TRANSFLOW_BUSINESS_ERROR",
			wantMessage: "Token 验证失败",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/translation-orders/bad-id", nil)
			rec := httptest.NewRecorder()
			writeTransflowClientError(rec, req, test.err)
			if rec.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, test.wantStatus, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"code":"`+test.wantCode+`"`) ||
				!strings.Contains(rec.Body.String(), test.wantMessage) {
				t.Fatalf("body = %s, want code=%s message=%s", rec.Body.String(), test.wantCode, test.wantMessage)
			}
		})
	}
}

func TestHandleTransflowStatusUpdateErrorAcknowledgesMissingRelation(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/integrations/transflow/v1/translation-orders/status", nil)
	rec := httptest.NewRecorder()

	if !handleTransflowStatusUpdateError(rec, req, transflow.ErrRelationNotFound) {
		t.Fatal("missing relation error was not handled")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"result":"IGNORED_NOT_FOUND"`) {
		t.Fatalf("body = %s, want ignored result", rec.Body.String())
	}
}

func TestParseTransflowPage(t *testing.T) {
	for _, raw := range []string{"?page=0", "?page=x", "?pageSize=0", "?pageSize=101"} {
		req := httptest.NewRequest("GET", "/api/requirements/req/translation-orders"+raw, nil)
		if _, _, ok := parseTransflowPage(req); ok {
			t.Fatalf("query %q accepted", raw)
		}
	}
	req := httptest.NewRequest("GET", "/api/requirements/req/translation-orders?page=2&pageSize=100", nil)
	page, size, ok := parseTransflowPage(req)
	if !ok || page != 2 || size != 100 {
		t.Fatalf("page=%d size=%d ok=%v", page, size, ok)
	}
}

func TestParseTransflowSourceQuery(t *testing.T) {
	tests := []struct {
		name     string
		rawQuery string
		wantType string
		wantID   string
		wantOK   bool
	}{
		{name: "requirement", rawQuery: "?type=requirements&id=req-1", wantType: transflowObjectRequirements, wantID: "req-1", wantOK: true},
		{name: "bug", rawQuery: "?type=bugs&id=bug-1", wantType: transflowObjectBugs, wantID: "bug-1", wantOK: true},
		{name: "singular aliases", rawQuery: "?type=bug&id=bug-2", wantType: transflowObjectBugs, wantID: "bug-2", wantOK: true},
		{name: "missing type", rawQuery: "?id=req-1", wantOK: false},
		{name: "unsupported type", rawQuery: "?type=tasks&id=task-1", wantOK: false},
		{name: "missing id", rawQuery: "?type=requirements", wantOK: false},
		{name: "invalid id", rawQuery: "?type=requirements&id=%20", wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/internal/v1/integrations/transflow/v1/requirements"+test.rawQuery, nil)
			gotType, gotID, gotOK := parseTransflowSourceQuery(req)
			if gotType != test.wantType || gotID != test.wantID || gotOK != test.wantOK {
				t.Fatalf("parseTransflowSourceQuery() = (%q, %q, %v), want (%q, %q, %v)", gotType, gotID, gotOK, test.wantType, test.wantID, test.wantOK)
			}
		})
	}
}

func TestDeveloperUsersUsesRawRoleIntersection(t *testing.T) {
	users := []transflow.UserRef{
		{UserKey: "one", Roles: []string{"PM", "BE"}},
		{UserKey: "two", Roles: []string{"QC"}},
		{UserKey: "three", Roles: []string{"WBE"}},
	}
	got := developerUsers(users)
	if len(got) != 2 || got[0].UserKey != "one" || got[1].UserKey != "three" {
		t.Fatalf("developers = %+v", got)
	}
}

func TestBuildTransflowBusinessLineTreeNestsChildrenLikeBusinessesAPI(t *testing.T) {
	rootID := "biz-root"
	middleID := "biz-web3"
	updated := time.Date(2026, 8, 24, 7, 30, 0, 0, time.UTC)
	got := buildTransflowBusinessLineTree([]transflowBusinessLineRow{
		{BusinessLineID: "biz-root", Name: "交易", Status: "ACTIVE", UpdatedAt: updated},
		{BusinessLineID: "biz-web3", Name: "WEB3-交易", ParentID: &rootID, Status: "ACTIVE", UpdatedAt: updated},
		{BusinessLineID: "biz-swap", Name: "闪兑", ParentID: &middleID, Status: "ACTIVE", UpdatedAt: updated},
		{BusinessLineID: "biz-inactive", Name: "停用子线", ParentID: &rootID, Status: "INACTIVE", UpdatedAt: updated},
		{BusinessLineID: "biz-other", Name: "钱包", Status: "ACTIVE", UpdatedAt: updated},
	})

	if len(got) != 2 {
		t.Fatalf("root count = %d, want 2 complete parent list", len(got))
	}
	if got[0].BusinessLineID != "biz-root" || got[1].BusinessLineID != "biz-other" {
		t.Fatalf("root order = [%s %s], want [biz-root biz-other]", got[0].BusinessLineID, got[1].BusinessLineID)
	}
	if got[0].Children == nil || got[1].Children == nil {
		t.Fatal("children must be [] not null")
	}
	if len(got[1].Children) != 0 {
		t.Fatalf("wallet children = %+v, want empty", got[1].Children)
	}
	if len(got[0].Children) != 2 {
		t.Fatalf("trade children = %d, want 2", len(got[0].Children))
	}
	if got[0].Children[0].BusinessLineID != "biz-web3" || got[0].Children[1].BusinessLineID != "biz-inactive" {
		t.Fatalf("child order = [%s %s]", got[0].Children[0].BusinessLineID, got[0].Children[1].BusinessLineID)
	}
	child := got[0].Children[0]
	if child.Code != "biz-web3" || child.ParentID == nil || *child.ParentID != "biz-root" || child.Level != 2 || !child.Enabled {
		t.Fatalf("active child = %+v", child)
	}
	if got[0].Children[1].Enabled {
		t.Fatal("inactive child should keep enabled=false")
	}
	if child.Children == nil {
		t.Fatal("nested children must be [] not null")
	}
	if len(child.Children) != 1 || child.Children[0].BusinessLineID != "biz-swap" || child.Children[0].Level != 3 {
		t.Fatalf("third level = %+v", child.Children)
	}
}

func TestSelectTransflowBusinessLineBranchReturnsRootToSelectedLeaf(t *testing.T) {
	rootID := "biz-root"
	middleID := "biz-web3"
	tree := buildTransflowBusinessLineTree([]transflowBusinessLineRow{
		{BusinessLineID: rootID, Name: "交易", Status: "ACTIVE"},
		{BusinessLineID: middleID, Name: "WEB3-交易", ParentID: &rootID, Status: "ACTIVE"},
		{BusinessLineID: "biz-swap", Name: "闪兑", ParentID: &middleID, Status: "ACTIVE"},
		{BusinessLineID: "biz-contract", Name: "合约", ParentID: &middleID, Status: "ACTIVE"},
		{BusinessLineID: "biz-wallet", Name: "钱包", ParentID: &rootID, Status: "ACTIVE"},
	})

	got, ok := selectTransflowBusinessLineBranch(tree, "biz-swap")
	if !ok {
		t.Fatal("selected business line branch not found")
	}
	if got.BusinessLineID != rootID || len(got.Children) != 1 || got.Children[0].BusinessLineID != middleID {
		t.Fatalf("root branch = %+v", got)
	}
	if len(got.Children[0].Children) != 1 || got.Children[0].Children[0].BusinessLineID != "biz-swap" {
		t.Fatalf("selected path = %+v", got.Children[0].Children)
	}
	if got.Children[0].Children[0].Children == nil || len(got.Children[0].Children[0].Children) != 0 {
		t.Fatalf("selected leaf children = %#v, want []", got.Children[0].Children[0].Children)
	}
}

func TestTransflowBusinessLineTreeRefLoadsFullSelectedPath(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	updated := time.Date(2026, 8, 31, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`SELECT id, name, parent_id, status, updated_at FROM "business" WHERE deleted_at IS NULL ORDER BY created_at ASC, id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id", "status", "updated_at"}).
			AddRow("biz-root", "交易", nil, "ACTIVE", updated).
			AddRow("biz-web3", "WEB3-交易", "biz-root", "ACTIVE", updated).
			AddRow("biz-swap", "闪兑", "biz-web3", "ACTIVE", updated).
			AddRow("biz-other", "钱包", "biz-root", "ACTIVE", updated))

	req := httptest.NewRequest("GET", "/internal/v1/integrations/transflow/v1/requirements?type=requirements&id=req-1", nil)
	selection := transflowBusinessLineTreeRef(req, &svc.ServiceContext{DefaultDB: gormDB}, "biz-swap")
	if selection.BusinessLine == nil {
		t.Fatal("leadBusinessLine is empty")
	}
	got := *selection.BusinessLine
	if got.BusinessLineID != "biz-root" || len(got.Children) != 1 || got.Children[0].BusinessLineID != "biz-web3" ||
		len(got.Children[0].Children) != 1 || got.Children[0].Children[0].BusinessLineID != "biz-swap" {
		t.Fatalf("leadBusinessLine = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBuildTransflowBusinessLineTreeKeepsOrphanAsRoot(t *testing.T) {
	missingParent := "biz-gone"
	got := buildTransflowBusinessLineTree([]transflowBusinessLineRow{
		{BusinessLineID: "biz-orphan", Name: "孤儿", ParentID: &missingParent, Status: "ACTIVE"},
	})
	if len(got) != 1 || got[0].BusinessLineID != "biz-orphan" || got[0].Level != 2 {
		t.Fatalf("orphan root = %+v", got)
	}
}

func TestBuildTransflowBusinessLineTreeEmptyIsEmptySlice(t *testing.T) {
	got := buildTransflowBusinessLineTree(nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("empty tree = %#v, want []", got)
	}
}

func TestTransflowRequirementURLUsesForwardedOrigin(t *testing.T) {
	req := httptest.NewRequest("GET", "http://backend.local/api", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "codrive.example.com")
	got := transflowRequirementURL(req, "req-1")
	if got != "https://codrive.example.com/project-space/requirements/req-1" {
		t.Fatalf("url = %q", got)
	}
}

func TestTransflowBugURLUsesForwardedOrigin(t *testing.T) {
	req := httptest.NewRequest("GET", "http://backend.local/api", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "codrive.example.com")
	got := transflowBugURL(req, "bug-1")
	if got != "https://codrive.example.com/project-space/bugs/bug-1" {
		t.Fatalf("url = %q", got)
	}
}

func TestTransflowPrefillResponseKeepsExistingJSONFields(t *testing.T) {
	raw, err := json.Marshal(transflowRequirementPrefill{})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{
		"sourcePlatform", "requirementId", "requirementNo", "taskTitle", "requirementUrl",
		"requiresTranslation", "isCreatable", "blockedReason", "creator", "members",
		"developerOwners", "leadBusinessLine", "space", "translationDefaults",
	}
	if len(got) != len(wantKeys) {
		t.Fatalf("field count = %d, want %d: %s", len(got), len(wantKeys), raw)
	}
	for _, key := range wantKeys {
		if _, ok := got[key]; !ok {
			t.Fatalf("response field %q is missing: %s", key, raw)
		}
	}
	leadBusinessLine, ok := got["leadBusinessLine"].(map[string]any)
	if !ok || len(leadBusinessLine) != 0 {
		t.Fatalf("empty leadBusinessLine = %#v, want {}", got["leadBusinessLine"])
	}
}

func TestTransflowBugMembersUsesAssociatedRequirementRoles(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	mock.ExpectQuery(`(?s)JOIN bugs b ON b\.id = bwi\.bug_id AND b\.deleted_at IS NULL.*JOIN users u ON u\.id::text = wi\.assignee_user_id AND u\.deleted_at IS NULL.*LEFT JOIN requirement_participants rp ON rp\.requirement_id = b\.requirement_id AND rp\.user_id = u\.id AND rp\.deleted_at IS NULL.*LEFT JOIN roles ON roles\.id = rp\.role_id AND roles\.deleted_at IS NULL`).
		WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows([]string{"user_key", "role_key"}).
			AddRow("alice", "").
			AddRow("rock", "PD"))

	req := httptest.NewRequest("GET", "/internal/v1/integrations/transflow/v1/requirements?type=bugs&id=bug-1", nil)
	got, err := transflowBugMembers(req, &svc.ServiceContext{DefaultDB: gormDB}, "bug-1")
	if err != nil {
		t.Fatalf("transflowBugMembers: %v", err)
	}
	if len(got) != 2 || got[0].UserKey != "alice" || len(got[0].Roles) != 0 || got[1].UserKey != "rock" || len(got[1].Roles) != 1 || got[1].Roles[0] != "PD" {
		t.Fatalf("members = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTransflowSpaceRefEmptyWhenMissingID(t *testing.T) {
	got := transflowSpaceRef("", "研发")
	if got == nil || len(got) != 0 {
		t.Fatalf("empty space = %#v, want {}", got)
	}
}

func TestTransflowSpaceRefKeepsIDAndName(t *testing.T) {
	got := transflowSpaceRef("  space-1  ", "研发空间")
	if got["spaceId"] != "space-1" || got["name"] != "研发空间" || len(got) != 2 {
		t.Fatalf("space = %#v", got)
	}
}

func TestBuildTransflowSpacesMapsEnabledAndSkipsBlankIDs(t *testing.T) {
	updated := time.Date(2026, 8, 26, 9, 0, 0, 0, time.UTC)
	got := buildTransflowSpaces([]transflowSpaceRow{
		{SpaceID: "space-active", Name: "研发", Status: "ACTIVE", UpdatedAt: updated},
		{SpaceID: "  ", Name: "空白", Status: "ACTIVE", UpdatedAt: updated},
		{SpaceID: "space-off", Name: "停用", Status: "INACTIVE", UpdatedAt: updated},
	})
	if len(got) != 2 {
		t.Fatalf("count = %d, want 2", len(got))
	}
	if got[0].SpaceID != "space-active" || got[0].Name != "研发" || !got[0].Enabled || !got[0].UpdatedAt.Equal(updated) {
		t.Fatalf("active = %+v", got[0])
	}
	if got[1].SpaceID != "space-off" || got[1].Enabled {
		t.Fatalf("inactive = %+v", got[1])
	}
}

func TestBuildTransflowSpacesEmptyIsEmptySlice(t *testing.T) {
	got := buildTransflowSpaces(nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("empty spaces = %#v, want []", got)
	}
}
