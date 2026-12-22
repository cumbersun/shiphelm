package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

const CapabilityResultChunks = "result_chunks_v1"
const EventResultChunk EventName = "result.chunk"
const EventResult EventType = "result"

// Even six-byte JSON escapes leave room for the event envelope.
const ResultChunkBytes = 48 << 10

type FinalTextRef struct {
	FirstSeq int64  `json:"first_seq"`
	Count    int    `json:"count"`
	Bytes    int    `json:"bytes"`
	SHA256   string `json:"sha256"`
}
type ResultChunk struct {
	Index   int    `json:"index"`
	SHA256  string `json:"sha256"`
	Content string `json:"content"`
}

func TerminalEvent(name EventName) bool {
	return name == EventRunCompleted || name == EventRunFailed || name == EventRunStopped
}

// ExpandTerminal preserves small legacy events. Large results are stored as
// dedicated events, never text.delta, followed by a verifiable final reference.
func ExpandTerminal(event RunEvent) ([]RunEvent, error) {
	if err := ValidateRunEvents([]RunEvent{event}); err == nil {
		return []RunEvent{event}, nil
	}
	if !TerminalEvent(event.Name) {
		return nil, errors.New("oversized event is not a terminal result")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(event.Data, &fields); err != nil {
		return nil, err
	}
	var text string
	if err := json.Unmarshal(fields["final_text"], &text); err != nil {
		return nil, err
	}
	if !utf8.ValidString(text) {
		return nil, errors.New("invalid UTF-8 result")
	}
	hash := sha256.Sum256([]byte(text))
	digest := hex.EncodeToString(hash[:])
	chunks := []RunEvent{}
	for start := 0; start < len(text); {
		end := min(start+ResultChunkBytes, len(text))
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end--
		}
		data, _ := json.Marshal(ResultChunk{Index: len(chunks), SHA256: digest, Content: text[start:end]})
		chunk := event
		chunk.Seq = event.Seq + int64(len(chunks))
		chunk.EventType = EventResult
		chunk.Name = EventResultChunk
		chunk.Data = data
		if err := ValidateRunEvents([]RunEvent{chunk}); err != nil {
			return nil, err
		}
		chunks = append(chunks, chunk)
		start = end
	}
	if len(chunks) == 0 {
		return nil, errors.New("oversized terminal metadata")
	}
	ref := FinalTextRef{FirstSeq: event.Seq, Count: len(chunks), Bytes: len(text), SHA256: digest}
	delete(fields, "final_text")
	fields["final_text_ref"], _ = json.Marshal(ref)
	event.Data, _ = json.Marshal(fields)
	event.Seq += int64(len(chunks))
	if err := ValidateRunEvents([]RunEvent{event}); err != nil {
		return nil, errors.New("oversized terminal metadata")
	}
	return append(chunks, event), nil
}
