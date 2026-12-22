package auto

import (
	"context"
	"testing"
)

func TestArtifactTargetIDFallsBackAcrossAllMaterialOwners(t *testing.T) {
	tests := []struct {
		name string
		ids  []string
		want string
	}{
		{name: "bug execution", ids: []string{"bug-1", "work-item-1", "node-1", "requirement-1", "task-1"}, want: "bug-1"},
		{name: "requirement work item", ids: []string{"", "work-item-1", "node-1", "requirement-1", "task-1"}, want: "work-item-1"},
		{name: "manual node upload", ids: []string{"", "", "node-1", "requirement-1", ""}, want: "node-1"},
		{name: "manual requirement upload", ids: []string{"", "", "", "requirement-1", ""}, want: "requirement-1"},
		{name: "task fallback", ids: []string{"", "", "", "", "task-1"}, want: "task-1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := artifactTargetID(tt.ids...); got != tt.want {
				t.Fatalf("artifactTargetID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestApplyArtifactAccessFieldsKeepsLinkMetadataOnly(t *testing.T) {
	payload := map[string]any{
		"sourceUrl":   "https://example.com/document",
		"downloadUrl": "/stale/download",
		"artifactUrl": "/stale/artifact",
	}

	applyArtifactAccessFields(payload, "artifact-link-1", "LINK", "https://example.com/document")

	for _, field := range []string{"sourceUrl", "downloadUrl", "artifactUrl"} {
		if _, exists := payload[field]; exists {
			t.Fatalf("LINK payload must not expose fetchable field %q: %#v", field, payload)
		}
	}
	if payload["linkedUrl"] != "https://example.com/document" || payload["materialKind"] != "link" {
		t.Fatalf("LINK metadata missing: %#v", payload)
	}
	if payload["contentAccess"] != "metadata_only" || payload["fetchAllowed"] != false {
		t.Fatalf("LINK fetch policy missing: %#v", payload)
	}
}

func TestApplyArtifactAccessFieldsPreservesFileDownloadContract(t *testing.T) {
	payload := map[string]any{"linkedUrl": "https://example.com/stale"}

	applyArtifactAccessFields(payload, "artifact-file-1", "FILE", "")

	want := "/internal/v1/artifacts/artifact-file-1/content"
	for _, field := range []string{"sourceUrl", "downloadUrl", "artifactUrl"} {
		if payload[field] != want {
			t.Fatalf("%s = %#v, want %q", field, payload[field], want)
		}
	}
	if _, exists := payload["linkedUrl"]; exists {
		t.Fatalf("FILE payload retained linkedUrl: %#v", payload)
	}
}

func TestREQ6943MissionArtifactHasItsOwnScope(t *testing.T) {
	payload, e := buildArtifact(context.Background(), nil, "art-1", "artifact.created", map[string]any{"missionId": "mis-1", "missionSpaceId": "space-1", "missionSpaceName": "空间", "missionBusinessId": "biz-1", "missionBusinessIds": []string{"biz-1", "biz-2"}, "artifactKind": "LINK", "sourceUrl": "https://example.com/link"})
	if e != nil {
		t.Fatal(e)
	}
	if payload["targetId"] != "mis-1" || payload["spaceId"] != "space-1" || payload["businessId"] != "biz-1" || payload["metadata"].(map[string]any)["codriveMissionId"] != "mis-1" {
		t.Fatal(payload)
	}
	if payload["fetchAllowed"] != false {
		t.Fatal("link became fetchable")
	}
}
