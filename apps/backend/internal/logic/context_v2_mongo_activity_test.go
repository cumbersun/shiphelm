package logic

import (
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestContextV2MongoActivityLaneIsIndependentlyConfigurable(t *testing.T) {
	t.Parallel()

	logicSvc := NewContextV2Logic(nil, &svc.ServiceContext{Config: config.Config{ContextMCP: config.ContextMCPConf{
		MongoActivityLaneEnabled: true,
	}}})
	lanes := logicSvc.contextV2SearchLanes()
	if len(lanes) != 1 || lanes[0].Name() != "mongo-activity" {
		t.Fatalf("lanes = %#v, want mongo-activity only", lanes)
	}
}

func TestContextV2ActivityCommentContentUsesVisibleText(t *testing.T) {
	t.Parallel()

	doc := activityCommentDocument{
		ID: "comment-1", ItemType: types.ActivityItemTypeComment,
		Author:    activityEventActor{Name: "Bodhi-RD-AI（波迪）"},
		Content:   activityContentDocument{Format: types.ActivityContentFormatHTML, Raw: "<p>第一行</p><script>secret</script><p>MCPPROD_20260901_COMMENT_001</p>"},
		UpdatedAt: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC),
	}
	content, title := contextV2ActivityCommentContent(doc)
	if strings.Contains(content, "secret") || !strings.Contains(content, "MCPPROD_20260901_COMMENT_001") {
		t.Fatalf("content = %q", content)
	}
	if title != "评论 · Bodhi-RD-AI（波迪）" {
		t.Fatalf("title = %q", title)
	}
}

func TestContextV2ActivitySourceFilterDoesNotBroadenCommentSource(t *testing.T) {
	t.Parallel()

	refs := []contextV2ActivityObjectRef{
		{ObjectType: "requirement", ObjectID: "req-1", RequirementID: "req-1"},
		{ObjectType: "task", ObjectID: "task-1", RequirementID: "req-1"},
		{ObjectType: "bug", ObjectID: "bug-2", RequirementID: "req-2"},
	}
	filtered, commentIDs := contextV2FilterActivitySources(refs, []types.ContextV2Ref{{ObjectType: "comment", ObjectID: "comment-9"}})
	if len(filtered) != len(refs) || len(commentIDs) != 1 || commentIDs[0] != "comment-9" {
		t.Fatalf("comment source filter = refs:%#v ids:%#v", filtered, commentIDs)
	}
	filtered, commentIDs = contextV2FilterActivitySources(refs, []types.ContextV2Ref{{ObjectType: "requirement", ObjectID: "req-1"}})
	if len(filtered) != 2 || len(commentIDs) != 0 {
		t.Fatalf("requirement source filter = refs:%#v ids:%#v", filtered, commentIDs)
	}
}

func TestContextV2ActivityRefsStayInsideBugAndTaskScope(t *testing.T) {
	t.Parallel()

	refs := []contextV2ActivityObjectRef{
		{ObjectType: "bug", ObjectID: "bug-1", RequirementID: "requirement-1"},
		{ObjectType: "bug", ObjectID: "bug-2", RequirementID: "requirement-1"},
		{ObjectType: "task", ObjectID: "work-item-1", RequirementID: "requirement-1"},
		{ObjectType: "task", ObjectID: "work-item-2", RequirementID: "requirement-1"},
	}
	bugTree := &contextV1ScopeTree{BugID: "bug-1", BugRequirementID: "requirement-1"}
	bugRefs := contextV2ActivityRefsWithinScope(bugTree, types.ContextV2Ref{ObjectType: "bug", ObjectID: "bug-1"}, refs)
	if len(bugRefs) != 1 || bugRefs[0].ObjectID != "bug-1" {
		t.Fatalf("bug refs = %#v", bugRefs)
	}

	taskTree := &contextV1ScopeTree{
		Requirements: []contextV1RequirementRow{{ID: "requirement-1", Title: "Requirement"}},
		Phases:       []contextV1PhaseRow{{ID: "phase-1", RequirementID: "requirement-1", Name: "Phase"}},
		Nodes:        []contextV1NodeRow{{ID: "node-1", RequirementID: "requirement-1", PhaseID: "phase-1", Title: "Node"}},
		WorkItems: []contextV1WorkItemRow{
			{ID: "work-item-1", RequirementID: "requirement-1", NodeID: "node-1"},
			{ID: "work-item-2", RequirementID: "requirement-1", NodeID: "node-1"},
		},
	}
	taskTree.index()
	taskRefs := contextV2ActivityRefsWithinScope(taskTree, types.ContextV2Ref{ObjectType: "work_item", ObjectID: "work-item-1"}, refs)
	if len(taskRefs) != 1 || taskRefs[0].ObjectID != "work-item-1" {
		t.Fatalf("task refs = %#v", taskRefs)
	}
}
