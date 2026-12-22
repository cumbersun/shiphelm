package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

func TestAnalyzeSkillHandlerUsesExistingAIClientAndReturnsOverview(t *testing.T) {
	var upstreamBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		upstreamBody = buf.String()
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"oneLineOverview\":\"识别风险并生成登记表\",\"capabilities\":[{\"title\":\"识别项目风险\",\"description\":\"根据项目材料定位风险。\"}],\"outcomes\":[{\"title\":\"形成风险登记表\",\"description\":\"输出可跟踪的风险清单。\"}],\"suitableScenarios\":[\"项目风险检查\"],\"unsuitableScenarios\":[\"目标尚未确定\"],\"requiredInputs\":[\"项目背景｜提供项目目标和范围\"],\"expectedOutputs\":[\"风险清单｜形成可跟踪的风险登记表\"]}"}}]}`))
	}))
	defer server.Close()

	svcCtx := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{
		BaseURL: server.URL, APIKey: "key", Model: "mg-gate-codrive-deepseek-deepseek-v4-pro", TimeoutSeconds: 2,
	}}}
	req := httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"name":"风险助手","description":"检查风险","content":"# Instructions\nBuild a risk register"}`))
	rec := httptest.NewRecorder()

	AnalyzeSkillHandler(svcCtx)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{"Build a risk register", "skill_content", "oneLineOverview", "标题｜说明"} {
		if !strings.Contains(upstreamBody, want) {
			t.Fatalf("upstream request missing %q: %s", want, upstreamBody)
		}
	}
	var payload struct {
		MaxTokens int `json:"max_tokens"`
		Thinking  struct {
			Type string `json:"type"`
		} `json:"thinking"`
		Messages       []chatMessage `json:"messages"`
		ResponseFormat struct {
			Type string `json:"type"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal([]byte(upstreamBody), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ResponseFormat.Type != "json_object" {
		t.Fatalf("missing JSON output constraint: %s", upstreamBody)
	}
	if payload.MaxTokens != 2048 || payload.Thinking.Type != "disabled" {
		t.Fatalf("overview must use bounded output without thinking: max_tokens=%d thinking=%q", payload.MaxTokens, payload.Thinking.Type)
	}
	if len(payload.Messages) != 2 || !strings.Contains(payload.Messages[0].Content[0].Text, "Skill") {
		t.Fatal("overview must use its own system role")
	}
	if !strings.Contains(rec.Body.String(), "识别项目风险") || !strings.Contains(rec.Body.String(), "项目背景｜提供项目目标和范围") {
		t.Fatalf("response missing AI overview: %s", rec.Body.String())
	}
}

func TestAnalyzeSkillHandlerRejectsMissingAIConfiguration(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"skill body"}`))
	rec := httptest.NewRecorder()
	AnalyzeSkillHandler(&svc.ServiceContext{})(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAnalyzeSkillHandlerRejectsOversizedContent(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"`+strings.Repeat("x", maxSkillAIContentBytes)+`"}`))
	rec := httptest.NewRecorder()
	AnalyzeSkillHandler(&svc.ServiceContext{})(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestParseSkillAIOverviewAcceptsFencedJSON(t *testing.T) {
	got, err := parseSkillAIOverview("```json\n{\"oneLineOverview\":\"概览\",\"capabilities\":[{\"title\":\"能力\",\"description\":\"能力说明\"}],\"outcomes\":[{\"title\":\"效果\",\"description\":\"效果说明\"}],\"suitableScenarios\":[\"适合\"],\"unsuitableScenarios\":[\"不适合\"],\"requiredInputs\":[\"输入\"],\"expectedOutputs\":[\"输出\"]}\n```")
	if err != nil || got.OneLineOverview != "概览" || got.Capabilities[0].Title != "能力" || got.Outcomes[0].Title != "效果" {
		t.Fatalf("unexpected parse result: %#v, %v", got, err)
	}
}

func TestAnalyzeSkillHandlerReportsTimeout(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: "http://127.0.0.1:1", APIKey: "test", Model: "test"}}}
	req := httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"# Review"}`)).WithContext(ctx)
	rec := httptest.NewRecorder()
	AnalyzeSkillHandler(service)(rec, req)
	if rec.Code != http.StatusGatewayTimeout || !strings.Contains(rec.Body.String(), "超时") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestOverviewOptionsDoNotLeakToOtherModelsOrMetrics(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		skill       bool
	}{
		{"other provider overview", "other-model", true},
		{"metrics unchanged", "deepseek-v4-pro", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var payload map[string]json.RawMessage
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
			}))
			defer server.Close()
			cfg := config.MetricsAIConf{BaseURL: server.URL, APIKey: "test", Model: tc.model}
			var err error
			if tc.skill {
				_, err = callSkillOverviewAI(context.Background(), cfg, "prompt")
			} else {
				_, err = callMetricsAI(context.Background(), cfg, "prompt")
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := payload["thinking"]; ok {
				t.Fatal("unexpected provider-specific thinking option")
			}
			if _, ok := payload["response_format"]; ok != tc.skill {
				t.Fatal("JSON mode must be limited to skill analysis")
			}
			if _, ok := payload["max_tokens"]; ok != tc.skill {
				t.Fatal("output limit leaked into metrics diagnosis")
			}
		})
	}
}

func TestAnalyzeSkillHandlerRejectsTruncatedOverview(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"{\"oneLineOverview\":\"概览\""}}]}`))
	}))
	defer server.Close()
	service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: server.URL, APIKey: "test", Model: "deepseek-v4-pro"}}}
	rec := httptest.NewRecorder()
	AnalyzeSkillHandler(service)(rec, httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"# Skill"}`)))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("truncated overview must not be accepted: status=%d", rec.Code)
	}
}

func TestAnalyzeSkillHandlerRecoversTransientFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantCalls  int
	}{
		{"internal server error", 500, "upstream unavailable", 200, 2},
		{"empty choices", 200, `{"choices":[]}`, 200, 2},
		{"bad gateway", 502, "upstream unavailable", 200, 2},
		{"unavailable", 503, "upstream unavailable", 200, 2},
		{"gateway timeout", 504, "upstream unavailable", 200, 2},
		{"rate limit", 429, "rate limited", 200, 2},
		{"invalid overview", 200, `{"choices":[{"message":{"content":"invalid JSON"}}]}`, 200, 2},
		{"incomplete overview", 200, `{"choices":[{"message":{"content":"{}"}}]}`, 200, 2},
		{"authentication", 401, "invalid key", 502, 1},
		{"bad request", 400, "invalid request", 502, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					w.WriteHeader(tc.status)
					w.Write([]byte(tc.body))
					return
				}
				writeTestSkillOverview(w)
			}))
			defer server.Close()
			service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: server.URL, APIKey: "test", Model: "test", TimeoutSeconds: 2}}}
			rec := httptest.NewRecorder()
			AnalyzeSkillHandler(service)(rec, httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"# Skill"}`)))
			if rec.Code != tc.wantStatus || calls.Load() != int32(tc.wantCalls) {
				t.Fatalf("status=%d calls=%d body=%s", rec.Code, calls.Load(), rec.Body.String())
			}
			if tc.wantStatus == 200 && !strings.Contains(rec.Body.String(), "技能概览") {
				t.Fatalf("missing recovered overview: %s", rec.Body.String())
			}
		})
	}
}

const testSkillOverviewJSON = `{"oneLineOverview":"技能概览","capabilities":[{"title":"能力","description":"能力说明"}],"outcomes":[{"title":"效果","description":"效果说明"}],"suitableScenarios":["适合"],"unsuitableScenarios":["不适合"],"requiredInputs":["输入"],"expectedOutputs":["输出"]}`

func writeTestSkillOverview(w http.ResponseWriter) {
	overview := testSkillOverviewJSON
	json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": overview}}}})
}

func TestAnalyzeSkillHandlerBoundsRetries(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "unavailable", http.StatusBadGateway)
	}))
	defer server.Close()
	service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: server.URL, APIKey: "test", Model: "test"}}}
	rec := httptest.NewRecorder()
	AnalyzeSkillHandler(service)(rec, httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"# Skill"}`)))
	if rec.Code != 502 || calls.Load() != 2 {
		t.Fatalf("status=%d calls=%d", rec.Code, calls.Load())
	}
}

func TestAnalyzeSkillHandlerSharesTimeoutAcrossAttempts(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			time.Sleep(400 * time.Millisecond)
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: server.URL, APIKey: "test", Model: "test", TimeoutSeconds: 1}}}
	rec := httptest.NewRecorder()
	start := time.Now()
	AnalyzeSkillHandler(service)(rec, httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"# Skill"}`)))
	elapsed := time.Since(start)
	if rec.Code != http.StatusGatewayTimeout || calls.Load() != 2 || elapsed > 1400*time.Millisecond {
		t.Fatalf("status=%d calls=%d elapsed=%s", rec.Code, calls.Load(), elapsed)
	}
}

func TestAnalyzeSkillHandlerCancelsRetryBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstResponse := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		close(firstResponse)
	}))
	defer server.Close()
	go func() {
		<-firstResponse
		cancel()
	}()
	service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: server.URL, APIKey: "test", Model: "test"}}}
	rec := httptest.NewRecorder()
	start := time.Now()
	AnalyzeSkillHandler(service)(rec, httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"# Skill"}`)).WithContext(ctx))
	if rec.Code != http.StatusBadGateway || time.Since(start) > time.Second {
		t.Fatalf("status=%d elapsed=%s", rec.Code, time.Since(start))
	}
}

func TestParseSkillAIOverviewBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"explanation braces", "说明 {placeholder}：\n" + testSkillOverviewJSON + "\n说明 {done}", true},
		{"fenced with explanation", "结果：\n```json\n" + testSkillOverviewJSON + "\n```\n说明 {done}", true},
		{"escaped string braces", strings.Replace(testSkillOverviewJSON, "技能概览", `使用 {name} 和 \"引号\"`, 1), true},
		{"ambiguous objects", testSkillOverviewJSON + "\n" + testSkillOverviewJSON, false},
		{"truncated", testSkillOverviewJSON[:len(testSkillOverviewJSON)-1], false},
		{"syntax error", strings.Replace(testSkillOverviewJSON, `"capabilities":`, `"capabilities" `, 1), false},
		{"nested wrapper", `{"data":` + testSkillOverviewJSON + `}`, false},
		{"bare array", "[" + testSkillOverviewJSON + "]", false},
		{"fenced array", "```json\n[" + testSkillOverviewJSON + "]\n```", false},
		{"explained array", "分析结果：\n[" + testSkillOverviewJSON + "]", false},
		{"nested array", "```json\n[[" + testSkillOverviewJSON + "]]\n```", false},
		{"truncated array", "结果：\n[" + testSkillOverviewJSON, false},
		{"brackets in string", strings.Replace(testSkillOverviewJSON, "技能概览", "使用 [name] 和 {value}", 1), true},
		{"explanation brackets", "说明 [placeholder]：\n" + testSkillOverviewJSON, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseSkillAIOverview(tc.input)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%t err=%v", tc.valid, err)
			}
		})
	}
}

func TestAnalyzeSkillHandlerFormatRecoveryAndDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, text, finish string
		recover            bool
	}{
		{"syntax recovers", strings.Replace(testSkillOverviewJSON, `"capabilities":`, `"capabilities" `, 1), "stop", true},
		{"length recovers", testSkillOverviewJSON, "length", true},
		{"syntax persists", strings.Replace(testSkillOverviewJSON, `"capabilities":`, `"capabilities" `, 1), "stop", false},
		{"fenced array recovers", "```json\n[" + testSkillOverviewJSON + "]\n```", "stop", true},
		{"fenced array persists", "```json\n[" + testSkillOverviewJSON + "]\n```", "stop", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			logx.SetWriter(logx.NewWriter(&logs))
			defer logx.SetWriter(logx.NewWriter(os.Stderr))
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := calls.Add(1)
				if attempt == 2 && tc.recover {
					writeTestSkillOverview(w)
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": tc.finish, "message": map[string]string{"content": tc.text}}}})
			}))
			defer server.Close()
			service := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{BaseURL: server.URL, APIKey: "secret-api-key", Model: "deepseek-v4-pro"}}}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/skill-management/skills/analyze", strings.NewReader(`{"content":"secret-skill-body"}`))
			req.Header.Set("X-Trace-ID", "0c288b79d0f8d57a485932b3d9e69726")
			AnalyzeSkillHandler(service)(rec, req)
			want := http.StatusBadGateway
			if tc.recover {
				want = http.StatusOK
			}
			if rec.Code != want || calls.Load() != 2 {
				t.Fatalf("status=%d calls=%d", rec.Code, calls.Load())
			}
			output := strings.ReplaceAll(logs.String(), `\"`, `"`)
			for _, field := range []string{"skill overview response rejected", "stage=overview", "0c288b79d0f8d57a485932b3d9e69726", "attempt=1", `model="deepseek-v4-pro"`, `finish_reason="` + tc.finish + `"`, "output_bytes=", "error_offset="} {
				if !strings.Contains(output, field) {
					t.Errorf("missing %s: %s", field, output)
				}
			}
			if strings.HasPrefix(tc.name, "syntax") && (!strings.Contains(output, "json.SyntaxError") || strings.Contains(output, "error_offset=0")) {
				t.Errorf("lost syntax diagnostics: %s", output)
			}
			for _, secret := range []string{"secret-api-key", "secret-skill-body", "技能概览", "capabilities"} {
				if strings.Contains(output, secret) {
					t.Errorf("sensitive output leaked: %s", output)
				}
			}
		})
	}
}

func TestSkillOverviewPreservesSyntaxError(t *testing.T) {
	cfg := config.MetricsAIConf{APIKey: "test", Model: "test"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"oneLineOverview" "broken"}`}}}})
	}))
	defer server.Close()
	cfg.BaseURL = server.URL
	_, err := analyzeSkillOverview(context.Background(), cfg, "test")
	var syntaxErr *json.SyntaxError
	if !errors.Is(err, errInvalidSkillOverview) || !errors.As(err, &syntaxErr) {
		t.Fatalf("lost syntax error: %v", err)
	}
}

func TestParseSkillAIOverviewErrorOffsets(t *testing.T) {
	for _, invalid := range []string{`{"oneLineOverview" "broken"}`, testSkillOverviewJSON[:len(testSkillOverviewJSON)-1]} {
		prefix := "说明：\n```json\n"
		var value any
		originalErr := json.Unmarshal([]byte(invalid), &value)
		var originalSyntax *json.SyntaxError
		if !errors.As(originalErr, &originalSyntax) {
			t.Fatal(originalErr)
		}
		_, err := parseSkillAIOverview(prefix + invalid)
		var syntax *json.SyntaxError
		if !errors.As(err, &syntax) || syntax.Offset != originalSyntax.Offset+int64(len(prefix)) {
			t.Fatalf("offset mismatch: %v", err)
		}
	}
}

func TestExtractChatCompletionMetadata(t *testing.T) {
	completion, err := extractChatCompletion([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"  partial  "}}]}`))
	if err != nil || completion.FinishReason != "length" || completion.Text != "  partial  " {
		t.Fatalf("completion=%+v err=%v", completion, err)
	}
	completion, err = extractChatCompletion([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"   "}}]}`))
	if err == nil || completion.FinishReason != "stop" || len(completion.Text) != 3 {
		t.Fatalf("lost empty-output metadata: %+v, %v", completion, err)
	}
}
