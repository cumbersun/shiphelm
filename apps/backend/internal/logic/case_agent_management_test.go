package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/caseimport"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func TestCaseAgentMarkdownReceiptAndDiscovery(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	md := caseMdSample(t, "aacw_api.md")
	req := uuid.NewString()
	b, _ := json.Marshal(map[string]string{"md": md, "space_id": f.space, "business_id": f.biz, "requirement_id": req, "module_id": f.module})
	cmd := CaseAgentCommand{RequestID: uuid.NewString(), Fields: b}
	type outcome struct {
		result json.RawMessage
		err    *CaseError
	}
	outcomes := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			r, e := RunCaseAgentCommand(f.ctx, f.svcCtx, "case_markdown.import", "", "", cmd)
			outcomes <- outcome{r, e}
		}()
	}
	var id string
	for i := 0; i < 2; i++ {
		o := <-outcomes
		if o.err != nil {
			t.Fatal(o.err)
		}
		var v types.CaseMarkdownImportResp
		if err := json.Unmarshal(o.result, &v); err != nil || v.DocVersion != 1 || v.ID == "" || id != "" && id != v.ID {
			t.Fatalf("import result = %s", o.result)
		}
		id = v.ID
	}
	native, e := CaseMarkdownContent(f.ctx, f.svcCtx, id, 0)
	if e != nil || native.Content != md || native.Version != 1 {
		t.Fatalf("native read: %v", e)
	}
	query := &types.CaseSetListReq{SpaceID: f.space, RequirementID: req}
	list, e := CaseSetList(f.ctx, f.svcCtx, query)
	if e != nil || list.Total != 1 || list.Items[0].ID != id {
		t.Fatalf("list: %+v %v", list, e)
	}
	other := context.WithValue(f.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{}})
	scoped, e := CaseAgentManagementContext(other, f.svcCtx)
	if e != nil {
		t.Fatal(e)
	}
	list, e = CaseSetList(scoped, f.svcCtx, query)
	if e != nil || len(list.Items) != 0 || list.Total != 0 {
		t.Fatalf("unauthorized list: %+v %v", list, e)
	}
	if _, e := RunCaseAgentCommand(scoped, f.svcCtx, "case_markdown.import", "", "", cmd); e == nil {
		t.Fatal("receipt exposed after access revoked")
	}
	other = context.WithValue(f.ctx, ctxkey.UserIDKey, uuid.NewString())
	if _, e := RunCaseAgentCommand(other, f.svcCtx, "case_markdown.import", "", "", cmd); e == nil {
		t.Fatal("another actor replayed request")
	}
	cmd.Fields = json.RawMessage(`{"md":"different"}`)
	if _, e := RunCaseAgentCommand(f.ctx, f.svcCtx, "case_markdown.import", "", "", cmd); e == nil {
		t.Fatal("changed request accepted")
	}
}

// MCP 的 codrive.case_markdown.import 也认新版生成的用例与 Multica 用例集（2026-12-02 决议）：不再存成 0 条用例的纯文档，
// 而是建普通用例集并在这一次调用（同一个事务）里导完，结果里带格式、条数与待补全条数；
// 没带需求、或带了 doc_key / base_version 直接报错且什么都不留；md 集合格式与认不出的内容行为不变。
func TestCaseAgentMarkdownImportStructured(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	f.svcCtx.StorageClient = &caseMdFakeStorage{}
	atk := caseMdSample(t, "atk_native.md")
	parsed, err := caseimport.Parse(caseimport.KindAtk, []byte(atk))
	if err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	total, pending := 0, 0
	caseimport.WalkIDs(parsed, nil, func(_, _ string, c *caseimport.Case) {
		total++
		if c.Incomplete {
			pending++
		}
	})
	requirement := uuid.NewString()
	run := func(fields map[string]any) (*types.CaseMarkdownImportResp, *CaseError) {
		t.Helper()
		raw, _ := json.Marshal(fields)
		result, cerr := RunCaseAgentCommand(f.ctx, f.svcCtx, "case_markdown.import", "", "", CaseAgentCommand{RequestID: uuid.NewString(), Fields: raw})
		if cerr != nil {
			return nil, cerr
		}
		var resp types.CaseMarkdownImportResp
		if err := json.Unmarshal(result, &resp); err != nil {
			t.Fatalf("decode %s: %v", result, err)
		}
		return &resp, nil
	}
	setCount := func() int64 {
		t.Helper()
		var n int64
		if err := db.Raw(`select count(*) from case_sets where business_id = ?`, f.biz).Scan(&n).Error; err != nil {
			t.Fatalf("count sets: %v", err)
		}
		return n
	}

	// 没带需求：报错，不留下集合
	if _, cerr := run(map[string]any{"md": atk, "space_id": f.space, "business_id": f.biz}); cerr == nil || cerr.Code != "CASE_IMPORT_REQUIREMENT_REQUIRED" {
		t.Fatalf("missing requirement err = %v", cerr)
	}
	// 普通用例集没有 doc_key 版本链：带了直接报错
	if _, cerr := run(map[string]any{"md": atk, "space_id": f.space, "business_id": f.biz, "requirement_id": requirement, "doc_key": "MM-atk-agent"}); cerr == nil ||
		cerr.Code != "CASE_INVALID_PARAM" || !strings.Contains(cerr.Message, "doc_key") {
		t.Fatalf("doc_key err = %v", cerr)
	}
	if got := setCount(); got != 0 {
		t.Fatalf("rejected imports left %d set(s) behind", got)
	}

	// 带需求：建普通用例集，这一次调用里导完
	resp, cerr := run(map[string]any{"md": atk, "space_id": f.space, "business_id": f.biz, "requirement_id": requirement, "module_id": f.module})
	if cerr != nil {
		t.Fatalf("structured import: %v", cerr)
	}
	if !resp.Structured || resp.CaseFormat != "atk" || resp.ImportStatus != "DONE" || resp.CaseCount != total || resp.PendingFix != pending ||
		resp.DocKey != "" || resp.DocVersion != 0 || resp.ImportID == "" || resp.ID == "" {
		t.Fatalf("structured resp = %+v (want %d cases, %d pending)", resp, total, pending)
	}
	set, cerr := CaseSetGet(f.ctx, f.svcCtx, resp.ID)
	if cerr != nil || set.DocKey != "" || set.RequirementID != requirement || set.BlockingOp != "" || set.Name != parsed.Name {
		t.Fatalf("set = %+v err %v", set, cerr)
	}
	graph, cerr := CaseGraph(f.ctx, f.svcCtx, &types.CaseGraphReq{ID: resp.ID})
	if cerr != nil || len(graph.Cases) != total {
		t.Fatalf("graph cases = %d err %v", len(graph.Cases), cerr)
	}
	if st, cerr := CaseImportGet(f.ctx, f.svcCtx, resp.ImportID); cerr != nil || st.Status != "DONE" {
		t.Fatalf("batch = %+v err %v", st, cerr)
	}

	// Multica 用例集同理
	multica, cerr := run(map[string]any{"md": caseMdSample(t, "multica_soc.md"), "space_id": f.space, "business_id": f.biz, "requirement_id": requirement})
	if cerr != nil || !multica.Structured || multica.CaseFormat != "multica" || multica.ImportStatus != "DONE" || multica.CaseCount == 0 {
		t.Fatalf("multica = %+v err %v", multica, cerr)
	}

	// md 集合存得下的格式、认不出的内容：照旧
	design, cerr := run(map[string]any{"md": caseMdSample(t, "case_design_ui.md"), "space_id": f.space, "business_id": f.biz})
	if cerr != nil || design.Structured || design.CaseFormat != "case_design" || design.DocVersion != 1 || design.ImportStatus != "" {
		t.Fatalf("case_design = %+v err %v", design, cerr)
	}
	note, cerr := run(map[string]any{"md": "# 会议纪要\n\n只是一段说明文字。\n", "space_id": f.space, "business_id": f.biz})
	if cerr != nil || note.Structured || note.CaseFormat != "plain" || note.CaseCount != 0 {
		t.Fatalf("plain text = %+v err %v", note, cerr)
	}
}

func TestCaseAgentReviewPublishArchiveLifecycle(t *testing.T) {
	db := caseTestDB(t)
	f := newCaseAPIFixture(t, db)
	set := f.createSet(t, "Agent 评审")
	_, e := CaseDraftPut(f.ctx, f.svcCtx, &types.CaseDraftPutReq{ID: set.ID, Patch: types.CaseDraftPatch{Ops: map[string]types.CaseDraftOp{"c1": sampleDraftOp("回归用例")}}}, 0)
	if e != nil {
		t.Fatal(e)
	}
	commit, e := CaseDraftCommit(f.ctx, f.svcCtx, &types.CaseDraftCommitReq{ID: set.ID})
	if e != nil {
		t.Fatal(e)
	}
	caseID := commit.NewIDs["c1"]
	run := func(tool, id string, fields map[string]any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(fields)
		cmd := CaseAgentCommand{RequestID: uuid.NewString(), Fields: b}
		var value map[string]any
		for i := 0; i < 2; i++ {
			raw, e := RunCaseAgentCommand(f.ctx, f.svcCtx, tool, id, "", cmd)
			if e != nil {
				t.Fatalf("%s: %s", tool, e)
			}
			if err := json.Unmarshal(raw, &value); err != nil {
				t.Fatal(err)
			}
		}
		return value
	}
	review := run("case_review.create", "", map[string]any{"set_id": set.ID})
	reviewID := review["id"].(string)
	run("case_review.comment", reviewID, map[string]any{"case_id": caseID, "content": "已验证"})
	comments, e := CaseReviewComments(f.ctx, f.svcCtx, reviewID, caseID)
	if e != nil || len(comments.Comments) != 1 {
		t.Fatalf("comments: %+v %v", comments, e)
	}
	run("case_review.mark", reviewID, map[string]any{"case_id": caseID, "mark": "PASS"})
	run("case_review.close", reviewID, map[string]any{})
	detail, e := CaseReviewGet(f.ctx, f.svcCtx, reviewID)
	if e != nil || detail.Head.Status != "CLOSED" {
		t.Fatalf("review: %+v %v", detail, e)
	}
	run("case_set.publish", set.ID, map[string]any{})
	run("case_set.archive", set.ID, map[string]any{})
	archived, e := CaseSetGet(f.ctx, f.svcCtx, set.ID)
	if e != nil || archived.Status != "ARCHIVED" || archived.HeadVersion != 1 {
		t.Fatalf("native set: %+v %v", archived, e)
	}
	run("case_set.unarchive", set.ID, map[string]any{})
}
