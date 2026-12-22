package larkabee

import (
	"strings"
	"testing"
)

func TestCompactCodriveLinks(t *testing.T) {
	base := "https://gate-codriver-test.gatexsecurity.com/"
	url := "https://gate-codriver-test.gatexsecurity.com/project-space/projects/890ac6a7?spaceId=82bc37e3"
	input := "- PRJ-0893 rina（项目）：" + url + "\n其他：" + url + "\n已有 [项目](" + url + ")\n外部 https://example.com/x\n```\n" + url + "\n```"
	got := compactCodriveLinks(input, base)
	if !strings.Contains(got, "- [PRJ-0893 rina（项目）]("+url+")") || !strings.Contains(got, "其他：[查看 Codrive 页面]("+url+")") {
		t.Fatalf("bare links not shortened: %q", got)
	}
	if !strings.Contains(got, "已有 [项目]("+url+")") || !strings.Contains(got, "外部 https://example.com/x") || !strings.Contains(got, "```\n"+url+"\n```") {
		t.Fatalf("existing markdown, external URL or code changed: %q", got)
	}
}
