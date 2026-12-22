package webhook

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrUnsafeTarget = errors.New("webhook target is not permitted")

type TargetPolicy struct {
	privateOrigins map[string]bool
	lookup         func(context.Context, string) ([]net.IPAddr, error)
	dial           func(context.Context, string, string) (net.Conn, error)
}

// Private origins are deployment-owned exact scheme/host/port entries, never user input.
// Loopback, link-local and special-use ranges cannot be allowed by this exception.
func NewTargetPolicy(privateOrigins []string) *TargetPolicy {
	p := &TargetPolicy{privateOrigins: map[string]bool{}, lookup: net.DefaultResolver.LookupIPAddr, dial: (&net.Dialer{Timeout: 10 * time.Second}).DialContext}
	for _, raw := range privateOrigins {
		u, err := parseTarget(raw)
		if err == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
			p.privateOrigins[targetOrigin(u)] = true
		}
	}
	return p
}

func parseTarget(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, targetError("invalid_url", "URL 格式或端口格式无效")
	}
	if u.Hostname() == "" {
		return nil, targetError("missing_host", "URL 缺少主机名")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, targetError("invalid_scheme", "仅允许 HTTP 或 HTTPS")
	}
	if u.User != nil {
		return nil, targetError("credentials_in_url", "URL 不允许包含账号密码")
	}
	if u.Fragment != "" {
		return nil, targetError("fragment_not_allowed", "URL 不允许包含 fragment")
	}
	if strings.Contains(u.Hostname(), "%") {
		return nil, targetError("zone_not_allowed", "不允许 IPv6 zone 标识")
	}
	if strings.HasSuffix(u.Host, ":") {
		return nil, targetError("invalid_port", "端口不能为空，必须为 1–65535")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, targetError("invalid_port", "端口必须为 1–65535")
		}
	}
	return u, nil
}
func targetOrigin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

var deniedTargetRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("168.63.129.16/32"),  // Azure platform virtual address.
	netip.MustParsePrefix("fd00:ec2::254/128"), // AWS IPv6 instance metadata.
	netip.MustParsePrefix("fd20:ce::254/128"),  // Google IPv6 instance metadata.
}

func validateTargetIP(ip net.IP, private bool) error {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return targetError("invalid_ip", "目标 IP 无效")
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return targetError("loopback_blocked", "禁止连接本机回环地址")
	}
	if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return targetError("link_local_blocked", "禁止连接链路本地地址（含云元数据地址）")
	}
	if !addr.IsGlobalUnicast() {
		return targetError("non_unicast_blocked", "禁止连接非单播或未指定地址")
	}
	for _, prefix := range deniedTargetRanges {
		if prefix.Contains(addr) {
			return targetError("reserved_ip_blocked", "禁止连接保留或云平台特殊地址")
		}
	}
	if addr.IsPrivate() && !private {
		return targetError("private_ip_not_allowed", "目标为私网 IP，来源未匹配 AllowedPrivateOrigins")
	}
	return nil
}

func (p *TargetPolicy) addresses(ctx context.Context, host, origin string) ([]net.IPAddr, error) {
	var addresses []net.IPAddr
	if ip := net.ParseIP(host); ip != nil {
		addresses = []net.IPAddr{{IP: ip}}
	} else {
		var err error
		addresses, err = p.lookup(ctx, host)
		if err != nil {
			return nil, &TargetError{Code: "dns_resolution_failed", Reason: "目标域名 DNS 解析失败", Retryable: true}
		}
	}
	if len(addresses) == 0 {
		return nil, targetError("dns_no_addresses", "DNS 未返回目标 IP")
	}
	for _, a := range addresses {
		if a.Zone != "" {
			return nil, targetError("zone_not_allowed", "不允许 IPv6 zone 标识")
		}
		if err := validateTargetIP(a.IP, p.privateOrigins[origin]); err != nil {
			return nil, err
		}
	}
	return addresses, nil
}

// ValidateSyntax checks URL structure and literal IPs without DNS or network requests.
// Domain resolution and the actual destination are checked again when dialing.
func (p *TargetPolicy) ValidateSyntax(raw string) error {
	u, err := parseTarget(raw)
	if err != nil {
		return err
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return targetError("localhost_blocked", "禁止 localhost 及其子域名")
	}
	if ip := net.ParseIP(host); ip != nil {
		return validateTargetIP(ip, p.privateOrigins[targetOrigin(u)])
	}
	return nil
}

func (p *TargetPolicy) Validate(ctx context.Context, raw string) error {
	u, err := parseTarget(raw)
	if err != nil {
		return err
	}
	_, err = p.addresses(ctx, u.Hostname(), targetOrigin(u))
	return err
}

type targetOriginKey struct{}
type guardedTransport struct {
	policy    *TargetPolicy
	transport *http.Transport
}

func (g guardedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	u, err := parseTarget(r.URL.String())
	if err != nil {
		return nil, err
	}
	// Bind the private-address exception to this request's complete origin.
	r = r.Clone(context.WithValue(r.Context(), targetOriginKey{}, targetOrigin(u)))
	return g.transport.RoundTrip(r)
}
func (p *TargetPolicy) Client(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // Environment proxies must not bypass destination validation.
	transport.DisableKeepAlives = true
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, targetError("invalid_dial_address", "连接目标地址格式无效")
		}
		origin, _ := ctx.Value(targetOriginKey{}).(string)
		addresses, err := p.addresses(ctx, host, origin)
		if err != nil {
			return nil, err
		}
		// Dial the checked IP directly, retaining the original hostname for HTTP/TLS.
		for _, ip := range addresses {
			conn, dialErr := p.dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			err = dialErr
		}
		return nil, err
	}
	return &http.Client{Timeout: timeout, Transport: guardedTransport{p, transport}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return targetError("redirect_blocked", "禁止自动跟随 HTTP 重定向，请配置最终接收地址")
	}}
}
