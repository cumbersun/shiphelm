package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCursorPermissionCapabilityWire(t *testing.T) {
	var report CapabilityReportPayload
	if err := json.Unmarshal([]byte(`{"providers":[{"provider":"cursor","available":true,"permission_modes":["ask","auto","full"]}]}`), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Providers) != 1 || !reflect.DeepEqual(report.Providers[0].PermissionModes, []string{"ask", "auto", "full"}) {
		t.Fatalf("lost modes: %+v", report)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip CapabilityReportPayload
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(roundTrip.Providers, report.Providers) {
		t.Fatal("capability changed across wire")
	}
	var legacy ProviderCapability
	if err := json.Unmarshal([]byte(`{"provider":"cursor","available":true}`), &legacy); err != nil || len(legacy.PermissionModes) != 0 {
		t.Fatalf("legacy advertises unsupported modes: %+v", legacy)
	}
}
