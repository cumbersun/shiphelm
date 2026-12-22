/**
 * @file apps/local-gateway/internal/conversation/provider/codex_integration_test.go
 * @module local-gateway/conversation/provider
 * @description 可选真实 Codex app-server 单轮与 Resume 集成验证，默认跳过以避免消耗用量。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestCodexAdapterRealSessionAndResume(t *testing.T) {
	if os.Getenv("RUN_REAL_CODEX_INTEGRATION") != "1" {
		t.Skip("set RUN_REAL_CODEX_INTEGRATION=1 to use the locally authenticated Codex CLI")
	}
	adapter, err := NewAdapter(Codex)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	workspace := t.TempDir()
	first, err := adapter.Start(ctx, RunInput{Provider: Codex, Workspace: workspace, Prompt: "Reply with exactly: first-ok"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	firstResult := <-first.Done
	if firstResult.Err != nil || firstResult.ProviderSessionID == "" || firstResult.FinalText == "" {
		t.Fatalf("first result=%+v", firstResult)
	}
	second, err := adapter.Resume(ctx, RunInput{Provider: Codex, Workspace: workspace, Prompt: "Reply with exactly: second-ok"}, firstResult.ProviderSessionID, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	secondResult := <-second.Done
	if secondResult.Err != nil || secondResult.ProviderSessionID != firstResult.ProviderSessionID || secondResult.FinalText == "" {
		t.Fatalf("second result=%+v first_session=%q", secondResult, firstResult.ProviderSessionID)
	}
}
