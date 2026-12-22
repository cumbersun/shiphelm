package review

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func jsonHTTPResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func statusHTTPResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

type readErrorBody struct {
	reader *strings.Reader
	err    error
}

func (b *readErrorBody) Read(target []byte) (int, error) {
	if b.reader.Len() > 0 {
		return b.reader.Read(target)
	}
	return 0, b.err
}

func (b *readErrorBody) Close() error { return nil }

func statusHTTPResponseWithReadError(status int, partialBody string, err error) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       &readErrorBody{reader: strings.NewReader(partialBody), err: err},
	}
}

type contextDeadlineBody struct {
	ctx context.Context
}

func (b *contextDeadlineBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b *contextDeadlineBody) Close() error { return nil }

func validSuggestionJSON() string {
	return `{"title":"审查后的标题","description":"审查后的完整描述","priority":"P2","complexity":"L2","requirementType":"AI/网关/成本中心/内部工具","clientTypes":["web"],"reasons":{"title":"标题更清楚","description":"描述更完整","priority":"没有硬截止","complexity":"单域流程","requirementType":"内部 AI 工具","clientTypes":"管理工作流"},"signals":[]}`
}

func TestBuildReviewPromptPreservesRichTextDescriptionStructure(t *testing.T) {
	prompt, err := buildReviewPrompt(ReviewSourceSnapshot{
		EditableFields: ReviewSnapshotEditableFields{
			Description: `<p>原描述</p><p><img src="https://example.test/image.png"></p>`,
		},
	}, "/mnt/user-data/outputs/requirement-info-review-message.json")
	if err != nil {
		t.Fatalf("buildReviewPrompt() error = %v", err)
	}
	for _, expected := range []string{"保留原有图片、链接、表格", "不得新增输入中不存在的图片", `\"https://example.test/image.png\"`} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt does not contain %q: %s", expected, prompt)
		}
	}
}

func TestBuildReviewPromptRequiresBEMachineValueForServerSide(t *testing.T) {
	outputPath := "/mnt/user-data/outputs/requirement-info-review-message.json"
	prompt, err := buildReviewPrompt(ReviewSourceSnapshot{}, outputPath)
	if err != nil {
		t.Fatalf("buildReviewPrompt() error = %v", err)
	}
	for _, expected := range []string{"web、APP、H5、BE", "BE 表示服务端", "不得返回中文“服务端”", `"clientTypes": ["web|APP|H5|BE，至少一个"]`} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt does not contain %q: %s", expected, prompt)
		}
	}
	for _, expected := range []string{outputPath, "write_file", "present_files", "最终聊天回复不承载审查结果"} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("prompt does not contain artifact instruction %q: %s", expected, prompt)
		}
	}
}

func TestParseSuggestionRejectsTextAroundArtifactJSON(t *testing.T) {
	content := "结果如下：\n" + validSuggestionJSON()
	if _, err := parseSuggestion(content); err == nil || !strings.Contains(err.Error(), "exactly one JSON object") {
		t.Fatalf("parseSuggestion() must reject surrounding text, got %v", err)
	}
}

func TestLimenResponseLogBodyKeepsOnlyLastMessage(t *testing.T) {
	body := []byte(`{"messages":[{"type":"human","content":"输入"},{"type":"ai","content":"最终结果","response_metadata":{"finish_reason":"stop"}}]}`)
	label, got := limenResponseLogBody("首次需求信息审查", body)
	if label != "最后一条 Message" || strings.Contains(string(got), "输入") || !strings.Contains(string(got), "最终结果") {
		t.Fatalf("unexpected response log body: label=%q body=%s", label, got)
	}
}

func TestLimenConfigDoesNotRequireStaticGateUserID(t *testing.T) {
	if err := (LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"}).Validate(); err != nil {
		t.Fatalf("Validate() must not require GateUserID: %v", err)
	}
}

func TestDownloadThreadFileLogsCompleteRequestBeforeSending(t *testing.T) {
	previousWriter := logx.Reset()
	var logs bytes.Buffer
	logx.SetWriter(logx.NewWriter(&logs))
	t.Cleanup(func() {
		logx.Reset()
		if previousWriter != nil {
			logx.SetWriter(previousWriter)
		}
	})

	client := NewLimenClient(LimenConfig{
		BaseURL:          "https://limen.test/api/v1",
		AssistantID:      "assistant",
		ModelName:        "model",
		DebugLogPayloads: false,
	})
	const outputPath = "/mnt/user-data/outputs/requirement-review.json"
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		var entry struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &entry); err != nil {
			t.Fatalf("decode request log: %v; log=%s", err, logs.String())
		}
		logged := entry.Content
		for _, expected := range []string{
			"[review-limen]",
			"【用户 ID】user-1",
			"【请求方法】GET",
			"【请求地址】https://limen.test/api/v1/threads/thread-1/files/download?path=%2Fmnt%2Fuser-data%2Foutputs%2Frequirement-review.json",
			`【查询参数】{"path":["/mnt/user-data/outputs/requirement-review.json"]}`,
			`"X-Gate-User-Id":"user-1"`,
			`"X-Gate-User-Plan":"pro"`,
		} {
			if !strings.Contains(logged, expected) {
				t.Fatalf("download request log missing %q: %s", expected, logged)
			}
		}
		return jsonHTTPResponse(`{"ok":true}`), nil
	})

	if _, err := client.downloadThreadFile(context.Background(), "thread-1", "user-1", outputPath, "首次需求信息审查"); err != nil {
		t.Fatalf("downloadThreadFile() error = %v", err)
	}
}

func TestLimenDebugRequestHeadersRedactsCredentials(t *testing.T) {
	headers := http.Header{
		"Authorization":         []string{"Bearer secret"},
		"Cookie":                []string{"session=secret"},
		"X-Limen-Codrive-Token": []string{"codrive-secret"},
		"X-Gate-User-Id":        []string{"user-1"},
	}
	got := limenDebugRequestHeaders(headers)
	if got["Authorization"] != "[REDACTED]" || got["Cookie"] != "[REDACTED]" || got["X-Limen-Codrive-Token"] != "[REDACTED]" {
		t.Fatalf("sensitive headers were not redacted: %#v", got)
	}
	if got["X-Gate-User-Id"] != "user-1" {
		t.Fatalf("non-sensitive header missing: %#v", got)
	}
}

func TestDoPostJSONSetsLimenCodriveTokenFromConfig(t *testing.T) {
	var gotToken string
	client := NewLimenClient(LimenConfig{
		BaseURL:      "https://limen.test/api/v1",
		AssistantID:  "assistant",
		ModelName:    "model",
		CodriveToken: "config-token",
	})
	client.http = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		gotToken = request.Header.Get("X-Limen-Codrive-Token")
		return jsonHTTPResponse(`{"thread_id":"t1"}`), nil
	})}
	var target map[string]any
	if err := client.doPostJSON(context.Background(), "/threads", "create", "user-1", map[string]any{}, &target, false); err != nil {
		t.Fatalf("doPostJSON() error = %v", err)
	}
	if gotToken != "config-token" {
		t.Fatalf("X-Limen-Codrive-Token = %q, want config-token", gotToken)
	}
}

func TestDoPostJSONPrefersContextLimenCodriveToken(t *testing.T) {
	var gotToken string
	client := NewLimenClient(LimenConfig{
		BaseURL:      "https://limen.test/api/v1",
		AssistantID:  "assistant",
		ModelName:    "model",
		CodriveToken: "config-token",
	})
	client.http = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		gotToken = request.Header.Get("X-Limen-Codrive-Token")
		return jsonHTTPResponse(`{"ok":true}`), nil
	})}
	ctx := ContextWithLimenCodriveToken(context.Background(), "cookie-token")
	if err := client.doPostJSON(ctx, "/threads/t1/runs/wait", "run", "user-1", map[string]any{}, nil, false); err != nil {
		t.Fatalf("doPostJSON() error = %v", err)
	}
	if gotToken != "cookie-token" {
		t.Fatalf("X-Limen-Codrive-Token = %q, want cookie-token", gotToken)
	}
}

func TestDownloadThreadFileSetsLimenCodriveToken(t *testing.T) {
	var gotToken string
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "a", ModelName: "m", CodriveToken: "dl-token"})
	client.http = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		gotToken = request.Header.Get("X-Limen-Codrive-Token")
		return jsonHTTPResponse(`{"ok":true}`), nil
	})}
	if _, err := client.downloadThreadFile(context.Background(), "thread-1", "user-1", "/mnt/out.json", "stage"); err != nil {
		t.Fatalf("downloadThreadFile() error = %v", err)
	}
	if gotToken != "dl-token" {
		t.Fatalf("X-Limen-Codrive-Token = %q, want dl-token", gotToken)
	}
}

func TestLimenExecuteDownloadsExpectedArtifactWithTriggeringUser(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	userID := "11111111-1111-4111-8111-111111111111"
	messageID := "qckhwKbZQBj6Wg8_cO4hT"
	workItemID := "4A2006BE-7E9C-4C61-A536-8D322E90F8B0"
	outputPath := "/mnt/user-data/outputs/requirement-info-review-qckhwkbzqbj6wg8_co4ht-4a2006be-7e9c-4c61-a536-8d322e90f8b0.json"
	var paths []string
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		paths = append(paths, request.URL.Path)
		if got := request.Header.Get("x-gate-user-id"); got != userID {
			t.Fatalf("x-gate-user-id = %q", got)
		}
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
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
			if len(body.Input.Messages) != 1 || body.Input.Messages[0].ID != messageID || !strings.Contains(body.Input.Messages[0].Content[0].Text, outputPath) {
				t.Fatalf("unexpected message payload: %+v", body.Input.Messages)
			}
			return jsonHTTPResponse(`{"artifacts":["/mnt/user-data/outputs/old.json","` + outputPath + `"],"messages":[]}`), nil
		case "/api/v1/threads/thread-1/files/download":
			if request.Method != http.MethodGet || request.URL.Query().Get("path") != outputPath {
				t.Fatalf("unexpected download request: %s %s", request.Method, request.URL.String())
			}
			return jsonHTTPResponse(validSuggestionJSON()), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	result, err := client.Execute(context.Background(), ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{Title: "原题"}}, "trace", messageID, userID, workItemID)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.ThreadID != "thread-1" || result.RunCount != 1 || result.Suggestion.Values.Priority != "P2" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(paths) != 3 || paths[0] != "/api/v1/threads" || paths[1] != "/api/v1/threads/thread-1/runs/wait" || paths[2] != "/api/v1/threads/thread-1/files/download" {
		t.Fatalf("unexpected request sequence: %v", paths)
	}
}

func TestLimenExecutePersistsThreadBeforeRunWait(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	threadPersisted := false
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
			return jsonHTTPResponse(validSuggestionJSON()), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.ExecuteWithThreadObserver(
		context.Background(), ReviewSourceSnapshot{}, "trace", "message-1",
		"11111111-1111-4111-8111-111111111111", "work-1",
		func(threadID string) error {
			if threadID != "thread-1" {
				t.Fatalf("threadID = %q", threadID)
			}
			threadPersisted = true
			return nil
		},
	)
	if err != nil {
		t.Fatalf("ExecuteWithThreadObserver() error = %v", err)
	}
}

func TestLimenRecoverInformationDownloadsPreviousArtifact(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/api/v1/threads/previous-thread/files/download" {
			t.Fatalf("unexpected path: %s", request.URL.Path)
		}
		if request.URL.Query().Get("path") != requirementInfoOutputPath("previous-message", "work-1") {
			t.Fatalf("unexpected output path: %s", request.URL.Query().Get("path"))
		}
		if request.Header.Get("x-gate-user-id") != "previous-user" {
			t.Fatalf("x-gate-user-id = %q", request.Header.Get("x-gate-user-id"))
		}
		return jsonHTTPResponse(validSuggestionJSON()), nil
	})

	result, err := client.RecoverInformation(context.Background(), "previous-thread", "previous-trace", "previous-message", "previous-user", "work-1")
	if err != nil || result.ThreadID != "previous-thread" || result.Suggestion.Values.Title != "审查后的标题" {
		t.Fatalf("recovered result=%+v err=%v", result, err)
	}
}

func TestLimenExecuteDownloadsExpectedPathWhenRunWait200BodyReadFails(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	messageID := "initial-message-id-001"
	outputPath := requirementInfoOutputPath(messageID, "review-work-1")
	var downloaded bool
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return statusHTTPResponseWithReadError(http.StatusOK, `{"artifacts":[`, syscall.ECONNRESET), nil
		case "/api/v1/threads/thread-1/files/download":
			downloaded = true
			if request.URL.Query().Get("path") != outputPath {
				t.Fatalf("download path = %q", request.URL.Query().Get("path"))
			}
			return jsonHTTPResponse(validSuggestionJSON()), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	result, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", messageID, "11111111-1111-4111-8111-111111111111", "review-work-1")
	if err != nil {
		t.Fatalf("Execute() must continue to the known result path after a 200 response: %v", err)
	}
	if !downloaded || result.Suggestion.Values.Title != "审查后的标题" {
		t.Fatalf("expected downloaded result, downloaded=%t result=%+v", downloaded, result)
	}
}

func TestLimenExecuteDoesNotFallbackWhenExpectedResultFileIsMissing(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			runCount++
			return jsonHTTPResponse(`{"artifacts":["/mnt/user-data/outputs/historical.json"],"messages":[{"type":"ai","content":` + mustJSONQuote(validSuggestionJSON()) + `}]}`), nil
		case "/api/v1/threads/thread-1/files/download":
			return statusHTTPResponse(http.StatusNotFound, `{"detail":"not found"}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_FILE_MISSING" || runCount != 1 {
		t.Fatalf("missing result file must fail without content fallback or repair, runs=%d err=%#v", runCount, err)
	}
}

func TestLimenExecuteStopsWhenRunWaitReportsBusyInterruption(t *testing.T) {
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

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_LIMEN_INTERRUPTED" || typed.RunCount != 1 {
		t.Fatalf("busy interruption must return an explicit provider interruption, err=%#v", err)
	}
	if downloaded {
		t.Fatal("busy interruption must not download a result file")
	}
}

func TestLimenExecuteDoesNotRepairInvalidArtifact(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		}
		if request.URL.Path == "/api/v1/threads/thread-1/files/download" {
			return jsonHTTPResponse("not JSON"), nil
		}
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
		runCount++
		outputPath := requirementInfoOutputPath(body.Input.Messages[0].ID, "review-work-1")
		return jsonHTTPResponse(`{"artifacts":["` + outputPath + `"],"messages":[]}`), nil
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_PARSE_FAILED" || typed.RunCount != 1 || typed.FormatRepairCount != 0 {
		t.Fatalf("invalid information artifact must fail after one run: %#v", err)
	}
	if runCount != 1 || typed.FormatRepairMessageID != "" {
		t.Fatalf("information review must not invoke JSON repair: runs=%d error=%+v", runCount, typed)
	}
}

func TestLimenExecuteReturnsExplicitParseFailureWithoutRepair(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		}
		if request.URL.Path == "/api/v1/threads/thread-1/files/download" {
			return jsonHTTPResponse("still not JSON"), nil
		}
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
		return jsonHTTPResponse(`{"artifacts":["` + requirementInfoOutputPath(body.Input.Messages[0].ID, "review-work-1") + `"],"messages":[]}`), nil
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_PARSE_FAILED" || typed.RunCount != 1 || typed.FormatRepairCount != 0 {
		t.Fatalf("unexpected error without format repair: %#v", err)
	}
	if runCount != 1 || typed.FormatRepairMessageID != "" {
		t.Fatalf("format repair must not run: runs=%d error=%+v", runCount, typed)
	}
	if typed.Message != "response was not valid JSON" {
		t.Fatalf("parse failure must expose a stable non-user-facing diagnostic: %+v", typed)
	}
}

func TestLimenDownloadForbiddenHasExplicitError(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	messageID := "initial-message-id-001"
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return jsonHTTPResponse(`{"artifacts":["` + requirementInfoOutputPath(messageID, "review-work-1") + `"],"messages":[]}`), nil
		default:
			return statusHTTPResponse(http.StatusForbidden, `{"detail":"forbidden"}`), nil
		}
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", messageID, "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_FILE_FORBIDDEN" {
		t.Fatalf("expected explicit forbidden error, got %#v", err)
	}
}

func TestLimenDownloadFailureHasExplicitReadError(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	messageID := "initial-message-id-001"
	runCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			runCount++
			return jsonHTTPResponse(`{"artifacts":["` + requirementInfoOutputPath(messageID, "review-work-1") + `"],"messages":[]}`), nil
		default:
			return statusHTTPResponse(http.StatusInternalServerError, `{"detail":"storage unavailable"}`), nil
		}
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", messageID, "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_FILE_READ_FAILED" || runCount != 1 {
		t.Fatalf("download failure must not trigger repair, runs=%d err=%#v", runCount, err)
	}
}

func TestLimenGatewayTimeoutHasExplicitError(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		}
		return statusHTTPResponse(http.StatusGatewayTimeout, `{"detail":"timeout"}`), nil
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_LIMEN_REQUEST_TIMEOUT" {
		t.Fatalf("expected Limen request timeout, got %#v", err)
	}
}

func TestLimenRunWaitHTTPStatusHasExplicitError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		wantCode   string
	}{
		{name: "forbidden", statusCode: http.StatusForbidden, wantCode: "AI_LIMEN_REQUEST_FORBIDDEN"},
		{name: "request timeout", statusCode: http.StatusRequestTimeout, wantCode: "AI_LIMEN_REQUEST_TIMEOUT"},
		{name: "gateway timeout", statusCode: http.StatusGatewayTimeout, wantCode: "AI_LIMEN_REQUEST_TIMEOUT"},
		{name: "rate limited", statusCode: http.StatusTooManyRequests, wantCode: "AI_LIMEN_RATE_LIMITED"},
		{name: "request rejected", statusCode: http.StatusUnprocessableEntity, wantCode: "AI_LIMEN_REQUEST_REJECTED"},
		{name: "service unavailable", statusCode: http.StatusServiceUnavailable, wantCode: "AI_LIMEN_SERVICE_ERROR"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
			downloaded := false
			client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
				switch request.URL.Path {
				case "/api/v1/threads":
					return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
				case "/api/v1/threads/thread-1/runs/wait":
					return statusHTTPResponse(test.statusCode, `{"detail":"failure"}`), nil
				case "/api/v1/threads/thread-1/files/download":
					downloaded = true
					return jsonHTTPResponse(validSuggestionJSON()), nil
				default:
					t.Fatalf("unexpected path: %s", request.URL.Path)
					return nil, nil
				}
			})

			_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
			typed, ok := err.(*LimenExecutionError)
			if !ok || typed.Code != test.wantCode {
				t.Fatalf("status %d error = %#v, want code %s", test.statusCode, err, test.wantCode)
			}
			if downloaded {
				t.Fatal("non-200 run response must not download the result file")
			}
		})
	}
}

func TestLimenRunWaitPreservesForbiddenStatusWhenErrorBodyReadFails(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		}
		return statusHTTPResponseWithReadError(http.StatusForbidden, `{"detail":`, syscall.ECONNRESET), nil
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_LIMEN_REQUEST_FORBIDDEN" {
		t.Fatalf("forbidden status must survive an error-body read failure, got %#v", err)
	}
}

func TestLimenDownloadMissingHasExplicitError(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return jsonHTTPResponse(`{}`), nil
		default:
			return statusHTTPResponse(http.StatusNotFound, `{"detail":"not found"}`), nil
		}
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_FILE_MISSING" {
		t.Fatalf("expected explicit missing result error, got %#v", err)
	}
}

func TestLimenDownloadBodyReadFailureHasExplicitError(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return jsonHTTPResponse(`{}`), nil
		default:
			return statusHTTPResponseWithReadError(http.StatusOK, `{"title":`, syscall.ECONNRESET), nil
		}
	})

	_, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_FILE_READ_FAILED" {
		t.Fatalf("expected explicit result read failure, got %#v", err)
	}
}

func TestPlatformExecutionDeadlineHasDistinctError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path == "/api/v1/threads" {
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		}
		<-request.Context().Done()
		return nil, request.Context().Err()
	})

	_, err := client.Execute(ctx, ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_EXECUTION_TIMEOUT" {
		t.Fatalf("expected platform execution timeout, got %#v", err)
	}
}

func TestIncompleteRunWaitUsesDynamicRecoveryWindowAndMapsMissingFileToExecutionTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	overallDeadline, _ := ctx.Deadline()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	var waitDeadline time.Time
	downloadCount := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			waitDeadline, _ = request.Context().Deadline()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       &contextDeadlineBody{ctx: request.Context()},
			}, nil
		case "/api/v1/threads/thread-1/files/download":
			downloadCount++
			return statusHTTPResponse(http.StatusNotFound, `{"detail":"not found"}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.Execute(ctx, ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_EXECUTION_TIMEOUT" {
		t.Fatalf("recovery 404 must become platform execution timeout, got %#v", err)
	}
	if waitDeadline.IsZero() || !waitDeadline.Before(overallDeadline) {
		t.Fatalf("run wait deadline = %v, want before dynamic overall deadline %v", waitDeadline, overallDeadline)
	}
	if downloadCount != 1 {
		t.Fatalf("download attempts = %d, want exactly one timeout recovery download", downloadCount)
	}
}

func TestIncompleteRunWaitInvalidRecoveryFileSkipsFormatRepairAndReturnsExecutionTimeout(t *testing.T) {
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

	_, err := client.Execute(ctx, ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_EXECUTION_TIMEOUT" || typed.RunCount != 1 || typed.FormatRepairCount != 0 {
		t.Fatalf("invalid timeout-recovery artifact must return platform timeout without repair, waits=%d downloads=%d err=%#v", waits, downloads, err)
	}
	if waits != 1 || downloads != 1 {
		t.Fatalf("timeout recovery must not start a format repair, waits=%d downloads=%d", waits, downloads)
	}
}

func TestIncompleteRunWaitDownloadFailureReturnsExecutionTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	downloads := 0
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &contextDeadlineBody{ctx: request.Context()}}, nil
		case "/api/v1/threads/thread-1/files/download":
			downloads++
			return statusHTTPResponse(http.StatusInternalServerError, `{"detail":"storage unavailable"}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.Execute(ctx, ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_EXECUTION_TIMEOUT" || downloads != 1 {
		t.Fatalf("timeout-recovery download failure must become platform timeout, downloads=%d err=%#v", downloads, err)
	}
}

func TestIncompleteRunWaitPreservesRecoveryDownloadForbidden(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: &contextDeadlineBody{ctx: request.Context()}}, nil
		case "/api/v1/threads/thread-1/files/download":
			return statusHTTPResponse(http.StatusForbidden, `{"detail":"forbidden"}`), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})

	_, err := client.Execute(ctx, ReviewSourceSnapshot{}, "trace", "initial-message-id-001", "11111111-1111-4111-8111-111111111111", "review-work-1")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_RESULT_FILE_FORBIDDEN" {
		t.Fatalf("timeout recovery must preserve file permission error, got %#v", err)
	}
}

func TestLimenExecuteSendsReqCheckExpertMode(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model"})
	var expertMode []string
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.Path {
		case "/api/v1/threads":
			return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
		case "/api/v1/threads/thread-1/runs/wait":
			expertMode = decodeExpertMode(t, request)
			return jsonHTTPResponse(`{}`), nil
		case "/api/v1/threads/thread-1/files/download":
			return jsonHTTPResponse(validSuggestionJSON()), nil
		default:
			t.Fatalf("unexpected path: %s", request.URL.Path)
			return nil, nil
		}
	})
	if _, err := client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "123456789012345678901", "dev-user", "work-item"); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(expertMode) != 1 || expertMode[0] != ExpertModeReqCheck {
		t.Fatalf("info review expert_mode=%v, want [%s]", expertMode, ExpertModeReqCheck)
	}
}

func TestRunWaitBlocksRejectsUnknownExpertMode(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model", GateUserID: "dev-user"})
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		t.Fatal("unknown expert_mode must not call Limen")
		return nil, nil
	})
	_, err := client.runWaitInlineBlocks(context.Background(), "thread-1", "trace", "msg", []any{map[string]any{"type": "text", "text": "x"}}, "test", "codrive_unknown")
	typed, ok := err.(*LimenExecutionError)
	if !ok || typed.Code != "AI_CONFIG_ERROR" {
		t.Fatalf("unknown expert_mode must fail with AI_CONFIG_ERROR, got %#v", err)
	}
}

func TestRunWaitBlocksSendsExplicitExpertMode(t *testing.T) {
	client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model", GateUserID: "dev-user"})
	var expertMode []string
	client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		expertMode = decodeExpertMode(t, request)
		return jsonHTTPResponse(`{"messages":[{"type":"ai","content":"ok","response_metadata":{"finish_reason":"stop"}}]}`), nil
	})
	if _, err := client.runWaitInlineBlocks(context.Background(), "thread-1", "trace", "msg", []any{map[string]any{"type": "text", "text": "x"}}, "test", ExpertModeCollabNeedAssess); err != nil {
		t.Fatalf("runWaitBlocks() error = %v", err)
	}
	if len(expertMode) != 1 || expertMode[0] != ExpertModeCollabNeedAssess {
		t.Fatalf("expert_mode=%v, want [%s]", expertMode, ExpertModeCollabNeedAssess)
	}
}

func decodeExpertMode(t *testing.T, request *http.Request) []string {
	t.Helper()
	var body struct {
		Config struct {
			Configurable struct {
				ExpertMode []string `json:"expert_mode"`
			} `json:"configurable"`
		} `json:"config"`
	}
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		t.Fatalf("decode expert_mode: %v", err)
	}
	return body.Config.Configurable.ExpertMode
}

func mustJSONQuote(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// GA-1887：Codriver Agent 的三种 limen 调用（建 thread / runs/wait / 下载结果）都要带业务令牌；
// 空令牌不发头，避免把空串当凭证送出去。
func TestLimenClientSendsBusinessTokenOnEveryRequest(t *testing.T) {
	for _, token := range []string{"sk-limen-codrive-test", ""} {
		client := NewLimenClient(LimenConfig{BaseURL: "https://limen.test/api/v1", AssistantID: "assistant", ModelName: "model", Token: token})
		seen := map[string]string{}
		client.http.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
			value, present := request.Header["X-Limen-Token"]
			if present {
				seen[request.URL.Path] = value[0]
			} else {
				seen[request.URL.Path] = "<absent>"
			}
			switch request.URL.Path {
			case "/api/v1/threads":
				return jsonHTTPResponse(`{"thread_id":"thread-1"}`), nil
			case "/api/v1/threads/thread-1/runs/wait":
				return jsonHTTPResponse(`{"artifacts":["/mnt/user-data/outputs/x.json"],"messages":[]}`), nil
			case "/api/v1/threads/thread-1/files/download":
				return jsonHTTPResponse(`{"summary":"ok"}`), nil
			}
			return jsonHTTPResponse(`{}`), nil
		})
		_, _ = client.Execute(context.Background(), ReviewSourceSnapshot{}, "trace", "msg", "11111111-1111-4111-8111-111111111111", "wi")
		want := token
		if token == "" {
			want = "<absent>"
		}
		for _, path := range []string{"/api/v1/threads", "/api/v1/threads/thread-1/runs/wait"} {
			if seen[path] != want {
				t.Fatalf("token=%q path=%s: X-Limen-Token = %q, want %q", token, path, seen[path], want)
			}
		}
	}
}

func TestLimenDebugRequestHeadersRedactsLimenToken(t *testing.T) {
	headers := http.Header{}
	headers.Set("X-Limen-Token", "sk-limen-codrive-secret")
	headers.Set("X-Limen-Codrive-Token", "user-session")
	got := limenDebugRequestHeaders(headers)
	if got["X-Limen-Token"] != "[REDACTED]" || got["X-Limen-Codrive-Token"] != "[REDACTED]" {
		t.Fatalf("令牌必须脱敏后才能进日志：%v", got)
	}
}
