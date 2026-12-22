package auto

import "testing"

func TestProjectCreatedRequiresCommittedWikiMapping(t *testing.T) {
	if err := validateProjectEventPayload("project.created", map[string]any{}); err == nil {
		t.Fatal("project.created without wiki mapping must be retried")
	}
	if err := validateProjectEventPayload("project.created", map[string]any{"nexusWikiId": "wiki-1"}); err != nil {
		t.Fatalf("project.created with wiki mapping returned error: %v", err)
	}
}

func TestProjectUpdatedDoesNotRequireWikiMapping(t *testing.T) {
	if err := validateProjectEventPayload("project.updated", map[string]any{}); err != nil {
		t.Fatalf("project.updated returned error: %v", err)
	}
}
