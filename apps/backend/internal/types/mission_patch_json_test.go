package types

import (
	"encoding/json"
	"testing"
)

func TestAcceptanceEstimateNullIsDistinctFromOmitted(t *testing.T) {
	for _, tt := range []struct {
		body  string
		clear bool
		value *float64
	}{{`{}`, false, nil}, {`{"estimateDays":null}`, true, nil}, {`{"estimateDays":0}`, false, new(float64)}} {
		var input PatchMissionRequest
		if err := json.Unmarshal([]byte(tt.body), &input); err != nil {
			t.Fatal(err)
		}
		if input.ClearEstimate != tt.clear || (input.EstimateDays == nil) != (tt.value == nil) {
			t.Fatalf("estimate contract %s: %+v", tt.body, input)
		}
	}
	var input PatchMissionRequest
	if err := json.Unmarshal([]byte(`{"clearEstimate":true}`), &input); err != nil || input.ClearEstimate {
		t.Fatal("client spoofed server-derived null marker")
	}
	if err := json.Unmarshal([]byte(`{"estimateDays":"1.5"}`), &input); err == nil {
		t.Fatal("string estimate accepted")
	}
}
