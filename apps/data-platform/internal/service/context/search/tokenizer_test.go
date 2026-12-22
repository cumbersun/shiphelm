package search_test

import (
	"strings"
	"testing"

	"gateai_aicp/apps/data-platform/internal/service/context/search"
)

func TestTokenizerBuildsStableChineseUnigramsBigramsAndIdentifiers(t *testing.T) {
	got := (search.Tokenizer{}).Terms("退款失败后进入补偿队列", "PaymentCallback API_V2")
	want := []string{
		"退", "款", "失", "败", "后", "进", "入", "补", "偿", "队", "列",
		"退款", "款失", "失败", "败后", "后进", "进入", "入补", "补偿", "偿队", "队列",
		"paymentcallback", "payment", "callback", "api_v2", "api", "v", "2",
	}
	terms := strings.Fields(got)
	if len(terms) != len(want) {
		t.Fatalf("terms = %q, want %q", terms, want)
	}
	for i := range want {
		if terms[i] != want[i] {
			t.Fatalf("terms[%d] = %q, want %q (all=%q)", i, terms[i], want[i], terms)
		}
	}
}

func TestTokenizerNormalizesAndDeduplicates(t *testing.T) {
	got := (search.Tokenizer{}).Terms("ＡＰＩ api", "退款退款")
	if got != "api 退 款 退款 款退" {
		t.Fatalf("Terms() = %q", got)
	}
}

func TestHTMLTextDropsExecutableContent(t *testing.T) {
	got := search.HTMLText(`<html><style>.secret{}</style><body><h1>退款方案</h1><script>token = "secret"</script><p>进入补偿队列</p></body></html>`)
	if got != "退款方案 进入补偿队列" {
		t.Fatalf("HTMLText() = %q", got)
	}
}
