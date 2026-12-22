package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	bugProgressDeliveries       *prometheus.CounterVec
	bugProgressDeliveryDuration *prometheus.HistogramVec
	bugProgressAbeeReceiptLag   *prometheus.HistogramVec
	recommendationQueries       *prometheus.CounterVec
	recommendationQueryDuration *prometheus.HistogramVec
)

func initBugProgressMetrics(registerer prometheus.Registerer) error {
	bugProgressDeliveries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "aicp_bug_progress_deliveries_total", Help: "Bug trigger deliveries and Abee projection attempts by outcome; empty polls are excluded.",
	}, []string{"stage", "outcome"})
	bugProgressDeliveryDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "aicp_bug_progress_delivery_duration_seconds", Help: "Bug delivery attempt duration, excluding queue wait and earlier retries.",
		Buckets: []float64{0.01, 0.05, 0.1, 0.5, 1, 2, 5, 10, 15, 30, 60},
	}, []string{"stage", "outcome"})
	bugProgressAbeeReceiptLag = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "aicp_bug_progress_abee_receipt_lag_seconds", Help: "Time from persisted send_not_before until the PostgreSQL publication receipt commits; reconciliation includes receipt recovery delay.",
		Buckets: []float64{1, 5, 10, 30, 60, 120, 300, 600, 1800, 3600, 21600, 86400},
	}, []string{"schedule", "outcome"})
	recommendationQueries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "aicp_workbench_recommendation_queries_total", Help: "Recommendation snapshot and page queries; page mode includes the snapshot read and cursor validation.",
	}, []string{"mode", "outcome"})
	recommendationQueryDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "aicp_workbench_recommendation_query_duration_seconds", Help: "Recommendation snapshot or page query duration, excluding HTTP serialization and mission attachment.",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30},
	}, []string{"mode", "outcome"})
	for _, collector := range []prometheus.Collector{bugProgressDeliveries, bugProgressDeliveryDuration, bugProgressAbeeReceiptLag, recommendationQueries, recommendationQueryDuration} {
		if err := registerCollector(registerer, collector); err != nil {
			return err
		}
	}
	return nil
}

func ObserveBugAbeeReceiptLag(schedule, outcome string, lag time.Duration) {
	bugProgressAbeeReceiptLag.WithLabelValues(schedule, outcome).Observe(max(0, lag.Seconds()))
}

func ObserveBugDelivery(stage, outcome string, duration time.Duration) {
	bugProgressDeliveries.WithLabelValues(stage, outcome).Inc()
	bugProgressDeliveryDuration.WithLabelValues(stage, outcome).Observe(duration.Seconds())
}

func ObserveWorkbenchRecommendationQuery(mode, outcome string, duration time.Duration) {
	recommendationQueries.WithLabelValues(mode, outcome).Inc()
	recommendationQueryDuration.WithLabelValues(mode, outcome).Observe(duration.Seconds())
}
