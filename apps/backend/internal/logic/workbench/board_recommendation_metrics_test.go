package workbench

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	"github.com/prometheus/client_golang/prometheus"
)

type failingRecommendationSnapshot struct{ recommendedBoardRepo }

func (r *failingRecommendationSnapshot) ReadRecommendationSnapshot(context.Context, func(repo.WorkbenchBoardRepository) error) error {
	return errors.New("private database unavailable")
}

func recommendationMetric(t *testing.T, mode, outcome string, histogram bool) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	name := "aicp_workbench_recommendation_queries_total"
	if histogram {
		name = "aicp_workbench_recommendation_query_duration_seconds"
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, m := range family.Metric {
			if len(m.Label) != 2 {
				t.Fatalf("unexpected private or high-cardinality labels: %v", m.Label)
			}
			values := map[string]string{}
			for _, label := range m.Label {
				values[label.GetName()] = label.GetValue()
			}
			if values["mode"] == mode && values["outcome"] == outcome {
				if histogram {
					return float64(m.GetHistogram().GetSampleCount())
				}
				return m.GetCounter().GetValue()
			}
		}
	}
	return 0
}

func TestBoardRecommendationMetricsDescribeCompleteQueries(t *testing.T) {
	for _, scenario := range []string{"snapshot", "page", "stale", "error", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			r := &recommendedBoardRepo{}
			s := NewBoardService(r).WithRecommendations(scenario != "disabled")
			mode, outcome := "snapshot", "succeeded"
			if scenario == "page" || scenario == "stale" {
				mode = "page"
			}
			if scenario == "stale" {
				outcome = "snapshot_stale"
			}
			if scenario == "error" {
				s = NewBoardService(&failingRecommendationSnapshot{}).WithRecommendations(true)
				outcome = "failed"
			}
			before := recommendationMetric(t, mode, outcome, false)
			beforeDuration := recommendationMetric(t, mode, outcome, true)
			var err error
			if mode == "page" {
				cursor := ""
				if scenario == "stale" {
					cursor = "stale-cursor"
				}
				_, err = s.QueryColumnPage(context.Background(), "private-user", BoardPending, cursor, 20)
			} else {
				_, err = s.Query(context.Background(), "private-user")
			}
			if (err != nil) != (scenario == "stale" || scenario == "error") {
				t.Fatalf("unexpected query error: %v", err)
			}
			delta := float64(1)
			if scenario == "disabled" {
				delta = 0
			}
			if recommendationMetric(t, mode, outcome, false) != before+delta || recommendationMetric(t, mode, outcome, true) != beforeDuration+delta {
				t.Fatalf("query outcome/duration missing for %s", scenario)
			}
		})
	}
}
