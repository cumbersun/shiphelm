package logic

import (
	"encoding/json"
	"testing"
)

func TestAcceptanceTestBenchCapabilityRequiresFlagInEveryMode(t *testing.T) {
	for _, tc := range []struct {
		mode                 string
		enabled, admin, want bool
	}{
		{"test", true, true, true}, {"test", false, true, false}, {"prod", true, true, true}, {"production", true, true, true}, {"pre", true, true, true}, {"dev", true, true, true}, {"test", true, false, true}, {"pro", true, true, true}, {"prod", false, true, false}, {"prod", true, false, true}, {"custom", true, true, true}, {"", true, true, true},
	} {
		t.Run(tc.mode+map[bool]string{true: "-on", false: "-off"}[tc.enabled]+map[bool]string{true: "-admin", false: "-user"}[tc.admin], func(t *testing.T) {
			service := newMissionDeleteService(t, nil, "11111111-1111-1111-1111-111111111111", map[string]interface{}{"is_system_admin": tc.admin})
			raw, _ := json.Marshal(map[string]any{"Mode": tc.mode, "ProductAcceptanceReview": map[string]any{"TestBenchEnabled": tc.enabled}})
			if err := json.Unmarshal(raw, &service.svcCtx.Config); err != nil {
				t.Fatal(err)
			}
			data, err := service.AcceptanceCapabilities()
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(data)
			var fields map[string]any
			json.Unmarshal(body, &fields)
			if got := fields["canTest"] == true; got != tc.want {
				t.Fatalf("canTest=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestAcceptanceTestBenchFridayClock(t *testing.T) {
	for _, tc := range []struct {
		date, clock string
		valid       bool
	}{
		{"2026-11-06", "17:00", true}, {"2026-11-05", "17:00", false}, {"2026-11-06", "24:00", false}, {"2026-02-30", "17:00", false},
	} {
		at, err := testBenchScheduledAt(tc.date, tc.clock)
		if (err == nil) != tc.valid {
			t.Fatalf("%+v %v", tc, err)
		}
		if tc.valid && at.UTC().Format("2006-01-02 15:04") != "2026-11-06 09:00" {
			t.Fatal("not Shanghai time", at)
		}
	}
}
