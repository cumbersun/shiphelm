package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

type gatewayMetricTaskRepo struct {
	task      types.Task
	updateErr error
}

func (r *gatewayMetricTaskRepo) Get(context.Context, string) (types.Task, error) {
	return r.task, nil
}

func (r *gatewayMetricTaskRepo) UpdateStatus(_ context.Context, _, status, _ string) (types.Task, error) {
	if r.updateErr != nil {
		return types.Task{}, r.updateErr
	}
	r.task.Status = status
	return r.task, nil
}

func (r *gatewayMetricTaskRepo) Complete(context.Context, string, string, string, []string, map[string]any) (types.Task, error) {
	r.task.Status = "success"
	return r.task, nil
}

func TestInnerTaskCallbacksRecordStatusAndDuplicateResult(t *testing.T) {
	runningBefore := gatewayCallbackCount(t, "running")
	duplicateBefore := gatewayCallbackCount(t, "duplicate")
	durationBefore := gatewayCallbackDurationCount(t)

	repo := &gatewayMetricTaskRepo{task: types.Task{ID: "task-1", Status: "pending", CreatedAt: time.Now().Add(-3 * time.Second).Unix()}}
	logic := NewInnerTaskLogic(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{TaskRepo: repo}})
	if _, err := logic.UpdateTaskStatus("task-1", "running", ""); err != nil {
		t.Fatalf("UpdateTaskStatus() error = %v", err)
	}
	repo.task.Status = "success"
	if _, err := logic.SubmitTaskResult("task-1", "done", "", nil, nil); err != nil {
		t.Fatalf("SubmitTaskResult() error = %v", err)
	}

	if got := gatewayCallbackCount(t, "running") - runningBefore; got != 1 {
		t.Fatalf("running callbacks = %v, want 1", got)
	}
	if got := gatewayCallbackCount(t, "duplicate") - duplicateBefore; got != 1 {
		t.Fatalf("duplicate results = %v, want 1", got)
	}
	if got := gatewayCallbackDurationCount(t) - durationBefore; got != 1 {
		t.Fatalf("callback duration samples = %v, want 1", got)
	}
}

func TestGatewayComponentsPullMarksFirstPendingTask(t *testing.T) {
	ctx := metrics.WithGatewayComponentsPull(context.Background())
	if !metrics.GatewayComponentsPull(ctx) {
		t.Fatal("components pull context was not marked")
	}
	if metrics.GatewayComponentsPull(context.Background()) {
		t.Fatal("plain context was marked as a components pull")
	}
}

func gatewayCallbackCount(t *testing.T, result string) float64 {
	t.Helper()
	family := gatewayMetricFamily(t, "aicp_gateway_callbacks_total")
	if family == nil {
		return 0
	}
	var total float64
	for _, metric := range family.Metric {
		for _, item := range metric.GetLabel() {
			if item.GetName() == "result" && item.GetValue() == result {
				total += metric.GetCounter().GetValue()
			}
		}
	}
	return total
}

func gatewayCallbackDurationCount(t *testing.T) uint64 {
	t.Helper()
	family := gatewayMetricFamily(t, "aicp_gateway_callback_duration_milliseconds")
	if family == nil {
		return 0
	}
	var total uint64
	for _, metric := range family.Metric {
		total += metric.GetHistogram().GetSampleCount()
	}
	return total
}

func gatewayMetricFamily(t *testing.T, name string) *dto.MetricFamily {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	for _, family := range families {
		if family.GetName() == name {
			return family
		}
	}
	return nil
}

var _ repo.TaskRepository = (*gatewayMetricTaskRepo)(nil)
