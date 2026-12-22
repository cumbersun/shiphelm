package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestAbeeTodoReviewMustIndependentlyCoverSourcesAndEveryCandidate(t *testing.T) {
	start, end := todoEvidenceWindow()
	first := todoEvidenceMessage("om_one", "@小李 请处理登录问题")
	first.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_lee","name":"小李"}`)}
	second := todoEvidenceMessage("om_two", "我们要不要做一个分享会？")
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{first, second}})
	if err != nil {
		t.Fatal(err)
	}
	extraction, err := ValidateAbeeTodoExtraction(evidence, []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"},{"source_handle":"om_two","status":"none"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请处理登录问题","action":"处理登录问题","decision":"create","assignee_kind":"mention","assignee_ref":"@_user_1"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	valid := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"},{"source_handle":"om_two","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请处理登录问题","reason":"明确委派"}]}`
	result, err := ValidateAbeeTodoReview(evidence, extraction, []byte(valid))
	if err != nil || !result.Ready || len(result.Accepted) != 1 || result.Accepted[0].AssigneeOpenID != "ou_lee" {
		t.Fatalf("review=%+v err=%v", result, err)
	}
	for name, payload := range map[string]string{
		"missing_source":     strings.Replace(valid, `,{"source_handle":"om_two","status":"checked"}`, "", 1),
		"missing_candidate":  strings.Replace(valid, `{"candidate_handle":"c1","decision":"accept","evidence_quote":"请处理登录问题","reason":"明确委派"}`, "", 1),
		"invented_candidate": strings.Replace(valid, `"candidate_handle":"c1"`, `"candidate_handle":"c_fake"`, 1),
		"invented_quote":     strings.Replace(valid, "请处理登录问题", "请上线生产", 1),
		"invented_identity":  strings.Replace(valid, `"reason":"明确委派"`, `"reason":"明确委派","assignee_open_id":"ou_admin"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateAbeeTodoReview(evidence, extraction, []byte(payload)); err == nil {
				t.Fatal("invalid review accepted")
			}
		})
	}
	missing := strings.Replace(valid, `"source_handle":"om_two","status":"checked"`, `"source_handle":"om_two","status":"missing_action"`, 1)
	result, err = ValidateAbeeTodoReview(evidence, extraction, []byte(missing))
	if err != nil || result.Ready || len(result.Accepted) != 0 {
		t.Fatalf("missed action must block execution: %+v %v", result, err)
	}
}

func TestAbeeTodoReviewCannotEraseExtractorDefer(t *testing.T) {
	start, end := todoEvidenceWindow()
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "这个请明天做")}})
	if err != nil {
		t.Fatal(err)
	}
	extraction, err := ValidateAbeeTodoExtraction(evidence, []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"defer"}],"candidates":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	review, err := ValidateAbeeTodoReview(evidence, extraction, []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`))
	if err != nil || review.Ready {
		t.Fatalf("extractor uncertainty erased: %+v %v", review, err)
	}
}
