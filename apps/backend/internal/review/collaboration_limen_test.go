package review

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestParseCollaborationAssessmentRejectsMarkdown(t *testing.T) {
	t.Parallel()
	content := "```json\n" + validCollaborationJSON() + "\n```"
	if _, err := parseCollaborationAssessmentJSON(content); err == nil {
		t.Fatal("markdown fence must not be accepted as a successful collab result")
	}
}

func TestParseCollaborationAssessmentRejectsIllegalEnum(t *testing.T) {
	t.Parallel()
	payload := validCollaborationObject()
	payload["decisions"].(map[string]any)["tsNotificationForms"].(map[string]any)["values"] = []any{"none", "group_message"}
	raw, _ := json.Marshal(payload)
	if _, err := parseCollaborationAssessmentJSON(string(raw)); err == nil {
		t.Fatal("illegal tsNotificationForms must fail")
	}
}

func TestParseCollaborationAssessmentAcceptsLegalJSON(t *testing.T) {
	t.Parallel()
	result, err := parseCollaborationAssessmentJSON(validCollaborationJSON())
	if err != nil {
		t.Fatalf("legal JSON: %v", err)
	}
	if result.SchemaVersion != CollaborationSchemaVersion || result.Decisions.Promotion.Value != CollaborationValueNo {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestExecuteCollaborationUsesCollabExpertAndRepairsOnce(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model", GateUserID: "dev-user"})
	var modes [][]string
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"collab-thread"}`), nil
		}
		modes = append(modes, decodeExpertMode(t, request))
		runCount++
		if runCount == 1 {
			return jsonHTTPResponse(`{"messages":[{"type":"ai","content":"not-json","response_metadata":{"finish_reason":"stop"}}]}`), nil
		}
		return jsonHTTPResponse(`{"messages":[{"type":"ai","content":` + mustJSONQuote(validCollaborationJSON()) + `,"response_metadata":{"finish_reason":"stop"}}]}`), nil
	})

	execution, err := client.ExecuteCollaboration(context.Background(), CollaborationExecutionInput{
		TraceID: "trace", MessageID: "123456789012345678901",
		Snapshot: CollaborationSourceSnapshot{ArtifactID: "a1", Checksum: "c1", ContentHash: "h1", CompletionVersion: "src:v1", Body: "# PRD"},
	})
	if err != nil {
		t.Fatalf("ExecuteCollaboration() error = %v", err)
	}
	if execution.ThreadID != "collab-thread" || execution.FormatRepairCount != 1 {
		t.Fatalf("unexpected execution: %+v", execution)
	}
	for _, mode := range modes {
		if len(mode) != 1 || mode[0] != ExpertModeCollabNeedAssess {
			t.Fatalf("collab expert_mode=%v", mode)
		}
	}
}

func TestExecuteCollaborationFailsAfterOneRepair(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model", GateUserID: "dev-user"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"collab-thread"}`), nil
		}
		return jsonHTTPResponse(`{"messages":[{"type":"ai","content":"still-bad","response_metadata":{"finish_reason":"stop"}}]}`), nil
	})
	_, err := client.ExecuteCollaboration(context.Background(), CollaborationExecutionInput{TraceID: "t", MessageID: "123456789012345678901"})
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESPONSE_INVALID" || typed.FormatRepairCount != 1 {
		t.Fatalf("expected invalid after one repair, got %#v", err)
	}
}

func TestExecuteQualitySendsReqCheckExpertMode(t *testing.T) {
	input, result := validQualityResultFixture()
	input.MessageID = "quality-message-id-001"
	input.GateUserID = "dev-user"
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	var expertMode []string
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"quality-thread"}`), nil
		case "/api/v1/threads/quality-thread/runs/wait":
			expertMode = decodeExpertMode(t, request)
			return jsonHTTPResponse(`{}`), nil
		case "/api/v1/threads/quality-thread/files/download":
			return jsonHTTPResponse(string(payload)), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})
	if _, err := client.ExecuteQuality(context.Background(), input); err != nil {
		t.Fatalf("ExecuteQuality() error = %v", err)
	}
	if len(expertMode) != 1 || expertMode[0] != ExpertModeReqCheck {
		t.Fatalf("quality review expert_mode=%v, want [%s]", expertMode, ExpertModeReqCheck)
	}
}

func validCollaborationJSON() string {
	raw, _ := json.Marshal(validCollaborationObject())
	return string(raw)
}

func validCollaborationObject() map[string]any {
	return map[string]any{
		"schemaVersion": CollaborationSchemaVersion,
		"reviewState":   "completed",
		"meta": map[string]any{
			"requirementId": "req-1", "workItemId": "work-1", "unitId": "unit-1",
			"cycleId": "cycle-1", "attemptNo": 1, "environment": "test",
		},
		"source": map[string]any{
			"artifactId": "artifact-1", "artifactChecksum": "sum-1", "contentHash": "hash-1", "completionVersion": "src:v1",
		},
		"criteria": map[string]any{"skill": "collab-need-assess", "reference": "judgment-criteria.md", "version": "v1"},
		"decisions": map[string]any{
			"promotion":             map[string]any{"value": "no", "tagCode": nil, "reason": "不涉及宣发", "evidence": []any{}},
			"tsNotificationForms":   map[string]any{"values": []any{"group_message"}, "tagCodes": []any{"ts_group_message"}, "reason": "需群消息", "evidence": []any{}},
			"seoAcceptance":         map[string]any{"value": "no", "tagCode": nil, "reason": "非公开页", "evidence": []any{}},
			"riskAcceptance":        map[string]any{"value": "no", "tagCode": nil, "reason": "无资金", "evidence": []any{}},
			"securityAcceptance":    map[string]any{"value": "pending", "tagCode": nil, "reason": "材料不足", "evidence": []any{}},
			"gatepayContractChange": map[string]any{"value": "not_involved", "tagCode": nil, "reason": "不涉及", "evidence": []any{}},
		},
		"messages": []any{"请确认安全项"},
	}
}

func TestParseCollaborationAssessmentRejectsMissingDecision(t *testing.T) {
	t.Parallel()
	payload := validCollaborationObject()
	delete(payload["decisions"].(map[string]any), "seoAcceptance")
	raw, _ := json.Marshal(payload)
	_, err := parseCollaborationAssessmentJSON(string(raw))
	if err == nil || !strings.Contains(err.Error(), "seoAcceptance") {
		t.Fatalf("missing seoAcceptance must fail, got %v", err)
	}
}
