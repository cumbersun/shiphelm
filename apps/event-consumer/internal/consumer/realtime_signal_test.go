package consumer

import "testing"

// 排查"页面没刷新"时，第一个要问的就是这条信号到底来没来、谁发的。
func TestChangeSource(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ path, want string }{
		{path: "/api/agent/bugs", want: "agent"},
		{path: "  /api/agent/requirements/req-1/nodes:assign  ", want: "agent"},
		{path: "/api/bugs", want: "human"},
		{path: "/api/requirements/req-1/artifacts", want: "human"},
		{path: "", want: "human"},
	} {
		if got := changeSource(testCase.path); got != testCase.want {
			t.Fatalf("changeSource(%q) = %q, want %q", testCase.path, got, testCase.want)
		}
	}
}
