package observability

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Labels contain only engine causes, outcomes, rule IDs and error codes. Subject,
// user, workspace and scan IDs belong in logs, never in metric labels.
type bugProgressMetrics struct {
	calculations, results, scans, deliveries *prometheus.CounterVec
	calculationDuration, scanDuration        *prometheus.HistogramVec
	scanPages, scanCandidates                prometheus.Counter
	scanWindowLag                            prometheus.Histogram
	lastCompletedWindow                      prometheus.Gauge
}

func newBugProgressMetrics(registry *prometheus.Registry) bugProgressMetrics {
	const prefix = "codrive_data_platform_bug_progress_"
	m := bugProgressMetrics{
		calculations: prometheus.NewCounterVec(prometheus.CounterOpts{Name: prefix + "calculations_total", Help: "Bug calculation attempts by durable outcome, cause and error code; empty polls are excluded."}, []string{"cause", "outcome", "error_code"}),
		calculationDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: prefix + "calculation_duration_seconds", Help: "Bug calculation attempt duration, excluding queue wait and earlier attempts.",
			Buckets: []float64{0.01, 0.05, 0.1, 0.5, 1, 2, 5, 10, 30, 60, 120}}, []string{"cause", "outcome", "error_code"}),
		results: prometheus.NewCounterVec(prometheus.CounterOpts{Name: prefix + "results_total", Help: "Bug results whose Backend receipt and local job completion both succeeded."}, []string{"calculation_state", "rule_id", "error_code"}),
		scans:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: prefix + "scans_total", Help: "Bug scan attempts, including failed and skipped attempts; a resumed window may have several attempts."}, []string{"outcome", "error_code"}),
		scanDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: prefix + "scan_duration_seconds", Help: "Bug scan attempt duration.",
			Buckets: []float64{0.1, 1, 5, 10, 30, 60, 120, 240, 300}}, []string{"outcome", "error_code"}),
		scanPages:      prometheus.NewCounter(prometheus.CounterOpts{Name: prefix + "scan_pages_total", Help: "Bug scan pages committed with their checkpoint."}),
		scanCandidates: prometheus.NewCounter(prometheus.CounterOpts{Name: prefix + "scan_candidates_total", Help: "Candidates in committed Bug scan pages; not a count of newly created jobs."}),
		scanWindowLag: prometheus.NewHistogram(prometheus.HistogramOpts{Name: prefix + "scan_window_completion_lag_seconds", Help: "Time from the durable scan window to successful completion, including downtime and retries.",
			Buckets: []float64{1, 5, 10, 30, 60, 120, 300, 600, 1800, 3600, 21600, 86400}}),
		lastCompletedWindow: prometheus.NewGauge(prometheus.GaugeOpts{Name: prefix + "scan_last_completed_window_timestamp_seconds", Help: "Unix timestamp of the latest scan window completed by this process; zero until a completion is observed."}),
		deliveries:          prometheus.NewCounterVec(prometheus.CounterOpts{Name: prefix + "deliveries_total", Help: "Bug Kafka delivery outcomes after job persistence or DLQ delivery and ACK."}, []string{"outcome"}),
	}
	registry.MustRegister(m.calculations, m.calculationDuration, m.results, m.scans, m.scanDuration, m.scanPages, m.scanCandidates, m.scanWindowLag, m.lastCompletedWindow, m.deliveries)
	return m
}

func (m *Metrics) ObserveBugCalculation(cause, outcome, code string, duration time.Duration) {
	if m == nil {
		return
	}
	m.bugProgress.calculations.WithLabelValues(cause, outcome, code).Inc()
	m.bugProgress.calculationDuration.WithLabelValues(cause, outcome, code).Observe(duration.Seconds())
}

func (m *Metrics) ObserveBugResult(state, rule, code string) {
	if m != nil {
		m.bugProgress.results.WithLabelValues(state, rule, code).Inc()
	}
}

func (m *Metrics) ObserveBugScan(outcome, code string, duration time.Duration, scanAt, completedAt time.Time) {
	if m == nil {
		return
	}
	m.bugProgress.scans.WithLabelValues(outcome, code).Inc()
	m.bugProgress.scanDuration.WithLabelValues(outcome, code).Observe(duration.Seconds())
	if outcome == "succeeded" && !scanAt.IsZero() {
		m.bugProgress.scanWindowLag.Observe(max(0, completedAt.Sub(scanAt).Seconds()))
		m.bugProgress.lastCompletedWindow.Set(float64(scanAt.Unix()))
	}
}

func (m *Metrics) ObserveBugScanPage(candidates int) {
	if m != nil {
		m.bugProgress.scanPages.Inc()
		m.bugProgress.scanCandidates.Add(float64(candidates))
	}
}

func (m *Metrics) ObserveBugDelivery(outcome string) {
	if m != nil {
		m.bugProgress.deliveries.WithLabelValues(outcome).Inc()
	}
}
