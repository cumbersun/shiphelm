package workflowexecution

import (
	"strings"
	"testing"
)

func TestManualDocumentValidation(t *testing.T) {
	for _, tc := range []struct {
		kind, name, url, output string
		ok                      bool
	}{
		{"FILE", "plan.md", "", "MARKDOWN", true},
		{"FILE", "plan.pdf", "", "FILE", true},
		{"FILE", "plan.pdf", "", "MARKDOWN", false},
		{"LINK", "方案", "https://example.feishu.cn/docx/abc", "FILE", true},
		{"LINK", "方案", "https://example.larksuite.com/wiki/abc", "FILE", true},
		{"LINK", "方案", "https://example.feishu.cn.evil.com/docx/abc", "FILE", false},
		{"LINK", "方案", "javascript:alert(1)", "FILE", false},
		{"LINK", "方案", "https://example.feishu.cn/docx/abc", "MARKDOWN", true},
		{"LINK", "方案", "https://example.feishu.cn/docx/abc", "HTML", true},
		{"LINK", "方案", "https://example.feishu.cn/docx/abc", "TEXT", true},
		{"LINK", "方案", "https://example.feishu.cn/docx/abc", "FORM", false},
	} {
		a := ManualArtifact{Kind: tc.kind, FileName: tc.name, URL: tc.url}
		if err := validateManualArtifact(a, tc.output); (err == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestManualDocumentContentUsesArtifactBoundary(t *testing.T) {
	a := ManualArtifact{ID: "a", Kind: "FILE", FileName: "plan.md", Version: "v1"}
	r := Runtime{ResolveManualArtifact: func(id string) (ManualArtifact, error) {
		if id != "a" {
			t.Fatal(id)
		}
		return a, nil
	}, ReadManualArtifact: func(id string) (string, error) { return "# original", nil }}
	m := DocumentMaterial{MaterialRef: MaterialRef{ContentVersion: "v1"}, Type: "FILE", ManualArtifact: &a}
	body, err := r.manualDocumentContent(m)
	if err != nil || body != "# original" {
		t.Fatalf("%q %v", body, err)
	}
	a.Kind = "LINK"
	a.URL = "https://test.feishu.cn/docx/abc"
	r.ReadManualArtifact = func(string) (string, error) { t.Fatal("link must not fetch body"); return "", nil }
	if _, err = r.manualDocumentContent(m); err != nil {
		t.Fatal(err)
	}
	a.Version = "v2"
	if _, err = r.manualDocumentContent(m); err == nil {
		t.Fatal("changed source accepted")
	}
}

func TestBrowserDocumentMetadata(t *testing.T) {
	good := BrowserDocument{ID: "00000000-0000-4000-8000-000000000001", Name: "plan.md", Size: 12, SHA256: strings.Repeat("a", 64)}
	if err := validateBrowserDocument(good, "MARKDOWN"); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Name = "../secret.md"
	if validateBrowserDocument(bad, "MARKDOWN") == nil {
		t.Fatal("path accepted")
	}
	bad = good
	bad.SHA256 = "content"
	if validateBrowserDocument(bad, "MARKDOWN") == nil {
		t.Fatal("invalid checksum accepted")
	}
}

func TestBrowserContentNeverUploads(t *testing.T) {
	r := Runtime{}
	m := DocumentMaterial{Title: "local.md", Type: "FILE", BrowserFile: &BrowserDocument{SHA256: strings.Repeat("a", 64)}}
	body, err := r.browserDocumentContent(m)
	if err != nil || !strings.Contains(body, "未上传") {
		t.Fatalf("%s %v", body, err)
	}
	r.ResolveManualArtifact = func(string) (ManualArtifact, error) {
		return ManualArtifact{ID: "published", Kind: "FILE", FileName: "local.md", Version: "v1", Checksum: m.BrowserFile.SHA256}, nil
	}
	r.ReadManualArtifact = func(string) (string, error) { return "original text", nil }
	m.PublishedArtifactID = "published"
	body, err = r.browserDocumentContent(m)
	if err != nil || body != "original text" {
		t.Fatalf("%s %v", body, err)
	}
}

func TestBrowserDocumentChecksumMatchesStorage(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	for _, stored := range []string{digest, "sha256:" + digest} {
		if !browserChecksumMatches(stored, digest) {
			t.Errorf("storage checksum %q should match browser digest", stored)
		}
	}
	for _, stored := range []string{"", "sha256:", "sha256:" + strings.Repeat("cd", 32), "md5:" + digest} {
		if browserChecksumMatches(stored, digest) {
			t.Errorf("invalid or different checksum %q matched", stored)
		}
	}
}
