package localconversation

import (
	"testing"
)

func TestArtifactReplyEvidenceRequiresRealMarkdownLink(t *testing.T) {
	body := "[秋天](/work/docs/秋天.md)\n\n[ref][r]\n\n[r]: docs/a.html\n\n/work/docs/plain.md\n\n`[code](/work/docs/code.md)`\n\n![image](/work/docs/image.png)\n\n[web](https://example.com/a.md)"
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"/work/docs/秋天.md", true}, {"docs/a.html", true},
		{"/work/docs/plain.md", false}, {"/work/docs/code.md", false},
		{"/work/docs/image.png", false}, {"https://example.com/a.md", false},
	} {
		if got := artifactReplyContains(body, tc.raw); got != tc.want {
			t.Fatalf("%s: %v", tc.raw, got)
		}
	}
}

func TestArtifactAbsolutePathNormalization(t *testing.T) {
	for _, tc := range []struct{ raw, root, want string }{
		{"file:///work/docs/%E7%A7%8B%E5%A4%A9.md#L2", "", "/work/docs/秋天.md"},
		{"docs/plan.md:12", "/work", "/work/docs/plan.md"},
		{"docs/plan.md", "", ""}, {"https://example.com/a.md", "", ""},
		{"file://remote/work/a.md", "", ""}, {"//remote/a.md", "", ""},
		{"/work/../work/a.md", "", "/work/a.md"},
	} {
		got, err := artifactAbsolutePath(tc.raw, tc.root, true)
		if tc.want == "" {
			if err == nil {
				t.Fatalf("accepted %s", tc.raw)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%s: %s %v", tc.raw, got, err)
		}
	}
}
