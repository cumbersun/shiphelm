package svc

import (
	"fmt"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

// Both publishers and readers use production configuration methods. Published
// maps remain read-only; each reader may normalize its own batch snapshot.
func TestAcceptanceLiveConfigConcurrentPublicationIsWhole(t *testing.T) {
	const businessA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const businessB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	makeConfig := func(second bool) *config.Config {
		c := &config.Config{}
		c.Name = "acceptance-live-publication"
		if second {
			c.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: false, Schedule: "18:00", LeaderBusinesses: map[string][]string{"second": {businessB}}}
		} else {
			c.ProductAcceptanceReview = config.ProductAcceptanceReviewConf{Enabled: true, Schedule: "17:00", LeaderBusinesses: map[string][]string{" first ": {businessA, businessA}}}
		}
		business := businessA
		if second {
			business = businessB
		}
		c.ProductAcceptanceReview.TemplateKeys = []string{business}
		c.ProductAcceptanceReview.ExcludedBusinesses = config.BusinessScopeConf{Level1IDs: []string{business}}
		c.ProductAcceptanceReview.SkipLeaderBusinesses = config.BusinessScopeConf{Level2IDs: []string{business}}
		return c
	}
	first, second := makeConfig(false), makeConfig(true)
	s := &ServiceContext{Config: *first}
	old := s.ConfPtr()
	var wg sync.WaitGroup
	start := make(chan struct{})
	errors := make(chan error, 8)
	for reader := 0; reader < 8; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 500; i++ {
				current := s.ConfPtr()
				snapshot, err := current.ProductAcceptanceReview.Snapshot()
				if err != nil {
					errors <- err
					return
				}
				key, business := "first", businessA
				if snapshot.Schedule == "18:00" {
					key, business = "second", businessB
				} else if snapshot.Schedule != "17:00" {
					errors <- fmt.Errorf("unexpected schedule %q", snapshot.Schedule)
					return
				}
				if len(snapshot.TemplateKeys) != 1 || snapshot.TemplateKeys[0] != business {
					errors <- fmt.Errorf("mixed template keys: %+v", snapshot)
					return
				}
				snapshot.TemplateKeys[0] = "local-only"
				ids := snapshot.LeaderBusinesses[key]
				if snapshot.Enabled != (key == "first") || len(snapshot.LeaderBusinesses) != 1 || len(ids) != 1 || ids[0] != business {
					errors <- fmt.Errorf("mixed acceptance configuration: %+v", snapshot)
					return
				}
				if len(snapshot.ExcludedBusinesses.Level1IDs) != 1 || snapshot.ExcludedBusinesses.Level1IDs[0] != business || len(snapshot.SkipLeaderBusinesses.Level2IDs) != 1 || snapshot.SkipLeaderBusinesses.Level2IDs[0] != business {
					errors <- fmt.Errorf("mixed business scope configuration: %+v", snapshot)
					return
				}
				snapshot.ExcludedBusinesses.Level1IDs[0] = "batch-local"
				snapshot.SkipLeaderBusinesses.Level2IDs[0] = "batch-local"
				// Batch-local mutation must not touch the published map or any
				// other reader's snapshot, even while a new pointer is published.
				snapshot.LeaderBusinesses[key][0] = "batch-local"
				delete(snapshot.LeaderBusinesses, key)
			}
		}()
	}
	close(start)
	for i := 0; i < 500; i++ {
		if i%2 == 0 {
			s.SetLiveConfig(second)
		} else {
			s.SetLiveConfig(first)
		}
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	if old.ProductAcceptanceReview.Schedule != "17:00" || len(old.ProductAcceptanceReview.LeaderBusinesses[" first "]) != 2 || old.ProductAcceptanceReview.LeaderBusinesses[" first "][0] != businessA {
		t.Fatal("published or in-flight configuration was mutated")
	}
	if second.ProductAcceptanceReview.LeaderBusinesses["second"][0] != businessB {
		t.Fatal("second published configuration was mutated")
	}
}
