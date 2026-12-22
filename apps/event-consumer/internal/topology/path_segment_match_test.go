package topology

import "testing"

// REQ-3560：段内通配加字面后缀（{*}:complete）必须能匹配，同时不能放宽既有行为。
func TestMatchPathSegment(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		pattern string
		actual  string
		want    bool
	}{
		{name: "exact literal", pattern: "artifacts", actual: "artifacts", want: true},
		{name: "literal mismatch", pattern: "artifacts", actual: "bugs", want: false},
		{name: "whole segment wildcard", pattern: "{*}", actual: "upload-1", want: true},
		{name: "wildcard with action suffix", pattern: "{*}:complete", actual: "upload-1:complete", want: true},
		{name: "wrong action suffix", pattern: "{*}:complete", actual: "upload-1:cancel", want: false},
		{name: "empty parameter is rejected", pattern: "{*}:complete", actual: ":complete", want: false},
		{name: "missing suffix", pattern: "{*}:complete", actual: "upload-1", want: false},
		{name: "prefix form", pattern: "batch-{*}", actual: "batch-7", want: true},
		{name: "prefix form mismatch", pattern: "batch-{*}", actual: "job-7", want: false},
	}
	for _, testCase := range cases {
		tc := testCase
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := matchPathSegment(tc.pattern, tc.actual); got != tc.want {
				t.Fatalf("matchPathSegment(%q, %q) = %v, want %v", tc.pattern, tc.actual, got, tc.want)
			}
		})
	}
}
