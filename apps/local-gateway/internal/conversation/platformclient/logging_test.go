package platformclient

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

func TestAuthenticationFailureIsLoggedWithoutCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	var logs []string
	client, err := New(Config{BackendURL: server.URL + "/?secret=query-secret", Credentials: device.Credentials{GatewayID: "gateway", DeviceToken: "device-secret"}, Logf: func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		logs = append(logs, line)
		if strings.Contains(line, "disconnected") {
			cancel()
		}
	}}, db, integrationExecutor{durable: db})
	if err != nil {
		t.Fatal(err)
	}
	client.Run(ctx)
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "auth_failed") || !strings.Contains(joined, "action=stop_reconnect") {
		t.Fatalf("missing authentication revocation diagnostic: %s", joined)
	}
	if !client.Revoked() {
		t.Fatal("expected client to enter revoked state on 401")
	}
	for _, secret := range []string{"query-secret", "device-secret"} {
		if strings.Contains(joined, secret) {
			t.Fatal("credential leaked")
		}
	}
}

func TestHandshakeFailureLogsStatusAndSafeReason(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 426, 500, 502, 503, 599} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "https://example.com/?token=header-secret")
				w.WriteHeader(status)
				fmt.Fprint(w, "token=body-secret\nforged-log-line")
			}))
			defer server.Close()
			var logs []string
			client, err := New(Config{BackendURL: server.URL + "/?token=query-secret", Credentials: device.Credentials{GatewayID: "gateway", DeviceToken: "device-secret"}, Logf: func(format string, args ...any) {
				line := fmt.Sprintf(format, args...)
				logs = append(logs, line)
				if strings.Contains(line, "disconnected") {
					cancel()
				}
			}}, db, integrationExecutor{durable: db})
			if err != nil {
				t.Fatal(err)
			}
			client.Run(ctx)
			joined := strings.Join(logs, "\n")
			reason := http.StatusText(status)
			if reason == "" {
				reason = "Unknown HTTP Status"
			}
			for _, expected := range []string{fmt.Sprintf("http_status=%d", status), fmt.Sprintf("http_reason=%q", reason), "cause=websocket_bad_handshake"} {
				if !strings.Contains(joined, expected) {
					t.Errorf("missing %s in %s", expected, joined)
				}
			}
			for _, secret := range []string{"header-secret", "body-secret", "forged-log-line", "query-secret", "device-secret"} {
				if strings.Contains(joined, secret) {
					t.Fatal("unsafe response or credential leaked")
				}
			}
		})
	}
}
