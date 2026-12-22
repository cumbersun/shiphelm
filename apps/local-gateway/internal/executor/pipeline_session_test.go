package executor

import (
	"strings"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/client"
)

func TestPromptForContinuedTaskPreservesPromptAndRelinksTaskID(t *testing.T) {
	oldTaskID := "task-old"
	newTaskID := "task-new"
	original := "完整首次 prompt\n任务 ID: " + oldTaskID + "\n回传地址 /tasks/" + oldTaskID + "/status"
	got := promptForContinuedTask(original, oldTaskID, newTaskID)
	if strings.Contains(got, oldTaskID) {
		t.Fatalf("continued prompt still contains old task ID: %q", got)
	}
	if strings.Count(got, newTaskID) != 2 {
		t.Fatalf("continued prompt = %q, want both task references relinked", got)
	}
	if strings.ReplaceAll(got, newTaskID, oldTaskID) != original {
		t.Fatalf("continued prompt changed content beyond task ID: %q", got)
	}
}

func TestSameTaskScopeRequiresMatchingRequirementCardAndNode(t *testing.T) {
	base := &client.TaskDetail{RequirementID: "req-1", CardID: "card-1", RequirementNodeID: "node-1"}
	if !sameTaskScope(base, &client.TaskDetail{RequirementID: "req-1", CardID: "card-1", RequirementNodeID: "node-1"}) {
		t.Fatal("matching tasks should share a continuation scope")
	}
	if sameTaskScope(base, &client.TaskDetail{RequirementID: "req-1", CardID: "card-2", RequirementNodeID: "node-1"}) {
		t.Fatal("tasks from different cards must not share a continuation scope")
	}
	if sameTaskScope(base, nil) {
		t.Fatal("nil source task must not share a continuation scope")
	}
}

func TestSameTaskSkillsRequiresSameOrderedSnapshot(t *testing.T) {
	if !sameTaskSkills(&client.TaskDetail{SkillIDs: []string{"skill-a", "skill-b"}}, &client.TaskDetail{SkillIDs: []string{"skill-a", "skill-b"}}) {
		t.Fatal("matching skill snapshots should be reusable")
	}
	if sameTaskSkills(&client.TaskDetail{SkillIDs: []string{"skill-a", "skill-b"}}, &client.TaskDetail{SkillIDs: []string{"skill-b", "skill-a"}}) {
		t.Fatal("reordered skill snapshots must not be treated as identical")
	}
	if !sameTaskSkills(&client.TaskDetail{SkillID: "legacy"}, &client.TaskDetail{SkillIDs: []string{"legacy"}}) {
		t.Fatal("legacy single skill should match the normalized skill list")
	}
}
