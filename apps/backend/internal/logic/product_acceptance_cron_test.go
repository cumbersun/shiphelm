package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"testing"
	"time"
)

func TestAcceptanceTestBenchCronClock(t *testing.T) {
	for _, tc := range []struct{ date, schedule, want string }{
		{"2026-11-02", "30 18 * * 1", "2026-11-02T10:30:00Z"},
		{"2026-11-08", "0 0 * * 7", "2026-11-07T16:00:00Z"},
		{"2026-11-02", "0 0 * * MON", "2026-11-01T16:00:00Z"},
	} {
		got, err := testBenchScheduledAt(tc.date, tc.schedule)
		if err != nil || got.UTC().Format(time.RFC3339) != tc.want {
			t.Errorf("%+v: %v %v", tc, got, err)
		}
	}
	if _, err := testBenchScheduledAt("2026-11-06", "30 18 * * 1"); err == nil {
		t.Fatal("wrong weekday accepted")
	}
}

func TestAcceptanceTestBenchCronSettingsContract(t *testing.T) {
	service := newMissionDeleteService(t, nil, "11111111-1111-4111-8111-111111111111", nil)
	service.svcCtx.Config.LarkNotify.BoardBaseURL = "https://codrive.test"
	service.svcCtx.Config.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{TestBenchEnabled: true, SpaceIDs: []string{"82bc37e3-5f27-43aa-9b42-834bc46c3501"}, InitialWeekStart: "2026-11-02", Schedule: "30 18 * * 1"}
	settings, err := service.AcceptanceTestBenchSettings()
	if err != nil || !settings.Ready {
		t.Fatal(settings, err)
	}
	date, err := time.Parse("2006-01-02", settings.NextScheduledDate)
	if err != nil || date.Weekday() != time.Monday {
		t.Fatal(settings, err)
	}
	body, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(body, &wire); err != nil || wire["nextScheduledDate"] != settings.NextScheduledDate || wire["schedule"] != "30 18 * * 1" {
		t.Fatal(string(body), err)
	}
}
