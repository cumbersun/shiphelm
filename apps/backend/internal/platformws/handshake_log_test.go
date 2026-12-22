package platformws

import (
	"bytes"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandshakeFailureLogsReasonWithoutCredentials(t *testing.T) {
	for _, tc := range []struct{ name, header, value, reason string }{
		{"connection", "Connection", "keep-alive", "'upgrade' token not found in 'Connection' header"},
		{"upgrade", "Upgrade", "", "'websocket' token not found in 'Upgrade' header"},
		{"version", "Sec-WebSocket-Version", "12", "unsupported version"},
		{"key", "Sec-WebSocket-Key", "secret-invalid-key", "Sec-WebSocket-Key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&output)
			defer log.SetOutput(previous)
			r := httptest.NewRequest("GET", "/internal/v1/local-gateways/ws?token=secret-query", nil)
			r.Header.Set("Authorization", "Bearer secret-device-token")
			r.Header.Set("Cookie", "session=secret-cookie")
			r.Header.Set("Sec-WebSocket-Protocol", Subprotocol)
			r.Header.Set("Connection", "Upgrade")
			r.Header.Set("Upgrade", "websocket")
			r.Header.Set("Sec-WebSocket-Version", "13")
			r.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			r.Header.Set(tc.header, tc.value)
			w := httptest.NewRecorder()
			NewHub(&hubBackendFake{}).Handler().ServeHTTP(w, r)
			if w.Code != 400 || w.Body.String() != "Bad Request\n" {
				t.Fatalf("response changed: %d %q", w.Code, w.Body.String())
			}
			for _, expected := range []string{"[gateway-ws] handshake_failed", tc.reason, "gateway_id=", "connection=", "upgrade=", "http_protocol=", "websocket_version="} {
				if !strings.Contains(output.String(), expected) {
					t.Fatalf("missing %q in log: %s", expected, output.String())
				}
			}
			for _, secret := range []string{"secret-device-token", "secret-query", "secret-cookie", "secret-invalid-key", "dGhlIHNhbXBsZSBub25jZQ=="} {
				if strings.Contains(output.String(), secret) {
					t.Fatalf("secret exposed in log")
				}
			}
		})
	}
}
