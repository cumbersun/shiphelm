package platformclient

import (
	"context"
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCapabilityRefreshProbesAndReportsNewResult(t *testing.T) {
	reports := make(chan protocol.Envelope, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for i := 0; i < 2; i++ {
			var e protocol.Envelope
			if conn.ReadJSON(&e) != nil {
				return
			}
			reports <- e
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	calls := 0
	c := &Client{config: Config{Capabilities: []protocol.ProviderCapability{{Provider: "codex", Available: false}}, ProbeCapabilities: func(context.Context, string) []protocol.ProviderCapability {
		calls++
		return []protocol.ProviderCapability{{Provider: "codex", Available: calls == 1}}
	}}, activeConn: conn}
	for i := 0; i < 2; i++ {
		if i == 0 {
			_, err = c.RefreshCapabilities(context.Background(), "")
		} else {
			err = c.handle(context.Background(), conn, protocol.Envelope{Type: protocol.TypeCapabilityRefresh, RequestID: "refresh-2"})
		}
		if err != nil {
			t.Fatal(err)
		}
		report := <-reports
		var payload protocol.CapabilityReportPayload
		if err = json.Unmarshal(report.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if report.Type != protocol.TypeCapabilityReport || payload.Providers[0].Available != (i == 0) {
			t.Fatalf("stale report: %+v", report)
		}
		if i == 1 && report.RequestID != "refresh-2" {
			t.Fatal("request correlation lost")
		}
	}
	c.refreshMu.Lock()
	fresh := calls == 2 && !c.config.Capabilities[0].Available
	c.refreshMu.Unlock()
	if !fresh {
		t.Fatal("refresh did not replace cache")
	}
	c.activeMu.Lock()
	c.activeConn = nil
	c.activeMu.Unlock()
	if _, err = c.RefreshCapabilities(context.Background(), ""); err == nil {
		t.Fatal("offline refresh must fail")
	}
}

func TestCapabilityRefreshDoesNotBlockIncomingFrames(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release, returned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	c := &Client{activeConn: &websocket.Conn{}, config: Config{ProbeCapabilities: func(context.Context, string) []protocol.ProviderCapability { close(started); <-release; return nil }}}
	go func() {
		_ = c.handle(ctx, c.activeConn, protocol.Envelope{Type: protocol.TypeCapabilityRefresh})
		close(returned)
	}()
	<-started
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Error("refresh blocked platform frame processing")
	}
	cancel()
	close(release)
	c.refreshMu.Lock()
	c.refreshMu.Unlock()
}

func TestScopedRefreshPreservesOtherProviderCatalogs(t *testing.T) {
	reports := make(chan protocol.CapabilityReportPayload, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var e protocol.Envelope
		if conn.ReadJSON(&e) != nil {
			return
		}
		var report protocol.CapabilityReportPayload
		if json.Unmarshal(e.Payload, &report) == nil {
			reports <- report
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	codex := protocol.ProviderCapability{Provider: "codex", Available: true, Models: []protocol.Model{{ID: "existing-model"}}}
	c := &Client{activeConn: conn, config: Config{Capabilities: []protocol.ProviderCapability{codex, {Provider: "claude"}}, ProbeCapabilities: func(_ context.Context, target string) []protocol.ProviderCapability {
		if target != "claude" {
			t.Fatalf("wrong scope: %s", target)
		}
		return []protocol.ProviderCapability{{Provider: "claude", Installed: true}}
	}}}
	result, err := c.RefreshCapabilities(context.Background(), "claude")
	if err != nil {
		t.Fatal(err)
	}
	assertFull := func(caps []protocol.ProviderCapability) {
		t.Helper()
		if len(caps) != 2 || !caps[0].Available || len(caps[0].Models) != 1 || caps[0].Models[0].ID != "existing-model" || caps[1].Provider != "claude" || !caps[1].Installed {
			t.Fatalf("lost catalog: %+v", caps)
		}
	}
	assertFull(result)
	assertFull(c.config.Capabilities)
	select {
	case report := <-reports:
		assertFull(report.Providers)
	case <-time.After(time.Second):
		t.Fatal("no report")
	}
	c.config.ProbeCapabilities = func(context.Context, string) []protocol.ProviderCapability {
		return []protocol.ProviderCapability{{Provider: "cursor"}}
	}
	if _, err = c.RefreshCapabilities(context.Background(), "claude"); err == nil {
		t.Fatal("accepted wrong result")
	}
	assertFull(c.config.Capabilities)
}
