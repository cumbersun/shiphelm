package review

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateQualityResultAcceptsPlatformSchemaV12(t *testing.T) {
	input, result := validQualityResultFixture()
	if err := validateQualityResult(&result, input); err != nil {
		t.Fatalf("validate quality result: %v", err)
	}
}

func TestQualityReviewIncompleteRunWaitMissingRecoveryFileReturnsExecutionTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	downloadCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &contextDeadlineBody{ctx: request.Context()}}, nil
		case "/api/v1/threads/thread-1/files/download":
			downloadCount++
			return statusHTTPResponse(http.StatusNotFound, `{"detail":"not found"}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.ExecuteQuality(ctx, QualityExecutionInput{
		TaskID: "quality-work-1", MessageID: "quality-message-001", TraceID: "trace",
		GateUserID: "11111111-1111-4111-8111-111111111111",
	})
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_EXECUTION_TIMEOUT" || downloadCount != 1 {
		t.Fatalf("quality recovery must return platform timeout after one recovery download, downloads=%d err=%#v", downloadCount, err)
	}
}

func TestQualityReviewInvalidTimeoutRecoveryFileSkipsJSONRepair(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	waits := 0
	downloads := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			waits++
			if waits == 1 {
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &contextDeadlineBody{ctx: request.Context()}}, nil
			}
			return jsonHTTPResponse(`{}`), nil
		case "/api/v1/threads/thread-1/files/download":
			downloads++
			return jsonHTTPResponse("not JSON"), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.ExecuteQuality(ctx, QualityExecutionInput{
		TaskID: "quality-work-1", MessageID: "quality-message-001", TraceID: "trace",
		GateUserID: "11111111-1111-4111-8111-111111111111",
	})
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_EXECUTION_TIMEOUT" || typed.RunCount != 1 || typed.FormatRepairCount != 0 {
		t.Fatalf("invalid quality timeout-recovery artifact must return platform timeout without repair, waits=%d downloads=%d err=%#v", waits, downloads, err)
	}
	if waits != 1 || downloads != 1 {
		t.Fatalf("quality timeout recovery must not start JSON repair, waits=%d downloads=%d", waits, downloads)
	}
}

func TestQualityLimenStopsWhenRunWaitReportsBusyInterruption(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	downloaded := false
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return jsonHTTPResponse(`{"artifacts":[],"messages":[{"type":"ai","id":"interrupted-message","content":"Your task was interrupted — the system is busy. Reply \"Continue\" to resume from where it stopped."}]}`), nil
		case "/api/v1/threads/thread-1/files/download":
			downloaded = true
			return statusHTTPResponse(http.StatusNotFound, `{"detail":"not found"}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.ExecuteQuality(context.Background(), QualityExecutionInput{
		TaskID: "review-work-1", MessageID: "initial-message-id-001", TraceID: "trace",
		GateUserID: "11111111-1111-4111-8111-111111111111",
	})
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_LIMEN_INTERRUPTED" || typed.RunCount != 1 {
		t.Fatalf("busy interruption must return an explicit provider interruption, err=%#v", err)
	}
	if downloaded {
		t.Fatal("busy interruption must not download a result file")
	}
}

func TestQualityLimenPersistsThreadBeforeRunWait(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	threadPersisted := false
	input, validResult := validQualityResultFixture()
	payload, err := json.Marshal(validResult)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			if !threadPersisted {
				t.Fatal("thread must be persisted before runs/wait starts")
			}
			return jsonHTTPResponse(`{"artifacts":[],"messages":[]}`), nil
		case "/api/v1/threads/thread-1/files/download":
			return jsonHTTPResponse(string(payload)), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})
	input.TaskID = "work-1"
	input.MessageID = "message-1"
	input.TraceID = "trace"
	input.GateUserID = "11111111-1111-4111-8111-111111111111"

	_, err = client.ExecuteQualityWithThreadObserver(context.Background(), input, func(threadID string) error {
		threadPersisted = threadID == "thread-1"
		return nil
	})
	if err != nil {
		t.Fatalf("ExecuteQualityWithThreadObserver() error = %v", err)
	}
}

func TestParseQualityResultRejectsMissingRequiredJSONField(t *testing.T) {
	input, result := validQualityResultFixture()
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(payload, &object); err != nil {
		t.Fatal(err)
	}
	delete(object["meta"].(map[string]any), "owner")
	payload, _ = json.Marshal(object)
	if _, err := parseQualityResult(string(payload), input); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Fatalf("expected required field error, got %v", err)
	}
}

func TestParseQualityResultRejectsJSONMarkdownFence(t *testing.T) {
	input, result := validQualityResultFixture()
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	content := "```json\n" + string(payload) + "\n```"
	if _, err := parseQualityResult(content, input); err == nil || !strings.Contains(err.Error(), "exactly one JSON object") {
		t.Fatalf("expected fenced JSON rejection, got %v", err)
	}
}

func TestParseQualityResultRejectsExplanationAroundJSON(t *testing.T) {
	input, result := validQualityResultFixture()
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	content := "结果如下：\n```json\n" + string(payload) + "\n```"
	if _, err := parseQualityResult(content, input); err == nil || !strings.Contains(err.Error(), "exactly one JSON object") {
		t.Fatalf("expected surrounding explanation rejection, got %v", err)
	}
}

func TestParseQualityResultReportsMalformedQualityRootSyntaxError(t *testing.T) {
	input, _ := validQualityResultFixture()
	content := `{"schemaVersion":"1.2","meta":{"taskId":"quality-work-1"}],"findings":[]}`
	_, err := parseQualityResult(content, input)
	if err == nil || !strings.Contains(err.Error(), "invalid character ']'") {
		t.Fatalf("expected the malformed root syntax error, got %v", err)
	}
	if strings.Contains(err.Error(), "missing required field schemaVersion") {
		t.Fatalf("parser must not fall through to a nested JSON object: %v", err)
	}
}

func TestParseQualityResultAcceptsDisplayOnlyMarkdownHeadingMismatch(t *testing.T) {
	input, result := validQualityResultFixture()
	input.Document.Text = "# 范围\n\n### ~~5.5 数据与接口要点建议（评审时决策）~~"
	result.Findings[0].Locations = []QualityLocation{{
		Kind: "section", HeadingPath: []string{"5.5 数据与接口要点建议（评审时决策）"}, Confidence: "high",
	}}
	result.Findings[0].WritePlan.Mode = QualityWriteManual
	result.Findings[0].WritePlan.RiskLevel = "high"
	result.Findings[0].WritePlan.Changes = []QualityPatchChange{}
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseQualityResult(string(payload), input)
	if err != nil {
		t.Fatalf("display-only heading mismatch must not fail the review: %v", err)
	}
	if parsed.Findings[0].WritePlan.Mode != QualityWriteManual {
		t.Fatalf("manual finding mode changed unexpectedly: %s", parsed.Findings[0].WritePlan.Mode)
	}
}

func TestParseQualityResultDowngradesUnsafeStructuredPatch(t *testing.T) {
	input, result := validQualityResultFixture()
	missing := "当前 PRD 中不存在的写入目标"
	result.Findings[0].Locations[0].Quote = &missing
	result.Findings[0].WritePlan.Changes[0].ExpectedTargetText = missing
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseQualityResult(string(payload), input)
	if err != nil {
		t.Fatalf("unsafe patch must be downgraded instead of failing the review: %v", err)
	}
	plan := parsed.Findings[0].WritePlan
	if plan.Mode != QualityWriteManual || len(plan.Changes) != 0 {
		t.Fatalf("unsafe patch was not downgraded: %+v", plan)
	}
}

func TestParseQualityResultRecomputesScoreFromNormalizedFindings(t *testing.T) {
	input, result := validQualityResultFixture()
	result.Score.Percentage = 91
	result.Score.Total = 4
	result.Score.PassThreshold = 80
	result.Score.Conclusion = "incomplete"
	result.Score.Reviewable = false
	result.Score.Counts = QualityFindingCounts{}
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseQualityResult(string(payload), input)
	if err != nil {
		t.Fatalf("derived score mismatch must not fail the review: %v", err)
	}
	if parsed.Score.Percentage != 80 || parsed.Score.Total != 8 || parsed.Score.PassThreshold != QualityPassScore || parsed.Score.Conclusion != "needs_improvement" || parsed.Score.Reviewable {
		t.Fatalf("score was not recomputed from pending findings: %+v", parsed.Score)
	}
	if parsed.Score.Perspectives.PD != 8 || parsed.Score.Perspectives.RD != 10 || parsed.Score.Perspectives.QC != 10 || parsed.Score.Counts.Pending != 1 || parsed.Score.Counts.Total != 1 {
		t.Fatalf("score counts were not normalized from findings: %+v", parsed.Score.Counts)
	}
}

func TestQualityScoreFromFindingsCountsOnlyPendingDeductions(t *testing.T) {
	score := qualityScoreFromFindings([]QualityFinding{
		{Status: QualityFindingPending, Severity: "improvement", Deduction: .5, Role: "PD"},
		{Status: QualityFindingConfirmed, Severity: "improvement", Deduction: .5, Role: "PD"},
		{Status: QualityFindingNotApplicable, Severity: "block_development", Deduction: 2, Role: "QC"},
	})
	if score.Total != 9.5 || score.Percentage != 95 || score.Perspectives.PD != 9.5 || score.Perspectives.QC != 10 || !score.Reviewable || score.Conclusion != "pass" {
		t.Fatalf("unexpected platform-derived score: %+v", score)
	}
	if score.Counts.Pending != 1 || score.Counts.Confirmed != 1 || score.Counts.NotApplicable != 1 || score.Counts.Total != 3 {
		t.Fatalf("unexpected platform-derived counts: %+v", score.Counts)
	}
}

func TestParseQualityResultPreservesPlatformOwnedFindingStatus(t *testing.T) {
	input, result := validQualityResultFixture()
	previous := result
	previous.Findings = append([]QualityFinding(nil), result.Findings...)
	input.Previous = &previous
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings[0].Status = QualityFindingConfirmed
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseQualityResult(string(payload), input)
	if err != nil {
		t.Fatalf("AI status drift must be normalized instead of failing the review: %v", err)
	}
	if parsed.Findings[0].Status != QualityFindingPending {
		t.Fatalf("AI changed a platform-owned status without a resolution: %s", parsed.Findings[0].Status)
	}

	reason := "本问题不适用于当前需求"
	input.Resolutions = []QualityResolution{{FindingID: "Q-01", Action: QualityResolutionNotApplicable, Reason: reason}}
	result.Findings[0].Status = QualityFindingPending
	payload, _ = json.Marshal(result)
	parsed, err = parseQualityResult(string(payload), input)
	if err != nil {
		t.Fatalf("not-applicable resolution must be merged by the platform: %v", err)
	}
	finding := parsed.Findings[0]
	if finding.Status != QualityFindingNotApplicable || finding.StatusNote == nil || *finding.StatusNote != reason || finding.WritePlan.Mode != QualityWriteNone {
		t.Fatalf("platform not-applicable resolution was not preserved: %+v", finding)
	}
	if parsed.Score == nil || parsed.Score.Percentage != 100 || parsed.Score.Total != 10 || !parsed.Score.Reviewable {
		t.Fatalf("score was not recomputed after platform status normalization: %+v", parsed.Score)
	}
}

func TestQualityRepairPromptIncludesValidationFailure(t *testing.T) {
	input, _ := validQualityResultFixture()
	prompt := qualityRepairPrompt(input, "invalid response", fmt.Errorf("score perspectives do not match pending finding deductions"), qualityOutputPath("repair-message", input.TaskID))
	for _, expected := range []string{
		"score perspectives do not match pending finding deductions",
		"root 只能包含: schemaVersion, reviewState, meta, source, classification, score, findings, messages",
		"禁止输出旧字段 scores",
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("repair prompt does not include %q: %s", expected, prompt)
		}
	}
}

func TestQualityReviewPromptInstructsWikiNodeResolution(t *testing.T) {
	input, _ := validQualityResultFixture()
	objType := QualityLarkObjWiki
	sourceURL := "https://example.feishu.cn/wiki/wikiToken"
	input.Source.SourceType = QualitySourceLark
	input.Source.SourceID = "wikiToken"
	input.Source.ObjType = &objType
	input.Source.SourceURL = &sourceURL
	input.Document.Text = ""
	prompt := qualityReviewPrompt(input, qualityOutputPath(input.MessageID, input.TaskID))
	for _, expected := range []string{
		"wiki_v2_space_getNode",
		"objType=wiki",
		"保持 objType=wiki",
		sourceURL,
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("wiki prompt missing %q: %s", expected, prompt)
		}
	}
}

func TestQualityReviewPromptInstructsLarkMCPFetch(t *testing.T) {
	input, _ := validQualityResultFixture()
	objType := QualityLarkObjDocx
	sourceURL := "https://example.feishu.cn/docx/docToken1"
	input.Source.SourceType = QualitySourceLark
	input.Source.SourceID = "docToken1"
	input.Source.ObjType = &objType
	input.Source.SourceURL = &sourceURL
	input.Document.Text = ""
	prompt := qualityReviewPrompt(input, qualityOutputPath(input.MessageID, input.TaskID))
	for _, expected := range []string{
		"PRD 正文未内嵌在本消息中",
		"只读 Lark MCP",
		sourceURL,
		"docToken1",
		QualityLarkObjDocx,
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("lark prompt missing %q: %s", expected, prompt)
		}
	}
	if strings.Contains(prompt, "PRD 正文开始：") {
		t.Fatal("lark prompt must not embed a markdown body section")
	}
}

func TestQualityReviewPromptRequiresLocationsFromCurrentSnapshot(t *testing.T) {
	input, _ := validQualityResultFixture()
	prompt := qualityReviewPrompt(input, qualityOutputPath(input.MessageID, input.TaskID))
	for _, expected := range []string{
		"所有 finding（包括历史问题）",
		"重新基于本轮当前 PRD 正文定位",
		"quote 必须逐字复制当前 PRD 中存在的连续原文",
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("quality prompt does not include current-snapshot location rule %q", expected)
		}
	}
}

func TestQualityReviewPromptUsesCompactPreviousRoundSummary(t *testing.T) {
	input, previous := validQualityResultFixture()
	input.RoundNo = 2
	input.Previous = &previous
	input.Resolutions = []QualityResolution{{
		ResolutionID: "resolution-secret", FindingID: "Q-01", Action: QualityResolutionApplied,
		ActorID: "actor-secret", Changes: previous.Findings[0].WritePlan.Changes,
		Artifact: &QualityArtifactRef{ArtifactID: "artifact-secret"},
	}}
	prompt := qualityReviewPrompt(input, qualityOutputPath(input.MessageID, input.TaskID))
	for _, expected := range []string{
		"上一轮紧凑状态", `"maxFindingNo":1`, `"id":"Q-01"`, `"title":"目标不可测"`,
		`"rationale":"目标缺少基线和周期"`, `"previousWriteMode":"structured_patch"`, `"resolution":{"action":"applied"}`,
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("compact previous-round prompt does not include %q: %s", expected, prompt)
		}
	}
	for _, unexpected := range []string{"WP-Q-01-R1", "resolution-secret", "actor-secret", "artifact-secret", previous.Findings[0].Suggestion, `"percentage":80`, `"expectedTargetText"`} {
		if strings.Contains(prompt, unexpected) {
			t.Fatalf("compact previous-round prompt leaked %q", unexpected)
		}
	}
}

func TestQualityReviewPromptIncludesConfirmedInformationClassification(t *testing.T) {
	input, _ := validQualityResultFixture()
	input.RequirementType = "AI/网关/成本中心/内部工具"
	input.Complexity = "L2"
	input.ClientTypes = []string{"web", "BE"}
	prompt := qualityReviewPrompt(input, qualityOutputPath(input.MessageID, input.TaskID))
	for _, expected := range []string{
		`平台信息审查确认的需求类型="AI/网关/成本中心/内部工具"`,
		`平台信息审查确认的复杂度="L2"`,
		`平台信息审查确认的涉及端=["web","BE"]`,
		`BE 表示“服务端”`,
		`PRD 写入内容必须使用“服务端”`,
		`一个 finding 只表示一个可独立解决、独立关闭的质量缺口`,
		`页面/模块范围、Web/APP/H5/服务端（机器值 BE）等涉及端范围、站点/业务线范围是不同维度`,
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("quality prompt does not include confirmed information-review value %q", expected)
		}
	}
}

func TestQualityReviewPromptOmitsMissingInformationClassification(t *testing.T) {
	input, _ := validQualityResultFixture()
	input.RequirementType = ""
	input.Complexity = ""
	input.ClientTypes = nil
	prompt := qualityReviewPrompt(input, qualityOutputPath(input.MessageID, input.TaskID))
	for _, omitted := range []string{
		`平台信息审查确认的需求类型=`,
		`平台信息审查确认的复杂度=`,
		`平台信息审查确认的涉及端=`,
	} {
		if strings.Contains(prompt, omitted) {
			t.Fatalf("quality prompt should omit missing information-review value %q", omitted)
		}
	}
}

func TestQualityRepairPromptUsesInvalidResponseWithoutRepeatingReviewContext(t *testing.T) {
	input, _ := validQualityResultFixture()
	input.Document.Text = "# 当前版本 PRD\n\n本轮唯一正文标记。"
	invalidResponse := `{"suggestion":"涉及端=["web"]"}`
	prompt := qualityRepairPrompt(input, invalidResponse, fmt.Errorf("finding Q-05 has invalid source location"), qualityOutputPath("repair-message", input.TaskID))
	for _, expected := range []string{
		"finding Q-05 has invalid source location",
		"只修复 JSON 格式和校验错误",
		`字符串值内部出现的双引号必须转义为 \"`,
		`涉及端=[\"web\"]`,
		"JSON string literal",
	} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("repair prompt does not include compact repair context %q", expected)
		}
	}
	for _, unexpected := range []string{input.Document.Text, "PRD 正文开始", "上一轮原始结果", "本周期平台处理记录"} {
		if strings.Contains(prompt, unexpected) {
			t.Fatalf("repair prompt unexpectedly repeats full review context %q", unexpected)
		}
	}
}

func TestExecuteQualityDownloadsArtifactAndRepairsInvalidJSONOnce(t *testing.T) {
	input, result := validQualityResultFixture()
	input.MessageID = "QualityMsgABC_123"
	input.TaskID = "4A2006BE-7E9C-4C61-A536-8D322E90F8B0"
	result.Meta.TaskID = input.TaskID
	input.GateUserID = "11111111-1111-4111-8111-111111111111"
	initialOutputPath := "/mnt/user-data/outputs/prd-quality-review-qualitymsgabc_123-4a2006be-7e9c-4c61-a536-8d322e90f8b0.json"
	validPayload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}

	downloadedFinal := false
	cleanupCalls := 0
	sandbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanupCalls++
		if !downloadedFinal {
			t.Error("cleanup before repair artifact was downloaded")
		}
		w.Write([]byte(`{"code":0,"data":{"status":"deleted"}}`))
	}))
	defer sandbox.Close()
	client := NewLimenClient(LimenConfig{SandboxBaseURL: sandbox.URL, BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if got := request.Header.Get("x-gate-user-id"); got != input.GateUserID {
			t.Fatalf("x-gate-user-id = %q", got)
		}
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"quality-thread-new"}`), nil
		}
		if request.URL.Path == "/api/v1/threads/quality-thread-new/files/download" {
			if request.URL.Query().Get("path") == initialOutputPath {
				return jsonHTTPResponse(`{"schemaVersion":"1.2"`), nil
			}
			downloadedFinal = true
			return jsonHTTPResponse(string(validPayload)), nil
		}
		if request.URL.Path != "/api/v1/threads/quality-thread-new/runs/wait" {
			t.Fatalf("unexpected path: %s", request.URL.Path)
		}
		runCount++
		var body struct {
			Input struct {
				Messages []struct {
					ID      string `json:"id"`
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"messages"`
			} `json:"input"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatalf("decode run body: %v", err)
		}
		messageID := body.Input.Messages[0].ID
		outputPath := qualityOutputPath(messageID, input.TaskID)
		if !strings.Contains(body.Input.Messages[0].Content[0].Text, outputPath) {
			t.Fatalf("prompt does not contain output path %q", outputPath)
		}
		return jsonHTTPResponse(`{"artifacts":["` + outputPath + `"],"messages":[]}`), nil
	})

	execution, err := client.ExecuteQuality(context.Background(), input)
	if err != nil {
		t.Fatalf("ExecuteQuality() error = %v", err)
	}
	if cleanupCalls != 1 {
		t.Fatalf("cleanup calls = %d, want one after all repair rounds", cleanupCalls)
	}
	if execution.ThreadID != "quality-thread-new" || runCount != 2 || execution.Result.Score == nil || execution.Result.Score.Percentage != 80 {
		t.Fatalf("unexpected repaired execution: runs=%d execution=%+v", runCount, execution)
	}
}

func TestExecuteQualityReturnsExplicitParseFailureAfterSingleRepair(t *testing.T) {
	input, _ := validQualityResultFixture()
	input.MessageID = "initial-message-id-001"
	input.GateUserID = "11111111-1111-4111-8111-111111111111"
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"quality-thread"}`), nil
		case "/api/v1/threads/quality-thread/files/download":
			return jsonHTTPResponse("still not JSON"), nil
		case "/api/v1/threads/quality-thread/runs/wait":
			runCount++
			var body struct {
				Input struct {
					Messages []struct {
						ID string `json:"id"`
					} `json:"messages"`
				} `json:"input"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			return jsonHTTPResponse(`{"artifacts":["` + qualityOutputPath(body.Input.Messages[0].ID, input.TaskID) + `"],"messages":[]}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.ExecuteQuality(context.Background(), input)
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_PARSE_FAILED" || typed.RunCount != 2 || typed.FormatRepairCount != 1 {
		t.Fatalf("unexpected error after one repair: %#v", err)
	}
	if runCount != 2 {
		t.Fatalf("quality review must repair exactly once, runs=%d", runCount)
	}
}

func TestValidateQualityResultReportsScoreAndFindingErrorsTogether(t *testing.T) {
	input, result := validQualityResultFixture()
	result.Score.Perspectives.PD = 7.5
	missing := "PRD 中不存在的原文"
	result.Findings[0].Locations[0].Quote = &missing

	err := validateQualityResult(&result, input)
	if err == nil || !strings.Contains(err.Error(), "score perspectives") || !strings.Contains(err.Error(), "source location") {
		t.Fatalf("expected score and source-location failures together, got %v", err)
	}
}

func TestValidateQualityResultRequiresReasonWhenAppliedFindingReopens(t *testing.T) {
	input, result := validQualityResultFixture()
	input.Previous = &result
	input.Resolutions = []QualityResolution{{FindingID: "Q-01", Action: QualityResolutionApplied}}
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "statusNote") {
		t.Fatalf("expected reopened statusNote error, got %v", err)
	}
	reason := "上次改写只补了目标值，仍缺少评估周期"
	result.Findings[0].StatusNote = &reason
	if err := validateQualityResult(&result, input); err != nil {
		t.Fatalf("validate reopened finding: %v", err)
	}
}

func TestValidateQualityResultRequiresReasonWhenPreviouslyConfirmedFindingReopens(t *testing.T) {
	input, result := validQualityResultFixture()
	previous := result
	previous.Findings = append([]QualityFinding(nil), result.Findings...)
	note := "上一轮已写入"
	previous.Findings[0].Status = QualityFindingConfirmed
	previous.Findings[0].StatusNote = &note
	input.Previous = &previous
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "statusNote") {
		t.Fatalf("expected reopened confirmed finding statusNote error, got %v", err)
	}
}

func TestValidateQualityResultRejectsReusedHistoricalNumberForNewFinding(t *testing.T) {
	input, result := validQualityResultFixture()
	_, previous := validQualityResultFixture()
	previous.Findings[0].ID = "Q-02"
	previous.Findings[0].WritePlan.PlanID = "WP-Q-02-R1"
	input.Previous = &previous
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "appended") {
		t.Fatalf("expected historical id reuse error, got %v", err)
	}
}

func TestValidateQualityResultRequiresPlatformNotApplicableToRemain(t *testing.T) {
	input, result := validQualityResultFixture()
	input.Previous = &result
	input.Resolutions = []QualityResolution{{FindingID: "Q-01", Action: QualityResolutionNotApplicable, Reason: "不适用于本次范围"}}
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "not_applicable") {
		t.Fatalf("expected forced not-applicable error, got %v", err)
	}
	reason := "不适用于本次范围"
	result.Findings[0].Status = QualityFindingNotApplicable
	result.Findings[0].StatusNote = &reason
	result.Findings[0].WritePlan.Mode = QualityWriteNone
	result.Findings[0].WritePlan.RiskLevel = "low"
	result.Findings[0].WritePlan.Changes = []QualityPatchChange{}
	result.Score.Total = 10
	result.Score.Percentage = 100
	result.Score.Perspectives.PD = 10
	result.Score.Conclusion = "pass"
	result.Score.Reviewable = true
	result.Score.Counts = QualityFindingCounts{NotApplicable: 1, Total: 1}
	result.Score.FailureReasons = []string{}
	if err := validateQualityResult(&result, input); err != nil {
		t.Fatalf("validate preserved not-applicable: %v", err)
	}
}

func TestValidateQualityResultRejectsScoreThatDoesNotMatchFindings(t *testing.T) {
	input, result := validQualityResultFixture()
	result.Score.Total = 9.5
	result.Score.Percentage = 95
	result.Score.Conclusion = "pass"
	result.Score.Reviewable = true
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "deductions") {
		t.Fatalf("expected derived score error, got %v", err)
	}
}

func TestValidateQualityResultRejectsInitialResolvedFinding(t *testing.T) {
	input, result := validQualityResultFixture()
	note := "AI 不得代替用户确认"
	result.Findings[0].Status = QualityFindingConfirmed
	result.Findings[0].StatusNote = &note
	result.Findings[0].WritePlan.Mode = QualityWriteNone
	result.Findings[0].WritePlan.Changes = []QualityPatchChange{}
	result.Score.Total = 10
	result.Score.Percentage = 100
	result.Score.Perspectives.PD = 10
	result.Score.Conclusion = "pass"
	result.Score.Reviewable = true
	result.Score.Counts = QualityFindingCounts{Confirmed: 1, Total: 1}
	result.Score.FailureReasons = []string{}
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "must be pending") {
		t.Fatalf("expected initial pending error, got %v", err)
	}
}

func TestValidateQualityResultRejectsResolvedFindingFirstIntroducedInLaterRound(t *testing.T) {
	input, result := validQualityResultFixture()
	previous := result
	previous.Findings = []QualityFinding{}
	previous.Score = &QualityScore{
		Total: 10, Percentage: 100, PassThreshold: QualityPassScore,
		Perspectives: QualityPerspectives{PD: 10, RD: 10, QC: 10}, Conclusion: "pass", Reviewable: true,
		Counts: QualityFindingCounts{}, FailureReasons: []string{},
	}
	input.Previous = &previous
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	note := "不得由 AI 直接确认新问题"
	result.Findings[0].Status = QualityFindingConfirmed
	result.Findings[0].StatusNote = &note
	result.Findings[0].WritePlan.Mode = QualityWriteNone
	result.Findings[0].WritePlan.Changes = []QualityPatchChange{}
	result.Score.Total = 10
	result.Score.Percentage = 100
	result.Score.Perspectives.PD = 10
	result.Score.Conclusion = "pass"
	result.Score.Reviewable = true
	result.Score.Counts = QualityFindingCounts{Confirmed: 1, Total: 1}
	result.Score.FailureReasons = []string{}
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "must be pending") {
		t.Fatalf("expected newly introduced finding pending error, got %v", err)
	}
}

func TestValidateQualityResultRequiresHistoricalFindingToRemain(t *testing.T) {
	input, result := validQualityResultFixture()
	previous := result
	input.Previous = &previous
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	result.Findings = []QualityFinding{}
	result.Score = &QualityScore{
		Total: 10, Percentage: 100, PassThreshold: QualityPassScore,
		Perspectives: QualityPerspectives{PD: 10, RD: 10, QC: 10}, Conclusion: "pass", Reviewable: true,
		Counts: QualityFindingCounts{}, FailureReasons: []string{},
	}
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "must remain") {
		t.Fatalf("expected historical finding error, got %v", err)
	}
}

func TestValidateQualityResultRejectsChangedNotApplicableReason(t *testing.T) {
	input, result := validQualityResultFixture()
	previous := result
	input.Previous = &previous
	input.Resolutions = []QualityResolution{{FindingID: "Q-01", Action: QualityResolutionNotApplicable, Reason: "本周期不涉及交易"}}
	input.RoundNo = 2
	result.Meta.RoundNo = 2
	note := "AI 改写后的其他原因"
	result.Findings[0].Status = QualityFindingNotApplicable
	result.Findings[0].StatusNote = &note
	result.Findings[0].WritePlan.PlanID = "WP-Q-01-R2"
	result.Findings[0].WritePlan.Mode = QualityWriteNone
	result.Findings[0].WritePlan.Changes = []QualityPatchChange{}
	result.Score.Total = 10
	result.Score.Percentage = 100
	result.Score.Perspectives.PD = 10
	result.Score.Conclusion = "pass"
	result.Score.Reviewable = true
	result.Score.Counts = QualityFindingCounts{NotApplicable: 1, Total: 1}
	result.Score.FailureReasons = []string{}
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "preserve") {
		t.Fatalf("expected not-applicable reason error, got %v", err)
	}
}

func TestValidateQualityResultChecksLocationAgainstSnapshot(t *testing.T) {
	input, result := validQualityResultFixture()
	missing := "PRD 中不存在的原文"
	result.Findings[0].Locations[0].Quote = &missing
	result.Findings[0].WritePlan.Changes[0].ExpectedTargetText = missing
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "source location") {
		t.Fatalf("expected source location error, got %v", err)
	}
}

func TestQualityDocumentContainsHeadingNormalizesMarkdownDecoration(t *testing.T) {
	document := "### ~~5.5 数据与接口要点建议（评审时决策）~~\n## **背景与价值**"
	for _, heading := range []string{"5.5 数据与接口要点建议（评审时决策）", "背景与价值"} {
		if !qualityDocumentContainsHeading(document, heading) {
			t.Fatalf("visible markdown heading %q was not found", heading)
		}
	}
}

func TestValidateQualityResultRejectsUnknownRequirementType(t *testing.T) {
	input, result := validQualityResultFixture()
	result.Classification.RequirementTypes = []string{"NOT_A_PLATFORM_ENUM"}
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "requirement type") {
		t.Fatalf("expected requirement type error, got %v", err)
	}
}

func TestValidateQualityResultRequiresPatchTargetToMatchSelectedLocation(t *testing.T) {
	input, result := validQualityResultFixture()
	result.Findings[0].Locations[0] = QualityLocation{
		Kind: "insert_after", HeadingPath: []string{"目标"}, Confidence: "high",
	}
	result.Findings[0].WritePlan.Changes[0].Action = QualityPatchInsertAfter
	result.Findings[0].WritePlan.Changes[0].ExpectedTargetText = "提升体验"
	if err := validateQualityResult(&result, input); err == nil || !strings.Contains(err.Error(), "selected location") {
		t.Fatalf("expected patch location guard error, got %v", err)
	}
}

func TestValidateQualityStructuredPatchSequenceAllowsSharedSectionAnchor(t *testing.T) {
	input, result := validQualityResultFixture()
	input.Document.Text = "# PRD\n\n## 产品目标\n\n原有内容"
	result.Source.SourceType = "markdown"
	result.Findings = []QualityFinding{
		qualityHeadingInsertFinding([]string{"PRD", "产品目标"}, "### 指标 A\n\nA 的说明"),
		qualityHeadingInsertFinding([]string{"PRD", "产品目标"}, "## 产品目标\n\n### 指标 B\n\nB 的说明"),
	}
	for index := range result.Findings {
		result.Findings[index].ID = fmt.Sprintf("Q-%02d", index+1)
		result.Findings[index].Status = QualityFindingPending
	}
	if err := validateQualityStructuredPatchSequence(&result, input); err != nil {
		t.Fatalf("shared section patches should be sequentially writable: %v", err)
	}
}

func TestValidateQualityStructuredPatchSequenceRejectsInvalidatedLaterAnchor(t *testing.T) {
	input, result := validQualityResultFixture()
	second := result.Findings[0]
	second.ID = "Q-02"
	result.Findings = append(result.Findings, second)
	if err := validateQualityStructuredPatchSequence(&result, input); err == nil || !strings.Contains(err.Error(), "conflicts with another structured patch") {
		t.Fatalf("expected sequential structured patch conflict, got %v", err)
	}
}

func validQualityResultFixture() (QualityExecutionInput, QualityAIResult) {
	sourceVersion := "work-1:version-1"
	snapshotID := "storage-1"
	contentHash := "sha256:fixture"
	owner := "user-1"
	quote := "提升体验"
	newContent := "试点 4 周内需求返工率较基线下降 20%"
	source := QualityReviewSourceMeta{
		SourceID: "artifact-1", Title: "prd.md", SourceType: "markdown",
		SourceVersion: &sourceVersion, SnapshotID: &snapshotID, ContentHash: &contentHash,
	}
	input := QualityExecutionInput{
		TaskID: "quality-work-1", RoundNo: 1, Owner: owner, Source: source,
		Document: QualityDocumentSnapshot{Text: "# 目标\n提升体验", Hash: contentHash},
	}
	result := QualityAIResult{
		SchemaVersion: QualitySchemaVersion, ReviewState: "completed",
		Meta: QualityReviewMeta{
			TaskID: input.TaskID, RoundNo: input.RoundNo, ReviewedAt: time.Now().UTC().Format(time.RFC3339),
			SkillVersion: QualitySkillVersion, StandardVersion: QualityStandardVersion, Environment: "platform", Owner: &owner,
		},
		Source:         source,
		Classification: QualityClassification{DocumentShape: "prd", Complexity: qualityString("L2"), RequirementTypes: []string{"OTHER"}, ScopeSummary: qualityString("目标优化")},
		Score: &QualityScore{
			Total: 8, Percentage: 80, PassThreshold: QualityPassScore,
			Perspectives: QualityPerspectives{PD: 8, RD: 10, QC: 10}, Conclusion: "needs_improvement", Reviewable: false,
			Counts: QualityFindingCounts{Pending: 1, Total: 1}, FailureReasons: []string{"目标不可测"},
		},
		Findings: []QualityFinding{{
			ID: "Q-01", Title: "目标不可测", Severity: "block_development", Deduction: 2, Role: "PD",
			Standards: []QualityStandardReference{{Section: "§8.1", Label: "DoD"}}, Tags: []string{"目标"}, Status: QualityFindingPending,
			LocationLabel: "目标", Locations: []QualityLocation{{Kind: "exact", HeadingPath: []string{"目标"}, Quote: &quote, Confidence: "high"}},
			Excerpt: quote, Suggestion: newContent, Rationale: "目标缺少基线和周期",
			WritePlan: QualityWritePlan{
				PlanID: "WP-Q-01-R1", Mode: QualityWriteStructured, RiskLevel: "low", Reason: "可精确替换",
				SourceGuard: QualitySourceGuard{SourceVersion: &sourceVersion, SnapshotID: &snapshotID, ContentHash: &contentHash},
				Changes:     []QualityPatchChange{{ChangeID: "C-01", Action: QualityPatchReplace, LocationIndex: 0, ExpectedTargetText: quote, NewContent: &newContent, ContentFormat: "markdown", ChangeSummary: "目标改为可测"}},
			},
		}},
		Messages: []string{},
	}
	return input, result
}

func qualityString(value string) *string { return &value }
