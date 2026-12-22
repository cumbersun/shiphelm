package observability

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	registry        *prometheus.Registry
	moduleReady     *prometheus.GaugeVec
	contextMessages *prometheus.CounterVec
	contextDuration *prometheus.HistogramVec
	contextFailures *prometheus.CounterVec
	bugProgress     bugProgressMetrics
}

func NewMetrics() *Metrics {
	registry := prometheus.NewRegistry()
	moduleReady := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: "codrive",
		Subsystem: "data_platform",
		Name:      "module_ready",
		Help:      "Whether an enabled Data Platform module is ready.",
	}, []string{"module"})
	contextMessages := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "codrive",
		Subsystem: "data_platform",
		Name:      "context_messages_total",
		Help:      "Number of Context messages completed by stream and outcome.",
	}, []string{"stream", "outcome"})
	contextDuration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: "codrive",
		Subsystem: "data_platform",
		Name:      "context_message_duration_seconds",
		Help:      "Context message handling duration by stream and outcome.",
		Buckets:   prometheus.ExponentialBuckets(0.1, 2, 12),
	}, []string{"stream", "outcome"})
	contextFailures := prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: "codrive",
		Subsystem: "data_platform",
		Name:      "context_failures_total",
		Help:      "Number of Context failures routed to retry, DLQ or reject.",
	}, []string{"stream", "destination", "stage", "error_code"})
	registry.MustRegister(moduleReady, contextMessages, contextDuration, contextFailures)
	return &Metrics{
		registry: registry, moduleReady: moduleReady,
		contextMessages: contextMessages, contextDuration: contextDuration, contextFailures: contextFailures,
		bugProgress: newBugProgressMetrics(registry),
	}
}

func (m *Metrics) ObserveContextMessage(stream, outcome string, duration time.Duration) {
	if m == nil {
		return
	}
	m.contextMessages.WithLabelValues(stream, outcome).Inc()
	m.contextDuration.WithLabelValues(stream, outcome).Observe(duration.Seconds())
}

func (m *Metrics) ObserveContextFailure(stream, destination, stage, errorCode string) {
	if m == nil {
		return
	}
	m.contextFailures.WithLabelValues(stream, destination, stage, errorCode).Inc()
}

func (m *Metrics) SetModuleReady(module string, ready bool) {
	value := 0.0
	if ready {
		value = 1
	}
	m.moduleReady.WithLabelValues(module).Set(value)
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
