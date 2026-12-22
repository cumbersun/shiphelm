package lexorank

import (
	"sort"
	"testing"
)

func TestBetweenOrdering(t *testing.T) {
	cases := []struct{ a, b string }{
		{"", ""}, {"", "n"}, {"n", ""}, {"b", "c"}, {"", "b"},
		{"az", "b"}, {"an", "b"}, {"z", ""}, {"n", "o"}, {"abc", "abd"},
	}
	for _, tc := range cases {
		got := Between(tc.a, tc.b)
		if !Valid(got) {
			t.Fatalf("Between(%q,%q) = %q invalid", tc.a, tc.b, got)
		}
		if tc.a != "" && got <= tc.a {
			t.Fatalf("Between(%q,%q) = %q not above a", tc.a, tc.b, got)
		}
		if tc.b != "" && got >= tc.b {
			t.Fatalf("Between(%q,%q) = %q not below b", tc.a, tc.b, got)
		}
	}
}

// 反复向同一空隙插入 200 次仍保持全序且键合法（长度退化但不崩）。
func TestBetweenRepeatedInsert(t *testing.T) {
	keys := []string{"n"}
	for i := 0; i < 200; i++ {
		k := Between("", keys[0]) // 一直插最前
		if !Valid(k) || k >= keys[0] {
			t.Fatalf("iter %d: %q vs %q", i, k, keys[0])
		}
		keys = append([]string{k}, keys...)
	}
	for i := 0; i < 200; i++ {
		last := keys[len(keys)-1]
		k := Between(last, "") // 一直插最后
		if !Valid(k) || k <= last {
			t.Fatalf("append iter %d: %q vs %q", i, k, last)
		}
		keys = append(keys, k)
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatal("keys lost total order")
	}
}

func TestNormalize(t *testing.T) {
	if Normalize("") != Default || Normalize("A1") != Default || Normalize("na") != Default {
		t.Fatal("normalize fallback broken")
	}
	if Normalize("abz") != "abz" {
		t.Fatal("valid key altered")
	}
}
