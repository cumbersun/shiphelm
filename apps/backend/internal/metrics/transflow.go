package metrics

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	transflowHTTPRequests  *prometheus.CounterVec
	transflowHTTPDuration  *prometheus.HistogramVec
	transflowCallbackAuth  *prometheus.CounterVec
	transflowSnapshot      *prometheus.CounterVec
	transflowSyncOrders    *prometheus.CounterVec
	transflowSyncPending   *prometheus.CounterVec
	transflowPendingExpiry *prometheus.CounterVec
)

func initTransflowMetrics(registerer prometheus.Registerer) error {
	transflowHTTPRequests = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "http_requests_total", Help: "Transflow outbound HTTP requests."}, []string{"operation", "status"})
	transflowHTTPDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "http_duration_milliseconds", Help: "Transflow outbound HTTP duration in milliseconds."}, []string{"operation"})
	transflowCallbackAuth = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "callback_auth_failures_total", Help: "Rejected Transflow callbacks."}, []string{"reason"})
	transflowSnapshot = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "snapshot_conflicts_total", Help: "Equal-version conflicting Transflow snapshots."}, []string{"source"})
	transflowSyncOrders = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "sync_orders_total", Help: "Orders processed by Transflow sync."}, []string{"result"})
	transflowSyncPending = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "sync_pending_total", Help: "Pending relations reconciled by Transflow sync."}, []string{"result"})
	transflowPendingExpiry = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricsNamespace, Subsystem: transflowMetricsSubsystem, Name: "pending_expired_total", Help: "Pending relations older than the compensation window."}, []string{"operation"})
	for _, collector := range []prometheus.Collector{transflowHTTPRequests, transflowHTTPDuration, transflowCallbackAuth, transflowSnapshot, transflowSyncOrders, transflowSyncPending, transflowPendingExpiry} {
		if err := registerCollector(registerer, collector); err != nil {
			return err
		}
	}
	return nil
}

func ObserveTransflowHTTP(operation string, status int, duration time.Duration) {
	transflowHTTPRequests.WithLabelValues(operation, strconv.Itoa(status)).Inc()
	transflowHTTPDuration.WithLabelValues(operation).Observe(float64(duration.Microseconds()) / 1000)
}

func IncTransflowCallbackAuthFailure(reason string) {
	transflowCallbackAuth.WithLabelValues(reason).Inc()
}
func IncTransflowSnapshotConflict(source string) { transflowSnapshot.WithLabelValues(source).Inc() }
func IncTransflowSyncOrder(result string)        { transflowSyncOrders.WithLabelValues(result).Inc() }
func IncTransflowSyncPending(result string)      { transflowSyncPending.WithLabelValues(result).Inc() }
func IncTransflowPendingExpired(operation string) {
	transflowPendingExpiry.WithLabelValues(operation).Inc()
}
