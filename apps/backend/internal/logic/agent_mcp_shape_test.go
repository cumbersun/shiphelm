package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// 整形层的第一条规则：一个对象只给一个 id。
// 节点在人工返回体里同时叫 id / cardId / requirementNodeId / nodeId，页面知道该拿哪个，
// 模型不知道——它只能全读进去然后挑一个，挑错了不会报错，只会在写工具里传错对象。
// 这个用例把"这些名字一个都不许出现在 Agent 返回体里"钉死。
func TestAgentReadResponsesNeverLeakUIObjectIdentifiers(t *testing.T) {
	t.Parallel()
	forbidden := []string{"cardId", "requirementNodeId", "nodeId", "card_id", "requirement_node_id"}

	workItem := shapeAgentWorkItemDetail(&types.WorkItemResponse{
		Id:                "wi-1",
		RequirementId:     "req-1",
		RequirementNodeId: "node-1",
		NodeCode:          "design_2",
		NodeTitle:         "方案设计",
		Title:             "写技术方案",
		Status:            "in_progress",
		AssigneeUserId:    "user-1",
		AssigneeName:      "Jory",
		BlockedBy:         []types.BlockedByNode{{NodeId: "node-0", NodeName: "需求澄清", Status: "pending"}},
		FinalArtifacts:    []types.FinalArtifactSummary{{Id: "art-1", FileName: "design.md"}},
	}, agentTitledRef("req-1", "REQ-3774", "MCP 优化"))

	node := shapeAgentRequirementNode(&types.LifecycleCardDetail{
		ID:     "node-1",
		CardID: "design_2",
		Title:  "方案设计",
		Status: "active",
	}, map[string]bool{})

	for name, payload := range map[string]any{"work_item": workItem, "node": node} {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		body := string(encoded)
		for _, key := range forbidden {
			if strings.Contains(body, `"`+key+`"`) {
				t.Fatalf("%s 返回体泄露了 UI 侧的对象标识 %q：%s", name, key, body)
			}
		}
		if !strings.Contains(body, `"node_id"`) {
			t.Fatalf("%s 返回体缺少 node_id：%s", name, body)
		}
		if !strings.Contains(body, `"node_code"`) {
			t.Fatalf("%s 返回体缺少 node_code：%s", name, body)
		}
	}
}

// 整形层的第二条规则：给了 id 就必须给名字或编号；什么都没有的引用直接不返回。
// 返回 {"id":""} 比不返回更糟——模型会当成一个真实存在、只是名字没查到的对象。
func TestAgentRefDropsEmptyReferences(t *testing.T) {
	t.Parallel()
	if ref := agentUserRef("  ", " "); ref != nil {
		t.Fatalf("空引用应当为 nil，实际 %+v", ref)
	}
	if ref := agentTitledRef("", "", ""); ref != nil {
		t.Fatalf("空引用应当为 nil，实际 %+v", ref)
	}
	if ref := agentNodeRefOf(" ", "", "标题"); ref != nil {
		t.Fatalf("只有标题、没有任何标识的节点引用应当为 nil，实际 %+v", ref)
	}
	ref := agentTitledRef("req-1", "REQ-3774", "MCP 优化")
	if ref == nil || ref.ID != "req-1" || ref.No != "REQ-3774" || ref.Title != "MCP 优化" {
		t.Fatalf("引用装配错误：%+v", ref)
	}
}

// 整形层的第三条规则：枚举码与中文标签同时给。
// 只给 in_progress，模型要么原样念给用户，要么自己猜一个译法——两种都不对。
func TestAgentStatusAlwaysCarriesALabel(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		status string
		want   string
	}{
		{status: "pending", want: "待开始"},
		{status: "in_progress", want: "进行中"},
		{status: "pending_review", want: "待评审"},
		{status: "completed", want: "已完成"},
		{status: "IN_PROGRESS", want: "进行中"},
		{status: " blocked ", want: "阻塞中"},
	} {
		if got := agentWorkItemStatusLabel(testCase.status); got != testCase.want {
			t.Fatalf("agentWorkItemStatusLabel(%q) = %q, want %q", testCase.status, got, testCase.want)
		}
	}
	// 认不出来的状态给空标签而不是编个词：宁可少一个字段，也不要一个编出来的中文。
	if got := agentWorkItemStatusLabel("brand_new_status"); got != "" {
		t.Fatalf("未知状态应当返回空标签，实际 %q", got)
	}
}

// 分页上限不是业务规则而是上下文预算：一次塞几百行进模型，后面的推理就没地方放了。
func TestAgentPageSizeClampsToBudget(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		requested, want int
	}{
		{requested: 0, want: 30},
		{requested: -5, want: 30},
		{requested: 10, want: 10},
		{requested: 100, want: 100},
		{requested: 5000, want: 100},
	} {
		if got := agentPageSize(testCase.requested, 30, 100); got != testCase.want {
			t.Fatalf("agentPageSize(%d) = %d, want %d", testCase.requested, got, testCase.want)
		}
	}
}

// 节点分段必须显式点名才返回：正文、文档、任务、成员进度各自都可能很长，
// 只传 node 时给最小的那份。
func TestAgentRequirementNodeSectionsAreOptIn(t *testing.T) {
	t.Parallel()
	card := &types.LifecycleCardDetail{
		ID:          "node-1",
		CardID:      "design_2",
		Title:       "方案设计",
		Status:      "active",
		Description: "很长的一段节点说明",
		Documents: []types.LifecycleDocumentOutput{
			{ArtifactID: "art-1", Name: "方案"},
			{DocumentID: "doc-1", TaskID: "task-1", Name: "方案", Body: "private body"},
		},
		Tasks: []types.LifecycleTask{{ID: "task-1", Status: "completed"}},
		MemberProgress: &types.LifecycleMemberProgress{
			TotalAssignees: 2,
			Members:        []types.LifecycleMemberProgressMember{{UserID: "user-1", Username: "Jory"}},
		},
	}

	minimal := shapeAgentRequirementNode(card, agentSelectedNodeSections(nil))
	if minimal.Description != "" || minimal.Documents != nil || minimal.Tasks != nil || minimal.Progress != nil {
		t.Fatalf("只传 node 时不该带出四个内容块：%+v", minimal)
	}

	full := shapeAgentRequirementNode(card, agentSelectedNodeSections([]string{
		agentNodeSectionInput, agentNodeSectionDocuments, agentNodeSectionTasks, agentNodeSectionProgress,
	}))
	if full.Description == "" || len(full.Documents) != 2 || len(full.Tasks) != 1 || full.Progress == nil {
		t.Fatalf("点名了四个分段却没带出来：%+v", full)
	}
	listed, err := json.Marshal(full.Documents)
	if err != nil || !strings.Contains(string(listed), `"document_id":"doc-1"`) ||
		!strings.Contains(string(listed), `"task_id":"task-1"`) || strings.Contains(string(listed), "private body") {
		t.Fatalf("node documents lost their identity or included body: %s", listed)
	}
	// 任务的 prompt / 输入载荷 / 产物正文一律不外泄。
	encoded, _ := json.Marshal(full.Tasks)
	for _, key := range []string{"prompt", "input_payload", "generated_material"} {
		if strings.Contains(string(encoded), key) {
			t.Fatalf("任务摘要泄露了 %q：%s", key, encoded)
		}
	}
}
