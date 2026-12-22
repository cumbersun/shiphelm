package logic

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func TestResolveAbeeTodoTaskStatusReconcileSettings(t *testing.T) {
	interval, batch, err := resolveAbeeTodoTaskStatusReconcileSettings(config.LarkAbeeConf{})
	if err != nil || interval != 15*time.Minute || batch != 25 {
		t.Fatalf("defaults interval=%s batch=%d err=%v", interval, batch, err)
	}
	interval, batch, err = resolveAbeeTodoTaskStatusReconcileSettings(config.LarkAbeeConf{TodoTaskStatusReconcileIntervalSeconds: 300, TodoTaskStatusReconcileBatchSize: 12})
	if err != nil || interval != 5*time.Minute || batch != 12 {
		t.Fatalf("configured interval=%s batch=%d err=%v", interval, batch, err)
	}
	for _, conf := range []config.LarkAbeeConf{
		{TodoTaskStatusReconcileIntervalSeconds: 59},
		{TodoTaskStatusReconcileIntervalSeconds: 3601},
		{TodoTaskStatusReconcileBatchSize: 0 - 1},
		{TodoTaskStatusReconcileBatchSize: 101},
	} {
		if _, _, err := resolveAbeeTodoTaskStatusReconcileSettings(conf); err == nil {
			t.Fatalf("accepted invalid reconciliation settings: %+v", conf)
		}
	}
}
