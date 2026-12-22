package logic

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/caseimport"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// md 真源集合集成测试（技术方案 §21.7）：CASE_POSTGRES_TEST_DSN 门控；对象存储用记录 Put 的假客户端
// 与假登记模型隔离（登记模型同时把行写进本地 storage_objects，满足版本表外键，形态同生产）。

type caseMdFakeStorage struct {
	puts []storage.PutObjectInput
	err  error
}

func (s *caseMdFakeStorage) Put(_ context.Context, in storage.PutObjectInput) (storage.ObjectInfo, error) {
	if s.err != nil {
		return storage.ObjectInfo{}, s.err
	}
	s.puts = append(s.puts, in)
	return storage.ObjectInfo{Provider: "s3", Bucket: "test-bucket", Key: in.Key, ContentType: in.ContentType, SizeBytes: int64(len(in.Body))}, nil
}
func (s *caseMdFakeStorage) Get(context.Context, string) ([]byte, error) { return nil, nil }
func (s *caseMdFakeStorage) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, nil
}
func (s *caseMdFakeStorage) SignURL(context.Context, string, int) (string, error) { return "", nil }
func (s *caseMdFakeStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "", nil
}

type caseMdFakeObjects struct {
	db   *gorm.DB
	rows []*model.StorageObject
}

func (m *caseMdFakeObjects) Insert(_ context.Context, row *model.StorageObject) error {
	m.rows = append(m.rows, row)
	return m.db.Exec(`insert into storage_objects(id, provider, bucket, object_key, content_type, size_bytes, status, created_by, extra)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb)`,
		row.Id, row.Provider, row.Bucket, row.ObjectKey, row.ContentType.String, row.SizeBytes.Int64, row.Status, row.CreatedBy.String, row.Extra).Error
}
func (m *caseMdFakeObjects) FindOne(context.Context, string) (*model.StorageObject, error) {
	return nil, nil
}
func (m *caseMdFakeObjects) FindOneByBucketKey(context.Context, string, string) (*model.StorageObject, error) {
	return nil, nil
}
func (m *caseMdFakeObjects) FindActiveByBucketKeyPrefix(context.Context, string, string) ([]*model.StorageObject, error) {
	return nil, nil
}
func (m *caseMdFakeObjects) FindDraftBefore(context.Context, time.Time, int) ([]*model.StorageObject, error) {
	return nil, nil
}
func (m *caseMdFakeObjects) CountDraftsByCreatorAndExtraKey(context.Context, string, string, time.Time) (int, error) {
	return 0, nil
}
func (m *caseMdFakeObjects) MarkDeleted(context.Context, string) error          { return nil }
func (m *caseMdFakeObjects) UpdateStatus(context.Context, string, string) error { return nil }

func caseMdSample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "pkg", "caseimport", "testdata", name))
	if err != nil {
		t.Fatalf("read sample %s: %v", name, err)
	}
	return string(b)
}

func caseMdSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func caseMdExpectedCount(t *testing.T, kind caseimport.Kind, md string) int {
	t.Helper()
	parsed, err := caseimport.Parse(kind, []byte(md))
	if err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	return caseMarkdownCountCases(parsed.Groups)
}

func caseMdVersionRows(t *testing.T, db *gorm.DB, setID string) []repo.CaseSetMarkdownVersionRow {
	t.Helper()
	var rows []repo.CaseSetMarkdownVersionRow
	if err := db.Where("set_id = ?", setID).Order("version").Find(&rows).Error; err != nil {
		t.Fatalf("version rows: %v", err)
	}
	return rows
}

func caseMdSetByKey(t *testing.T, db *gorm.DB, key string) (*repo.CaseSetRow, bool) {
	t.Helper()
	var row repo.CaseSetRow
	res := db.Where("doc_key = ?", key).Limit(1).Find(&row)
	if res.Error != nil {
		t.Fatalf("set by key: %v", res.Error)
	}
	return &row, res.RowsAffected == 1
}

// 首推：建 ACTIVE 的需求目录集合（空间由 space_business 推导、模块归「未分类」）、落 v1 版本行、镜像登记并回填。
func TestCaseMarkdownImportCreatesSetVersionAndMirror(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	store := &caseMdFakeStorage{}
	objects := &caseMdFakeObjects{db: db}
	f.svcCtx.StorageClient = store
	f.svcCtx.StorageObjectsModel = objects

	md := caseMdSample(t, "aacw_api.md")
	key := "MM-md-test-api-" + uuid.NewString()[:8]
	resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: md, RequirementName: "交易闪兑优化需求", Workflow: "api", CaseFormat: "aacw", DocKey: key,
		Operator: "tester", BusinessID: f.biz,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	want := caseMdExpectedCount(t, caseimport.KindAacw, md)
	if resp.DocVersion != 1 || resp.DocKey != key || resp.CaseSHA256 != caseMdSHA(md) || resp.CaseCount != want ||
		resp.Workflow != "api" || resp.CaseFormat != "aacw" || resp.URL != "/test-cases/sets/"+url.PathEscape(key) {
		t.Fatalf("resp = %+v", resp)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, resp.ID)
	if cerr != nil {
		t.Fatalf("get set: %v", cerr)
	}
	if set.DocKey != key || set.MarkdownVersion != 1 || set.MarkdownFormat != "aacw" || set.Name != "交易闪兑优化需求" ||
		set.SpaceID != f.space || set.BusinessID != f.biz || set.ModuleID != f.module || set.CatalogType != "REQUIREMENT" ||
		set.Status != "ACTIVE" || set.ActiveCaseCount != want || set.TotalCaseCount != want || set.OwnerID != f.uid {
		t.Fatalf("set = %+v", set)
	}
	rows := caseMdVersionRows(t, db, resp.ID)
	if len(rows) != 1 {
		t.Fatalf("version rows = %d", len(rows))
	}
	v := rows[0]
	if v.Version != 1 || v.Content != md || v.ContentSHA256 != caseMdSHA(md) || v.CaseCount != want || v.Source != "import" ||
		v.Operator != "tester" || strOrEmpty(v.CreatedBy) != f.uid || v.StorageObjectID == nil {
		t.Fatalf("version row = %+v", v)
	}
	if len(store.puts) != 1 || len(objects.rows) != 1 {
		t.Fatalf("mirror puts = %d registered = %d", len(store.puts), len(objects.rows))
	}
	wantKey := storage.CaseSetMarkdownObjectKey(f.space, resp.ID, 1, *v.StorageObjectID, "content.md")
	if store.puts[0].Key != wantKey || string(store.puts[0].Body) != md || store.puts[0].ContentType != "text/markdown; charset=utf-8" {
		t.Fatalf("put = key %s ct %s", store.puts[0].Key, store.puts[0].ContentType)
	}
	if obj := objects.rows[0]; obj.Id != *v.StorageObjectID || obj.Status != "ACTIVE" || !strings.Contains(obj.Extra, key) {
		t.Fatalf("registered object = %+v", obj)
	}
}

// 同 doc_key 再推：追加版本、集合名不被改写、无需再带业务线；版本列表与图谱按版本读取。
func TestCaseMarkdownImportAppendsVersionOnSameKey(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	md1 := caseMdSample(t, "case_design_ui.md")
	md2 := md1 + "\n\n<!-- v2 -->\n"
	key := "MM-md-test-ui-" + uuid.NewString()[:8]
	first, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: md1, RequirementName: "闪兑 UI", DocKey: key, BusinessID: f.biz, SpaceID: f.space, Operator: "a",
	})
	if cerr != nil {
		t.Fatalf("first: %v", cerr)
	}
	second, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: md2, RequirementName: "改名不生效", DocKey: key, Operator: "b", BaseVersion: 1,
	})
	if cerr != nil {
		t.Fatalf("second: %v", cerr)
	}
	if second.ID != first.ID || second.DocVersion != 2 || second.CaseFormat != "case_design" || second.Workflow != "ui" {
		t.Fatalf("second = %+v (first id %s)", second, first.ID)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, first.ID)
	if cerr != nil || set.MarkdownVersion != 2 || set.Name != "闪兑 UI" {
		t.Fatalf("set = %+v err = %v", set, cerr)
	}
	versions, cerr := CaseSetVersions(f.ctx, f.svcCtx, first.ID)
	if cerr != nil {
		t.Fatalf("versions: %v", cerr)
	}
	if len(versions.Versions) != 2 || versions.Versions[0].Version != 2 || versions.Versions[0].Operator != "b" ||
		versions.Versions[1].ContentSHA256 != caseMdSHA(md1) || versions.Versions[0].CaseCount != second.CaseCount {
		t.Fatalf("versions = %+v", versions.Versions)
	}
	latest, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: first.ID})
	if cerr != nil || latest.View != "markdown" || latest.Version != 2 {
		t.Fatalf("latest graph = view %s version %d err %v", latest.View, latest.Version, cerr)
	}
	old, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: first.ID, Version: 1})
	if cerr != nil || old.View != "markdown" || old.Version != 1 || len(old.Cases) != first.CaseCount {
		t.Fatalf("v1 graph = %+v err %v", old, cerr)
	}
}

// 镜像失败整笔回滚：既无集合也无版本行。
func TestCaseMarkdownImportMirrorFailureLeavesNothing(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	f.svcCtx.StorageClient = &caseMdFakeStorage{err: errors.New("s3 down")}
	f.svcCtx.StorageObjectsModel = &caseMdFakeObjects{db: db}
	key := "MM-md-test-fail-" + uuid.NewString()[:8]
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "aacw_api.md"), DocKey: key, BusinessID: f.biz, SpaceID: f.space,
	}); cerr == nil {
		t.Fatal("expected mirror failure")
	}
	if _, found := caseMdSetByKey(t, db, key); found {
		t.Fatal("set should not exist after rollback")
	}
}

// 参数与冲突：首推缺业务线、doc_key 形态、空正文、解析不到用例、格式不一致、base_version 过期。
func TestCaseMarkdownImportValidationAndConflicts(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	api := caseMdSample(t, "aacw_api.md")
	ui := caseMdSample(t, "case_design_ui.md")
	expectCode := func(name string, req *types.CaseMarkdownImportReq, code string) {
		t.Helper()
		_, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, req)
		if cerr == nil || cerr.Code != code {
			t.Fatalf("%s: err = %v, want %s", name, cerr, code)
		}
	}
	expectCode("no business", &types.CaseMarkdownImportReq{MD: api, DocKey: "MM-md-nobiz-" + uuid.NewString()[:8]}, "CASE_INVALID_PARAM")
	expectCode("uuid key", &types.CaseMarkdownImportReq{MD: api, DocKey: uuid.NewString(), BusinessID: f.biz, SpaceID: f.space}, "CASE_INVALID_PARAM")
	expectCode("bad key", &types.CaseMarkdownImportReq{MD: api, DocKey: "a/b", BusinessID: f.biz, SpaceID: f.space}, "CASE_INVALID_PARAM")
	expectCode("empty", &types.CaseMarkdownImportReq{BusinessID: f.biz, SpaceID: f.space}, "CASE_INVALID_PARAM")
	expectCode("no cases", &types.CaseMarkdownImportReq{MD: "# 标题\n\n随便一段", CaseFormat: "aacw", BusinessID: f.biz, SpaceID: f.space}, "CASE_MARKDOWN_PARSE_FAILED")
	expectCode("other business", &types.CaseMarkdownImportReq{MD: api, DocKey: "MM-md-other-" + uuid.NewString()[:8], BusinessID: uuid.NewString(), SpaceID: f.space}, "CASE_BUSINESS_NOT_ENABLED")

	key := "MM-md-test-conflict-" + uuid.NewString()[:8]
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: api, DocKey: key, BusinessID: f.biz, SpaceID: f.space}); cerr != nil {
		t.Fatalf("seed: %v", cerr)
	}
	expectCode("format mismatch", &types.CaseMarkdownImportReq{MD: ui, DocKey: key}, "CASE_MARKDOWN_FORMAT_MISMATCH")
	expectCode("stale base", &types.CaseMarkdownImportReq{MD: api, DocKey: key, BaseVersion: 5}, "CASE_MARKDOWN_VERSION_CONFLICT")
}

// 认不出用例格式的正文按纯文档保存：原文照存、版本照记、用例数 0，集合名取第一个一级标题；图谱不出分组和用例；
// 全文替换、同 doc_key 再推、回滚照常走版本链；不支持脑图编辑；往纯文档集合推一份认得出的用例 md，按格式不一致拒绝。
func TestCaseMarkdownImportPlainFallback(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	store := &caseMdFakeStorage{}
	f.svcCtx.StorageClient = store
	f.svcCtx.StorageObjectsModel = &caseMdFakeObjects{db: db}

	md := "# 执行契约（用例清单）\n\n## WEB-HOT-001 关注流默认展示\n- 优先级：P0\n- 测试步骤：打开关注流页面。\n- 预期结果：页面正常打开。\n"
	key := "MM-md-plain-" + uuid.NewString()[:8]
	resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: md, DocKey: key, BusinessID: f.biz, SpaceID: f.space})
	if cerr != nil {
		t.Fatalf("import plain: %v", cerr)
	}
	if resp.CaseFormat != "plain" || resp.CaseCount != 0 || resp.DocVersion != 1 || resp.CaseSHA256 != caseMdSHA(md) || resp.Workflow != "ui" {
		t.Fatalf("resp = %+v", resp)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, resp.ID)
	if cerr != nil || set.MarkdownFormat != "plain" || set.Name != "执行契约（用例清单）" || set.MarkdownVersion != 1 || set.ActiveCaseCount != 0 {
		t.Fatalf("set = %+v err = %v", set, cerr)
	}
	if rows := caseMdVersionRows(t, db, resp.ID); len(rows) != 1 || rows[0].Content != md || rows[0].CaseCount != 0 || len(store.puts) != 1 {
		t.Fatalf("version rows = %+v puts = %d", rows, len(store.puts))
	}
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: resp.ID})
	if cerr != nil || graph.View != "markdown" || graph.Version != 1 || len(graph.Groups) != 0 || len(graph.Cases) != 0 {
		t.Fatalf("graph = %+v err = %v", graph, cerr)
	}

	// 全文替换：纯文档本来就没有用例，任意正文都能存，不按「解析不出用例」拦
	replaced, cerr := CaseMarkdownReplaceContent(f.ctx, f.svcCtx, &types.CaseMarkdownReplaceReq{ID: resp.ID, BaseVersion: 1, Content: "随便改成一段话"})
	if cerr != nil || replaced.MarkdownVersion != 2 || replaced.CaseCount != 0 {
		t.Fatalf("replace = %+v err = %v", replaced, cerr)
	}
	again, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: md + "\n补充一行\n", DocKey: key, BaseVersion: 2})
	if cerr != nil || again.ID != resp.ID || again.DocVersion != 3 || again.CaseFormat != "plain" {
		t.Fatalf("push again = %+v err = %v", again, cerr)
	}
	// 版本链里不混两种格式：认得出的用例 md 推进纯文档集合按格式不一致拒绝
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: caseMdSample(t, "case_design_ui.md"), DocKey: key}); cerr == nil || cerr.Code != "CASE_MARKDOWN_FORMAT_MISMATCH" {
		t.Fatalf("push recognized md into plain set: err = %v, want CASE_MARKDOWN_FORMAT_MISMATCH", cerr)
	}
	rolled, cerr := CaseMarkdownRollback(f.ctx, f.svcCtx, &types.CaseMarkdownRollbackReq{ID: resp.ID, ToVersion: 1})
	if cerr != nil || rolled.MarkdownVersion != 4 {
		t.Fatalf("rollback = %+v err = %v", rolled, cerr)
	}
	if latest, cerr := CaseMarkdownContent(f.ctx, f.svcCtx, resp.ID, 0); cerr != nil || latest.Content != md {
		t.Fatalf("content after rollback = %+v err = %v", latest, cerr)
	}
	if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{
		ID: resp.ID, BaseVersion: 4, Ops: []types.CaseMarkdownOp{{Op: "rename_group", GroupID: "g1", Name: "x"}},
	}); cerr == nil || cerr.Code != "CASE_MARKDOWN_EDIT_UNSUPPORTED" {
		t.Fatalf("apply ops on plain: err = %v, want CASE_MARKDOWN_EDIT_UNSUPPORTED", cerr)
	}
}

// 兜底只给「完全认不出格式」的正文：显式指定 plain 可把任何 md 按纯文档存；认得出格式但解析不出用例的照旧报错，提示去改；
// 链接拉来的内容认不出格式也照旧报错（多半是链接给错了）。
func TestCaseMarkdownImportPlainOnlyWhenUnrecognized(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	f.svcCtx.StorageClient = &caseMdFakeStorage{}
	f.svcCtx.StorageObjectsModel = &caseMdFakeObjects{db: db}

	forced, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "case_design_ui.md"), CaseFormat: "plain", RequirementName: "按文档存",
		DocKey: "MM-md-forced-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil || forced.CaseFormat != "plain" || forced.CaseCount != 0 {
		t.Fatalf("forced plain = %+v err = %v", forced, cerr)
	}
	// 有 `#### TC_` 和 **测试步骤**，认得出是 UI 用例格式；用例不在任何模块下，解析不出用例
	broken := "#### TC_M01_001: 标题\n**测试步骤**:\n1. 打开页面\n\n**预期结果**:\n1. 页面打开\n"
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: broken, BusinessID: f.biz, SpaceID: f.space}); cerr == nil || cerr.Code != "CASE_MARKDOWN_PARSE_FAILED" {
		t.Fatalf("recognized but no cases: err = %v, want CASE_MARKDOWN_PARSE_FAILED", cerr)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("not a case document"))
	}))
	defer srv.Close()
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		SourceRef: srv.URL + "/api/v1/case-mindmap/KEY", BusinessID: f.biz, SpaceID: f.space,
	}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("fetched unrecognized: err = %v, want CASE_INVALID_PARAM", cerr)
	}
}

// 等一个导入批次走到终态（后台解析 + 确认）。
func caseMdWaitImport(t *testing.T, f *caseAPIFixture, id string) *types.CaseImportStatusResp {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		st, cerr := CaseImportGet(f.ctx, f.svcCtx, id)
		if cerr != nil {
			t.Fatalf("import status: %v", cerr)
		}
		if st.Status == "DONE" || st.Status == "FAILED" || st.Status == "AWAITING_RESOLUTION" {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("import %s did not settle in time", id)
	return nil
}

// 列表页「导入」遇到 md 集合存不了、导入向导认得的用例格式（2026-12-02 决议）：请求带 structured_fallback 时
// 建一个普通用例集并在后台走导入向导的解析与确认；不带时照旧（正文存成纯文档、链接报无法识别）。
// 普通需求用例集必须关联需求：没带需求直接报错，不留下空集合。
func TestCaseMarkdownImportStructuredFallback(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	f.svcCtx.StorageClient = &caseMdFakeStorage{}
	f.svcCtx.StorageObjectsModel = &caseMdFakeObjects{db: db}
	atk := caseMdSample(t, "atk_native.md")
	parsed, err := caseimport.Parse(caseimport.KindAtk, []byte(atk))
	if err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	total := caseMarkdownCountCases(parsed.Groups)
	requirement := uuid.NewString()
	setCount := func() int64 {
		t.Helper()
		var n int64
		if err := db.Raw(`select count(*) from case_sets where business_id = ?`, f.biz).Scan(&n).Error; err != nil {
			t.Fatalf("count sets: %v", err)
		}
		return n
	}

	// 不带开关：照旧按纯文档保存
	plain, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: atk, RequirementName: "新版-纯文档", DocKey: "MM-atk-plain-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil || plain.CaseFormat != "plain" || plain.Structured || plain.ImportID != "" {
		t.Fatalf("without the switch = %+v err %v", plain, cerr)
	}

	// 带开关但没选需求：报错，不建集合
	before := setCount()
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: atk, StructuredFallback: true, BusinessID: f.biz, SpaceID: f.space}); cerr == nil || cerr.Code != "CASE_IMPORT_REQUIREMENT_REQUIRED" {
		t.Fatalf("missing requirement err = %v", cerr)
	}
	if got := setCount(); got != before {
		t.Fatalf("a set was created without a requirement: %d -> %d", before, got)
	}

	// 带开关 + 需求：建普通用例集，后台解析并确认
	resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: atk, StructuredFallback: true, RequirementID: requirement, BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("structured import: %v", cerr)
	}
	if !resp.Structured || resp.ImportID == "" || resp.CaseFormat != "atk" || resp.CaseCount != total ||
		resp.DocKey != "" || resp.DocVersion != 0 || resp.CaseSHA256 != caseMdSHA(atk) || !strings.HasSuffix(resp.URL, "/test-cases/sets/"+resp.ID) {
		t.Fatalf("structured resp = %+v", resp)
	}
	st := caseMdWaitImport(t, f, resp.ImportID)
	var stats struct {
		Kind       string `json:"kind"`
		Created    int    `json:"created"`
		PendingFix int    `json:"pending_fix"`
	}
	_ = json.Unmarshal(st.Stats, &stats)
	if st.Status != "DONE" || st.SetID != resp.ID || stats.Created+stats.PendingFix != total {
		t.Fatalf("import settled as %s stats %s", st.Status, st.Stats)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, resp.ID)
	if cerr != nil || set.DocKey != "" || set.Name != parsed.Name || set.RequirementID != requirement || set.ModuleID != f.module || set.BlockingOp != "" {
		t.Fatalf("set = %+v err %v", set, cerr)
	}
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: resp.ID})
	if cerr != nil || len(graph.Cases) != total || len(graph.Groups) == 0 {
		t.Fatalf("graph cases = %d groups = %d err %v", len(graph.Cases), len(graph.Groups), cerr)
	}
	withSteps := 0
	for _, c := range graph.Cases {
		if len(c.Data.Steps) > 0 && c.Data.Precondition != "" {
			withSteps++
		}
	}
	if withSteps == 0 {
		t.Fatalf("imported cases carry no steps or preconditions")
	}

	// 同名再导一次：与 md 导入同口径，自动取建议名
	again, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: atk, StructuredFallback: true, RequirementID: requirement, BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil || !again.Structured || again.ID == resp.ID {
		t.Fatalf("second structured import = %+v err %v", again, cerr)
	}
	if st := caseMdWaitImport(t, f, again.ImportID); st.Status != "DONE" {
		t.Fatalf("second import settled as %s stats %s", st.Status, st.Stats)
	}
	if set2, cerr := CaseSetGet(f.ctx, f.svcCtx, again.ID); cerr != nil || set2.Name == set.Name || !strings.HasPrefix(set2.Name, set.Name) {
		t.Fatalf("second set name = %q err %v", set2.Name, cerr)
	}

	// 链接：拉回的原文是新版格式。不带开关照旧报无法识别；带开关同样建普通用例集，集合名用填的
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(atk))
	}))
	defer srv.Close()
	link := srv.URL + "/api/v1/case-mindmap/KEY"
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{SourceRef: link, BusinessID: f.biz, SpaceID: f.space}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("link without the switch: err = %v", cerr)
	}
	linked, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		SourceRef: link, StructuredFallback: true, RequirementName: "链接导入的用例集", RequirementID: requirement, BusinessID: f.biz, SpaceID: f.space, ModuleID: f.module,
	})
	if cerr != nil || !linked.Structured || linked.CaseCount != total {
		t.Fatalf("link with the switch = %+v err %v", linked, cerr)
	}
	if st := caseMdWaitImport(t, f, linked.ImportID); st.Status != "DONE" {
		t.Fatalf("linked import settled as %s stats %s", st.Status, st.Stats)
	}
	if set3, cerr := CaseSetGet(f.ctx, f.svcCtx, linked.ID); cerr != nil || set3.Name != "链接导入的用例集" {
		t.Fatalf("linked set = %+v err %v", set3, cerr)
	}

	// Multica 用例集同理
	multica, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "multica_soc.md"), StructuredFallback: true, RequirementID: requirement, BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil || !multica.Structured || multica.CaseFormat != "multica" || multica.CaseCount == 0 {
		t.Fatalf("multica = %+v err %v", multica, cerr)
	}
	if st := caseMdWaitImport(t, f, multica.ImportID); st.Status != "DONE" {
		t.Fatalf("multica import settled as %s stats %s", st.Status, st.Stats)
	}

	// md 集合存得下的格式不受开关影响；认不出的内容照旧按纯文档保存
	design, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "case_design_ui.md"), StructuredFallback: true, DocKey: "MM-atk-design-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil || design.Structured || design.CaseFormat != "case_design" || design.DocVersion != 1 {
		t.Fatalf("case_design with the switch = %+v err %v", design, cerr)
	}
	note, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: "# 会议纪要\n\n只是一段说明文字。\n", StructuredFallback: true, DocKey: "MM-atk-note-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil || note.Structured || note.CaseFormat != "plain" {
		t.Fatalf("unrecognized text with the switch = %+v err %v", note, cerr)
	}
}

// 同模块同名：按平台规则取建议名（-2），不报错——同一需求的 ui/api 两份文档可并存。
func TestCaseMarkdownImportDedupesNameInModule(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	name := "闪兑需求-" + uuid.NewString()[:6]
	f.createSet(t, name)
	resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "aacw_api.md"), RequirementName: name, DocKey: "MM-md-dup-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, resp.ID)
	if cerr != nil || set.Name != name+"-2" {
		t.Fatalf("set name = %q err %v, want %s-2", set.Name, cerr, name)
	}
}

// 图谱与下载：集合图接口对 md 集合读时解析（Raw 原文块、合成 id）；下载按 uuid 或 doc_key、按版本，字节与推送一致；
// 无权业务线的集合按 404；普通集合也能下载（见 TestCaseStructuredSetDownloads）。
func TestCaseMarkdownGraphAndDownload(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	md := caseMdSample(t, "case_design_ui.md")
	key := "MM-md-test-graph-" + uuid.NewString()[:8]
	resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: md, RequirementName: "交易闪兑优化需求", DocKey: key, BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: resp.ID})
	if cerr != nil {
		t.Fatalf("graph: %v", cerr)
	}
	if graph.View != "markdown" || graph.Version != 1 || graph.Set.DocKey != key || len(graph.Groups) == 0 || len(graph.Cases) != resp.CaseCount {
		t.Fatalf("graph = view %s version %d groups %d cases %d", graph.View, graph.Version, len(graph.Groups), len(graph.Cases))
	}
	groupIDs := map[string]bool{}
	for _, g := range graph.Groups {
		groupIDs[g.ID] = true
	}
	for i, c := range graph.Cases {
		if c.Raw == "" || c.ExternalSource != "case_design" || !groupIDs[c.GroupID] || c.DisplayNo != int64(i+1) || c.Data.Title == "" {
			t.Fatalf("case %d = %+v", i, c)
		}
	}
	if _, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: resp.ID, Version: 99}); cerr == nil || cerr.Code != "CASE_VERSION_NOT_FOUND" {
		t.Fatalf("missing version err = %v", cerr)
	}
	for _, ref := range []string{key, resp.ID} {
		filename, content, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, ref, 0)
		if cerr != nil || filename != "交易闪兑优化需求.md" || content != md {
			t.Fatalf("download by %s: name %q err %v equal %v", ref, filename, cerr, content == md)
		}
	}
	if _, _, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, key, 2); cerr == nil || cerr.Code != "CASE_VERSION_NOT_FOUND" {
		t.Fatalf("download missing version err = %v", cerr)
	}
	structured := f.createSet(t, "结构化-"+uuid.NewString()[:6])
	if filename, _, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, structured.ID, 0); cerr != nil || filename != structured.Name+".md" {
		t.Fatalf("structured set download: name %q err %v", filename, cerr)
	}
	other := context.WithValue(context.WithValue(context.Background(), ctxkey.UserIDKey, f.uid),
		ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{uuid.NewString()}})
	if _, _, cerr := CaseMarkdownDownload(other, f.svcCtx, key, 0); cerr == nil || cerr.Status != 404 {
		t.Fatalf("unauthorized download err = %v", cerr)
	}
	if _, cerr := CaseGraph(other, f.svcCtx, &types.CaseGraphReq{ID: resp.ID}); cerr == nil || cerr.Status != 404 {
		t.Fatalf("unauthorized graph err = %v", cerr)
	}
}

// 列表：md 集合与结构化集合同列，用例数取推送时解析数。
func TestCaseMarkdownSetVisibleInList(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	name := "列表可见-" + uuid.NewString()[:6]
	resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "aacw_api.md"), RequirementName: name, DocKey: "MM-md-list-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	list, cerr := CaseSetList(f.ctx, f.svcCtx, &types.CaseSetListReq{SpaceID: f.space, BusinessID: f.biz, Keyword: name})
	if cerr != nil {
		t.Fatalf("list: %v", cerr)
	}
	if len(list.Items) != 1 || list.Items[0].ID != resp.ID || list.Items[0].DocKey != resp.DocKey ||
		list.Items[0].MarkdownVersion != 1 || list.Items[0].TotalCaseCount != resp.CaseCount || list.Items[0].Status != "ACTIVE" {
		t.Fatalf("list items = %+v", list.Items)
	}
}

// 脑图编辑（§21.5）：整批 ops 落新版本（source=edit、ops_json 留痕）、图谱按最新版本反映改动；
// base_version 过期 409、非法 op 422；回滚追加 source=rollback 的新版本、内容等于目标版本；
// seven_level 方言不支持编辑。
func TestCaseMarkdownOpsAndRollback(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	md := caseMdSample(t, "case_design_ui.md")
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: md, RequirementName: "编辑测试", DocKey: "MM-md-ops-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	ops := []types.CaseMarkdownOp{
		{Op: "rename_group", GroupID: "g1-1", Name: "改名后的模块"},
		{Op: "add_case", TempID: "tmpc-1", GroupID: "g1-1", Title: "新用例"},
		{Op: "edit_case", CaseID: "g1-1-c1", Title: "改过的标题", Raw: "**用例编号**: TC_M01_001\n**优先级**: P0\n**测试步骤**:\n1. 打开\n**预期结果**:\n1. 看到"},
	}
	resp, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: imported.ID, BaseVersion: 1, Ops: ops})
	if cerr != nil {
		t.Fatalf("ops: %v", cerr)
	}
	if resp.MarkdownVersion != 2 || resp.CaseCount != imported.CaseCount+1 || resp.Added["tmpc-1"] != "TC_M01_013" || len(resp.Updated) != 1 {
		t.Fatalf("ops resp = %+v", resp)
	}
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: imported.ID})
	if cerr != nil || graph.Version != 2 || len(graph.Cases) != imported.CaseCount+1 {
		t.Fatalf("graph = version %d cases %d err %v", graph.Version, len(graph.Cases), cerr)
	}
	renamed := false
	for _, g := range graph.Groups {
		if g.ID == "g1-1" && g.Name == "改名后的模块" {
			renamed = true
		}
	}
	if !renamed || graph.Cases[0].Data.Title != "改过的标题" || graph.Cases[0].Data.Level != "P0" {
		t.Fatalf("graph not reflecting ops: renamed=%v first=%+v", renamed, graph.Cases[0].Data)
	}
	// 用例时间线：改过/新增的用例最近更新落在 v2，没动的仍是 v1（按版本链 diff 得出，供脑图日期筛选）。
	byExt := map[string]types.CaseGraphCase{}
	for _, c := range graph.Cases {
		byExt[c.ExternalID] = c
	}
	if c := byExt["TC_M01_001"]; c.UpdatedVersion != 2 || c.UpdatedAt == "" {
		t.Fatalf("edited case timeline = %+v", c)
	}
	if c := byExt["TC_M01_013"]; c.UpdatedVersion != 2 {
		t.Fatalf("added case timeline = %+v", c)
	}
	if c := byExt["TC_M01_002"]; c.UpdatedVersion != 1 || c.UpdatedAt == "" {
		t.Fatalf("untouched case timeline = %+v", c)
	}
	rows := caseMdVersionRows(t, db, imported.ID)
	if len(rows) != 2 || rows[1].Source != "edit" || !strings.Contains(string(rows[1].OpsJSON), `"rename_group"`) || rows[1].CaseCount != resp.CaseCount {
		t.Fatalf("version rows = %+v", rows)
	}
	set, _ := CaseSetGet(f.ctx, f.svcCtx, imported.ID)
	if set.MarkdownVersion != 2 || set.TotalCaseCount != resp.CaseCount {
		t.Fatalf("set after ops = %+v", set)
	}

	// 过期 base_version → 409；非法 op → 422；空 ops → 400。
	if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: imported.ID, BaseVersion: 1, Ops: ops[:1]}); cerr == nil || cerr.Code != "CASE_MARKDOWN_VERSION_CONFLICT" {
		t.Fatalf("stale base err = %v", cerr)
	}
	if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: imported.ID, BaseVersion: 2, Ops: []types.CaseMarkdownOp{{Op: "delete_case", CaseID: "g9-c9"}}}); cerr == nil || cerr.Code != "CASE_MARKDOWN_OPS_INVALID" {
		t.Fatalf("invalid op err = %v", cerr)
	}
	if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: imported.ID, BaseVersion: 2}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("empty ops err = %v", cerr)
	}

	// 回滚到 v1：追加 v3，内容与用例数等于 v1；当前版本与不存在的版本被拒。
	rb, cerr := CaseMarkdownRollback(f.ctx, f.svcCtx, &types.CaseMarkdownRollbackReq{ID: imported.ID, ToVersion: 1})
	if cerr != nil || rb.MarkdownVersion != 3 || rb.CaseCount != imported.CaseCount {
		t.Fatalf("rollback = %+v err %v", rb, cerr)
	}
	rows = caseMdVersionRows(t, db, imported.ID)
	var rollbackOps []map[string]any
	_ = json.Unmarshal(rows[len(rows)-1].OpsJSON, &rollbackOps)
	if len(rows) != 3 || rows[2].Source != "rollback" || rows[2].Content != rows[0].Content ||
		len(rollbackOps) != 1 || rollbackOps[0]["op"] != "rollback" || rollbackOps[0]["to"] != float64(1) {
		t.Fatalf("rollback rows = %d source %s ops %s", len(rows), rows[len(rows)-1].Source, string(rows[len(rows)-1].OpsJSON))
	}
	if _, _, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, imported.ID, 0); cerr != nil {
		t.Fatalf("download latest after rollback: %v", cerr)
	}
	versions, _ := CaseSetVersions(f.ctx, f.svcCtx, imported.ID)
	if len(versions.Versions) != 3 || versions.Versions[0].Source != "rollback" || versions.Versions[1].Source != "edit" {
		t.Fatalf("versions = %+v", versions.Versions)
	}
	if _, cerr := CaseMarkdownRollback(f.ctx, f.svcCtx, &types.CaseMarkdownRollbackReq{ID: imported.ID, ToVersion: 3}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("rollback to current err = %v", cerr)
	}
	if _, cerr := CaseMarkdownRollback(f.ctx, f.svcCtx, &types.CaseMarkdownRollbackReq{ID: imported.ID, ToVersion: 99}); cerr == nil || cerr.Code != "CASE_VERSION_NOT_FOUND" {
		t.Fatalf("rollback missing err = %v", cerr)
	}

	// seven_level 方言：导入可以，编辑不支持。
	seven, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "seven_level.md"), CaseFormat: "seven_level", RequirementName: "七级", DocKey: "MM-md-seven-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("seven import: %v", cerr)
	}
	if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: seven.ID, BaseVersion: 1, Ops: ops[:1]}); cerr == nil || cerr.Code != "CASE_MARKDOWN_EDIT_UNSUPPORTED" {
		t.Fatalf("seven_level edit err = %v", cerr)
	}
}

// md 集合评审结论（2026-11-25 决议）：能看到集合的人都能给「评审通过 / 需修改」，记下谁、对哪个版本给的；
// 内容变了「已通过」退回「未评审」，同 sha256 重推不失效；「待修复」保留到下次给结论。
// 2026-12-02 起「评审通过」会把未标状态的用例写上「通过」并落成新版本，结论记在新版本上（细节见 TestCaseMarkdownReviewApproveMarksUnmarked）。
func TestCaseMarkdownReview(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	key := "MM-md-review-" + uuid.NewString()[:8]
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "case_design_ui.md"), RequirementName: "评审测试", DocKey: key, BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	status := func() string {
		t.Helper()
		set, cerr := CaseSetGet(f.ctx, f.svcCtx, imported.ID)
		if cerr != nil {
			t.Fatalf("get set: %v", cerr)
		}
		return set.EffectiveReviewStatus
	}
	if got := status(); got != "NONE" {
		t.Fatalf("initial status = %s", got)
	}
	list, cerr := CaseMarkdownReviews(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || len(list.Items) != 0 {
		t.Fatalf("initial reviews = %+v err %v", list, cerr)
	}

	// 不是创建人、也没关联需求 QC 的成员，能看到集合就能给结论，记录落在他名下。
	reviewer := uuid.NewString()
	if err := db.Exec(`insert into users(id, username) values (?, 'case-reviewer')`, reviewer).Error; err != nil {
		t.Fatalf("reviewer: %v", err)
	}
	reviewerCtx := context.WithValue(f.ctx, ctxkey.UserIDKey, reviewer)
	resp, cerr := CaseMarkdownReview(reviewerCtx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "NEED_FIX", Note: "步骤和预期对不上"})
	if cerr != nil {
		t.Fatalf("need_fix: %v", cerr)
	}
	if resp.EffectiveReviewStatus != "NEED_FIX" || resp.Review.Decision != "NEED_FIX" || resp.Review.MarkdownVersion != 1 ||
		resp.Review.CreatedBy != reviewer || resp.Review.CreatedByName != "case-reviewer" || resp.Review.Note != "步骤和预期对不上" || resp.Review.CreatedAt == "" {
		t.Fatalf("need_fix resp = %+v", resp)
	}
	if got := status(); got != "NEED_FIX" {
		t.Fatalf("status after need_fix = %s", got)
	}

	// 结论非法 / 缺 base_version → 400。
	if _, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "PASS"}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("bad decision err = %v", cerr)
	}
	if _, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, Decision: "APPROVED"}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("missing base err = %v", cerr)
	}

	edit := func(base int64, title string) {
		t.Helper()
		if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: imported.ID, BaseVersion: base,
			Ops: []types.CaseMarkdownOp{{Op: "rename_case", CaseID: "g1-1-c1", Title: title}}}); cerr != nil {
			t.Fatalf("ops at v%d: %v", base, cerr)
		}
	}
	// 改内容：待修复保留；对着旧版本给结论 → 409。
	edit(1, "评审后修改")
	if got := status(); got != "NEED_FIX" {
		t.Fatalf("need_fix should survive edits, got %s", got)
	}
	if _, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "APPROVED"}); cerr == nil || cerr.Code != "CASE_MARKDOWN_VERSION_CONFLICT" {
		t.Fatalf("stale base err = %v", cerr)
	}

	// 创建人在 v2 给通过：样本里的用例都没标状态，全部写上「通过」落成 v3，结论记在 v3；历史按时间倒序，各记各的人和版本。
	if resp, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 2, Decision: "APPROVED"}); cerr != nil ||
		resp.EffectiveReviewStatus != "APPROVED" || resp.Review.MarkdownVersion != 3 || resp.MarkedCount != imported.CaseCount {
		t.Fatalf("approve = %+v err %v", resp, cerr)
	}
	list, cerr = CaseMarkdownReviews(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || len(list.Items) != 2 ||
		list.Items[0].Decision != "APPROVED" || list.Items[0].MarkdownVersion != 3 || list.Items[0].CreatedBy != f.uid ||
		list.Items[1].Decision != "NEED_FIX" || list.Items[1].MarkdownVersion != 1 || list.Items[1].CreatedBy != reviewer {
		t.Fatalf("reviews = %+v err %v", list, cerr)
	}
	// 结论行不是一场结构化评审：结构化评审的列表与按 id 读都不返回它，md 结论只走上面的 markdown/reviews。
	if heads, cerr := CaseReviewListBySet(f.ctx, f.svcCtx, imported.ID); cerr != nil || len(heads) != 0 {
		t.Fatalf("structured review list = %+v err %v", heads, cerr)
	}
	if _, cerr := CaseReviewGet(f.ctx, f.svcCtx, list.Items[0].ID); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("md conclusion read as a structured review: err = %v", cerr)
	}
	// 结论记成已关闭的评审行，不占「每集合一个进行中评审」；结构化重算不动 md 集合的评审状态。
	var open int64
	if err := db.Raw(`select count(*) from case_reviews where set_id = ? and status = 'OPEN'`, imported.ID).Scan(&open).Error; err != nil || open != 0 {
		t.Fatalf("open reviews = %d err %v", open, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return caseRecomputeEffective(tx, imported.ID, nil) }); err != nil {
		t.Fatalf("recompute: %v", err)
	}
	if got := status(); got != "APPROVED" {
		t.Fatalf("recompute clobbered md review status: %s", got)
	}

	// 同 doc_key 重推一模一样的内容：出 v4，已通过不失效。
	cur, cerr := CaseMarkdownContent(f.ctx, f.svcCtx, imported.ID, 0)
	if cerr != nil {
		t.Fatalf("content: %v", cerr)
	}
	if _, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: cur.Content, RequirementName: "评审测试", DocKey: key, BusinessID: f.biz, SpaceID: f.space,
	}); cerr != nil {
		t.Fatalf("re-push same content: %v", cerr)
	}
	if got := status(); got != "APPROVED" {
		t.Fatalf("same-content push should keep approval, got %s", got)
	}
	// 改内容、回滚都会让已通过退回未评审。
	edit(4, "通过后又改")
	if got := status(); got != "NONE" {
		t.Fatalf("edit after approval should reset, got %s", got)
	}
	// 上次标的「通过」还在正文里：这次没有可标的，不出新版本，结论记在 v5。
	if resp, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 5, Decision: "APPROVED"}); cerr != nil ||
		resp.Review.MarkdownVersion != 5 || resp.MarkedCount != 0 {
		t.Fatalf("approve v5 = %+v err %v", resp, cerr)
	}
	if _, cerr := CaseMarkdownRollback(f.ctx, f.svcCtx, &types.CaseMarkdownRollbackReq{ID: imported.ID, ToVersion: 1}); cerr != nil {
		t.Fatalf("rollback: %v", cerr)
	}
	if got := status(); got != "NONE" {
		t.Fatalf("rollback after approval should reset, got %s", got)
	}

	// 看不到集合（没有该业务线授权）→ 404；七级标题不能标状态，也不给结论 → 422。
	outsider := context.WithValue(context.WithValue(context.Background(), ctxkey.UserIDKey, reviewer),
		ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{uuid.NewString()}})
	if _, cerr := CaseMarkdownReview(outsider, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 6, Decision: "APPROVED"}); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("outsider err = %v", cerr)
	}
	if _, cerr := CaseMarkdownReviews(outsider, f.svcCtx, imported.ID); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("outsider list err = %v", cerr)
	}
	seven, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "seven_level.md"), CaseFormat: "seven_level", RequirementName: "七级", DocKey: "MM-md-review7-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("seven import: %v", cerr)
	}
	if _, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: seven.ID, BaseVersion: 1, Decision: "APPROVED"}); cerr == nil || cerr.Code != "CASE_MARKDOWN_REVIEW_UNSUPPORTED" {
		t.Fatalf("seven_level review err = %v", cerr)
	}
}

// 评审用的小文档：三条用例，第二条已标「不通过」，第三条带「类型」行。
const caseMdReviewDoc = `# 评审标记 - 测试用例

## M01 模块一

### 子模块

#### TC_M01_001: [正常] 第一条
**用例编号**: TC_M01_001
**优先级**: P1
**前置条件**: 已登录
**测试步骤**:
1. 打开页面

**预期结果**:
1. 页面打开

---

#### TC_M01_002: [异常] 第二条
**用例状态**: ❌ 不通过
**用例编号**: TC_M01_002
**优先级**: P1
**测试步骤**:
1. 输入错误密码

**预期结果**:
1. 提示密码错误

---

#### TC_M01_003: 第三条
**类型**: 正向
**优先级**: P2
**测试步骤**:
1. 点击提交

**预期结果**:
1. 提交成功
`

func caseMdStatuses(t *testing.T, md string) map[string]string {
	t.Helper()
	parsed, err := caseimport.Parse(caseimport.KindCaseDesign, []byte(md))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	out := map[string]string{}
	caseimport.WalkIDs(parsed, nil, func(_, _ string, c *caseimport.Case) {
		out[c.ExternalID] = caseimport.CaseStatusName(c.CustomFields[caseimport.CaseStatusField])
	})
	return out
}

// 评审通过时给未标的用例写上「通过」（2026-12-02 决议）：标记写进正文、落成一个新版本，结论记在新版本上；
// 已标了别的状态的不动；没有可标的不出新版本；「需修改」不标。点的人只要能看到集合。
func TestCaseMarkdownReviewApproveMarksUnmarked(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdReviewDoc, RequirementName: "评审标记", DocKey: "MM-md-mark-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	reviewer := uuid.NewString()
	if err := db.Exec(`insert into users(id, username) values (?, 'case-mark-reviewer')`, reviewer).Error; err != nil {
		t.Fatalf("reviewer: %v", err)
	}
	reviewerCtx := context.WithValue(f.ctx, ctxkey.UserIDKey, reviewer)

	// 「需修改」不动正文
	if resp, cerr := CaseMarkdownReview(reviewerCtx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "NEED_FIX"}); cerr != nil ||
		resp.Review.MarkdownVersion != 1 || resp.MarkedCount != 0 {
		t.Fatalf("need_fix = %+v err %v", resp, cerr)
	}
	if rows := caseMdVersionRows(t, db, imported.ID); len(rows) != 1 {
		t.Fatalf("need_fix should not add a version, rows = %d", len(rows))
	}

	// 「评审通过」：两条未标的写上通过，出 v2，结论记在 v2
	resp, cerr := CaseMarkdownReview(reviewerCtx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "APPROVED", Note: "可以了"})
	if cerr != nil {
		t.Fatalf("approve: %v", cerr)
	}
	if resp.EffectiveReviewStatus != "APPROVED" || resp.MarkedCount != 2 || resp.Review.MarkdownVersion != 2 || resp.Review.CreatedBy != reviewer {
		t.Fatalf("approve resp = %+v", resp)
	}
	rows := caseMdVersionRows(t, db, imported.ID)
	if len(rows) != 2 {
		t.Fatalf("version rows = %d", len(rows))
	}
	v2 := rows[1]
	if v2.Source != "edit" || strOrEmpty(v2.CreatedBy) != reviewer || v2.CaseCount != 3 || v2.ContentSHA256 != caseMdSHA(v2.Content) {
		t.Fatalf("v2 row = source %s by %s count %d", v2.Source, strOrEmpty(v2.CreatedBy), v2.CaseCount)
	}
	if !strings.Contains(string(v2.OpsJSON), `"review_mark"`) || !strings.Contains(string(v2.OpsJSON), "TC_M01_001") || !strings.Contains(string(v2.OpsJSON), "TC_M01_003") {
		t.Fatalf("v2 ops_json = %s", v2.OpsJSON)
	}
	if got := caseMdStatuses(t, v2.Content); got["TC_M01_001"] != "通过" || got["TC_M01_002"] != "不通过" || got["TC_M01_003"] != "通过" {
		t.Fatalf("statuses after approve = %v", got)
	}
	if !caseimport.OnlyMissingStatusMarks(caseMdReviewDoc, v2.Content) {
		t.Fatalf("approve changed more than status lines:\n%s", v2.Content)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || set.EffectiveReviewStatus != "APPROVED" || set.MarkdownVersion != 2 {
		t.Fatalf("set after approve = %+v err %v", set, cerr)
	}
	list, cerr := CaseMarkdownReviews(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || len(list.Items) != 2 || list.Items[0].Decision != "APPROVED" || list.Items[0].MarkdownVersion != 2 || list.Items[0].Note != "可以了" {
		t.Fatalf("reviews = %+v err %v", list, cerr)
	}

	// 对着旧版本给结论照旧 409；在 v2 再点通过：没有可标的，不出新版本
	if _, cerr := CaseMarkdownReview(reviewerCtx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "APPROVED"}); cerr == nil || cerr.Code != "CASE_MARKDOWN_VERSION_CONFLICT" {
		t.Fatalf("stale base err = %v", cerr)
	}
	again, cerr := CaseMarkdownReview(reviewerCtx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 2, Decision: "APPROVED"})
	if cerr != nil || again.MarkedCount != 0 || again.Review.MarkdownVersion != 2 || again.EffectiveReviewStatus != "APPROVED" {
		t.Fatalf("second approve = %+v err %v", again, cerr)
	}
	if rows := caseMdVersionRows(t, db, imported.ID); len(rows) != 2 {
		t.Fatalf("second approve should not add a version, rows = %d", len(rows))
	}
}

// 评审通过后，上游把没带状态标记的原文原样重推（如定稿时重推）：标记和「已通过」都保留，返回的指纹仍是所推文件的；
// 重推的内容有别的改动时照旧按推送的内容落库、「已通过」退回未评审。
func TestCaseMarkdownRepushKeepsReviewMarks(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	key := "MM-md-repush-" + uuid.NewString()[:8]
	push := func(md string) *types.CaseMarkdownImportResp {
		t.Helper()
		resp, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{MD: md, RequirementName: "重推保留", DocKey: key, BusinessID: f.biz, SpaceID: f.space})
		if cerr != nil {
			t.Fatalf("push: %v", cerr)
		}
		return resp
	}
	imported := push(caseMdReviewDoc)
	if _, cerr := CaseMarkdownReview(f.ctx, f.svcCtx, &types.CaseMarkdownReviewReq{ID: imported.ID, BaseVersion: 1, Decision: "APPROVED"}); cerr != nil {
		t.Fatalf("approve: %v", cerr)
	}
	marked := caseMdVersionRows(t, db, imported.ID)[1].Content

	// 原样重推（连原有的「不通过」都没带）：出 v3，正文仍是带标记的那份，已通过不失效
	original := strings.Replace(caseMdReviewDoc, "**用例状态**: ❌ 不通过\n", "", 1)
	again := push(original)
	if again.DocVersion != 3 || again.CaseCount != 3 || again.CaseSHA256 != caseMdSHA(original) {
		t.Fatalf("re-push resp = %+v", again)
	}
	rows := caseMdVersionRows(t, db, imported.ID)
	if len(rows) != 3 || rows[2].Source != "import" || rows[2].Content != marked || rows[2].ContentSHA256 != caseMdSHA(marked) {
		t.Fatalf("v3 should keep the marked text; rows = %d", len(rows))
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || set.EffectiveReviewStatus != "APPROVED" || set.MarkdownVersion != 3 {
		t.Fatalf("set after re-push = %+v err %v", set, cerr)
	}

	// 重推的内容改了一步：按推送的内容落库，已通过退回未评审
	edited := strings.Replace(original, "1. 点击提交", "1. 点击保存", 1)
	changed := push(edited)
	rows = caseMdVersionRows(t, db, imported.ID)
	if changed.DocVersion != 4 || changed.CaseSHA256 != caseMdSHA(edited) || rows[3].Content != edited {
		t.Fatalf("changed push resp = %+v", changed)
	}
	if set, cerr := CaseSetGet(f.ctx, f.svcCtx, imported.ID); cerr != nil || set.EffectiveReviewStatus != "NONE" {
		t.Fatalf("set after changed push = %+v err %v", set, cerr)
	}
}

// 全文编辑 + XMind 导出：读全文、整篇替换落新版本（乐观锁 409、无变化 400、解析失败 422）、XMind 为含 content.json 的 zip。
func TestCaseMarkdownReplaceContentAndXMind(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	md := caseMdSample(t, "case_design_ui.md")
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: md, RequirementName: "全文编辑", DocKey: "MM-md-replace-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	content, cerr := CaseMarkdownContent(f.ctx, f.svcCtx, imported.ID, 0)
	if cerr != nil || content.Content != md || content.Version != 1 || content.MarkdownVersion != 1 || content.CaseCount != imported.CaseCount {
		t.Fatalf("content = %+v err %v", content, cerr)
	}
	edited := md + "\n#### TC_M01_099: 全文编辑新增\n**用例编号**: TC_M01_099\n**测试步骤**:\n1. 做\n**预期结果**:\n1. 成\n\n---\n"
	resp, cerr := CaseMarkdownReplaceContent(f.ctx, f.svcCtx, &types.CaseMarkdownReplaceReq{ID: imported.ID, BaseVersion: 1, Content: edited})
	if cerr != nil || resp.MarkdownVersion != 2 || resp.CaseCount != imported.CaseCount+1 {
		t.Fatalf("replace = %+v err %v", resp, cerr)
	}
	rows := caseMdVersionRows(t, db, imported.ID)
	if len(rows) != 2 || rows[1].Source != "edit" || rows[1].Content != edited || !strings.Contains(string(rows[1].OpsJSON), "replace_content") {
		t.Fatalf("rows = %d source %s", len(rows), rows[len(rows)-1].Source)
	}
	if _, cerr := CaseMarkdownReplaceContent(f.ctx, f.svcCtx, &types.CaseMarkdownReplaceReq{ID: imported.ID, BaseVersion: 1, Content: edited + "x"}); cerr == nil || cerr.Code != "CASE_MARKDOWN_VERSION_CONFLICT" {
		t.Fatalf("stale replace err = %v", cerr)
	}
	if _, cerr := CaseMarkdownReplaceContent(f.ctx, f.svcCtx, &types.CaseMarkdownReplaceReq{ID: imported.ID, BaseVersion: 2, Content: edited}); cerr == nil || cerr.Code != "CASE_INVALID_PARAM" {
		t.Fatalf("unchanged replace err = %v", cerr)
	}
	// /cases 载荷：按 doc_key 或 uuid、按版本；形状对齐 qc-infra。
	payload, cerr := CaseMarkdownCases(f.ctx, f.svcCtx, imported.DocKey, 1)
	if cerr != nil || payload.DocKey != imported.DocKey || payload.DocVersion != 1 || payload.Dialect != "ui" || len(payload.Cases) != imported.CaseCount || len(payload.Modules) != 5 || payload.TaskName != "全文编辑" {
		t.Fatalf("cases payload = %+v err %v", payload, cerr)
	}
	if latest, _ := CaseMarkdownCases(f.ctx, f.svcCtx, imported.ID, 0); latest.DocVersion != 2 || len(latest.Cases) != imported.CaseCount+1 {
		t.Fatalf("latest payload = version %d cases %d", latest.DocVersion, len(latest.Cases))
	}
	name, data, cerr := CaseMarkdownDownloadXMind(f.ctx, f.svcCtx, imported.ID, 0)
	if cerr != nil || name != "全文编辑.xmind" || len(data) < 4 || string(data[:2]) != "PK" {
		t.Fatalf("xmind = %s %d bytes err %v", name, len(data), cerr)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	names := map[string]bool{}
	for _, zf := range zr.File {
		names[zf.Name] = true
	}
	if !names["content.json"] || !names["content.xml"] || !names["META-INF/manifest.xml"] {
		t.Fatalf("zip entries = %v", names)
	}
	if _, _, cerr := CaseMarkdownDownloadXMind(f.ctx, f.svcCtx, imported.ID, 1); cerr != nil {
		t.Fatalf("xmind v1: %v", cerr)
	}
	seven, _ := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "seven_level.md"), CaseFormat: "seven_level", RequirementName: "七级X", DocKey: "MM-md-sevenx-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if _, _, cerr := CaseMarkdownDownloadXMind(f.ctx, f.svcCtx, seven.ID, 0); cerr == nil || cerr.Code != "CASE_MARKDOWN_XMIND_UNSUPPORTED" {
		t.Fatalf("seven xmind err = %v", cerr)
	}
	if _, cerr := CaseMarkdownCases(f.ctx, f.svcCtx, seven.ID, 0); cerr == nil || cerr.Code != "CASE_MARKDOWN_CASES_UNSUPPORTED" {
		t.Fatalf("seven cases err = %v", cerr)
	}
}

// 草稿：按人一份；保存后可读回；基于旧版本的草稿读到即丢；空 ops 即删；ops 保存后草稿消失；回滚后草稿消失。
// 全文替换：空正文 400（文案不露字段名）；解析不出任何用例时拒绝（与导入「无法识别的用例格式」同口径），集合不能被一句话清空。
func TestCaseMarkdownReplaceContentRejectsNoCases(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "case_design_ui.md"), RequirementName: "替换空文", DocKey: "MM-md-empty-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	_, cerr = CaseMarkdownReplaceContent(f.ctx, f.svcCtx, &types.CaseMarkdownReplaceReq{ID: imported.ID, BaseVersion: 1, Content: " \n\t"})
	if cerr == nil || cerr.Code != "CASE_INVALID_PARAM" || cerr.Message != "正文不能为空" {
		t.Fatalf("replace with empty content = %+v, want 400 CASE_INVALID_PARAM 正文不能为空", cerr)
	}
	_, cerr = CaseMarkdownReplaceContent(f.ctx, f.svcCtx, &types.CaseMarkdownReplaceReq{ID: imported.ID, BaseVersion: 1, Content: "这只是一句普通文字，不是用例。"})
	if cerr == nil || cerr.Code != "CASE_MARKDOWN_NO_CASES" || cerr.Status != 422 {
		t.Fatalf("replace with no cases = %+v, want 422 CASE_MARKDOWN_NO_CASES", cerr)
	}
	set, _ := CaseSetGet(f.ctx, f.svcCtx, imported.ID)
	if set.MarkdownVersion != 1 {
		t.Fatalf("set version after rejected replace = %d, want 1", set.MarkdownVersion)
	}
}

// 对账任务不能把 md 集合的用例数清零：md 集合没有 cases 行，active_case_count 来自最新版本行；
// 历史上被清零的集合由对账按版本行修回。
func TestCaseMarkdownCountSurvivesReconcile(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "case_design_ui.md"), RequirementName: "对账计数", DocKey: "MM-md-count-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	if imported.CaseCount == 0 {
		t.Fatal("sample parsed 0 cases")
	}
	count := func() int {
		var n int
		if err := db.Raw(`select active_case_count from case_sets where id = ?`, imported.ID).Scan(&n).Error; err != nil {
			t.Fatalf("read count: %v", err)
		}
		return n
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return caseRecomputeEffective(tx, imported.ID, nil) }); err != nil {
		t.Fatalf("recompute: %v", err)
	}
	if got := count(); got != imported.CaseCount {
		t.Fatalf("recompute clobbered md count: %d, want %d", got, imported.CaseCount)
	}
	if err := db.Exec(`update case_sets set active_case_count = 0 where id = ?`, imported.ID).Error; err != nil {
		t.Fatalf("damage: %v", err)
	}
	caseReconcileMarkdownCounts(f.ctx, f.svcCtx)
	if got := count(); got != imported.CaseCount {
		t.Fatalf("repair = %d, want %d", got, imported.CaseCount)
	}
}

func TestCaseMarkdownDrafts(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	imported, cerr := CaseMarkdownImport(f.ctx, f.svcCtx, &types.CaseMarkdownImportReq{
		MD: caseMdSample(t, "case_design_ui.md"), RequirementName: "草稿", DocKey: "MM-md-draft-" + uuid.NewString()[:8], BusinessID: f.biz, SpaceID: f.space,
	})
	if cerr != nil {
		t.Fatalf("import: %v", cerr)
	}
	empty, cerr := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || empty.Exists || len(empty.Ops) != 0 {
		t.Fatalf("empty draft = %+v err %v", empty, cerr)
	}
	ops := []types.CaseMarkdownOp{{Op: "rename_group", GroupID: "g1-1", Name: "草稿改名"}, {Op: "add_case", TempID: "xyz", GroupID: "g1-1", Title: "草稿新增"}}
	kinds := []types.CaseMarkdownTempKind{{ID: "xyz", Kind: "case"}}
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 1, Ops: ops, TempKinds: kinds}); cerr != nil {
		t.Fatalf("put: %v", cerr)
	}
	got, cerr := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID)
	if cerr != nil || !got.Exists || got.BaseVersion != 1 || len(got.Ops) != 2 || got.Ops[1].TempID != "xyz" || len(got.TempKinds) != 1 || got.TempKinds[0].Kind != "case" {
		t.Fatalf("get = %+v err %v", got, cerr)
	}
	// 再存覆盖（同人同集合一份）。
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 1, Ops: ops[:1]}); cerr != nil {
		t.Fatalf("put again: %v", cerr)
	}
	if got, _ := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID); len(got.Ops) != 1 || len(got.TempKinds) != 0 {
		t.Fatalf("overwrite = %+v", got)
	}
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 9, Ops: ops}); cerr == nil || cerr.Code != "CASE_MARKDOWN_VERSION_CONFLICT" {
		t.Fatalf("stale put err = %v", cerr)
	}
	// 保存 ops 落新版本后，本人草稿被清。
	if _, cerr := CaseMarkdownApplyOps(f.ctx, f.svcCtx, &types.CaseMarkdownOpsReq{ID: imported.ID, BaseVersion: 1, Ops: ops[:1]}); cerr != nil {
		t.Fatalf("ops: %v", cerr)
	}
	if got, _ := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID); got.Exists {
		t.Fatal("draft should be dropped after saving ops")
	}
	// 写一份基于 v2 的草稿，再直接把库里的 base 改旧：读取时丢弃。
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 2, Ops: ops}); cerr != nil {
		t.Fatalf("put v2: %v", cerr)
	}
	if err := db.Exec(`update case_set_markdown_drafts set base_version = 1 where set_id = ?`, imported.ID).Error; err != nil {
		t.Fatalf("age draft: %v", err)
	}
	if got, _ := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID); got.Exists {
		t.Fatal("stale draft should be dropped on read")
	}
	// 空 ops 即删；显式删除。
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 2, Ops: ops}); cerr != nil {
		t.Fatalf("put v2 again: %v", cerr)
	}
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 2}); cerr != nil {
		t.Fatalf("put empty: %v", cerr)
	}
	if got, _ := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID); got.Exists {
		t.Fatal("empty ops should delete the draft")
	}
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 2, Ops: ops}); cerr != nil {
		t.Fatalf("put v2 third: %v", cerr)
	}
	if cerr := CaseMarkdownDraftDelete(f.ctx, f.svcCtx, imported.ID); cerr != nil {
		t.Fatalf("delete: %v", cerr)
	}
	if got, _ := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID); got.Exists {
		t.Fatal("draft should be deleted")
	}
	// 回滚也清本人草稿。
	if _, cerr := CaseMarkdownDraftPut(f.ctx, f.svcCtx, &types.CaseMarkdownDraftPutReq{ID: imported.ID, BaseVersion: 2, Ops: ops}); cerr != nil {
		t.Fatalf("put before rollback: %v", cerr)
	}
	if _, cerr := CaseMarkdownRollback(f.ctx, f.svcCtx, &types.CaseMarkdownRollbackReq{ID: imported.ID, ToVersion: 1}); cerr != nil {
		t.Fatalf("rollback: %v", cerr)
	}
	if got, _ := CaseMarkdownDraftGet(f.ctx, f.svcCtx, imported.ID); got.Exists {
		t.Fatal("draft should be dropped after rollback")
	}
}

// 「新建」/ Agent 保存的普通集合也能下载：md 按导出口径现生成，XMind 按模块树还原层级（不压平成路径）。
// version=0 下载工作副本，草稿、废弃用例一并带上并标状态（与脑图所见一致）；version>0 下载指定已发布版本；
// 不存在的版本 404；无权业务线 404。md 集合的下载见 TestCaseMarkdownGraphAndDownload，行为不变。
func TestCaseStructuredSetDownloads(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	saved, cerr := CaseAgentSave(f.ctx, f.svcCtx, &types.AgentCaseSaveReq{
		RequestID: "dl-" + uuid.NewString()[:8], BusinessID: f.biz, RequirementID: uuid.NewString(), SetName: "下载集合",
		Cases: []types.AgentCaseInput{
			{ExternalID: "tc-1", GroupPath: []string{"首页", "登录"}, Title: "账号登录", Precondition: "已注册",
				Steps: []types.AgentCaseStep{{Step: "输入账号密码", Expected: "登录成功"}}, Level: "P0", TestObject: "UI", TestType: "正常流程"},
			{ExternalID: "tc-2", GroupPath: []string{"首页"}, Title: "首页加载",
				Steps: []types.AgentCaseStep{{Step: "打开首页", Expected: "页面加载完成"}}, Level: "P1", TestObject: "UI", TestType: "正常流程"},
			{ExternalID: "tc-3", GroupPath: []string{"首页"}, Title: "缺步骤的草稿", Level: "P2", TestObject: "UI", TestType: "正常流程"},
		},
	})
	if cerr != nil {
		t.Fatalf("save: %v", cerr)
	}
	setID := saved.Set.ID
	published, cerr := CaseSetPublish(f.ctx, f.svcCtx, &types.CasePublishReq{ID: setID})
	if cerr != nil {
		t.Fatalf("publish: %v", cerr)
	}
	rows, err := f.svcCtx.CaseRepo.ListBySet(f.ctx, setID)
	if err != nil {
		t.Fatalf("list cases: %v", err)
	}
	for i := range rows {
		if rows[i].Title == "首页加载" {
			if cerr := CaseSetLifecycle(f.ctx, f.svcCtx, rows[i].ID, "DEPRECATED", "下载测试"); cerr != nil {
				t.Fatalf("deprecate: %v", cerr)
			}
		}
	}

	name, md, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, setID, 0)
	if cerr != nil {
		t.Fatalf("download working md: %v", cerr)
	}
	for _, want := range []string{"# 下载集合 - 测试用例", "## 首页 / 登录", "账号登录", "首页加载", "缺步骤的草稿", "**状态**: 草稿", "**状态**: 已废弃"} {
		if !strings.Contains(md, want) {
			t.Fatalf("working md missing %q:\n%s", want, md)
		}
	}
	if name != "下载集合.md" {
		t.Fatalf("md filename = %q", name)
	}
	if parsed, err := caseimport.Parse(caseimport.KindCaseDesign, []byte(md)); err != nil || caseMarkdownCountCases(parsed.Groups) != 3 {
		t.Fatalf("working md should parse back to 3 cases, err = %v", err)
	}
	_, v1, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, setID, published.Version)
	if cerr != nil {
		t.Fatalf("download published md: %v", cerr)
	}
	if !strings.Contains(v1, "首页加载") || strings.Contains(v1, "缺步骤的草稿") || strings.Contains(v1, "**状态**") {
		t.Fatalf("published v%d md should hold the two active cases only:\n%s", published.Version, v1)
	}

	name, data, cerr := CaseMarkdownDownloadXMind(f.ctx, f.svcCtx, setID, 0)
	if cerr != nil {
		t.Fatalf("download working xmind: %v", cerr)
	}
	if name != "下载集合.xmind" {
		t.Fatalf("xmind filename = %q", name)
	}
	outline := caseXMindOutline(t, data)
	if raw := caseXMindContentJSON(t, data); !strings.Contains(raw, "状态：草稿") || !strings.Contains(raw, "状态：已废弃") || strings.Contains(raw, "DEPRECATED") {
		t.Fatalf("xmind notes should carry 草稿 / 已废弃 status:\n%s", raw)
	}
	for _, want := range []string{"下载集合/首页/TC_0002 首页加载", "下载集合/首页/TC_0003 缺步骤的草稿", "下载集合/首页/登录/TC_0001 账号登录",
		"下载集合/首页/登录/TC_0001 账号登录/前置条件：已注册", "下载集合/首页/登录/TC_0001 账号登录/步骤：输入账号密码/预期：登录成功"} {
		if !outline[want] {
			t.Fatalf("xmind outline missing %q; got %v", want, outline)
		}
	}

	if _, _, cerr := CaseMarkdownDownload(f.ctx, f.svcCtx, setID, 99); cerr == nil || cerr.Code != "CASE_VERSION_NOT_FOUND" {
		t.Fatalf("missing version: err = %v, want CASE_VERSION_NOT_FOUND", cerr)
	}
	other := context.WithValue(f.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{uuid.NewString()}})
	if _, _, cerr := CaseMarkdownDownloadXMind(other, f.svcCtx, setID, 0); cerr == nil || cerr.Code != "CASE_NOT_FOUND" {
		t.Fatalf("unauthorized business: err = %v, want CASE_NOT_FOUND", cerr)
	}
}

// caseXMindContentJSON 解开 .xmind，返回 content.json 原文。
func caseXMindContentJSON(t *testing.T, data []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("xmind zip: %v", err)
	}
	for _, file := range zr.File {
		if file.Name != "content.json" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open content.json: %v", err)
		}
		defer rc.Close()
		raw, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read content.json: %v", err)
		}
		return string(raw)
	}
	t.Fatal("xmind has no content.json")
	return ""
}

// caseXMindOutline 解开 .xmind 的 content.json，把节点树展开成「标题/标题/…」路径集合。
func caseXMindOutline(t *testing.T, data []byte) map[string]bool {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("xmind zip: %v", err)
	}
	type topic struct {
		Title    string              `json:"title"`
		Children map[string][]*topic `json:"children"`
	}
	var sheets []struct {
		RootTopic *topic `json:"rootTopic"`
	}
	for _, file := range zr.File {
		if file.Name != "content.json" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("open content.json: %v", err)
		}
		err = json.NewDecoder(rc).Decode(&sheets)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("decode content.json: %v", err)
		}
	}
	if len(sheets) == 0 || sheets[0].RootTopic == nil {
		t.Fatal("content.json has no root topic")
	}
	out := map[string]bool{}
	var walk func(prefix string, n *topic)
	walk = func(prefix string, n *topic) {
		p := n.Title
		if prefix != "" {
			p = prefix + "/" + n.Title
		}
		out[p] = true
		for _, c := range n.Children["attached"] {
			walk(p, c)
		}
	}
	walk("", sheets[0].RootTopic)
	return out
}
