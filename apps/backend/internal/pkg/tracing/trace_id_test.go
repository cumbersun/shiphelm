package tracing

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

var hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

func TestNewIsBareHex(t *testing.T) {
	seen := make(map[string]struct{}, 500)
	for i := 0; i < 500; i++ {
		id := New()
		if !hex32.MatchString(id) {
			t.Fatalf("New() = %q，必须是 32 位小写 hex", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != 500 {
		t.Fatalf("500 次只生成了 %d 个不同值，随机性有问题", len(seen))
	}
}

// Normalize 的口径必须与 limen 的 _make_trace_context 完全一致，
// 否则会出现「我方认为合法、limen 却丢弃」——而 limen 丢弃后会自己生成
// 一个 uuid4，链路照样断，且断得很隐蔽（两边各有各的 id，都不报错）。
func TestNormalizeMatchesLimenRules(t *testing.T) {
	cases := []struct {
		name, in, want string
		ok             bool
	}{
		{"裸 hex 原样通过", "70230cb593e44142b39bdfa78e0184b8", "70230cb593e44142b39bdfa78e0184b8", true},
		{"带横杠 UUID 去横杠", "70230cb5-93e4-4142-b39b-dfa78e0184b8", "70230cb593e44142b39bdfa78e0184b8", true},
		{"大写转小写", "70230CB593E44142B39BDFA78E0184B8", "70230cb593e44142b39bdfa78e0184b8", true},
		{"剥掉非 hex 首段", "app-70230cb593e44142b39bdfa78e0184b8", "70230cb593e44142b39bdfa78e0184b8", true},
		{"长度不够判不可用", "70230cb5", "", false},
		{"含非 hex 字符判不可用", "zzz30cb593e44142b39bdfa78e0184b8", "", false},
		{"空串判不可用", "   ", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := Normalize(c.in)
			if ok != c.ok || got != c.want {
				t.Fatalf("Normalize(%q) = (%q,%v), want (%q,%v)", c.in, got, ok, c.want, c.ok)
			}
		})
	}
}

// 不可用的输入必须换成新的，绝不能把垃圾值发给 limen——
// 发过去它会丢弃并自己生成，我方却以为自己发过了。
func TestNormalizeOrNewAlwaysUsable(t *testing.T) {
	for _, in := range []string{"", "  ", "not-a-trace", "70230cb5"} {
		got := NormalizeOrNew(in)
		if !hex32.MatchString(got) {
			t.Fatalf("NormalizeOrNew(%q) = %q，必须仍是可用的 32 位 hex", in, got)
		}
	}
	// 合法输入要原样保留，不能无谓换值（换了就和调用方日志里的对不上）。
	const good = "70230cb593e44142b39bdfa78e0184b8"
	if got := NormalizeOrNew(good); got != good {
		t.Fatalf("NormalizeOrNew(%q) = %q，合法输入不该被替换", good, got)
	}
}

// 这条是「不需要文档」的可执行版本：拿到的 id 能原样拼进 Langfuse 的 trace URL。
func TestIDGoesStraightIntoLangfuseURL(t *testing.T) {
	for _, id := range []string{New(), NormalizeOrNew("70230cb5-93e4-4142-b39b-dfa78e0184b8")} {
		url := "https://langfuse.example/project/p1/traces/" + id // 注意：没有任何 Replace
		if strings.Contains(url, "-") {
			t.Fatalf("URL = %q 含横杠，说明查的人还得手动转换一次", url)
		}
	}
}

// FromRequest 必须以 OTel 的 trace id 为准。
//
// 这是整条链路"只有一个值"的支点：响应信封的 rid（internal/lifecyclehttp）
// 和 [audit_access] 日志的 rid（internal/middleware）取的都是 OTel 那个值。
// 这里另生成一个，四处就分裂成两套——而且都是 32 位 hex，形态一致、
// 肉眼分不出，只有真拿去搜才发现对不上。
func TestFromRequestPrefersOTelTraceID(t *testing.T) {
	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("构造 trace id: %v", err)
	}
	spanCtx := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8},
	})
	req := httptest.NewRequest("POST", "/api/abee/limen/threads", nil)
	// 客户端自带一个不同的值，也必须让位给 OTel——否则 rid 与 trace id 又分家。
	req.Header.Set(RequestIDHeader, "11111111111111111111111111111111")
	req = req.WithContext(trace.ContextWithSpanContext(req.Context(), spanCtx))

	if got := FromRequest(req); got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("FromRequest() = %q，必须等于 OTel trace id", got)
	}
}

func TestFromRequestFallsBackToClientHeader(t *testing.T) {
	req := httptest.NewRequest("POST", "/api/abee/limen/threads", nil)
	req.Header.Set(RequestIDHeader, "70230CB5-93E4-4142-B39B-DFA78E0184B8")

	if got := FromRequest(req); got != "70230cb593e44142b39bdfa78e0184b8" {
		t.Fatalf("FromRequest() = %q，应把客户端的 UUID 收敛成裸小写 hex", got)
	}
}

func TestFromRequestAlwaysReturnsBareHex(t *testing.T) {
	for _, raw := range []string{"", "   ", "not-a-trace", "短", "ZZZZ"} {
		req := httptest.NewRequest("POST", "/api/abee/limen/threads", nil)
		if raw != "" {
			req.Header.Set(RequestIDHeader, raw)
		}
		got := FromRequest(req)
		if !hex32.MatchString(got) {
			t.Errorf("FromRequest(%q) = %q，任何输入都必须产出 32 位小写 hex——"+
				"发不出合法值时 limen 会自己生成，链路就断了", raw, got)
		}
	}
	if got := FromRequest(nil); !hex32.MatchString(got) {
		t.Errorf("FromRequest(nil) = %q，必须仍给出合法值", got)
	}
}
