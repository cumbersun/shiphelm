package protocol

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestResultChunksWireContract(t *testing.T) {
	for _, name := range []EventName{EventRunCompleted, EventRunFailed, EventRunStopped} {
		for _, text := range []string{"small", strings.Repeat("中文🙂\x00\"<&>\n", 70000)} {
			data, _ := json.Marshal(map[string]any{"final_text": text, "exit_code": -1, "error_code": "provider_failed"})
			original := RunEvent{Seq: 12, EventType: EventLifecycle, Name: name, Data: data, ExecutionBootID: "boot", EmittedAt: RFC3339Time{Time: time.Now().UTC()}}
			events, err := ExpandTerminal(original)
			if err != nil {
				t.Fatal(err)
			}
			if len(text) < 100 && (len(events) != 1 || string(events[0].Data) != string(data)) {
				t.Fatal("legacy format changed")
			}
			var answer strings.Builder
			for i, event := range events {
				if err := ValidateRunEvents([]RunEvent{event}); err != nil {
					t.Fatal(err)
				}
				if event.Seq != original.Seq+int64(i) {
					t.Fatal("sequence gap")
				}
				if event.Name == EventResultChunk {
					var c ResultChunk
					json.Unmarshal(event.Data, &c)
					answer.WriteString(c.Content)
				}
			}
			last := events[len(events)-1]
			if last.Name != name {
				t.Fatal("outcome changed")
			}
			if len(events) > 1 && answer.String() != text {
				t.Fatal("text changed")
			}
		}
	}
}
