package logic

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryRuntimeStoreSpy struct {
	ordinaryDailyRuntimeStore
	daily             []repo.AbeeDailySummaryJob
	debug             []repo.AbeeDailySummaryJob
	cancelled, listed []string
	claims            int
	scopeErr          bool
}

func (s *ordinaryRuntimeStoreSpy) EnqueueOrdinaryDailyChat(_ context.Context, env, app string, c repo.AbeeDailyChatCandidate, day, start, end, now time.Time, age time.Duration) (bool, error) {
	s.scopeErr = s.scopeErr || env != "test" || app != "app" || age != 5*time.Minute || now.IsZero()
	s.daily = append(s.daily, repo.AbeeDailySummaryJob{ChatID: c.ChatID, GroupScope: c.Scope, MembershipGeneration: c.Generation, LocalDate: day, WindowStart: start, WindowEnd: end})
	return true, nil
}
func (s *ordinaryRuntimeStoreSpy) EnqueueOrdinaryDebugChat(_ context.Context, j repo.AbeeDailySummaryJob, now time.Time, age time.Duration) (bool, error) {
	s.scopeErr = s.scopeErr || j.Environment != "test" || j.AppID != "app" || age != 5*time.Minute || now.IsZero()
	s.debug = append(s.debug, j)
	return true, nil
}
func (s *ordinaryRuntimeStoreSpy) CancelInvalidOrdinaryDailyJobs(_ context.Context, env, app string, age time.Duration, chats ...string) (int64, error) {
	s.scopeErr = s.scopeErr || env != "test" || app != "app" || age != 5*time.Minute
	s.cancelled = append(s.cancelled, chats...)
	return 0, nil
}
func (s *ordinaryRuntimeStoreSpy) ListOrdinaryBackfillJobs(_ context.Context, env, app string, chats []string, limit int, age time.Duration) ([]repo.AbeeDailySummaryJob, error) {
	s.scopeErr = s.scopeErr || env != "test" || app != "app" || age != 5*time.Minute || limit != 1
	s.listed = append(s.listed, chats...)
	return nil, nil
}
func (s *ordinaryRuntimeStoreSpy) ClaimOrdinaryDailyJobs(_ context.Context, env, app string, limit, lease int, age time.Duration) ([]repo.AbeeDailySummaryJob, error) {
	s.scopeErr = s.scopeErr || env != "test" || app != "app" || limit != 1 || lease != abeeDailyClaimLeaseSecond || age != 5*time.Minute
	s.claims++
	return nil, nil
}

type ordinaryRuntimeUnavailableInventory struct {
	fresh bool
	err   error
}

func (f ordinaryRuntimeUnavailableInventory) DailyChatCandidates(context.Context, string, string, time.Time, time.Duration, int) ([]repo.AbeeDailyChatCandidate, bool, error) {
	return nil, f.fresh, f.err
}

func ordinaryRuntimeFixture(candidates []repo.AbeeDailyChatCandidate, c config.LarkAbeeConf) (ordinaryDailyRuntime, *ordinaryRuntimeStoreSpy) {
	s := &ordinaryRuntimeStoreSpy{}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", formalTestChatID: "oc_target", ordinaryMaxAge: 5 * time.Minute}
	return ordinaryDailyRuntime{processor: p, store: s, inventory: ordinaryPrefillInventoryFake{candidates: candidates}, conf: c, gate: make(chan struct{}, 1)}, s
}
func assertOrdinaryRuntimeScope(t *testing.T, s *ordinaryRuntimeStoreSpy) {
	t.Helper()
	if s.scopeErr || !reflect.DeepEqual(s.cancelled, []string{"oc_target"}) || !reflect.DeepEqual(s.listed, []string{"oc_target"}) || s.claims != 1 {
		t.Fatalf("runtime scope: invalid=%v cancel=%v list=%v claims=%d", s.scopeErr, s.cancelled, s.listed, s.claims)
	}
}

func TestAbeeOrdinaryRuntimeFormalEnqueuesOnlyInsideUTC8Window(t *testing.T) {
	day := time.Date(2026, 10, 22, 0, 0, 0, 0, abeeDailyZone)
	candidate := repo.AbeeDailyChatCandidate{ChatID: "oc_target", Scope: "unbound", Generation: 3, JoinedAt: day.Add(-time.Hour)}
	for _, tc := range []struct {
		name   string
		offset time.Duration
		want   int
	}{{"before", 6*time.Hour - time.Second, 0}, {"start", 6 * time.Hour, 1}, {"last_second", 8*time.Hour - time.Second, 1}, {"end", 8 * time.Hour, 0}, {"late", 10 * time.Hour, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			r, s := ordinaryRuntimeFixture([]repo.AbeeDailyChatCandidate{candidate}, config.LarkAbeeConf{})
			if err := r.tick(context.Background(), day.Add(tc.offset).UTC()); err != nil {
				t.Fatal(err)
			}
			if len(s.daily) != tc.want || len(s.debug) != 0 {
				t.Fatalf("daily=%d debug=%d want=%d", len(s.daily), len(s.debug), tc.want)
			}
			assertOrdinaryRuntimeScope(t, s)
			if tc.want == 1 {
				j := s.daily[0]
				if j.ChatID != candidate.ChatID || j.MembershipGeneration != 3 || !j.WindowStart.Equal(day.AddDate(0, 0, -1)) || !j.WindowEnd.Equal(day) || !j.LocalDate.Equal(j.WindowStart) {
					t.Fatalf("wrong natural-day job: %+v", j)
				}
			}
		})
	}
}

func TestAbeeOrdinaryRuntimeOnlyPinnedUnboundPreviousDayMembers(t *testing.T) {
	day := time.Date(2026, 10, 22, 0, 0, 0, 0, abeeDailyZone)
	for _, tc := range []struct {
		name, chat, scope string
		joined            time.Time
		want              int
	}{{"allowed", "oc_target", "unbound", day.Add(-time.Second), 1}, {"foreign", "oc_other", "unbound", day.Add(-time.Hour), 0}, {"auto", "oc_target", "auto_requirement", day.Add(-time.Hour), 0}, {"manual_binding", "oc_target", "other_binding", day.Add(-time.Hour), 0}, {"joined_today", "oc_target", "unbound", day, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			r, s := ordinaryRuntimeFixture([]repo.AbeeDailyChatCandidate{{ChatID: tc.chat, Scope: tc.scope, Generation: 2, JoinedAt: tc.joined}}, config.LarkAbeeConf{})
			if err := r.tick(context.Background(), day.Add(7*time.Hour)); err != nil {
				t.Fatal(err)
			}
			if len(s.daily) != tc.want {
				t.Fatalf("enqueued %d want %d", len(s.daily), tc.want)
			}
			assertOrdinaryRuntimeScope(t, s)
		})
	}
}

func TestAbeeOrdinaryRuntimeDebugStopsNewEnqueueAtDueButKeepsClaiming(t *testing.T) {
	day := time.Date(2026, 10, 22, 0, 0, 0, 0, abeeDailyZone)
	start, end := day.Add(7*time.Hour), day.Add(7*time.Hour+5*time.Minute)
	joined := start.Add(-time.Hour)
	conf := config.LarkAbeeConf{DailySummaryDebugEnabled: true, DailySummaryDebugWindowStart: start.Format(time.RFC3339), DailySummaryDebugWindowEnd: end.Format(time.RFC3339), DailySummaryDebugRunID: "ordinary-run", DailySummarySendTime: "08:30"}
	for _, tc := range []struct {
		name string
		at   time.Time
		want int
	}{{"unfinished", end.Add(-time.Second), 0}, {"window_closed", end, 1}, {"before_due", day.Add(8*time.Hour + 30*time.Minute - time.Second), 1}, {"at_due", day.Add(8*time.Hour + 30*time.Minute), 0}, {"restart_after_due", day.Add(9 * time.Hour), 0}} {
		t.Run(tc.name, func(t *testing.T) {
			r, s := ordinaryRuntimeFixture([]repo.AbeeDailyChatCandidate{{ChatID: "oc_target", Scope: "unbound", Generation: 4, JoinedAt: joined}}, conf)
			if err := r.tick(context.Background(), tc.at); err != nil {
				t.Fatal(err)
			}
			if len(s.debug) != tc.want || len(s.daily) != 0 {
				t.Fatalf("debug=%d daily=%d want=%d", len(s.debug), len(s.daily), tc.want)
			}
			assertOrdinaryRuntimeScope(t, s)
			if tc.want == 1 {
				j := s.debug[0]
				if j.RunKind != "debug" || j.DebugRunID != "ordinary-run" || j.ChatID != "oc_target" || j.GroupScope != "unbound" || j.MembershipGeneration != 4 || j.MembershipJoinedAt == nil || !j.MembershipJoinedAt.Equal(joined) || !j.WindowStart.Equal(start) || !j.WindowEnd.Equal(end) {
					t.Fatalf("campaign scope changed: %+v", j)
				}
			}
		})
	}
}

func TestAbeeOrdinaryRuntimeUnknownMembershipCannotCancelOrClaim(t *testing.T) {
	for _, tc := range []struct {
		name      string
		inventory ordinaryRuntimeUnavailableInventory
	}{{"refresh_failed", ordinaryRuntimeUnavailableInventory{fresh: true, err: errors.New("refresh unavailable")}}, {"stale", ordinaryRuntimeUnavailableInventory{fresh: false}}} {
		t.Run(tc.name, func(t *testing.T) {
			r, s := ordinaryRuntimeFixture(nil, config.LarkAbeeConf{})
			r.inventory = tc.inventory
			if err := r.tick(context.Background(), time.Now()); err == nil {
				t.Fatal("unknown membership accepted")
			}
			if len(s.cancelled) != 0 || len(s.listed) != 0 || s.claims != 0 || len(s.daily) != 0 || len(s.debug) != 0 {
				t.Fatalf("unknown inventory mutated queues: %+v", s)
			}
		})
	}
}
