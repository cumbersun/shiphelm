package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestPostMetricsDiagnosisCallsAIWithMetricsPayload(t *testing.T) {
	var gotRule string
	var gotAuth string
	var gotAppID string
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRule = r.Header.Get("Rule")
		gotAuth = r.Header.Get("Authorization")
		gotAppID = r.Header.Get("app-id")
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		gotBody = buf.String()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"关键结论：测试分析"}}]}`))
	}))
	defer server.Close()

	svcCtx := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{
		BaseURL:        server.URL + "/v1/chat/completions",
		APIKey:         "test-key",
		Rule:           "test-rule",
		AppID:          "gate-codrive",
		Model:          "test-model",
		TimeoutSeconds: 2,
	}}}
	body := `{
		"filter":{"from":"2026-07-01","to":"2026-07-31"},
		"overview":{
			"filter":{"from":"2026-07-01","to":"2026-07-31"},
			"deliveryCycle":{"count":2,"avgDays":3.5,"p50Days":2.5,"p90Days":5.5},
			"deliveryCycleSegments":[],
			"nodeDwell":[],
			"agentTaskSuccess":{"total":1,"success":1,"failed":0,"cancelled":0,"running":0,"pending":0,"finished":1},
			"agentCoverage":{"totalRequirements":2,"coveredRequirements":1,"coverageRate":0.5},
			"agentArtifactAdoption":{"total":1,"adopted":1,"adoptionRate":1}
		}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/metrics/diagnosis", strings.NewReader(body))
	rec := httptest.NewRecorder()

	PostMetricsDiagnosisHandler(svcCtx)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gotRule != "test-rule" || gotAuth != "Bearer test-key" || gotAppID != "gate-codrive" {
		t.Fatalf("headers rule=%q auth=%q app=%q", gotRule, gotAuth, gotAppID)
	}
	for _, want := range []string{"test-model", "deliveryCycle", "agentCoverage", "Gate Codrive", "节点停留时长", "nodeDwellLegacy", "FINAL active", "PRD 质量审查节点耗时", "不适用和误报", "只能作参考对比"} {
		if !strings.Contains(gotBody, want) {
			t.Fatalf("ai request missing %q: %s", want, gotBody)
		}
	}
	if !strings.Contains(rec.Body.String(), "关键结论") {
		t.Fatalf("response missing analysis: %s", rec.Body.String())
	}
}

func TestPostMetricsDiagnosisReturnsUnconfiguredWhenAIConfigMissing(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/metrics/diagnosis", strings.NewReader(`{"overview":{}}`))
	rec := httptest.NewRecorder()

	PostMetricsDiagnosisHandler(&svc.ServiceContext{})(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("expected configured=false: %s", rec.Body.String())
	}
}

func TestPostMetricsDiagnosisStreamRelaysDeltas(t *testing.T) {
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		gotBody = buf.String()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"关键\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"结论\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	svcCtx := &svc.ServiceContext{Config: config.Config{MetricsAI: config.MetricsAIConf{
		BaseURL:        server.URL + "/v1/chat/completions",
		APIKey:         "test-key",
		Model:          "test-model",
		TimeoutSeconds: 2,
	}}}
	req := httptest.NewRequest(http.MethodPost, "/api/metrics/diagnosis/stream", strings.NewReader(`{"overview":{}}`))
	rec := httptest.NewRecorder()

	PostMetricsDiagnosisStreamHandler(svcCtx)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(gotBody, `"stream":true`) {
		t.Fatalf("upstream request is not streaming: %s", gotBody)
	}
	for _, want := range []string{`"type":"connected"`, `"text":"关键"`, `"text":"结论"`, `"type":"done"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("stream response missing %q: %s", want, rec.Body.String())
		}
	}
}
