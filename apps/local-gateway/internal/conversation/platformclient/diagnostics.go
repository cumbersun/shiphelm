package platformclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gorilla/websocket"
)

const CloseCodeDeviceRevoked = 4003

var ErrCredentialsRevoked = errors.New("gateway device credentials revoked")

func isCredentialRevokedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrCredentialsRevoked) {
		return true
	}
	var handshake *handshakeError
	if errors.As(err, &handshake) && handshake.status == http.StatusUnauthorized {
		return true
	}
	var closed *websocket.CloseError
	if errors.As(err, &closed) && closed.Code == CloseCodeDeviceRevoked {
		return true
	}
	return false
}

// Keep handshake metadata separate from untrusted response bodies and headers.
type handshakeError struct {
	status int
	cause  error
}

func (e *handshakeError) Error() string {
	return fmt.Sprintf("platform websocket handshake status %d: %v", e.status, e.cause)
}

func (e *handshakeError) Unwrap() error { return e.cause }

// Never log raw URLs or errors: they may include credentials, signed URLs or prompts.
func diagnosticOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "invalid_url"
	}
	return u.Scheme + "://" + u.Host
}

func diagnosticError(err error) string {
	if err == nil {
		return "ok"
	}
	var handshake *handshakeError
	if errors.As(err, &handshake) {
		reason := "handshake_failed"
		switch handshake.status {
		case http.StatusUnauthorized:
			reason = "auth_failed"
		case http.StatusForbidden:
			reason = "forbidden"
		}
		statusText := http.StatusText(handshake.status)
		if statusText == "" {
			statusText = "Unknown HTTP Status"
		}
		cause := "handshake_error"
		if errors.Is(handshake.cause, websocket.ErrBadHandshake) {
			cause = "websocket_bad_handshake"
		}
		return fmt.Sprintf("%s http_status=%d http_reason=%q cause=%s", reason, handshake.status, statusText, cause)
	}
	if strings.Contains(err.Error(), "handshake status 401:") {
		return "auth_failed"
	}
	if strings.Contains(err.Error(), "handshake status 403:") {
		return "forbidden"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "timeout"
	}
	var closed *websocket.CloseError
	if errors.As(err, &closed) {
		if closed.Code == CloseCodeDeviceRevoked {
			return fmt.Sprintf("device_revoked close_code=%d", closed.Code)
		}
		return "connection_closed"
	}
	var network *net.OpError
	if errors.As(err, &network) {
		return "network_error"
	}
	return "connection_or_protocol_error"
}
