package taskengine

import (
	"testing"
)

func TestDecodeAIContextValidatesTargetAndEvidenceWhitelist(t *testing.T) {
	t.Parallel()
	raw := []byte(`{
		"schemaVersion":"ai-context.v1",
		"targetComment":{"commentId":"comment-2","commentRevision":3},
		"affectedWorkItemIds":["work-item-1"],
		"signals":[{"type":"EXPLICIT_BLOCKER","state":"ACTIVE","subject":"等待接口","relatedPerson":"李四","expectedDate":null,"confidence":"HIGH","evidence":[{"sourceType":"WORK_ITEM_COMMENT","referenceId":"comment-2","quote":"等待接口"}]}],
		"progress":{"state":"PARTIAL","remainingWork":"联调"},
		"scheduleRequest":null
	}`)
	result, err := DecodeAIContext(raw, CommentTarget{CommentID: "comment-2", CommentRevision: 3}, map[string]struct{}{"comment-2": {}})
	if err != nil {
		t.Fatalf("DecodeAIContext() error = %v", err)
	}
	if len(result.Signals) != 1 || result.Signals[0].Type != SignalExplicitBlocker {
		t.Fatalf("result = %#v", result)
	}

	if _, err := DecodeAIContext(raw, CommentTarget{CommentID: "comment-2", CommentRevision: 4}, map[string]struct{}{"comment-2": {}}); err == nil {
		t.Fatal("target revision mismatch error = nil")
	}
	if _, err := DecodeAIContext(raw, CommentTarget{CommentID: "comment-2", CommentRevision: 3}, map[string]struct{}{}); err == nil {
		t.Fatal("evidence whitelist error = nil")
	}
}

func TestDecodeAIContextRejectsUnknownFields(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"schemaVersion":"ai-context.v1","targetComment":{"commentId":"c","commentRevision":1},"affectedWorkItemIds":[],"signals":[],"progress":null,"scheduleRequest":null,"finalResult":"BLOCKED"}`)
	if _, err := DecodeAIContext(raw, CommentTarget{CommentID: "c", CommentRevision: 1}, map[string]struct{}{"c": {}}); err == nil {
		t.Fatal("DecodeAIContext() error = nil")
	}
}

func TestDecodeAIContextRejectsInvalidEvidenceSource(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"schemaVersion":"ai-context.v1","targetComment":{"commentId":"c","commentRevision":1},"affectedWorkItemIds":[],"signals":[{"type":"EXPLICIT_BLOCKER","state":"ACTIVE","subject":"等待接口","relatedPerson":"","expectedDate":null,"confidence":"HIGH","evidence":[{"sourceType":"WEB","referenceId":"c","quote":"等待接口"}]}],"progress":null,"scheduleRequest":null}`)
	if _, err := DecodeAIContext(raw, CommentTarget{CommentID: "c", CommentRevision: 1}, map[string]struct{}{"c": {}}); err == nil {
		t.Fatal("invalid evidence source error = nil")
	}
}

func TestValidateAffectedWorkItemsRejectsUnknownAndDuplicateTargets(t *testing.T) {
	t.Parallel()
	allowed := map[string]struct{}{"work-1": {}, "work-2": {}}
	if err := ValidateAffectedWorkItems([]string{"work-2"}, allowed); err != nil {
		t.Fatalf("valid affected work items error = %v", err)
	}
	if err := ValidateAffectedWorkItems([]string{"work-3"}, allowed); err == nil {
		t.Fatal("unknown affected work item error = nil")
	}
	if err := ValidateAffectedWorkItems([]string{"work-1", "work-1"}, allowed); err == nil {
		t.Fatal("duplicate affected work item error = nil")
	}
}

func TestAIContextConvertsScheduleRequestToRuleSignal(t *testing.T) {
	t.Parallel()
	requestedEndAt := "2026-09-10"
	result := AIContext{ScheduleRequest: &AIScheduleRequest{
		RequestedEndAt: &requestedEndAt, Reason: "等待联调", Confidence: AIConfidenceHigh,
		Evidence: []AIEvidence{{SourceType: "WORK_ITEM_COMMENT", ReferenceID: "comment-1", Quote: "延期到 9 月 10 日"}},
	}}
	signals := result.RuleSignals()
	if len(signals) != 1 || signals[0].Type != SignalScheduleChangeRequest || signals[0].ExpectedDate != "2026-09-10" || len(signals[0].EvidenceIDs) != 1 {
		t.Fatalf("signals = %#v", signals)
	}
}
