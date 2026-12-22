package webhook

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTargetPolicy(t *testing.T) {
	p := NewTargetPolicy([]string{"https://hooks.internal.example:8443"})
	p.lookup = func(_ context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("10.2.3.4")}}, nil
	}
	for _, tc := range []struct {
		url     string
		allowed bool
	}{
		{"https://hooks.internal.example:8443/callback", true},
		{"https://hooks.internal.example/callback", false},
		{"http://hooks.internal.example:8443/callback", false},
		{"https://other.example/callback", false},
		{"http://127.0.0.1/a", false}, {"http://[::1]/", false},
		{"http://169.254.169.254/latest/meta-data", false},
		{"https://user:pass@example.com", false}, {"file:///etc/passwd", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			if err := p.Validate(context.Background(), tc.url); (err == nil) != tc.allowed {
				t.Fatalf("allowed=%v, error=%v", tc.allowed, err)
			}
		})
	}
	p.lookup = func(_ context.Context, _ string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}
	if err := p.Validate(context.Background(), "https://public.example/hook"); err != nil {
		t.Fatal(err)
	}
	p.lookup = func(_ context.Context, _ string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}, {IP: net.ParseIP("127.0.0.1")}}, nil
	}
	if err := p.Validate(context.Background(), "https://public.example/hook"); err == nil {
		t.Fatal("mixed private/public DNS accepted")
	}
}

func TestTargetPolicyBlocksRebindingAndCrossOriginRedirect(t *testing.T) {
	p := NewTargetPolicy(nil)
	p.lookup = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	called := false
	p.dial = func(context.Context, string, string) (net.Conn, error) { called = true; return nil, nil }
	c := p.Client(0)
	r, _ := http.NewRequest("POST", "https://public.example/hook", nil)
	if _, err := c.Do(r); err == nil || called {
		t.Fatalf("unsafe DNS reached dial: called=%v error=%v", called, err)
	}
	next, _ := http.NewRequest("GET", "https://other.example/hook", nil)
	if err := c.CheckRedirect(next, []*http.Request{r}); err == nil {
		t.Fatal("cross-origin redirect allowed")
	}
}

func TestTargetPolicyDialsCheckedPublicIP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "hooks.example" {
			t.Errorf("original Host lost: %s", r.Host)
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	p := NewTargetPolicy(nil)
	p.lookup = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}
	p.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "93.184.216.34:80" {
			t.Errorf("unchecked dial destination %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(server.URL, "http://"))
	}
	response, err := p.Client(time.Second).Get("http://hooks.example/path")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 204 {
		t.Fatal(response.StatusCode)
	}
}

func TestPrivateExceptionsNeverPermitMetadataOrLoopback(t *testing.T) {
	for _, raw := range []string{"http://[fd00:ec2::254]", "http://[fd20:ce::254]", "http://168.63.129.16", "http://127.0.0.1", "http://169.254.169.254"} {
		p := NewTargetPolicy([]string{raw})
		if err := p.Validate(context.Background(), raw); err == nil {
			t.Fatalf("unsafe exception allowed: %s", raw)
		}
	}
}

func TestTargetSyntaxBasicChecksWithoutDNS(t *testing.T) {
	p := NewTargetPolicy([]string{"https://10.0.0.1:8443", "http://127.0.0.1", "http://169.254.169.254"})
	p.lookup = func(context.Context, string) ([]net.IPAddr, error) {
		t.Fatal("saving must not resolve DNS")
		return nil, nil
	}
	for _, raw := range []string{"https://pending.example/hook", "https://nexus-wiki-test.gateio.tech/api", "https://10.0.0.1:8443/hook", "http://93.184.216.34/hook", "https://example.com:1/hook", "https://example.com:65535/hook"} {
		if err := p.ValidateSyntax(raw); err != nil {
			t.Errorf("valid URL rejected: %s: %v", raw, err)
		}
	}
	for _, raw := range []string{"http://localhost/hook", "http://LOCALHOST./hook", "http://foo.localhost/hook", "http://127.0.0.1", "http://[::1]", "http://169.254.169.254", "https://10.0.0.1/hook", "http://10.0.0.1:8443", "https://example.com:0", "https://example.com:65536", "https://example.com:", "https://example.com:abc"} {
		if err := p.ValidateSyntax(raw); err == nil {
			t.Errorf("invalid target accepted: %s", raw)
		}
	}
}

func TestTargetPolicyNeverFollowsRedirects(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/hook" {
			http.Redirect(w, r, "/destination", http.StatusTemporaryRedirect)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	p := NewTargetPolicy(nil)
	p.lookup = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
	}
	p.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(server.URL, "http://"))
	}
	_, err := p.Client(time.Second).Get("http://hooks.example/hook")
	if err == nil || calls != 1 {
		t.Fatalf("redirect followed: calls=%d err=%v", calls, err)
	}
}

func TestTargetPolicyReportsSafeSpecificReasons(t *testing.T) {
	p := NewTargetPolicy(nil)
	for _, tc := range []struct{ url, reason string }{
		{"https://example.com:65536/secret-path?token=secret-value", "invalid_port"},
		{"http://localhost/hook", "localhost_blocked"},
		{"http://127.0.0.1/hook", "loopback_blocked"},
		{"http://10.0.0.1/hook", "private_ip_not_allowed"},
		{"http://169.254.169.254/hook", "link_local_blocked"},
		{"https://user:secret-value@example.com/secret-path", "credentials_in_url"},
	} {
		err := p.ValidateSyntax(tc.url)
		if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "secret-") {
			t.Errorf("unsafe or vague error for %s: %v", tc.reason, err)
		}
	}
}

func TestTargetLogURLRedactsSecrets(t *testing.T) {
	for _, raw := range []string{
		"https://user:secret-password@example.com/api/hook?token=secret-query#secret-fragment",
		"https://open.feishu.cn/open-apis/bot/v2/hook/secret-bot-token",
		"https://open.larksuite.com/open-apis/bot/v2/hook/secret-bot-token",
	} {
		got := TargetLogURL(raw)
		if strings.Contains(got, "secret-") || strings.Contains(got, "user:") || !strings.HasPrefix(got, "https://") {
			t.Fatalf("unsafe URL: %s", got)
		}
	}
	if got := TargetLogURL("https://example.com:8443/api/hook"); got != "https://example.com:8443/api/hook" {
		t.Fatal(got)
	}
}

func TestTargetFailureMessageUnwrapsWithoutURL(t *testing.T) {
	policy := NewTargetPolicy(nil)
	policy.lookup = func(context.Context, string) ([]net.IPAddr, error) { return nil, fmt.Errorf("resolver secret-value") }
	_, err := policy.Client(time.Second).Get("https://example.com/secret-path?token=secret-query")
	message, ok := TargetFailureMessage(err)
	if !ok || !strings.Contains(message, "dns_resolution_failed") || strings.Contains(message, "secret-") || errors.Is(err, ErrUnsafeTarget) {
		t.Fatalf("unsafe DNS diagnostic or wrong retry classification: %s", message)
	}
	first, _ := http.NewRequest("GET", "https://example.com/hook", nil)
	err = policy.Client(time.Second).CheckRedirect(first, []*http.Request{first})
	message, ok = TargetFailureMessage(err)
	if !ok || !strings.Contains(message, "redirect_blocked") || !errors.Is(err, ErrUnsafeTarget) {
		t.Fatalf("missing redirect diagnostic: %s", message)
	}
}
