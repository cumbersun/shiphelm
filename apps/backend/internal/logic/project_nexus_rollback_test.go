package logic

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestRegisterProjectNexusRollbackDeletesCreatedWiki(t *testing.T) {
	deleted := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deleted <- r.Method + " " + r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	requestContext, cancelRequest := context.WithCancel(context.Background())
	callbacks := make([]func(*LifecycleAPILogic), 0, 1)
	logic := NewLifecycleAPILogic(requestContext, &svc.ServiceContext{
		NexusClient: nexus.NewClient(nexus.Config{BaseURL: server.URL}),
	})
	logic.afterRollback = &callbacks
	logic.registerProjectNexusRollback("wiki-1")
	if len(callbacks) != 1 {
		t.Fatalf("callbacks=%d", len(callbacks))
	}
	cancelRequest()
	callbacks[0](logic)
	if got := <-deleted; got != "DELETE /api/v1/wikis/wiki-1" {
		t.Fatalf("request=%q", got)
	}
}
