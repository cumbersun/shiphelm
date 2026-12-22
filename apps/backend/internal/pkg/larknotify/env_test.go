package larknotify

import "testing"

func TestResolveEnvDisplay(t *testing.T) {
	t.Parallel()
	cases := []struct {
		label, mode, want string
	}{
		{"生产集群A", "dev", "生产集群A"},
		{"", "pro", "生产环境"},
		{"", "prod", "生产环境"},
		{"", "dev", "开发环境"},
		{"", "staging", "预发环境"},
		{"", "test", "测试环境"},
		{"", "", "未标注环境"},
		{"", "custom-mode", "custom-mode"},
	}
	for _, tc := range cases {
		if got := ResolveEnvDisplay(tc.label, tc.mode); got != tc.want {
			t.Errorf("ResolveEnvDisplay(%q,%q)=%q want %q", tc.label, tc.mode, got, tc.want)
		}
	}
}
