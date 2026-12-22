/**
 * @file apps/backend/internal/localconversation/events.go
 * @module backend/local-conversation
 * @description 计算 run_id+seq Event 的稳定 hash、连续 ACK 水位及 Run/Session/terminal 投影。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

type EventProjection struct {
	startProjected         bool
	FinalTextRef           *protocol.FinalTextRef
	FinalEventSeq          int64
	legacyUnprojectedStart bool
	executionBootID        string
	Status                 RunStatus
	PersistedThroughSeq    int64
	ProviderSessionID      string
	FinalText              string
	ExitCode               *int
	ErrorCode              string
	ErrorMessage           string
	AcceptedBootID         string
	Usage                  json.RawMessage
	ProviderShouldLock     bool
}

func EventPayloadSHA256(event protocol.RunEvent) []byte {
	data, err := json.Marshal(event)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(data)
	return sum[:]
}

func ProjectEventBatch(run Run, events []protocol.RunEvent) (EventProjection, error) {
	projection := EventProjection{Status: run.Status, PersistedThroughSeq: run.PersistedThroughSeq, startProjected: run.StartedAt != nil,
		legacyUnprojectedStart: run.StartedAt == nil && (run.Status == RunRunning || run.Status == RunRunningUnconfirmed)}
	if run.AcceptedBootID != nil {
		projection.executionBootID = *run.AcceptedBootID
	}
	for _, event := range events {
		if event.Seq <= projection.PersistedThroughSeq {
			continue
		}
		if event.Seq != projection.PersistedThroughSeq+1 {
			break
		}
		if err := applyEventProjection(&projection, event); err != nil {
			return EventProjection{}, err
		}
		projection.PersistedThroughSeq = event.Seq
	}
	return projection, nil
}

func applyEventProjection(projection *EventProjection, event protocol.RunEvent) error {
	if protocol.TerminalEvent(event.Name) {
		var result struct {
			Ref  *protocol.FinalTextRef `json:"final_text_ref"`
			Text *string                `json:"final_text"`
		}
		if err := decodeEventData(event, &result); err != nil {
			return err
		}
		if result.Ref != nil && result.Text != nil {
			return fmt.Errorf("ambiguous final text")
		}
		projection.FinalTextRef = result.Ref
		projection.FinalEventSeq = event.Seq
	}
	if event.Name == protocol.EventResultChunk {
		var chunk protocol.ResultChunk
		if err := decodeEventData(event, &chunk); err != nil {
			return err
		}
		if projection.Status.Terminal() || chunk.Index < 0 || len(chunk.SHA256) != 64 || len(chunk.Content) == 0 || len(chunk.Content) > protocol.ResultChunkBytes {
			return fmt.Errorf("invalid result chunk")
		}
	}
	switch event.Name {
	case protocol.EventRunStarted:
		if projection.startProjected {
			return fmt.Errorf("run already started: %w", ErrInvalidRunTransition)
		}
		projection.startProjected = true
		if projection.Status == RunRunning || projection.Status == RunRunningUnconfirmed {
			if !projection.legacyUnprojectedStart || projection.executionBootID == "" || projection.executionBootID != event.ExecutionBootID {
				return fmt.Errorf("started does not match legacy execution: %w", ErrInvalidRunTransition)
			}
		} else if err := ValidateTransition(projection.Status, RunRunning); err != nil {
			return err
		}
		projection.legacyUnprojectedStart = false
		projection.Status = RunRunning
		projection.AcceptedBootID = event.ExecutionBootID
		projection.ProviderShouldLock = true
	case protocol.EventRunStopping:
		if err := ValidateTransition(projection.Status, RunStopping); err != nil {
			return err
		}
		projection.Status = RunStopping
	case protocol.EventRunCompleted:
		if err := ValidateTransition(projection.Status, RunCompleted); err != nil {
			return err
		}
		var data struct {
			ExitCode  *int   `json:"exit_code"`
			FinalText string `json:"final_text"`
		}
		if err := decodeEventData(event, &data); err != nil {
			return err
		}
		projection.Status, projection.ExitCode, projection.FinalText = RunCompleted, data.ExitCode, data.FinalText
	case protocol.EventRunFailed:
		if err := ValidateTransition(projection.Status, RunFailed); err != nil {
			return err
		}
		var data struct {
			ExitCode     *int   `json:"exit_code"`
			FinalText    string `json:"final_text"`
			ErrorCode    string `json:"error_code"`
			ErrorMessage string `json:"error_message"`
		}
		if err := decodeEventData(event, &data); err != nil {
			return err
		}
		projection.Status, projection.ExitCode, projection.FinalText = RunFailed, data.ExitCode, data.FinalText
		projection.ErrorCode, projection.ErrorMessage = data.ErrorCode, data.ErrorMessage
	case protocol.EventRunStopped:
		if err := ValidateTransition(projection.Status, RunStopped); err != nil {
			return err
		}
		var data struct {
			ExitCode  *int   `json:"exit_code"`
			FinalText string `json:"final_text"`
		}
		if err := decodeEventData(event, &data); err != nil {
			return err
		}
		projection.Status, projection.ExitCode, projection.FinalText = RunStopped, data.ExitCode, data.FinalText
	case protocol.EventProviderSessionUpdated:
		var data struct {
			SessionID string `json:"session_id"`
		}
		if err := decodeEventData(event, &data); err != nil {
			return err
		}
		if data.SessionID == "" {
			return fmt.Errorf("provider session id is empty")
		}
		projection.ProviderSessionID = data.SessionID
	case protocol.EventUsageUpdated:
		projection.Usage = append(json.RawMessage(nil), event.Data...)
	}
	return nil
}

func decodeEventData(event protocol.RunEvent, target any) error {
	if err := json.Unmarshal(event.Data, target); err != nil {
		return fmt.Errorf("decode %s event data: %w", event.Name, err)
	}
	return nil
}
