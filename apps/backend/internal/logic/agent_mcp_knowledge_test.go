package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"strings"
	"testing"
)

func TestV4KnowledgeCanonicalSourceAndHonestReceipt(t *testing.T) {
	a, e := canonicalAgentMaterialURL("HTTPS://Example.COM/a?q=1#section")
	if e != nil || a != "https://example.com/a?q=1" {
		t.Fatal(a, e)
	}
	for _, s := range []string{"file:///tmp/a", "https://user:password@example.com/a", "javascript:alert(1)", "http://"} {
		if _, e = canonicalAgentMaterialURL(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, tc := range []struct{ status, state string }{{"succeeded", "succeeded"}, {"processing", "processing"}, {"accepted", "processing"}, {"failed", "failed"}, {"mystery", "unknown"}} {
		out := agentMaterialOutcome(&nexus.UploadMaterialsResponse{WikiID: "wiki", Total: 1, Items: []nexus.MaterialUploadResult{{Index: 0, Status: tc.status, Result: map[string]any{"materialId": "m1", "secret": "must not escape"}}}}, "wiki")
		if out.State != tc.state {
			t.Fatal(tc, out)
		}
		if out.Result["secret"] != nil {
			t.Fatal(out)
		}
	}
	if out := agentMaterialOutcome(&nexus.UploadMaterialsResponse{Total: 1, Succeeded: 1}, "wiki"); out.State != "unknown" {
		t.Fatal("aggregate success invented item receipt", out)
	}
}

func TestV4KnowledgeExplicitRejectionsDoNotLeakBodiesOrReplayUnknown(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 405, 413, 415, 422} {
		out, known := agentMaterialRejection(fmt.Errorf("upstream: %w", &nexus.Error{StatusCode: status, Body: "private-body-must-not-escape"}), "wiki")
		raw, _ := json.Marshal(out.Result)
		if !known || out.State != "failed" || out.Result["upstream_http_status"] != status || strings.Contains(string(raw), "private-body") {
			t.Fatal("explicit rejection lost or body leaked")
		}
	}
	for _, status := range []int{409, 429, 500, 502, 503} {
		if _, known := agentMaterialRejection(&nexus.Error{StatusCode: status}, "wiki"); known {
			t.Fatal("ambiguous response invented definite failure", status)
		}
	}
	if _, known := agentMaterialRejection(fmt.Errorf("connection interrupted"), "wiki"); known {
		t.Fatal("transport failure must stay unknown")
	}
}

func TestV4KnowledgeModernSourceBoundsFailBeforeExternalWrite(t *testing.T) {
	var l *AgentMCPLogic
	if _, err := l.prepareAgentMaterial(agentMaterialSource{URL: "https://example.org", Slug: "old-path"}); !errors.Is(err, ErrAgentValidation) {
		t.Fatal("unsupported path silently accepted")
	}
	if _, err := l.prepareAgentMaterial(agentMaterialSource{URL: "https://example.org", Title: strings.Repeat("中", 500)}); err != nil {
		t.Fatal("valid native title bound rejected", err)
	}
	if _, err := l.prepareAgentMaterial(agentMaterialSource{URL: "https://example.org", Title: strings.Repeat("中", 501)}); !errors.Is(err, ErrAgentValidation) {
		t.Fatal("oversized title reached upstream")
	}
}
