package config

import (
	"errors"
	"testing"
	"time"
)

func TestValidateHotReloadRejectsEmptyName(t *testing.T) {
	if err := ValidateHotReload(&Config{}); err == nil {
		t.Fatal("empty nacos payload should be rejected and the previous config kept")
	}
	if err := ValidateHotReload(nil); err == nil {
		t.Fatal("nil config should be rejected")
	}
}

func TestNacosHotReloadPublishesLatestSnapshotOnFirstPoll(t *testing.T) {
	// Service creation already took a startup copy. The source changes before
	// hot-reload polling starts; reading a new baseline must not consume it.
	var live Config
	live.Mode = "dev"
	live.Auth = AuthConfig{DisableMiddleware: true, HookUserId: "test-user"}
	live.Name = "acceptance-reload-test"
	live.ProductAcceptanceReview = ProductAcceptanceReviewConf{Schedule: "17:00"}
	latest := live
	latest.ProductAcceptanceReview = ProductAcceptanceReviewConf{Enabled: true, Schedule: "18:00", LeaderBusinesses: map[string][]string{"leader-new": {"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}}}
	latest.ProductAcceptanceReview.TemplateKeys = []string{"new_prd", "new_prd_2"}
	latest.ProductAcceptanceReview.AlertRecipientUserKey = "updated-alert-recipient"
	latest.ProductAcceptanceReview.ExcludedBusinesses = BusinessScopeConf{Level1IDs: []string{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}}
	latest.ProductAcceptanceReview.SkipLeaderBusinesses = BusinessScopeConf{Level2IDs: []string{"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}}
	ticks := make(chan time.Time, 1)
	ticks <- time.Time{}
	close(ticks)
	applied := 0
	runNacosHotReload(func(next *Config) { live = *next; applied++ }, func() (*Config, error) { copy := latest; return &copy, nil }, ticks)
	if len(live.ProductAcceptanceReview.ExcludedBusinesses.Level1IDs) != 1 || len(live.ProductAcceptanceReview.SkipLeaderBusinesses.Level2IDs) != 1 {
		t.Fatal("Nacos reload dropped business scope rules")
	}
	if len(live.ProductAcceptanceReview.TemplateKeys) != 2 {
		t.Fatal("Nacos reload dropped template keys")
	}
	if applied != 1 || live.ProductAcceptanceReview.Schedule != "18:00" || !live.ProductAcceptanceReview.Enabled || len(live.ProductAcceptanceReview.LeaderBusinesses["leader-new"]) != 1 || live.ProductAcceptanceReview.AlertRecipientUserKey != "updated-alert-recipient" {
		t.Fatalf("latest acceptance configuration was lost before first poll: callbacks=%d live=%+v", applied, live.ProductAcceptanceReview)
	}
}

func TestNacosHotReloadKeepsValidConfigAndDeliversRepairsOnce(t *testing.T) {
	var first Config
	first.Mode = "dev"
	first.Auth = AuthConfig{DisableMiddleware: true, HookUserId: "test-user"}
	first.Name = "acceptance-reload-test"
	first.ProductAcceptanceReview = ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00"}
	malformedTime := first
	malformedTime.ProductAcceptanceReview.Schedule = "24:00"
	conflictingLeader := first
	conflictingLeader.ProductAcceptanceReview.LeaderBusinesses = map[string][]string{"one": {"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}, "two": {"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}}
	repaired := first
	repaired.ProductAcceptanceReview.Schedule = "18:00"
	repaired.ProductAcceptanceReview.LeaderBusinesses = map[string][]string{"new-leader": {"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}}
	disabled := repaired
	disabled.ProductAcceptanceReview.Enabled = false
	records := []struct {
		value Config
		err   error
	}{{value: first}, {value: malformedTime}, {value: conflictingLeader}, {err: errors.New("source read failed")}, {value: repaired}, {value: repaired}, {value: disabled}}
	ticks := make(chan time.Time, len(records))
	for range records {
		ticks <- time.Time{}
	}
	close(ticks)
	index := 0
	var published []ProductAcceptanceReviewConf
	runNacosHotReload(func(next *Config) {
		snapshot, err := next.ProductAcceptanceReview.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		published = append(published, snapshot)
	}, func() (*Config, error) {
		if index == 4 && (len(published) != 1 || published[0].Schedule != "17:00") {
			t.Fatalf("invalid or failed read replaced valid snapshot: %+v", published)
		}
		record := records[index]
		index++
		copy := record.value
		return &copy, record.err
	}, ticks)
	if index != len(records) || len(published) != 3 || published[1].Schedule != "18:00" || len(published[1].LeaderBusinesses["new-leader"]) != 1 || published[2].Enabled {
		t.Fatalf("invalid delivery order or duplicate callback: %+v", published)
	}
	if published[0].Schedule != "17:00" || len(published[0].LeaderBusinesses) != 0 {
		t.Fatalf("replacement mutated prior snapshot: %+v", published[0])
	}
}

// Publishing validates syntax, not live user/business existence or database
// availability. Semantic resolution belongs to the later batch transaction.
func TestAcceptanceHotReloadDoesNotResolveDatabaseOrPeople(t *testing.T) {
	for _, declared := range []bool{false, true} {
		name := "database not configured"
		if declared {
			name = "database configured without a client"
		}
		t.Run(name, func(t *testing.T) {
			var c Config
			c.Mode = "dev"
			c.Auth = AuthConfig{DisableMiddleware: true, HookUserId: "test-user"}
			c.Name = "acceptance-format-only"
			if declared {
				c.Databases = map[string]PGConf{DefaultDBKey: {Sources: []PGSource{{Path: "/nonexistent/acceptance-test-postgres-socket", Dbname: "fixture", Username: "fixture"}}}}
			}
			c.ProductAcceptanceReview = ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00", LeaderBusinesses: map[string][]string{"unresolved-old-key": {"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}}}
			next := c
			next.ProductAcceptanceReview = ProductAcceptanceReviewConf{Enabled: true, Schedule: "18:00", LeaderBusinesses: map[string][]string{"unresolved-new-key": {"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}}}
			source := []Config{c, next}
			ticks := make(chan time.Time, len(source))
			for range source {
				ticks <- time.Time{}
			}
			close(ticks)
			index := 0
			var delivered []ProductAcceptanceReviewConf
			runNacosHotReload(func(value *Config) {
				snapshot, err := value.ProductAcceptanceReview.Snapshot()
				if err != nil {
					t.Fatal(err)
				}
				delivered = append(delivered, snapshot)
			}, func() (*Config, error) {
				value := source[index]
				index++
				return &value, nil
			}, ticks)
			if index != 2 || len(delivered) != 2 || delivered[1].Schedule != "18:00" || len(delivered[1].LeaderBusinesses["unresolved-new-key"]) != 1 || len(delivered[1].LeaderBusinesses["unresolved-old-key"]) != 0 {
				t.Fatalf("format-valid publication incorrectly depended on live identities/database: %+v", delivered)
			}
		})
	}
}
