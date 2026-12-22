package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	querySearchDuration      *prometheus.HistogramVec
	querySearchStageDuration *prometheus.HistogramVec
)

func initQuerySearchMetrics(registerer prometheus.Registerer) error {
	querySearchDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: metricsNamespace,
			Subsystem: querySearchMetricsSubsystem,
			Name:      "duration_milliseconds",
			Help:      "End-to-end latency of query/search requests in milliseconds.",
			Buckets:   []float64{10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 10000, 30000, 60000},
		},
		[]string{"entity"},
	)
	querySearchStageDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Namespace: metricsNamespace,
			Subsystem: querySearchMetricsSubsystem,
			Name:      "stage_duration_milliseconds",
			Help:      "Latency of query/search internal stages in milliseconds.",
			Buckets:   []float64{5, 10, 25, 50, 100, 200, 500, 1000, 2000, 5000, 10000, 30000},
		},
		[]string{"entity", "stage"},
	)

	if err := registerCollector(registerer, querySearchDuration); err != nil {
		return err
	}
	if err := registerCollector(registerer, querySearchStageDuration); err != nil {
		return err
	}
	return nil
}

func ObserveQuerySearchRequest(entity string, duration time.Duration) {
	if querySearchDuration == nil {
		return
	}

	durationMs := float64(duration.Microseconds()) / 1000

	querySearchDuration.WithLabelValues(entity).Observe(durationMs)
}

func ObserveQuerySearchStage(entity, stage string, duration time.Duration) {
	if querySearchStageDuration == nil {
		return
	}
	durationMs := float64(duration.Microseconds()) / 1000
	querySearchStageDuration.WithLabelValues(entity, stage).Observe(durationMs)
}
