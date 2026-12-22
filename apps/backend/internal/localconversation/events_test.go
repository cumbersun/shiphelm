/**
 * @file apps/backend/internal/localconversation/events_test.go
 * @module backend/local-conversation
 * @description TDD 验证 Event 连续水位、payload hash 幂等和 lifecycle/session/terminal 投影。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func event(seq int64, eventType protocol.EventType, name protocol.EventName, data string) protocol.RunEvent {
	return protocol.RunEvent{Seq: seq, EventType: eventType, Name: name, ExecutionBootID: "boot-1", EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(data)}
}

func TestProjectEventBatchAdvancesOnlyContinuousSequence(t *testing.T) {
	projection, err := ProjectEventBatch(Run{Status: RunRunning, PersistedThroughSeq: 2}, []protocol.RunEvent{
		event(4, protocol.EventText, protocol.EventTextDelta, `{"content":"late"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if projection.PersistedThroughSeq != 2 {
		t.Fatalf("ack advanced across gap: %d", projection.PersistedThroughSeq)
	}

	projection, err = ProjectEventBatch(Run{Status: RunDispatched}, []protocol.RunEvent{
		event(1, protocol.EventLifecycle, protocol.EventRunStarted, `{"provider":"codex"}`),
		event(2, protocol.EventProviderSession, protocol.EventProviderSessionUpdated, `{"session_id":"session-1"}`),
		event(3, protocol.EventLifecycle, protocol.EventRunCompleted, `{"exit_code":0,"final_text":"done"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if projection.Status != RunCompleted || projection.PersistedThroughSeq != 3 || projection.ProviderSessionID != "session-1" || projection.FinalText != "done" {
		t.Fatalf("unexpected projection: %+v", projection)
	}
}

func TestProjectEventBatchRejectsStatusJump(t *testing.T) {
	_, err := ProjectEventBatch(Run{Status: RunQueued}, []protocol.RunEvent{
		event(1, protocol.EventLifecycle, protocol.EventRunCompleted, `{"final_text":"bad"}`),
	})
	if !errors.Is(err, ErrInvalidRunTransition) {
		t.Fatalf("error = %v, want invalid transition", err)
	}
}

func TestCanonicalEventHashIsStableAndSensitive(t *testing.T) {
	one := event(1, protocol.EventText, protocol.EventTextDelta, `{"content":"one"}`)
	two := one
	two.Data = json.RawMessage(`{"content":"two"}`)
	if string(EventPayloadSHA256(one)) != string(EventPayloadSHA256(one)) {
		t.Fatal("same event hash must be stable")
	}
	if string(EventPayloadSHA256(one)) == string(EventPayloadSHA256(two)) {
		t.Fatal("different payload must conflict")
	}
}

func TestStoppedRunPreservesPartialReply(t *testing.T) {
	p, err := ProjectEventBatch(Run{Status: RunRunning}, []protocol.RunEvent{event(1, protocol.EventLifecycle, protocol.EventRunStopped, `{"exit_code":-1,"final_text":"partial work"}`)})
	if err != nil || p.Status != RunStopped || p.FinalText != "partial work" {
		t.Fatalf("partial reply lost: %+v err=%v", p, err)
	}
}

func TestFailedRunPreservesPartialReply(t *testing.T) {
	p, err := ProjectEventBatch(Run{Status: RunRunning}, []protocol.RunEvent{event(1, protocol.EventLifecycle, protocol.EventRunFailed, `{"exit_code":-1,"error_code":"provider_process_interrupted","error_message":"signal: terminated","final_text":"partial answer"}`)})
	if err != nil || p.Status != RunFailed || p.FinalText != "partial answer" {
		t.Fatalf("partial reply lost: %+v err=%v", p, err)
	}
}

func TestLegacyHelloPromotedRunCanProjectFirstStartedOnly(t *testing.T) {
	boot := "boot-1"
	run := Run{Status: RunRunning, AcceptedBootID: &boot}
	p, err := ProjectEventBatch(run, []protocol.RunEvent{event(1, protocol.EventLifecycle, protocol.EventRunStarted, `{}`)})
	if err != nil || !p.ProviderShouldLock {
		t.Fatalf("lost first started after hello: %+v %v", p, err)
	}
	started := time.Now()
	run.StartedAt = &started
	if _, err := ProjectEventBatch(run, []protocol.RunEvent{event(1, protocol.EventLifecycle, protocol.EventRunStarted, `{}`)}); err == nil {
		t.Fatal("allowed second start")
	}
	run.StartedAt = nil
	wrong := "other"
	run.AcceptedBootID = &wrong
	if _, err := ProjectEventBatch(run, []protocol.RunEvent{event(1, protocol.EventLifecycle, protocol.EventRunStarted, `{}`)}); err == nil {
		t.Fatal("allowed foreign boot")
	}
}
