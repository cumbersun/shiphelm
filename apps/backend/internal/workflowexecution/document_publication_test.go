package workflowexecution

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestInlinePublicationMatchesUploadedContent(t *testing.T) {
	sum := sha256.Sum256([]byte("# final"))
	artifact := ManualArtifact{Kind: "FILE", Checksum: "sha256:" + hex.EncodeToString(sum[:])}
	if err := validateInlinePublication(artifact, "# final"); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []ManualArtifact{{Kind: "LINK", Checksum: artifact.Checksum}, {Kind: "FILE"}, {Kind: "FILE", Checksum: "wrong"}} {
		if err := validateInlinePublication(wrong, "# final"); err == nil {
			t.Fatal("accepted mismatched artifact")
		}
	}
	if err := validateInlinePublication(artifact, "# edited"); err == nil {
		t.Fatal("accepted a different version")
	}
}

func TestRevokePublicationDeletesOnlyMatchingCopy(t *testing.T) {
	m := DocumentMaterial{PublishedArtifactID: "published"}
	calls := 0
	remove := func(id string) error {
		calls++
		if id != "published" {
			t.Fatal(id)
		}
		return nil
	}
	if err := revokePublication(&m, "stale", remove); err == nil {
		t.Fatal("stale publication accepted")
	}
	if calls != 0 {
		t.Fatal("deleted stale copy")
	}
	if err := revokePublication(&m, "published", remove); err != nil {
		t.Fatal(err)
	}
	if m.PublishedArtifactID != "" || calls != 1 {
		t.Fatal("publication not revoked")
	}
	if err := revokePublication(&m, "published", remove); err != nil || calls != 1 {
		t.Fatal("retry must be idempotent")
	}
}
