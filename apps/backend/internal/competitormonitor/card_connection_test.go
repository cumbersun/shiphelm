package competitormonitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCardConnectionFailureAndCancellationDoNotExitBackend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	s := &Service{}
	done := make(chan error, 1)
	go func() { done <- s.RunCardConnection(ctx, "fake-app", "fake-secret", server.URL) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("SDK connection did not shut down after cancellation")
	}
	// Process and independent handlers remain operational after the failed transport.
	r, err := s.CardActionCallback(context.Background(), nil)
	if err != nil || r == nil {
		t.Fatal("callback service did not survive connection failure")
	}
}
func TestCardCallbackContainsHandlerPanic(t *testing.T) {
	s := &Service{Config: func() Config { panic("private dependency details") }}
	r, err := s.CardActionCallback(context.Background(), cardClick(Delivery{}))
	if err != nil || r == nil || r.Toast == nil || r.Toast.Type != "error" {
		t.Fatal("callback panic escaped transport", err)
	}
}
