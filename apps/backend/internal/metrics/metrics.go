package metrics

import (
	"errors"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	// metricsNamespace controls exported metric prefix: aicp_*.
	metricsNamespace = "aicp"
)

const (
	// httpMetricsSubsystem groups server HTTP metrics as aicp_http_*.
	httpMetricsSubsystem = "http"
	// querySearchMetricsSubsystem groups query/search metrics as aicp_query_search_*.
	querySearchMetricsSubsystem   = "query_search"
	transflowMetricsSubsystem     = "transflow"
	collaborationMetricsSubsystem = "collaboration"
)

func init() {
	registerer := prometheus.DefaultRegisterer
	if err := initMetrics(registerer); err != nil {
		panic(err)
	}
}

// initMetrics is the single entry to initialize all metric groups.
func initMetrics(registerer prometheus.Registerer) error {
	// 注册 HTTP 相关指标（请求量、耗时）
	if err := initHTTPMetrics(registerer); err != nil {
		return err
	}
	if err := initGoroutineMetrics(registerer); err != nil {
		return err
	}
	// 注册 query/search 专项指标（重查询观测）
	if err := initQuerySearchMetrics(registerer); err != nil {
		return err
	}
	if err := initTransflowMetrics(registerer); err != nil {
		return err
	}
	if err := initCollaborationMetrics(registerer); err != nil {
		return err
	}
	if err := initBugProgressMetrics(registerer); err != nil {
		return err
	}
	if err := initAbeeMetrics(registerer); err != nil {
		return err
	}
	if err := initGatewayMetrics(registerer); err != nil {
		return err
	}
	return nil
}

func registerCollector(registerer prometheus.Registerer, collector prometheus.Collector) error {
	if err := registerer.Register(collector); err != nil {
		var alreadyRegisteredErr prometheus.AlreadyRegisteredError
		if errors.As(err, &alreadyRegisteredErr) {
			return nil
		}
		return err
	}
	return nil
}
