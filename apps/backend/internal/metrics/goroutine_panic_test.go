package metrics

import (
	"testing"
	"time"

	"gateai_aicp/packages/safego"

	"github.com/prometheus/client_golang/prometheus"
)

func TestSafegoPanicIncrementsGoroutineCounter(t *testing.T) {
	safego.SetAppName("aicp")
	before := goroutinePanicCount("aicp")
	done := make(chan struct{})
	safego.Go(func() {
		defer close(done)
		panic("goroutine boom")
	})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("goroutine did not finish")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if goroutinePanicCount("aicp") >= before+1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("goroutine panics for aicp = %v, want at least %v", goroutinePanicCount("aicp"), before+1)
}

func goroutinePanicCount(appName string) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return 0
	}
	var total float64
	for _, family := range families {
		if family.GetName() != "aicp_goroutine_panics_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			if labels["app_name"] != appName {
				continue
			}
			total += metric.GetCounter().GetValue()
		}
	}
	return total
}
