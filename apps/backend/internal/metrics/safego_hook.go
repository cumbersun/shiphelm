package metrics

import (
	"context"

	"gateai_aicp/packages/safego"
)

func init() {
	safego.SetAppName("gate-aicp-api")
	safego.SetRecoverRecorder(func(_ context.Context, appName, caller string, _ any) {
		ObserveGoroutinePanic(appName, caller)
	})
}
