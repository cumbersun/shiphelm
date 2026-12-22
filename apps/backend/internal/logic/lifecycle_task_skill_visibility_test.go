package logic

import (
	"strings"
	"testing"
)

func TestNormalizeOrderedSkillIDsDeduplicatesAndPreservesOrder(t *testing.T) {
	got, err := normalizeOrderedSkillIDs([]string{" skill-2 ", "skill-1", "skill-2"})
	if err != nil {
		t.Fatalf("normalizeOrderedSkillIDs() error = %v", err)
	}
	want := []string{"skill-2", "skill-1"}
	if len(got) != len(want) {
		t.Fatalf("normalized = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("normalized[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestValidateVisibleSkillIDsAllowsVisibleSkillsWithoutNodeBinding(t *testing.T) {
	visible := map[string]bool{"skill-unbound": true}
	if err := validateVisibleSkillIDs([]string{"skill-unbound"}, visible); err != nil {
		t.Fatalf("validateVisibleSkillIDs() error = %v", err)
	}
}

func TestValidateVisibleSkillIDsRejectsInvisibleSkill(t *testing.T) {
	if err := validateVisibleSkillIDs([]string{"skill-hidden"}, map[string]bool{}); err == nil {
		t.Fatal("expected invisible skill to be rejected")
	}
}

func TestBuildSkillUsageEventsSkipsAutomaticEmptySelection(t *testing.T) {
	events := buildSkillUsageEvents("task-1", "user-1", "template-node-1", "node-1", "work-item-1", nil)
	if len(events) != 0 {
		t.Fatalf("events = %#v, want empty", events)
	}
}

func TestBuildSkillUsageEventsCreatesOneEventPerExplicitSkill(t *testing.T) {
	events := buildSkillUsageEvents("task-1", "user-1", "template-node-1", "node-1", "work-item-1", []string{"skill-2", "skill-1"})
	if len(events) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(events))
	}
	if events[0].SkillID != "skill-2" || events[1].SkillID != "skill-1" {
		t.Fatalf("events order = %#v", events)
	}
	if events[0].TemplateNodeID != "template-node-1" || events[0].RequirementNodeID != "node-1" || events[0].WorkItemID != "work-item-1" {
		t.Fatalf("event context = %#v", events[0])
	}
}

func TestSkillUsageEventInsertCastsWorkItemIDToUUID(t *testing.T) {
	normalized := strings.Join(strings.Fields(strings.ToLower(skillUsageEventInsertSQL)), " ")
	if !strings.Contains(normalized, "nullif(?, '')::uuid, ?, nullif(?, '')::uuid") {
		t.Fatalf("work_item_id insert must preserve nullable UUID semantics: %s", skillUsageEventInsertSQL)
	}
}
