/**
 * @file apps/local-gateway/internal/conversation/provider/adapter_test.go
 * @module local-gateway/conversation/provider
 * @description TDD 验证 JSONL Provider Adapter 的统一事件、进程身份、Prompt stdin 和进程组 Stop。
 * @owner Snow-Web3-BE
 */
package provider

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/testkit/fakecli"
	"gateai_aicp/packages/local-conversation-contract/protocol"
)

type collectingSink struct {
	mu     sync.Mutex
	events []SinkEvent
}

func (s *collectingSink) Emit(_ context.Context, event SinkEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func TestProviderHelperProcess(t *testing.T) {
	if os.Getenv("GO_PROVIDER_HELPER") != "1" {
		return
	}
	separator := 0
	for i, arg := range os.Args {
		if arg == "--" {
			separator = i + 1
			break
		}
	}
	if separator == 0 {
		os.Exit(2)
	}
	if err := fakecli.Run(os.Args[separator:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func helperFactory(scenario string) CommandFactory {
	return func(RunInput) (Invocation, []string, error) {
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=TestProviderHelperProcess", "--", "--provider=cursor", "--scenario=" + scenario}}, []string{"GO_PROVIDER_HELPER=1"}, nil
	}
}

func TestJSONLAdapterStreamsNormalizedEvents(t *testing.T) {
	adapter := NewJSONLAdapter(Cursor, helperFactory("success"))
	sink := &collectingSink{}
	handle, err := adapter.Start(context.Background(), RunInput{Provider: Cursor, Prompt: "hello"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if handle.PID <= 0 || handle.PGID <= 0 || handle.ExecutableIdentity == "" || handle.StartedAt.IsZero() {
		t.Fatalf("missing process identity: %+v", handle)
	}
	result := <-handle.Done
	if result.Err != nil || result.FinalText != "hello" || result.ProviderSessionID != "cursor-session-1" {
		t.Fatalf("result=%+v", result)
	}
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.events) != 3 {
		t.Fatalf("events=%+v", sink.events)
	}
	want := []protocol.EventName{protocol.EventProviderSessionUpdated, protocol.EventTextDelta, protocol.EventUsageUpdated}
	for i := range want {
		if sink.events[i].Name != want[i] || !json.Valid(sink.events[i].Data) {
			t.Fatalf("event[%d]=%+v", i, sink.events[i])
		}
	}
}

func TestJSONLAdapterClassifiesResumeRejected(t *testing.T) {
	adapter := NewJSONLAdapter(Cursor, helperFactory("resume-rejected"))
	handle, err := adapter.Resume(context.Background(), RunInput{Provider: Cursor}, "missing-session", &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if !result.ResumeRejected || result.SemanticActivity || result.Err == nil {
		t.Fatalf("result=%+v", result)
	}
	if !strings.Contains(result.Err.Error(), "session") {
		t.Fatalf("unexpected error: %v", result.Err)
	}
}

func TestJSONLAdapterStopReapsProcessGroup(t *testing.T) {
	adapter := NewJSONLAdapter(Cursor, helperFactory("hang-child"))
	handle, err := adapter.Start(context.Background(), RunInput{Provider: Cursor, Prompt: "wait"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := adapter.Stop(context.Background(), handle); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handle.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("process was not reaped")
	}
	if processGroupAlive(handle.PGID) {
		t.Fatalf("process group %d still alive", handle.PGID)
	}
}
