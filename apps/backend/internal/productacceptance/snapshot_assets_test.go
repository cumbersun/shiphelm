package productacceptance

import (
	"strings"
	"testing"
)

func TestSnapshotMediaReferences(t *testing.T) {
	refs, err := snapshotMediaReferences([]byte(`{"resultHtml":"<p>ok<img src=\"https://media.test/a.png?signature=old\" alt=\"evidence\"><video src=\"https://media.test/b.mp4\"></video><a href=\"https://media.test/c.pdf\">file</a></p>"}`), []AssetSource{{Kind: "storage", Bucket: "bucket", PublicURLTemplate: "https://media.test/{key}"}})
	if err != nil || len(refs) != 3 {
		t.Fatalf("refs %+v %v", refs, err)
	}
	if _, err := snapshotMediaReferences([]byte(`{"resultHtml":"<img src=\"https://unmanaged.test/a.png\">"}`), nil); err == nil {
		t.Fatal("unmanaged report media accepted as frozen evidence")
	}
	out, err := RewriteSnapshotContent([]byte(`{"report":{"resultHtml":"<p>ok<img src=\"https://media.test/a.png?signature=old\"><script>alert(1)</script></p>"},"bugIds":[]}`), []SnapshotAttachment{{ID: "attachment", OriginalURL: "https://media.test/a.png?signature=old"}}, func(id string) string { return "/restricted/" + id })
	if err != nil || strings.Contains(string(out), "media.test") || strings.Contains(string(out), "script") || !strings.Contains(string(out), "/restricted/attachment") {
		t.Fatalf("raw media escaped protected rendering: %s %v", out, err)
	}
}

func TestSnapshotRejectsUnprovenEmbeddedEvidence(t *testing.T) {
	for _, content := range []string{`{"resultHtml":"<img srcset=\"https://media.test/a.png 2x\">"}`, `{"resultHtml":"<iframe src=\"https://media.test/frame\"></iframe>"}`} {
		if _, err := snapshotMediaReferences([]byte(content), []AssetSource{{Kind: "storage", Bucket: "bucket", PublicURLTemplate: "https://media.test/{key}"}}); err == nil {
			t.Fatalf("unproven media accepted: %s", content)
		}
	}
}

func TestSnapshotAlsoRewritesAttachmentURLsInText(t *testing.T) {
	content := []byte(`{"report":{"basicInfo":{"reference":"https://media.test/file?signature=old"},"resultHtml":"<a href=\"https://media.test/file?signature=old\">https://media.test/file?signature=old</a>"},"bugIds":[]}`)
	out, err := RewriteSnapshotContent(content, []SnapshotAttachment{{ID: "asset", OriginalURL: "https://media.test/file?signature=old"}}, func(string) string { return "/restricted/asset" })
	if err != nil || strings.Contains(string(out), "media.test") || strings.Contains(string(out), "signature") {
		t.Fatalf("raw signed URL escaped in caption/plain field: %s %v", out, err)
	}
}
