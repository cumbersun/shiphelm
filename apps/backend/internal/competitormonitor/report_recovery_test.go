package competitormonitor

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func postReport(t *testing.T, s *Service, raw []byte, token string, status int) string {
	t.Helper()
	request := httptest.NewRequest("POST", "/internal/v1/competitor-monitor/reports", bytes.NewReader(raw))
	request.Header.Set("X-Service-Token", token)
	response := httptest.NewRecorder()
	s.ReportHTTP(response, request)
	if response.Code != status {
		t.Fatalf("expected HTTP %d, got %d: %s", status, response.Code, response.Body.String())
	}
	if status != 202 && status != 200 {
		return ""
	}
	var receipt struct {
		Data struct {
			ID string `json:"report_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil || receipt.Data.ID == "" {
		t.Fatalf("missing report receipt: %s", response.Body.String())
	}
	return receipt.Data.ID
}

func TestReportHTTPReplayAfterMappingUpgrade(t *testing.T) {
	s, _, _ := testService(t)
	raw := snapshotRequest(t)
	cfg := s.Config()
	s.Config = func() Config { return cfg }
	id := postReport(t, s, raw, "service", 202)
	cfg.Monitors[0].MappingVersion = "1.3.1"
	if got := postReport(t, s, raw, "service", 200); got != id {
		t.Fatalf("replay returned %s, want original %s", got, id)
	}
	postReport(t, s, raw, "invalid", 401)
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(raw, []byte(report.Items[0].Summary), []byte("another valid summary"), 1)
	postReport(t, s, changed, "service", 409)
	newRun := bytes.Replace(raw, []byte(report.RunID), []byte("new-run"), 1)
	postReport(t, s, newRun, "service", 422)
	postReport(t, s, bytes.Replace(newRun, []byte("1.2.0"), []byte("1.3.1"), 1), "service", 202)
	cfg.Monitors[0].SpaceID = uuid.NewString()
	postReport(t, s, raw, "service", 403)
	cfg.Monitors[0].SpaceID = report.RouteSnapshot.SpaceID
	cfg.Monitors[0].CompetitorID = "different"
	postReport(t, s, raw, "service", 403)
	cfg.Monitors = nil
	postReport(t, s, raw, "service", 403)
}

func TestPreparePendingReportsWhenMonitorChanges(t *testing.T) {
	for _, change := range []string{"removed", "space", "competitor"} {
		t.Run(change, func(t *testing.T) {
			s, _, _ := testService(t)
			checkPrepareRecovery(t, s, change, 1)
		})
	}
}

func TestPostgresConcurrentPrepareRecoversReauthorizedReports(t *testing.T) {
	for _, change := range []string{"removed", "space", "competitor"} {
		t.Run(change, func(t *testing.T) {
			cfg := Config{Enabled: true, ServiceToken: "service", Monitors: []Monitor{testMonitor()}}
			s := New(postgresDB(t), func() Config { return cfg }, &fakeMessenger{})
			s.Directory = &fakeDirectory{}
			checkPrepareRecovery(t, s, change, 4)
		})
	}
}

func checkPrepareRecovery(t *testing.T, s *Service, change string, workers int) {
	t.Helper()
	ctx := context.Background()
	cfg := s.Config()
	original := cfg.Monitors[0]
	s.Config = func() Config { return cfg }
	raw := snapshotRequest(t)
	old, _, err := s.Accept(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	current := original
	var next []byte
	switch change {
	case "removed":
		current.ID = uuid.NewString()
		next = bytes.Replace(raw, []byte(original.ID), []byte(current.ID), 1)
	case "space":
		current.SpaceID = uuid.NewString()
		next = bytes.Replace(raw, []byte(original.SpaceID), []byte(current.SpaceID), 1)
	case "competitor":
		current.CompetitorID = "replacement"
		next = bytes.Replace(raw, []byte(original.CompetitorID), []byte(current.CompetitorID), 1)
	}
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	next = bytes.Replace(next, []byte(report.RunID), []byte("next-report"), 1)
	next = bytes.ReplaceAll(next, []byte(report.Items[0].ID), []byte("new-item"))
	cfg.Monitors = []Monitor{current}
	newReport, _, err := s.Accept(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	prepare := func() {
		t.Helper()
		var wg sync.WaitGroup
		for n := 0; n < workers; n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := s.Prepare(ctx); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	assertDelivery := func(id string, expected int64) {
		t.Helper()
		var count int64
		if err := s.DB.Model(&Delivery{}).Where("report_id=? AND state='sent'", id).Count(&count).Error; err != nil || count != expected {
			t.Fatalf("sent deliveries for %s: %d, expected %d (%v)", id, count, expected, err)
		}
	}
	prepare()
	if _, err = s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	assertDelivery(newReport.ID, 1)
	assertDelivery(old.ID, 0)
	var pending StoredReport
	if err := s.DB.First(&pending, "id=?", old.ID).Error; err != nil || pending.Prepared {
		t.Fatalf("old report must remain pending: %v", err)
	}
	cfg.Monitors = []Monitor{original}
	prepare()
	if _, err = s.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	assertDelivery(old.ID, 1)
	prepare()
	var count int64
	if err := s.DB.Model(&Delivery{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("expected two deliveries, got %d (%v)", count, err)
	}
}

func TestReportHTTPAcceptsSkillMappingVersionWithoutNacosPin(t *testing.T) {
	s, _, _ := testService(t)
	cfg := s.Config()
	cfg.Monitors[0].MappingVersion = ""
	s.Config = func() Config { return cfg }

	raw := bytes.Replace(snapshotRequest(t), []byte(`"1.2.0"`), []byte(`"1.3.1"`), 1)
	id := postReport(t, s, raw, "service", 202)
	var saved StoredReport
	if err := s.DB.First(&saved, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal([]byte(saved.Body), &report); err != nil || report.MappingVersion != "1.3.1" {
		t.Fatalf("expected stored Skill mapping version 1.3.1, got %q: %v", report.MappingVersion, err)
	}
}
