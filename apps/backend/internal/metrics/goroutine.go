package metrics

import "github.com/prometheus/client_golang/prometheus"

var goroutinePanicsTotal *prometheus.CounterVec

func initGoroutineMetrics(registerer prometheus.Registerer) error {
	goroutinePanicsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: metricsNamespace,
			Name:      "goroutine_panics_total",
			Help:      "Total count of panics recovered from goroutines started through safego.",
		},
		[]string{"app_name", "caller"},
	)
	return registerCollector(registerer, goroutinePanicsTotal)
}

// ObserveGoroutinePanic records one panic recovered by safego.
// appName identifies the service. caller is a code location, not the panic message.
func ObserveGoroutinePanic(appName, caller string) {
	if goroutinePanicsTotal == nil {
		return
	}
	if appName == "" {
		appName = "unknown"
	}
	if caller == "" {
		caller = "unknown"
	}
	goroutinePanicsTotal.WithLabelValues(appName, caller).Inc()
}
