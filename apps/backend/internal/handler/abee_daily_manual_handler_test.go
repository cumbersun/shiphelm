package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

func TestAbeeDailyManualRouteClosedOutsideIsolatedTestMode(t *testing.T) {
	ctx := &svc.ServiceContext{}
	ctx.Config.Mode = "prod"
	ctx.Config.LarkAbee.DailySummaryManualTriggerEnabled = true
	if abeeDailyManualRouteEnabled(ctx) {
		t.Fatal("production route enabled")
	}
	ctx.Config.Mode = "test"
	ctx.Config.LarkAbee.DailySummaryManualTriggerEnabled = false
	if abeeDailyManualRouteEnabled(ctx) {
		t.Fatal("disabled route enabled")
	}
	ctx.Config.LarkAbee.DailySummaryManualTriggerEnabled = true
	ctx.Config.LarkAbee.DailySummaryDebugAllAutoChatsEnabled = true
	if abeeDailyManualRouteEnabled(ctx) {
		t.Fatal("all-auto mode exposed manual route")
	}
	ctx.Config.LarkAbee.DailySummaryDebugAllAutoChatsEnabled = false
	if !abeeDailyManualRouteEnabled(ctx) {
		t.Fatal("test manual route missing")
	}
	recorder := httptest.NewRecorder()
	PostAbeeDailyManualTestRunHandler(ctx)(recorder, httptest.NewRequest(http.MethodPost, "/", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST status=%d", recorder.Code)
	}
}
