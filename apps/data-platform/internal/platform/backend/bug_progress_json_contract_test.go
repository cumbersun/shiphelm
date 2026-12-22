package backend

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

func TestBugProgressJSONContract(t *testing.T) {
	raw, err := os.ReadFile("../../../../../docs/requirements/2026/REQ-5908/contract/bug-progress-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]any{
		"event": &bugv1.Event{}, "context": &bugv1.Context{}, "removedContext": &bugv1.Context{},
		"resultRequest": &bugv1.ResultRequest{}, "dataErrorResult": &bugv1.Result{}, "resultResponse": &bugv1.ResultResponse{},
		"scanRequest": &bugv1.ScanRequest{}, "scanResponse": &bugv1.ScanResponse{}, "emptyScanResponse": &bugv1.ScanResponse{},
	} {
		t.Run(name, func(t *testing.T) {
			decoder := json.NewDecoder(bytes.NewReader(fixtures[name]))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(target); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(target)
			if err != nil {
				t.Fatal(err)
			}
			var expected, got any
			if err := json.Unmarshal(fixtures[name], &expected); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(expected, got) {
				t.Fatalf("wire fields, omission or array shape changed: %s", encoded)
			}
		})
	}
	if _, err := bugv1.DecodeEvent(fixtures["event"]); err != nil {
		t.Fatal(err)
	}
}
