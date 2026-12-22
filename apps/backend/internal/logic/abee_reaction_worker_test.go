package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestReactionSettingsRequireExplicitScopedOptIn(t *testing.T) {
	c := config.LarkAbeeConf{MessageReactionsEnabled: true, MessageReactionsChatIDs: []string{"oc_group"}}
	s, err := resolveAbeeReactionSettings("test", "app_dev", c)
	if err != nil || s.limit != 4 || s.maxItems != 100 || s.interval != time.Minute || s.membershipMaxAge != 10*time.Minute {
		t.Fatalf("defaults: %#v %v", s, err)
	}
	for _, mutate := range []func(*config.LarkAbeeConf){func(c *config.LarkAbeeConf) { c.MessageReactionsEnabled = false }, func(c *config.LarkAbeeConf) { c.MessageReactionsMaxItems = 1001 }, func(c *config.LarkAbeeConf) { c.MessageReactionsBatchSize = 17 }, func(c *config.LarkAbeeConf) { c.MessageReactionsPollIntervalSeconds = 1 }} {
		bad := c
		mutate(&bad)
		if _, err := resolveAbeeReactionSettings("test", "app_dev", bad); err == nil {
			t.Fatalf("unsafe settings accepted: %#v", bad)
		}
	}
	c.MessageReactionsChatIDs = nil
	if _, err := resolveAbeeReactionSettings("prod", "app", c); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveAbeeReactionSettings("pre", "app", c); err == nil {
		t.Fatal("pre unpinned")
	}
}

type reactionTickQueue struct {
	reactionReconcileStore
	claim            repo.AbeeReactionClaim
	calls, scheduled int
}

func (q *reactionTickQueue) ScheduleTodoRefreshes(_ context.Context, interval, maxAge time.Duration, days, limit int) (int64, error) {
	q.scheduled++
	if days != 7 || limit != 2 || interval != time.Minute || maxAge != 10*time.Minute {
		panic("compensation contract")
	}
	return 1, nil
}
func (q *reactionTickQueue) Claim(_ context.Context, limit, seconds int) ([]repo.AbeeReactionClaim, error) {
	q.calls++
	if limit != 1 || seconds != 60 {
		panic("claim ahead of processing")
	}
	return []repo.AbeeReactionClaim{q.claim}, nil
}
func TestReactionTickBoundsClaimsAndKeepsPerMessageFailuresIsolated(t *testing.T) {
	r, a, _, c := reactionReconcileFixture()
	q := &reactionTickQueue{claim: c}
	r.store = q
	s := abeeReactionSettings{limit: 2, maxItems: 100, interval: time.Minute, membershipMaxAge: 10 * time.Minute}
	result, err := runAbeeReactionTick(context.Background(), r, q, s)
	if err != nil || result.Applied != 2 || q.calls != 2 || q.scheduled != 1 || a.reads != 2 {
		t.Fatalf("bad tick: %#v %v", result, err)
	}
	a.message.Deleted = true
	result, err = runAbeeReactionTick(context.Background(), r, q, s)
	if err != nil || result.Recalled != 2 || result.Failed != 0 || len(q.retries) != 0 {
		t.Fatalf("message failure halted bounded queue: %#v %v", result, err)
	}
}
