package logic

import (
	"gateai_aicp/apps/backend/internal/types"
	"strings"
	"testing"
)

func TestRequirementCreatedPushSnapshot(t *testing.T) {
	req := types.LifecycleRequirement{ID: "req", RequirementNo: "REQ-1", Title: "新建", CreatorID: "creator", CreatorName: "Wick", TemplateName: "常规需求", Priority: "P2", ProjectName: "Codrive", Members: []types.LifecycleProjectRoleGroup{
		{RoleKey: "PMO", Users: []types.LifecycleProjectRoleUser{{UserID: "sally", Username: "Sally"}}},
		{RoleKey: "PD", Users: []types.LifecycleProjectRoleUser{{UserID: "pd", Username: "产品"}}},
		{MemberType: "WATCHER", Users: []types.LifecycleProjectRoleUser{{UserID: "sally", Username: "Sally"}}},
	}}
	push := requirementCreatedPush(req, "主导业务", "迭代一")
	if push.TemplateType != "requirement_created" {
		t.Fatal(push.TemplateType)
	}
	lines := strings.Join(push.ExtraLines, "\n")
	for _, want := range []string{"创建人：Wick", "类型：常规需求", "优先级：P2", "主导业务线：主导业务", "所属迭代：迭代一", "所属项目：Codrive", "PMO：Sally", "PD：产品", "关注人：Sally"} {
		if !strings.Contains(lines, want) {
			t.Errorf("missing %s: %s", want, lines)
		}
	}
	if strings.Contains(lines, "QC：") {
		t.Fatal("empty roles should be hidden")
	}
}
