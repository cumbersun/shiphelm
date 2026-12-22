package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryPrefillInventoryFake struct{ candidates []repo.AbeeDailyChatCandidate }

func (f ordinaryPrefillInventoryFake) DailyChatCandidates(context.Context, string, string, time.Time, time.Duration, int) ([]repo.AbeeDailyChatCandidate, bool, error) {
	return f.candidates, true, nil
}

type ordinaryPrefillJobsFake struct {
	enqueued []string
	jobs     []repo.AbeeDailySummaryJob
	cursor   time.Time
	marked   int
	listErr  error
}

func (f *ordinaryPrefillJobsFake) EnqueueOrdinaryDailyChat(_ context.Context, _, _ string, candidate repo.AbeeDailyChatCandidate,
	_, _, _, _ time.Time, _ time.Duration,
) (bool, error) {
	f.enqueued = append(f.enqueued, candidate.ChatID)
	return true, nil
}
func (f *ordinaryPrefillJobsFake) CancelInvalidOrdinaryDailyJobs(context.Context, string, string, time.Duration, ...string) (int64, error) {
	return 0, nil
}
func (f *ordinaryPrefillJobsFake) ListOrdinaryBackfillJobs(context.Context, string, string, []string, int, time.Duration) ([]repo.AbeeDailySummaryJob, error) {
	return f.jobs, f.listErr
}
func (f *ordinaryPrefillJobsFake) OrdinaryThreadCursor(context.Context, repo.AbeeDailySummaryJob) (time.Time, error) {
	return f.cursor, nil
}
func (f *ordinaryPrefillJobsFake) AdvanceOrdinaryThreadCoverage(_ context.Context, _ repo.AbeeDailySummaryJob,
	_, end time.Time, _ []string, _ time.Duration,
) error {
	f.marked++
	f.cursor = end
	return nil
}

func TestOrdinaryDailyPrefillTickOnlyTouchesPinnedUnboundGroups(t *testing.T) {
	now := time.Now().In(abeeDailyZone).Truncate(time.Second)
	yesterday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, abeeDailyZone).AddDate(0, 0, -1)
	joined := yesterday.Add(time.Hour)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_a", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined, WindowEnd: yesterday.AddDate(0, 0, 1)}
	jobs := &ordinaryPrefillJobsFake{jobs: []repo.AbeeDailySummaryJob{job}, cursor: joined}
	inventory := ordinaryPrefillInventoryFake{candidates: []repo.AbeeDailyChatCandidate{
		{ChatID: "oc_a", Scope: "unbound", Generation: 1, JoinedAt: joined},
		{ChatID: "oc_b", Scope: "auto_requirement", Generation: 1, JoinedAt: joined},
		{ChatID: "oc_c", Scope: "unbound", Generation: 1, JoinedAt: joined},
	}}
	reader := &ordinaryBackfillReader{chatID: "oc_a"}
	p := ordinaryDailyPrefillProcessor{environment: "test", appID: "abee-dev", allowedChats: map[string]bool{"oc_a": true, "oc_b": true},
		inventory: inventory, jobs: jobs, history: reader, maxAge: 10 * time.Minute}
	if err := p.tick(context.Background(), now); err != nil || len(jobs.enqueued) != 1 || jobs.enqueued[0] != "oc_a" || jobs.marked != 1 || reader.reads != 1 {
		t.Fatalf("tick enqueued=%v marked=%d reads=%d err=%v", jobs.enqueued, jobs.marked, reader.reads, err)
	}
	jobs.listErr = errors.New("database unavailable")
	if err := p.tick(context.Background(), now); err == nil {
		t.Fatal("prefill list failure was hidden")
	}
}

func TestOrdinaryDailyPrefillConfigRequiresTestAndExplicitGroups(t *testing.T) {
	conf := config.LarkAbeeConf{DailySummaryOrdinaryPrefillEnabled: true, DailySummaryOrdinaryTestChatIDs: []string{"oc_a", "oc_b"}, DailySummarySendTime: "08:30", AppID: "abee-dev"}
	if _, err := validateAbeeOrdinaryPrefillConfig("test", conf); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		env   string
		chats []string
	}{
		{env: "prod", chats: []string{"oc_a"}},
		{env: "test", chats: nil},
		{env: "test", chats: []string{"oc_a", "oc_a"}},
		{env: "test", chats: []string{"bad"}},
	} {
		conf.DailySummaryOrdinaryTestChatIDs = tc.chats
		if _, err := validateAbeeOrdinaryPrefillConfig(tc.env, conf); err == nil {
			t.Fatalf("unsafe prefill config accepted: %+v", tc)
		}
	}
}

var _ AbeeDailyHistoryReader = (*ordinaryBackfillReader)(nil)
