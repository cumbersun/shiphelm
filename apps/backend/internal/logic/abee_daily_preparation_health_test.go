package logic

import (
	"bytes"
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/logx"
	"strings"
	"testing"
	"time"
)

type dailyPreparationReaderFake struct{ calls int }

func (f *dailyPreparationReaderFake) AutoFailures(context.Context, time.Time, time.Time, time.Time) ([]repo.AbeeDailyPreparationFailure, error) {
	f.calls++
	return []repo.AbeeDailyPreparationFailure{{ChatID: "oc_missing", Code: "DAILY_JOB_MISSING"}, {ChatID: "oc_pending", JobID: "job-coordinate", Code: "DAILY_DRAFT_NOT_READY"}}, nil
}
func (f *dailyPreparationReaderFake) OrdinaryFailures(context.Context, repo.AbeeDailyChatCandidate, time.Time, time.Time, time.Time) ([]repo.AbeeDailyPreparationFailure, error) {
	f.calls++
	return []repo.AbeeDailyPreparationFailure{{ChatID: "oc_ordinary", Code: "DAILY_JOB_MISSING"}}, nil
}
func TestDailyPreparationAt0815ReportsStageFailuresAndNeverWaitsQuietly(t *testing.T) {
	var logs bytes.Buffer
	old := logx.Reset()
	logx.SetWriter(logx.NewWriter(&logs))
	defer logx.SetWriter(old)
	reader := &dailyPreparationReaderFake{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{}, preparationHealth: reader}
	cutoff := time.Date(2026, 10, 21, 8, 15, 0, 0, abeeDailyZone)
	p.observePreparationDeadline(context.Background(), cutoff.Add(-time.Second), nil)
	if reader.calls != 0 {
		t.Fatal("premature deadline check")
	}
	spy := &dailyJobEnqueuerSpy{}
	if count, err := ScheduleAbeeDailySummaryJobs(context.Background(), spy, "test", "app", cutoff); err != nil || count != 0 || spy.calls != 0 {
		t.Fatal("08:15 missed job was retroactively enqueued")
	}
	p.observePreparationDeadline(context.Background(), cutoff, nil)
	p.observePreparationDeadline(context.Background(), cutoff.Add(time.Minute), nil)
	for _, code := range []string{"DAILY_JOB_MISSING", "DAILY_DRAFT_NOT_READY"} {
		if strings.Count(logs.String(), code) != 1 {
			t.Fatal("missing or repeated stage failure report", code)
		}
	}
	if !strings.Contains(logs.String(), "stage failed") || !strings.Contains(logs.String(), "job-coordinate") {
		t.Fatal("explicit phase failure coordinates missing")
	}
	p.observePreparationDeadline(context.Background(), cutoff, &repo.AbeeDailyChatCandidate{ChatID: "oc_ordinary"})
	if strings.Count(logs.String(), "oc_ordinary") != 1 {
		t.Fatal("ordinary group missing-job failure not reported")
	}
	p.queuedDebug = true
	p.observePreparationDeadline(context.Background(), cutoff, nil)
	if reader.calls != 3 {
		t.Fatal("short debug window entered formal deadline monitor")
	}
}
