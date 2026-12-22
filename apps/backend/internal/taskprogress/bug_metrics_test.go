package taskprogress

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func bugMetricValue(t *testing.T, name string, labels map[string]string, measure string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.Metric {
			match := len(metric.Label) == len(labels)
			for _, label := range metric.Label {
				if labels[label.GetName()] != label.GetValue() {
					match = false
				}
			}
			if match {
				switch measure {
				case "count":
					return float64(metric.GetHistogram().GetSampleCount())
				case "sum":
					return metric.GetHistogram().GetSampleSum()
				}
				return metric.GetCounter().GetValue()
			}
		}
	}
	return 0
}
