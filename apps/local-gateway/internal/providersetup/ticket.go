package providersetup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// NewTicketConsumer fixes the destination at startup, never at the browser's
// request. Redirects cannot forward the device credential to another origin.
func NewTicketConsumer(backend, deviceToken string) (func(context.Context, string, string, string) (Grant, error), error) {
	u, err := url.Parse(strings.TrimSpace(backend))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || deviceToken == "" {
		return nil, setupError("invalid_backend")
	}
	u.Path = "/internal/v1/local-gateways/setup-ticket/consume"
	u.RawPath = ""
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, ticket, provider, origin string) (Grant, error) {
		payload, _ := json.Marshal(map[string]string{"ticket": ticket, "provider": provider, "origin": origin})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
		if err != nil {
			return Grant{}, setupError("invalid_setup_ticket")
		}
		req.Header.Set("Authorization", "Bearer "+deviceToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return Grant{}, setupError("platform_offline")
		}
		defer resp.Body.Close()
		var envelope struct {
			Code int   `json:"code"`
			Data Grant `json:"data"`
		}
		if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&envelope) != nil || envelope.Code != 200 {
			return Grant{}, setupError("invalid_setup_ticket")
		}
		return envelope.Data, nil
	}, nil
}
