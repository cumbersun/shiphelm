package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSkillPackageWireRoundTrip(t *testing.T) {
	ref := SkillRef{SkillID: "skill", Version: "7", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "immutable-object"}
	payload := RunDispatchPayload{SkillRefs: []SkillRef{ref}}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var decoded RunDispatchPayload
	if json.Unmarshal(raw, &decoded) != nil || len(decoded.SkillRefs) != 1 || decoded.SkillRefs[0] != ref || decoded.SkillRefs[0].ValidatePackage() != nil {
		t.Fatalf("lost immutable reference: %s", raw)
	}
	result := SkillResolveResultPayload{SkillID: ref.SkillID, Version: ref.Version, Digest: ref.Digest, PackageObjectID: ref.PackageObjectID, DownloadURL: "https://storage/signed-package"}
	raw, _ = json.Marshal(result)
	var got SkillResolveResultPayload
	if json.Unmarshal(raw, &got) != nil || got.PackageObjectID != ref.PackageObjectID || got.DownloadURL != result.DownloadURL {
		t.Fatalf("lost package download contract: %s", raw)
	}
}

func TestSkillPackageRejectsIncompleteReference(t *testing.T) {
	ref := SkillRef{SkillID: "skill", Version: "7", Digest: strings.Repeat("a", 64), Source: "platform", PackageObjectID: "object"}
	for _, change := range []func(*SkillRef){func(r *SkillRef) { r.Digest = "sha256:" + r.Digest }, func(r *SkillRef) { r.PackageObjectID = "" }, func(r *SkillRef) { r.Source = "local" }, func(r *SkillRef) { r.Version = "" }, func(r *SkillRef) { r.SkillID = "" }} {
		bad := ref
		change(&bad)
		if bad.ValidatePackage() == nil {
			t.Fatalf("accepted invalid reference: %+v", bad)
		}
	}
}
