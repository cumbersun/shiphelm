package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 灰度开关已下线（配置项已删除）：空配置下用例域不被任何功能开关拦截，
// 与 BUG/需求一致放行到下一层（数据可见性由业务线授权在 logic 层收敛）。
func TestCaseAccessMiddlewareNoFeatureGate(t *testing.T) {
	cfg := config.Config{}
	mw := NewCaseAccessMiddleware(&svc.ServiceContext{Config: cfg})
	called := false
	h := mw(func(w http.ResponseWriter, r *http.Request) { called = true })

	req := httptest.NewRequest(http.MethodGet, "/api/case-sets", nil)
	rec := httptest.NewRecorder()
	h(rec, req)
	if !called {
		t.Fatal("next should be called: gray rollout retired, no feature gate")
	}
}

// 对象路由：非法 uuid 直接 404，不触达数据库（case-sets / case-docs 除外：非 uuid 段按 doc_key 点查，见下）。
func TestCaseAccessMiddlewareInvalidObjectID(t *testing.T) {
	cfg := config.Config{}
	mw := NewCaseAccessMiddleware(&svc.ServiceContext{Config: cfg})
	h := mw(func(w http.ResponseWriter, r *http.Request) { t.Fatal("next should not run") })

	req := httptest.NewRequest(http.MethodGet, "/api/cases/not-a-uuid", nil)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// 创建/列表类路由（无路径对象）放行到下一层。
func TestCaseAccessMiddlewarePassesListRoutes(t *testing.T) {
	cfg := config.Config{}
	mw := NewCaseAccessMiddleware(&svc.ServiceContext{Config: cfg})
	called := false
	h := mw(func(w http.ResponseWriter, r *http.Request) { called = true })

	for _, path := range []string{"/api/case-sets", "/api/case-modules", "/api/case-recycle", "/api/case-converts/preview"} {
		called = false
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h(rec, req)
		if !called {
			t.Fatalf("next not called for %s", path)
		}
	}
}

func TestCaseObjectFromPath(t *testing.T) {
	cases := []struct {
		path     string
		wantType string
		wantID   string
		wantOK   bool
	}{
		{"/api/case-sets/id-1/graph", "case-sets", "id-1", true},
		{"/api/cases/id-2", "cases", "id-2", true},
		{"/api/case-business-settings/b-1", "case-business-settings", "b-1", true},
		{"/api/case-sets/MM-需求-ui-20261030-1/graph", "case-sets", "MM-需求-ui-20261030-1", true},
		{"/api/case-docs/MM-需求-ui-20261030-1/download-markdown", "case-docs", "MM-需求-ui-20261030-1", true},
		{"/api/case-docs", "", "", false},
		{"/api/case-sets", "", "", false},
		{"/api/case-recycle", "", "", false},
		{"/api/case-converts/preview", "", "", false},
	}
	for _, tc := range cases {
		gotType, gotID, ok := caseObjectFromPath(tc.path)
		if gotType != tc.wantType || gotID != tc.wantID || ok != tc.wantOK {
			t.Fatalf("caseObjectFromPath(%s) = (%s,%s,%v), want (%s,%s,%v)",
				tc.path, gotType, gotID, ok, tc.wantType, tc.wantID, tc.wantOK)
		}
	}
}

// 拒绝口径分层（§18）：GET → 404；写且持 VIEW → 403 CASE_PERMISSION_DENIED；写且无 VIEW → 404。
func TestCaseDomainDenyResponse(t *testing.T) {
	get := httptest.NewRequest(http.MethodGet, "/api/case-sets/x", nil)
	post := httptest.NewRequest(http.MethodPost, "/api/case-sets/x/publish", nil)
	other := httptest.NewRequest(http.MethodGet, "/api/requirements", nil)

	vcView := &permission.ValidatorContext{Data: map[string]interface{}{"case_has_view": true}}
	vcNoView := &permission.ValidatorContext{Data: map[string]interface{}{}}

	if status, code, _, ok := caseDomainDenyResponse(get, vcView); !ok || status != 404 || code != "CASE_NOT_FOUND" {
		t.Fatalf("GET deny = (%d,%s,%v)", status, code, ok)
	}
	if status, code, _, ok := caseDomainDenyResponse(post, vcView); !ok || status != 403 || code != "CASE_PERMISSION_DENIED" {
		t.Fatalf("POST deny with view = (%d,%s,%v)", status, code, ok)
	}
	if status, code, _, ok := caseDomainDenyResponse(post, vcNoView); !ok || status != 404 || code != "CASE_NOT_FOUND" {
		t.Fatalf("POST deny without view = (%d,%s,%v)", status, code, ok)
	}
	if _, _, _, ok := caseDomainDenyResponse(other, vcView); ok {
		t.Fatal("non-case path should not map")
	}
}

// md 真源集合（§21）：case-sets / case-docs 路径段可为 doc_key（非 uuid）——不做 uuid 预校验，按 doc_key 列点查；
// case-sets 命中后把路径变量 id 改写成集合 uuid；未命中 404。
func TestCaseAccessMiddlewareResolvesSetByDocKey(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm: %v", err)
	}
	const key = "MM-需求-ui-20261030-1"
	const setID = "11111111-2222-4333-8444-555555555555"
	mock.ExpectQuery(`from case_sets where doc_key = \$1`).
		WithArgs(key).
		WillReturnRows(sqlmock.NewRows([]string{"set_id", "business_id", "space_id"}).AddRow(setID, "biz-1", "space-1"))
	mock.ExpectQuery(`from case_sets where doc_key = \$1`).
		WithArgs(key).
		WillReturnRows(sqlmock.NewRows([]string{"set_id", "business_id", "space_id"}).AddRow(setID, "biz-1", "space-1"))
	mock.ExpectQuery(`from case_sets where doc_key = \$1`).
		WithArgs("MM-missing").
		WillReturnRows(sqlmock.NewRows([]string{"set_id", "business_id", "space_id"}))

	mw := NewCaseAccessMiddleware(&svc.ServiceContext{Config: config.Config{}, DefaultDB: db})
	called := false
	var ref ctxkey.CaseObjectRef
	var pathID string
	h := mw(func(w http.ResponseWriter, r *http.Request) {
		called = true
		ref, _ = ctxkey.GetCaseObjectRef(r.Context())
		pathID = pathvar.Vars(r)["id"]
	})

	req := httptest.NewRequest(http.MethodGet, "/api/case-sets/MM-%E9%9C%80%E6%B1%82-ui-20261030-1/graph", nil)
	req = pathvar.WithVars(req, map[string]string{"id": key})
	rec := httptest.NewRecorder()
	h(rec, req)
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("doc_key set path should pass: called=%v code=%d body=%s", called, rec.Code, rec.Body.String())
	}
	if ref.SetID != setID || ref.BusinessID != "biz-1" || pathID != setID {
		t.Fatalf("ref = %+v path id = %q, want set %s", ref, pathID, setID)
	}

	called, pathID = false, ""
	req = httptest.NewRequest(http.MethodGet, "/api/case-docs/MM-%E9%9C%80%E6%B1%82-ui-20261030-1/download-markdown", nil)
	req = pathvar.WithVars(req, map[string]string{"id": key})
	rec = httptest.NewRecorder()
	h(rec, req)
	if !called || rec.Code != http.StatusOK || ref.SetID != setID || pathID != key {
		t.Fatalf("case-docs path: called=%v code=%d ref=%+v path id=%q (must stay doc_key)", called, rec.Code, ref, pathID)
	}

	called = false
	req = httptest.NewRequest(http.MethodGet, "/api/case-sets/MM-missing/graph", nil)
	rec = httptest.NewRecorder()
	h(rec, req)
	if called || rec.Code != http.StatusNotFound {
		t.Fatalf("missing doc_key should 404: called=%v code=%d", called, rec.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
