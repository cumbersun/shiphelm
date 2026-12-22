package taskengine

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestAIAnalysisReasonRoundTripAndLegacyCompatibility(t *testing.T) {
	target := CommentTarget{CommentID: "comment-1", CommentRevision: 1}
	legacy := []byte(`{"schemaVersion":"ai-context.v1","targetComment":{"commentId":"comment-1","commentRevision":1},"affectedWorkItemIds":[],"signals":[],"progress":null,"scheduleRequest":null}`)
	old, err := DecodeAIContext(legacy, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	const reason = "评论仅说这块还有问题，无法确定影响哪个候选任务，因此不输出信号。"
	var payload map[string]any
	if err := json.Unmarshal(legacy, &payload); err != nil {
		t.Fatal(err)
	}
	payload["analysisReason"] = reason
	raw, _ := json.Marshal(payload)
	result, err := DecodeAIResponse(raw, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip map[string]any
	if err := json.Unmarshal(stored, &roundTrip); err != nil || roundTrip["analysisReason"] != reason {
		t.Fatalf("analysis reason lost on serialization: %s, error=%v", stored, err)
	}
	if !reflect.DeepEqual(result.RuleSignals(), old.RuleSignals()) {
		t.Fatal("analysis reason must not change rule signals")
	}
	if _, err := DecodeAIContext(stored, target, nil); err != nil {
		t.Fatalf("stored result cannot be read: %v", err)
	}

	for _, value := range []any{nil, "", " \n\t", 123} {
		payload["analysisReason"] = value
		raw, _ := json.Marshal(payload)
		if _, err := DecodeAIResponse(raw, target, nil); err == nil {
			t.Errorf("new response accepted invalid analysisReason=%#v", value)
		}
	}
	if _, err := DecodeAIResponse(legacy, target, nil); err == nil {
		t.Fatal("new response accepted missing analysisReason")
	}
}
