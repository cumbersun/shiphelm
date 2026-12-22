package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	collaborationAssessmentAttempts          *prometheus.CounterVec
	collaborationAssessmentDuration          *prometheus.HistogramVec
	collaborationAssessmentPending           prometheus.Gauge
	collaborationNotificationTasks           *prometheus.CounterVec
	collaborationNotificationDeliveryLatency *prometheus.HistogramVec
	collaborationNotificationRetries         *prometheus.CounterVec
	collaborationNotificationFailedFinal     *prometheus.CounterVec
)

func initCollaborationMetrics(registerer prometheus.Registerer) error {
	collaborationAssessmentAttempts = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "assessment_attempt_total",
		Help:      "Collaboration assessment attempts completed by status.",
	}, []string{"status"})
	collaborationAssessmentDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "assessment_duration_ms",
		Help:      "Collaboration assessment attempt duration in milliseconds.",
		Buckets:   prometheus.ExponentialBuckets(100, 2, 12),
	}, []string{"status"})
	collaborationAssessmentPending = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "assessment_pending_count",
		Help:      "Queued or processing collaboration assessment jobs.",
	})
	collaborationNotificationTasks = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "notification_task_total",
		Help:      "Collaboration notification task outcomes by rule and status.",
	}, []string{"rule", "status"})
	collaborationNotificationDeliveryLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "notification_delivery_latency_ms",
		Help:      "Collaboration notification delivery latency from completion event in milliseconds.",
		Buckets:   prometheus.ExponentialBuckets(1_000, 2, 12),
	}, []string{"rule"})
	collaborationNotificationRetries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "notification_retry_total",
		Help:      "Collaboration notification tasks scheduled for retry by rule.",
	}, []string{"rule"})
	collaborationNotificationFailedFinal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: metricsNamespace,
		Subsystem: collaborationMetricsSubsystem,
		Name:      "notification_failed_final_total",
		Help:      "Collaboration notification tasks that exhausted retries by rule.",
	}, []string{"rule"})

	for _, collector := range []prometheus.Collector{
		collaborationAssessmentAttempts,
		collaborationAssessmentDuration,
		collaborationAssessmentPending,
		collaborationNotificationTasks,
		collaborationNotificationDeliveryLatency,
		collaborationNotificationRetries,
		collaborationNotificationFailedFinal,
	} {
		if err := registerCollector(registerer, collector); err != nil {
			return err
		}
	}
	return nil
}

func ObserveCollaborationAssessmentAttempt(status string, duration time.Duration) {
	collaborationAssessmentAttempts.WithLabelValues(status).Inc()
	collaborationAssessmentDuration.WithLabelValues(status).Observe(float64(duration.Microseconds()) / 1_000)
}

func SetCollaborationAssessmentPending(count float64) {
	collaborationAssessmentPending.Set(count)
}

func IncCollaborationNotificationTask(rule, status string) {
	collaborationNotificationTasks.WithLabelValues(rule, status).Inc()
}

func ObserveCollaborationNotificationDeliveryLatency(rule string, duration time.Duration) {
	collaborationNotificationDeliveryLatency.WithLabelValues(rule).Observe(float64(duration.Microseconds()) / 1_000)
}

func IncCollaborationNotificationRetry(rule string) {
	collaborationNotificationRetries.WithLabelValues(rule).Inc()
}

func IncCollaborationNotificationFailedFinal(rule string) {
	collaborationNotificationFailedFinal.WithLabelValues(rule).Inc()
}
