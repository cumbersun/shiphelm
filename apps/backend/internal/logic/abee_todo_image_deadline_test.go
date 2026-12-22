package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

func imageDeadlineFixture(t *testing.T) (AbeeTodoEvidence, map[string]any, map[string]any) {
	t.Helper()
	start, end := todoEvidenceWindow()
	m := todoResourceMessage("om_image", "post", `{"content":[[{"tag":"text","text":"我负责整理图中蓝框的登录复现记录，按图里的截止时间"},{"tag":"img","image_key":"img_1"}]]}`)
	resources, err := ReadAbeeTodoResources(t.Context(), abeeTodoResourceLookupFake{}, []larkopenapi.ChatMessage{m})
	if err != nil {
		t.Fatal(err)
	}
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}, Resources: resources, ResourceLookup: abeeTodoResourceLookupFake{}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	ref := map[string]string{"resource_handle": e.Resources[0].Handle, "sha256": e.Resources[0].SHA256, "quote": "蓝框：整理登录复现记录，11月7日18:30截止"}
	deadline := map[string]string{"status": "resolved", "quote": ref["quote"], "date": "2026-11-07", "at": "2026-11-07T18:30:00+08:00", "timezone": "Asia/Taipei"}
	c := map[string]any{"candidate_handle": "c1", "source_handle": "om_image", "evidence_quote": "我负责整理图中蓝框的登录复现记录，按图里的截止时间", "action": "整理登录复现记录", "decision": "create", "assignee_kind": "absent", "due_text": "11月7日18:30", "deadline": deadline, "deadline_resource": ref}
	x := map[string]any{"schema_version": "2", "coverage": []any{map[string]string{"source_handle": "om_image", "status": "candidate"}}, "resource_coverage": []any{map[string]string{"resource_handle": ref["resource_handle"], "status": "read"}}, "candidates": []any{c}}
	v := map[string]any{"candidate_handle": "c1", "decision": "accept", "evidence_quote": c["evidence_quote"], "reason": "独立读同一图片核实蓝框行动与日期", "deadline": deadline, "deadline_resource": ref}
	r := map[string]any{"schema_version": "2", "coverage": []any{map[string]string{"source_handle": "om_image", "status": "checked"}}, "resource_coverage": []any{map[string]string{"resource_handle": ref["resource_handle"], "status": "checked"}}, "verdicts": []any{v}}
	return e, x, r
}

func TestTodoImageDeadlineRequiresBoundIndependentEvidence(t *testing.T) {
	e, x, r := imageDeadlineFixture(t)
	raw, _ := json.Marshal(x)
	ex, err := ValidateAbeeTodoExtraction(e, raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(r)
	review, err := ValidateAbeeTodoReview(e, ex, raw)
	if err != nil {
		t.Fatal(err)
	}
	review.ResultDigest = strings.Repeat("a", 64)
	_, end := todoEvidenceWindow()
	review.RecognizedAt = end.Add(time.Minute)
	p, err := PlanAbeeTodoReviewedRun(e, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(p) != 1 {
		t.Fatalf("plan %v %v", p, err)
	}
	if p[0].Item.DueDate != "2026-11-07" || p[0].Item.DueAt == nil || p[0].Item.DueAt.Hour() != 18 || p[0].Item.AssigneeOpenID != e.Sources[0].SenderOpenID {
		t.Fatalf("wrong image deadline or owner: %+v", p[0].Item)
	}
	for _, name := range []string{"wrong_hash", "wrong_source", "wrong_version", "not_image", "missing_ref", "unread", "review_disagrees", "review_unchecked", "tampered_plan"} {
		t.Run(name, func(t *testing.T) {
			ev, proposal, audit := imageDeadlineFixture(t)
			c := proposal["candidates"].([]any)[0].(map[string]any)
			ref := c["deadline_resource"].(map[string]string)
			switch name {
			case "wrong_hash":
				ref["sha256"] = strings.Repeat("f", 64)
			case "wrong_source":
				ev.Resources[0].SourceMessageID = "other"
			case "wrong_version":
				ev.Resources[0].SourceVersion = "other"
			case "not_image":
				ev.Resources[0].ResourceType = "file"
			case "missing_ref":
				delete(c, "deadline_resource")
			case "unread":
				proposal["resource_coverage"].([]any)[0].(map[string]string)["status"] = "defer"
			}
			b, _ := json.Marshal(proposal)
			ex, err := ValidateAbeeTodoExtraction(ev, b)
			if !strings.HasPrefix(name, "review_") && name != "tampered_plan" {
				if err == nil {
					t.Fatal("untrusted image accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if name == "review_disagrees" {
				audit["verdicts"].([]any)[0].(map[string]any)["deadline_resource"] = map[string]string{"resource_handle": ref["resource_handle"], "sha256": ref["sha256"], "quote": "其他行动11月8日"}
			}
			if name == "review_unchecked" {
				audit["resource_coverage"].([]any)[0].(map[string]string)["status"] = "needs_recheck"
			}
			b, _ = json.Marshal(audit)
			rv, err := ValidateAbeeTodoReview(ev, ex, b)
			if name != "tampered_plan" {
				if err == nil && len(rv.Accepted) > 0 {
					t.Fatal("unchecked image accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			rv.ResultDigest = review.ResultDigest
			rv.RecognizedAt = review.RecognizedAt
			ev.Resources[0].SHA256 = strings.Repeat("f", 64)
			if _, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
				t.Fatal("changed image reached plan")
			}
		})
	}
}
