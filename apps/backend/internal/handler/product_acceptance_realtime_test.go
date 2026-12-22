package handler

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAcceptancePrivateObjectsCannotOpenRealtimeSubscription(t *testing.T) {
	for _, kind := range []string{"product_acceptance_candidate", "product_acceptance_selection", "product_acceptance_batch", "product_acceptance_diagnostic", "mission_acceptance_record", "product_acceptance_rejected_object"} {
		t.Run(kind, func(t *testing.T) {
			service := newRealtimeSlotTestCtx(t, time.Second)
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/api/realtime/stream?objects="+url.QueryEscape(kind+":private-id"), nil)
			RealtimeStreamHandler(service)(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("private object entered SSE: %d %s", recorder.Code, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "private-id") || strings.Contains(recorder.Body.String(), `"type":"connected"`) {
				t.Fatalf("private object received subscription frame: %s", recorder.Body.String())
			}
		})
	}
}
