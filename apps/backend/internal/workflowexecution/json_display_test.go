package workflowexecution

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestJSONResultPresentationRemainsOrdinaryData(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","required":["display","entries"],"properties":{"display":{"type":"object","required":["mode","listField","titleField","showRaw"],"properties":{"mode":{"type":"string","enum":["LIST"]},"listField":{"type":"string","enum":["entries"]},"titleField":{"type":"string","enum":["caption"]},"showRaw":{"type":"boolean","enum":[false]}},"additionalProperties":false},"entries":{"type":"array","items":{"type":"object","required":["caption"],"properties":{"caption":{"type":"string"}}}}},"additionalProperties":false}`)
	decl := OutputDeclaration{ID: "result", Type: "JSON", JSONSchema: schema}
	for _, tc := range []struct{ name, data, want string }{
		{"generic list", `{"display":{"mode":"LIST","listField":"entries","titleField":"caption","showRaw":false},"entries":[{"caption":"任意业务"}]}`, "SUCCEEDED"},
		{"empty list", `{"display":{"mode":"LIST","listField":"entries","titleField":"caption","showRaw":false},"entries":[]}`, "SUCCEEDED"},
		{"invalid display", `{"display":{"mode":"HTML","listField":"entries","titleField":"caption","showRaw":false},"entries":[]}`, "FAILED"},
		{"missing display", `{"entries":[]}`, "FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"result","type":"JSON","data":` + tc.data + `}]}` + "\n```"
			got, status := ParseDocumentResult(reply, "i", "s", 1, []OutputDeclaration{decl})
			if status != tc.want {
				t.Fatalf("status=%s want=%s", status, tc.want)
			}
			if status == "SUCCEEDED" {
				if len(got) != 1 {
					t.Fatalf("outputs=%d", len(got))
				}
				var expected, actual any
				if err := json.Unmarshal([]byte(tc.data), &expected); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(got[0].Data, &actual); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(expected, actual) {
					t.Fatal("result data or presentation changed during reception")
				}
			}
		})
	}
}
