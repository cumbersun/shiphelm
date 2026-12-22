/**
 * @file apps/local-gateway/internal/conversation/testkit/fakecli/fakecli_test.go
 * @module local-conversation/testkit
 * @description 验证可复用 Fake CLI 能输出三种 Provider 协议及 Resume 拒绝场景。
 * @owner Snow-Web3-BE
 */
package fakecli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunEmitsProviderProtocol(t *testing.T) {
	for _, provider := range []string{"codex", "cursor", "claude"} {
		t.Run(provider, func(t *testing.T) {
			var stdout bytes.Buffer
			if err := Run([]string{"--provider", provider, "--scenario", "success"}, strings.NewReader("hello"), &stdout, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			got := stdout.String()
			for _, want := range []string{"session", "text", "completed"} {
				if !strings.Contains(got, `"fixture_kind":"`+want+`"`) {
					t.Errorf("output missing %q: %s", want, got)
				}
			}
		})
	}
}

func TestRunResumeRejected(t *testing.T) {
	var stdout bytes.Buffer
	if err := Run([]string{"--provider", "claude", "--scenario", "resume-rejected"}, strings.NewReader("hello"), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"fixture_kind":"resume_rejected"`) {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
}

func TestRunRejectsUnknownProvider(t *testing.T) {
	if err := Run([]string{"--provider", "other"}, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected validation error")
	}
}
