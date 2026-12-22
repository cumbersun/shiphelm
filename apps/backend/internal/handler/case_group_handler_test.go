package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// 普通集合既有分组改名 / 删除的 HTTP 契约（2026-11-25）：PATCH 走 JSON 体，DELETE 的 mode 走查询参数，
// delete-check 回子树计数。CASE_POSTGRES_TEST_DSN 门控，与 md 契约测试同一本地库。
func TestCaseGroupHandlersContract(t *testing.T) {
	db := caseMarkdownHandlerDB(t)
	uid, space, biz := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`insert into users(id, username) values (?, 'case-group-http') on conflict do nothing`, []any{uid}},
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

	set, cerr := logic.CaseSetCreate(ctx, svcCtx, &types.CaseSetCreateReq{SpaceID: space, BusinessID: biz, Name: "分组契约", RequirementID: uuid.NewString()})
	if cerr != nil {
		t.Fatalf("create set: %v", cerr)
	}
	temp := "tmp-g-1"
	op := types.CaseDraftOp{Op: logic.CaseOpCreate, GroupID: &temp, Data: casemerge.CaseData{
		Title: "契约用例", Steps: []casemerge.Step{{SID: "s1", Step: "打开", Expected: "看到"}},
		Level: "P1", TestObject: "UI", TestType: "正常流程", CustomFields: map[string]string{},
	}}
	if _, cerr := logic.CaseDraftPut(ctx, svcCtx, &types.CaseDraftPutReq{ID: set.ID, Patch: types.CaseDraftPatch{
		Ops: map[string]types.CaseDraftOp{"tmp-c-1": op}, NewGroups: []types.CaseDraftNewGroup{{TempID: temp, Name: "契约分组"}},
	}}, 0); cerr != nil {
		t.Fatalf("draft: %v", cerr)
	}
	if _, cerr := logic.CaseDraftCommit(ctx, svcCtx, &types.CaseDraftCommitReq{ID: set.ID}); cerr != nil {
		t.Fatalf("commit: %v", cerr)
	}
	graph, cerr := logic.CaseGraph(ctx, svcCtx, &types.CaseGraphReq{ID: set.ID})
	if cerr != nil || len(graph.Groups) != 1 {
		t.Fatalf("graph = %+v err %v", graph, cerr)
	}
	groupID := graph.Groups[0].ID
	withID := func(r *http.Request) *http.Request {
		return pathvar.WithVars(r.WithContext(ctx), map[string]string{"id": groupID})
	}

	body, _ := json.Marshal(map[string]any{"name": "契约改名"})
	patch := httptest.NewRequest(http.MethodPatch, "/api/case-groups/"+groupID, bytes.NewReader(body))
	patch.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CaseGroupPatchHandler(svcCtx)(rec, withID(patch))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"契约改名"`) {
		t.Fatalf("patch status = %d body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	CaseGroupDeleteCheckHandler(svcCtx)(rec, withID(httptest.NewRequest(http.MethodGet, "/api/case-groups/"+groupID+"/delete-check", nil)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"subtree_case_count":1`) || !strings.Contains(rec.Body.String(), `"subtree_group_count":0`) {
		t.Fatalf("delete-check status = %d body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	CaseGroupDeleteHandler(svcCtx)(rec, withID(httptest.NewRequest(http.MethodDelete, "/api/case-groups/"+groupID+"?mode=RECYCLE", nil)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"RECYCLE"`) ||
		!strings.Contains(rec.Body.String(), `"deleted_group_ids":["`+groupID+`"]`) || !strings.Contains(rec.Body.String(), `"deleted_case_ids":["`) {
		t.Fatalf("delete status = %d body = %s", rec.Code, rec.Body.String())
	}
}
