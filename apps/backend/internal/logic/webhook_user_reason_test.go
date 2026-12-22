package logic

import (
	"strings"
	"testing"
)

// 投递记录这一页存在的意义就是让人看懂"为什么没送到"。
// 这里逐条钉死翻译：翻得出的要是人话，翻不出的必须原样留着，不许编。
func TestDeliveryReasonTextHumanizesCommonFailures(t *testing.T) {
	cases := []struct {
		name           string
		responseStatus int
		raw            string
		wantContains   string
	}{
		{
			name:         "端口没服务",
			raw:          `Post "http://127.0.0.1:9/dead": dial tcp 127.0.0.1:9: connect: connection refused`,
			wantContains: "连接被拒绝",
		},
		{
			name:         "域名解析失败",
			raw:          `Post "https://nope.invalid/hook": dial tcp: lookup nope.invalid: no such host`,
			wantContains: "域名解析失败",
		},
		{
			name:         "超时",
			raw:          `Post "https://slow.example.com/hook": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
			wantContains: "响应超时",
		},
		{
			name:         "证书问题",
			raw:          `Post "https://bad.example.com/hook": x509: certificate has expired or is not yet valid`,
			wantContains: "HTTPS 证书校验失败",
		},
		{
			name:         "连接被断",
			raw:          `Post "https://x.example.com/hook": read tcp 10.0.0.1:1234->10.0.0.2:443: read: connection reset by peer`,
			wantContains: "连接被对方中断",
		},
		{
			name:           "对方鉴权拒收",
			responseStatus: 403,
			raw:            "unexpected status 403",
			wantContains:   "对方拒收（403）",
		},
		{
			name:           "路径不存在",
			responseStatus: 404,
			raw:            "unexpected status 404",
			wantContains:   "地址不存在",
		},
		{
			name:           "限流",
			responseStatus: 429,
			raw:            "unexpected status 429",
			wantContains:   "请求过于频繁",
		},
		{
			name:           "对方 5xx",
			responseStatus: 502,
			raw:            "unexpected status 502",
			wantContains:   "对方服务错误（502）",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := deliveryReasonText(tc.responseStatus, tc.raw)
			if !strings.Contains(got, tc.wantContains) {
				t.Fatalf("原因没翻成人话：want 含 %q，got %q", tc.wantContains, got)
			}
			// 人话之外必须保留技术原文，排查时要对照。
			if !strings.Contains(got, tc.raw) {
				t.Fatalf("丢了原始信息：got %q", got)
			}
		})
	}
}

// 认不出的错误宁可原样显示，也不能套一个似是而非的说法。
func TestDeliveryReasonTextKeepsUnknownErrorsVerbatim(t *testing.T) {
	raw := "some brand new transport failure nobody mapped yet"
	if got := deliveryReasonText(0, raw); got != raw {
		t.Fatalf("未知错误被篡改了：want %q，got %q", raw, got)
	}
}

// 成功的投递没有原因可言，不能凭空造一句。
func TestDeliveryReasonTextEmptyStaysEmpty(t *testing.T) {
	if got := deliveryReasonText(200, "   "); got != "" {
		t.Fatalf("成功的投递不该有原因文案，got %q", got)
	}
}

// 对方返回非 2xx 时存的是它的响应体原文，最多 64KB。
// 一整页 HTML 铺进投递记录会把页面撑爆，必须截断，且不能把汉字劈成乱码。
func TestDeliveryReasonTextTruncatesHugeResponseBody(t *testing.T) {
	huge := strings.Repeat("响", 5000)
	got := deliveryReasonText(500, huge)
	if len([]rune(got)) > 300 {
		t.Fatalf("原始信息没截断，长度 %d 个字符", len([]rune(got)))
	}
	if !strings.Contains(got, "对方服务错误（500）") {
		t.Fatalf("截断时把人话弄丢了：%q", got)
	}
	if !strings.Contains(got, "后续省略") {
		t.Fatalf("截断了却没告诉用户被截了：%q", got)
	}
	if strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("按字节截断产生了乱码：%q", got)
	}
}
