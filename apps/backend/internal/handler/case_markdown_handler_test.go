package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// md 真源集合 HTTP 契约（技术方案 §21.3）：按 tradeui 推送脚本的 JSON 形状（含平台不用的 req_uid / dialect_meta 对象）
// 走 handler 全链（httpx.Parse → logic → 信封）；集合图/版本接口对 md 集合返回 markdown 视图；
// download-markdown 路径段 doc_key 含中文，直出原文字节。CASE_POSTGRES_TEST_DSN 门控，与 logic 集成测试同一本地库。

func caseMarkdownHandlerDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("CASE_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("CASE_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	return db
}

func TestCaseMarkdownHandlersPushContract(t *testing.T) {
	db := caseMarkdownHandlerDB(t)
	uid, space, biz := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`insert into users(id, username) values (?, 'case-md-http') on conflict do nothing`, []any{uid}},
		{`insert into spaces(id, name) values (?, 'ts')`, []any{space}},
		{`insert into business(id, name) values (?, 'tb')`, []any{biz}},
		{`insert into space_business(space_id, business_id) values (?, ?) on conflict do nothing`, []any{space, biz}},
	} {
		if err := db.Exec(stmt.sql, stmt.args...).Error; err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	svcCtx := &svc.ServiceContext{Config: config.Config{}, DefaultDB: db}
	svcCtx.CaseModuleRepo = repo.NewCaseModuleRepository(db)
	svcCtx.CaseSetRepo = repo.NewCaseSetRepository(db)
	svcCtx.CaseRepo = repo.NewCaseRepository(db)
	svcCtx.SpaceRepo = repo.NewSpaceRepository(db)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, uid)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{biz}})
	mdBytes, err := os.ReadFile(filepath.Join("..", "pkg", "caseimport", "testdata", "case_design_ui.md"))
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	md := string(mdBytes)
	key := "MM-交易闪兑优化需求-ui-20261030120000-" + uuid.NewString()[:4]

	// 推送脚本的请求体形状（qc-infra import 契约字段 + 平台要求的 business_id）。
	payload, _ := json.Marshal(map[string]any{
		"md": md, "requirement_name": "交易闪兑优化需求", "workflow": "ui", "case_format": "case_design",
		"req_uid": "REQ-2610-8S6YT1", "doc_key": key, "dialect_meta": map[string]any{"dialect": "case_design", "schema": 1},
		"operator": "tester", "business_id": biz,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/case-docs", bytes.NewReader(payload)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CaseMarkdownImportHandler(svcCtx)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import status = %d body = %s", rec.Code, rec.Body.String())
	}
	var imported struct {
		Data types.CaseMarkdownImportResp `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode import: %v", err)
	}
	if imported.Data.DocKey != key || imported.Data.DocVersion != 1 || imported.Data.CaseCount == 0 ||
		imported.Data.URL != "/test-cases/sets/"+url.PathEscape(key) || uuid.Validate(imported.Data.ID) != nil {
		t.Fatalf("import resp = %+v", imported.Data)
	}

	withID := func(method, path, id string) *http.Request {
		r := httptest.NewRequest(method, path, nil).WithContext(ctx)
		return pathvar.WithVars(r, map[string]string{"id": id})
	}
	// 页面走集合图接口（路径段 doc_key 由访问中间件改写为 uuid，这里直接给 uuid）。
	rec = httptest.NewRecorder()
	CaseGraphHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/graph", imported.Data.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("graph status = %d body = %s", rec.Code, rec.Body.String())
	}
	var graph struct {
		Data types.CaseGraphResp `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil {
		t.Fatalf("decode graph: %v", err)
	}
	if graph.Data.View != "markdown" || graph.Data.Version != 1 || graph.Data.Set.DocKey != key ||
		len(graph.Data.Cases) != imported.Data.CaseCount || len(graph.Data.Groups) == 0 || graph.Data.Cases[0].Raw == "" {
		t.Fatalf("graph = view %s version %d set %s cases %d groups %d", graph.Data.View, graph.Data.Version, graph.Data.Set.DocKey, len(graph.Data.Cases), len(graph.Data.Groups))
	}

	rec = httptest.NewRecorder()
	CaseSetVersionsHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/versions", imported.Data.ID))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"case_count"`) || !strings.Contains(rec.Body.String(), `"operator":"tester"`) {
		t.Fatalf("versions status = %d body = %s", rec.Code, rec.Body.String())
	}

	// 脑图编辑保存：ops 走 httpx.Parse（嵌套对象数组），落 v2；回滚落 v3。
	withJSON := func(path, id string, body any) *http.Request {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		return pathvar.WithVars(r, map[string]string{"id": id})
	}
	rec = httptest.NewRecorder()
	CaseMarkdownOpsHandler(svcCtx)(rec, withJSON("/api/case-sets/"+imported.Data.ID+"/markdown/ops", imported.Data.ID, map[string]any{
		"base_version": 1,
		"ops": []map[string]any{
			{"op": "rename_case", "case_id": "g1-1-c1", "title": "HTTP 改名"},
			{"op": "add_case", "temp_id": "tmpc-1", "group_id": "g1-1", "title": "HTTP 新增"},
		},
	}))
	if rec.Code != http.StatusOK {
		t.Fatalf("ops status = %d body = %s", rec.Code, rec.Body.String())
	}
	var edited struct {
		Data types.CaseMarkdownOpsResp `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &edited); err != nil {
		t.Fatalf("decode ops: %v", err)
	}
	if edited.Data.MarkdownVersion != 2 || edited.Data.CaseCount != imported.Data.CaseCount+1 || edited.Data.Added["tmpc-1"] == "" {
		t.Fatalf("ops resp = %+v", edited.Data)
	}
	rec = httptest.NewRecorder()
	CaseGraphHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/graph", imported.Data.ID))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "HTTP 改名") || !strings.Contains(rec.Body.String(), `"version":2`) {
		t.Fatalf("graph after ops status = %d body = %.200s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	CaseMarkdownRollbackHandler(svcCtx)(rec, withJSON("/api/case-sets/"+imported.Data.ID+"/markdown/rollback", imported.Data.ID, map[string]any{"to_version": 1}))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"markdown_version":3`) {
		t.Fatalf("rollback status = %d body = %s", rec.Code, rec.Body.String())
	}

	// 全文：读 v3 原文 → 整篇替换落 v4。
	rec = httptest.NewRecorder()
	CaseMarkdownContentHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/markdown/content", imported.Data.ID))
	var content struct {
		Data types.CaseMarkdownContentResp `json:"data"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &content) != nil || content.Data.Content != md || content.Data.MarkdownVersion != 3 {
		t.Fatalf("content status = %d version %d", rec.Code, content.Data.MarkdownVersion)
	}
	replaceReq := withJSON("/api/case-sets/"+imported.Data.ID+"/markdown/content", imported.Data.ID, map[string]any{"base_version": 3, "content": md + "\n<!-- http edit -->\n"})
	replaceReq.Method = http.MethodPut
	rec = httptest.NewRecorder()
	CaseMarkdownReplaceHandler(svcCtx)(rec, replaceReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"markdown_version":4`) {
		t.Fatalf("replace status = %d body = %s", rec.Code, rec.Body.String())
	}

	// /cases：按 doc_key 路径段，键名对齐 qc-infra。
	rec = httptest.NewRecorder()
	CaseMarkdownCasesHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-docs/"+url.PathEscape(key)+"/cases", key))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dialect":"ui"`) || !strings.Contains(rec.Body.String(), `"docKey":"`+key+`"`) || !strings.Contains(rec.Body.String(), `"moduleId":"mod-`) {
		t.Fatalf("cases status = %d body = %.300s", rec.Code, rec.Body.String())
	}

	// XMind：zip 直出。
	rec = httptest.NewRecorder()
	CaseMarkdownDownloadXMindHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/markdown/xmind", imported.Data.ID))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/vnd.xmind.workbook" || !bytes.HasPrefix(rec.Body.Bytes(), []byte("PK")) ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), ".xmind") {
		t.Fatalf("xmind status = %d ct %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// 草稿：PUT（嵌套数组经 httpx.Parse）→ GET 读回 → DELETE。
	draftReq := withJSON("/api/case-sets/"+imported.Data.ID+"/markdown/draft", imported.Data.ID, map[string]any{
		"base_version": 4,
		"ops":          []map[string]any{{"op": "rename_group", "group_id": "g1", "name": "草稿"}},
		"temp_kinds":   []map[string]any{{"id": "n1", "kind": "group"}},
	})
	draftReq.Method = http.MethodPut
	rec = httptest.NewRecorder()
	CaseMarkdownDraftPutHandler(svcCtx)(rec, draftReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"exists":true`) {
		t.Fatalf("draft put status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	CaseMarkdownDraftGetHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/markdown/draft", imported.Data.ID))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"草稿"`) || !strings.Contains(rec.Body.String(), `"kind":"group"`) {
		t.Fatalf("draft get status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	CaseMarkdownDraftDeleteHandler(svcCtx)(rec, withID(http.MethodDelete, "/api/case-sets/"+imported.Data.ID+"/markdown/draft", imported.Data.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("draft delete status = %d body = %s", rec.Code, rec.Body.String())
	}

	// 评审结论（2026-11-25）：对当前 v4 给通过，记下谁点的；历史接口读回结论、版本与备注。
	// 2026-12-02 起通过时把未标的用例写上「通过」落成 v5，响应带 marked_count，结论记在 v5。
	rec = httptest.NewRecorder()
	CaseMarkdownReviewHandler(svcCtx)(rec, withJSON("/api/case-sets/"+imported.Data.ID+"/markdown/review", imported.Data.ID, map[string]any{
		"base_version": 4, "decision": "APPROVED", "note": "HTTP 通过",
	}))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"effective_review_status":"APPROVED"`) ||
		!strings.Contains(rec.Body.String(), `"created_by":"`+uid+`"`) || !strings.Contains(rec.Body.String(), `"created_by_name":"case-md-http"`) ||
		!strings.Contains(rec.Body.String(), `"marked_count":`) || strings.Contains(rec.Body.String(), `"marked_count":0`) || !strings.Contains(rec.Body.String(), `"markdown_version":5`) {
		t.Fatalf("review status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	CaseMarkdownReviewsHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-sets/"+imported.Data.ID+"/markdown/reviews", imported.Data.ID))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"decision":"APPROVED"`) ||
		!strings.Contains(rec.Body.String(), `"markdown_version":5`) || !strings.Contains(rec.Body.String(), `"note":"HTTP 通过"`) {
		t.Fatalf("reviews status = %d body = %s", rec.Code, rec.Body.String())
	}

	// 下载脚本按 doc_key 走路径段。
	rec = httptest.NewRecorder()
	CaseMarkdownDownloadHandler(svcCtx)(rec, withID(http.MethodGet, "/api/case-docs/"+url.PathEscape(key)+"/download-markdown?version=1", key))
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/markdown; charset=utf-8" {
		t.Fatalf("download content-type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, "filename*=UTF-8''") {
		t.Fatalf("download content-disposition = %q", cd)
	}
	if !bytes.Equal(rec.Body.Bytes(), mdBytes) {
		t.Fatalf("download bytes differ from pushed markdown (%d vs %d)", rec.Body.Len(), len(mdBytes))
	}
}

// 列表页「导入」弹窗的请求体带 structured_fallback（2026-12-02）：新版生成的用例不再存成纯文档，
// 响应带 structured / import_id，批次在后台走到 DONE；没带需求时 400 CASE_IMPORT_REQUIREMENT_REQUIRED。
func TestCaseMarkdownImportHandlerStructuredFallback(t *testing.T) {
	db := caseMarkdownHandlerDB(t)
	uid, space, biz := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`insert into users(id, username) values (?, 'case-md-http-atk') on conflict do nothing`, []any{uid}},
		{`insert into spaces(id, name) values (?, 'ts')`, []any{space}},
		{`insert into business(id, name) values (?, 'tb')`, []any{biz}},
		{`insert into space_business(space_id, business_id) values (?, ?) on conflict do nothing`, []any{space, biz}},
	} {
		if err := db.Exec(stmt.sql, stmt.args...).Error; err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	svcCtx := &svc.ServiceContext{Config: config.Config{}, DefaultDB: db}
	svcCtx.CaseModuleRepo = repo.NewCaseModuleRepository(db)
	svcCtx.CaseSetRepo = repo.NewCaseSetRepository(db)
	svcCtx.CaseRepo = repo.NewCaseRepository(db)
	svcCtx.SpaceRepo = repo.NewSpaceRepository(db)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, uid)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{biz}})
	mdBytes, err := os.ReadFile(filepath.Join("..", "pkg", "caseimport", "testdata", "atk_native.md"))
	if err != nil {
		t.Fatalf("sample: %v", err)
	}
	post := func(body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		payload, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/case-docs", bytes.NewReader(payload)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		CaseMarkdownImportHandler(svcCtx)(rec, req)
		return rec
	}

	rec := post(map[string]any{"md": string(mdBytes), "structured_fallback": true, "business_id": biz, "space_id": space})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "CASE_IMPORT_REQUIREMENT_REQUIRED") {
		t.Fatalf("missing requirement status = %d body = %s", rec.Code, rec.Body.String())
	}

	rec = post(map[string]any{"md": string(mdBytes), "structured_fallback": true, "business_id": biz, "space_id": space, "requirement_id": uuid.NewString()})
	if rec.Code != http.StatusOK {
		t.Fatalf("structured import status = %d body = %s", rec.Code, rec.Body.String())
	}
	var imported struct {
		Data types.CaseMarkdownImportResp `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &imported); err != nil {
		t.Fatalf("decode import: %v", err)
	}
	if !strings.Contains(rec.Body.String(), `"structured":true`) || imported.Data.ImportID == "" || imported.Data.CaseFormat != "atk" ||
		imported.Data.CaseCount == 0 || imported.Data.URL != "/test-cases/sets/"+imported.Data.ID {
		t.Fatalf("structured import body = %s", rec.Body.String())
	}
	deadline := time.Now().Add(30 * time.Second)
	status := ""
	for time.Now().Before(deadline) {
		st, cerr := logic.CaseImportGet(ctx, svcCtx, imported.Data.ImportID)
		if cerr != nil {
			t.Fatalf("import status: %v", cerr)
		}
		status = st.Status
		if status == "DONE" || status == "FAILED" || status == "AWAITING_RESOLUTION" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status != "DONE" {
		t.Fatalf("import settled as %q", status)
	}
}
