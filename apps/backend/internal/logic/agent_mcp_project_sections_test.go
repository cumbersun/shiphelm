package logic

import (
	"encoding/base64"
	"testing"
)

func TestV2ProjectSectionsAndBoundPagination(t *testing.T) {
	if !ValidAgentProjectDetailSections("schedule,materials,related_projects") {
		t.Fatal("missing supported project sections")
	}
	for _, o := range []AgentProjectSectionOptions{{Limit: 101}, {Limit: -1}, {ScheduleCursor: "not-base64"}, {MaterialsCursor: base64.RawURLEncoding.EncodeToString([]byte(`{"after":"x","fingerprint":"wrong"}`))}} {
		if _, err := normalizeAgentProjectSectionOptions("p", "u", o); err == nil {
			t.Fatalf("invalid or unrelated cursor accepted: %+v", o)
		}
	}
}
