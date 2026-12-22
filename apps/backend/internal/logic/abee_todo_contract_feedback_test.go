package logic

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestTodoContractRetryIdentifiesUngroundedImageReference(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_reply", "请核对截图里的筛选条件")}})
	if err != nil {
		t.Fatal(err)
	}
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_reply","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_reply","evidence_quote":"请核对截图里的筛选条件","action":"核对截图里的筛选条件","decision":"create","assignee_kind":"absent"}]}`
	bad := strings.Replace(good, `"action":`, `"object_reference":"REQ-888","action":`, 1)
	for _, tc := range []struct {
		name    string
		second  string
		wantErr bool
	}{{"corrected", good, false}, {"still_ungrounded", bad, true}} {
		t.Run(tc.name, func(t *testing.T) {
			extract := &todoReviewSequence{replies: []string{bad, tc.second}}
			review := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_reply","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请核对截图里的筛选条件","reason":"正文明确委派"}]}`}}
			result, err := RunAbeeTodoAgents(context.Background(), extract, review, evidence)
			if (err != nil) != tc.wantErr || extract.calls != 2 {
				t.Fatalf("result=%+v calls=%d error=%v", result, extract.calls, err)
			}
			prompt := extract.inputs[1].Prompt
			if !strings.Contains(prompt, "object_reference is absent from source") || !strings.Contains(prompt, "source_handle=om_reply") {
				t.Fatal("retry omitted the actual invalid field and source; a generic assignee reminder cannot diagnose it")
			}
			if tc.wantErr && review.calls != 0 {
				t.Fatal("ungrounded proposal reached review")
			}
		})
	}
}

func TestTodoContractRetryNamesPrimarySourcesWhenContextLeaksIntoCoverage(t *testing.T) {
	start, end := todoEvidenceWindow()
	background := todoEvidenceMessage("om_background", "昨天的会议记录")
	background.CreateTime = strconv.FormatInt(start.Add(-1).UnixMilli(), 10)
	ev, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_action", "我来验收导出功能，后天前完成")}, ContextMessages: []larkopenapi.ChatMessage{background}})
	if err != nil {
		t.Fatal(err)
	}
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_action","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_action","evidence_quote":"我来验收导出功能，后天前完成","action":"验收导出功能","decision":"create","assignee_kind":"absent","due_text":"后天前"}]}`
	leaked := strings.Replace(good, `"status":"candidate"}]`, `"status":"candidate"},{"source_handle":"om_background","status":"none"}]`, 1)
	reviewGood := `{"schema_version":"1","coverage":[{"source_handle":"om_action","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我来验收导出功能，后天前完成","reason":"明确自承诺及期限"}]}`
	for _, remainBad := range []bool{false, true} {
		second := good
		if remainBad {
			second = leaked
		}
		extract := &todoReviewSequence{replies: []string{leaked, second}}
		review := &todoReviewSequence{replies: []string{reviewGood}}
		result, e := RunAbeeTodoAgents(context.Background(), extract, review, ev)
		if (e != nil) != remainBad {
			t.Fatalf("leak persisted=%v result=%+v err=%v", remainBad, result, e)
		}
		if extract.calls != 2 {
			t.Fatalf("expected structural correction, calls=%d", extract.calls)
		}
		if !strings.Contains(extract.inputs[1].Prompt, `"coverage_source_handles":["om_action"]`) {
			t.Fatal("contract correction did not name the exact primary scope separately from background")
		}
		if remainBad && review.calls != 0 {
			t.Fatal("background leakage reached reviewer")
		}
		if !remainBad {
			if len(result.Accepted) != 1 || result.Accepted[0].SourceHandle != "om_action" {
				t.Fatal("wrong source accepted")
			}
			if !strings.Contains(review.inputs[0].Prompt, `"coverage_source_handles":["om_action"]`) || !strings.Contains(review.inputs[0].Prompt, `"verdict_candidate_handles":["c1"]`) {
				t.Fatal("review scope did not match extraction")
			}
		}
	}
}
