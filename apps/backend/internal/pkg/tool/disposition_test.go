package tool

import (
	"strings"
	"testing"
)

func TestBuildAttachmentContentDispositionASCII(t *testing.T) {
	got := BuildAttachmentContentDisposition("report.html", "attachment")
	want := `attachment; filename="report.html"`
	if got != want {
		t.Fatalf("BuildAttachmentContentDisposition() = %q, want %q", got, want)
	}
}

func TestBuildAttachmentContentDispositionChineseUsesRFC5987(t *testing.T) {
	got := BuildAttachmentContentDisposition("测试报告.html", "attachment")
	if !strings.Contains(got, `attachment; filename="____.html"`) {
		t.Fatalf("fallback filename missing from disposition: %q", got)
	}
	if !strings.Contains(got, "filename*=UTF-8''%E6%B5%8B%E8%AF%95%E6%8A%A5%E5%91%8A.html") {
		t.Fatalf("RFC 5987 filename missing from disposition: %q", got)
	}
}

func TestBuildAttachmentContentDispositionFallback(t *testing.T) {
	got := BuildAttachmentContentDisposition("", "materials.zip")
	want := `attachment; filename="materials.zip"`
	if got != want {
		t.Fatalf("BuildAttachmentContentDisposition() = %q, want %q", got, want)
	}
}
