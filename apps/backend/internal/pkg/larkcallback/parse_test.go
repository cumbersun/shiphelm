package larkcallback

import "testing"

func TestParseShareURL(t *testing.T) {
	t.Parallel()
	id := "6c0b6bee-3423-4520-9d61-9b1e643f81c1"
	bugID := "7d1c7cff-4534-5631-ae72-ac2f754092d2"
	cases := []struct {
		raw       string
		kind      Kind
		id        string
		listLabel string
		ok        bool
	}{
		{"https://gate-codriver.gatexsecurity.com/project-space/requirements/" + id, KindRequirement, id, "", true},
		{"https://gate-codriver.gatexsecurity.com/project-space/requirements/" + id + "/REQ-1?tab=comment", KindRequirement, id, "", true},
		{"https://x.test/board/" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/bugs/" + id + "/execute?spaceId=s1", KindBug, id, "", true},
		{"https://x.test/project-space/projects/" + id, KindProject, id, "", true},
		{"https://x.test/project-space/view-management/" + id, KindView, id, "", true},
		{"https://x.test/project-space/resource-calendar/" + id, KindResourceCalendar, id, "", true},
		{"https://x.test/topics/top_abc", KindTopic, "top_abc", "", true},
		{"https://x.test/project-space/projects", "", "", "项目列表", true},
		{"https://x.test/project-space/requirements?spaceId=s1", "", "", "需求列表", true},
		{"https://x.test/project-space/requirements-v2?previewRequirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/requirements-v2?spaceId=s1&viewId=v1&previewRequirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/requirements?requirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/requirements-legacy?previewRequirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/requirements-legacy", "", "", "需求列表", true},
		{"https://x.test/project-space/projects?previewProjectId=" + id, KindProject, id, "", true},
		{"https://x.test/project-space/projects?projectId=" + id, KindProject, id, "", true},
		{"https://x.test/project-space/bugs?bugId=" + id, KindBug, id, "", true},
		{"https://x.test/project-space/tasks?spaceId=s1&independentTask=" + id, KindMission, id, "", true},
		{"https://gate-codriver-test.gatexsecurity.com/project-space/tasks?spaceId=882b77e3-e87e-47a9-9c1c-fc4c6e3a3aba&independentTask=362e0f89-d34e-49be-b77b-1d20dcf97f80", KindMission, "362e0f89-d34e-49be-b77b-1d20dcf97f80", "", true},
		{"https://x.test/project-space/resource-calendar?independentTask=" + id, KindMission, id, "", true},
		{"https://x.test/project-space/tasks?spaceId=s1", "", "", "任务列表", true},
		{"https://x.test/project-space/view-management?viewId=" + id, KindView, id, "", true},
		{"https://x.test/project-space/requirements-v2?viewId=" + id, KindView, id, "", true},
		{"https://x.test/project-space/view-management?viewId=requirements_system_mine_participated", "", "", "视图列表", true},
		{"https://x.test/project-space/view-management?viewId=view-1", "", "", "视图列表", true},
		{"https://gate-codriver.gatexsecurity.com/project-space/requirements/1cc3da4b-0312-4bd7-82fc-5a34c830070b?spaceId=e5cb0368-085e-45ea-8f34-6d715e26da8a&viewId=requirements_system_mine_participated", KindRequirement, "1cc3da4b-0312-4bd7-82fc-5a34c830070b", "", true},
		{"https://x.test/project-space/requirements-v2?spaceId=s1&viewId=requirements_system_mine_participated", "", "", "需求列表", true},
		{"https://x.test/project-space/requirements/" + id + "?viewId=v1", KindRequirement, id, "", true},
		{"https://x.test/project-space/resource-calendar?resourceCalendarId=" + id, KindResourceCalendar, id, "", true},
		{"https://x.test/project-space/sprints?iterationId=" + id, KindIteration, id, "", true},
		{"https://x.test/project-space/view-management/view-1?previewId=" + id, KindDrawerPreview, id, "", true},
		{"https://x.test/project-space/resource-calendar/cal-1?previewId=" + id, KindDrawerPreview, id, "", true},
		{"https://x.test/project-space/projects/p-1?previewId=" + id, KindDrawerPreview, id, "", true},
		{"https://x.test/project-space/projects/p-1?requirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/projects/" + id + "?previewRequirementId=r1", KindRequirement, "r1", "", true},
		{"https://x.test/project-space/projects/p-1?requirementId=" + id + "&bugId=" + bugID, KindBug, bugID, "", true},
		{"https://x.test/project-space/view-management/view-1?requirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/view-management/view-1?bugId=" + bugID, KindBug, bugID, "", true},
		{"https://x.test/project-space/view-management/view-1?projectId=" + id, KindProject, id, "", true},
		{"https://x.test/project-space/resource-calendar/cal-1?requirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/unknown?previewProjectId=" + id, KindProject, id, "", true},
		{"https://x.test/project-space/projects?previewRequirementId=" + id, KindRequirement, id, "", true},
		{"https://x.test/project-space/requirements-v2?previewRequirementId=", "", "", "需求列表", true},
		{"https://x.test/project-space/resource-calendar/", "", "", "资源日历列表", true},
		{"https://x.test/project-space/view-management", "", "", "视图列表", true},
		{"https://x.test/project-space/requirements-v2", "", "", "需求列表", true},
		{"https://x.test/project-space/sprints", "", "", "迭代列表", true},
		{"https://x.test/project-space/space-management?spaceId=s1", "", "", "空间配置", true},
		{"https://x.test/", KindRequirement, "", "", false},
		{"", KindRequirement, "", "", false},
	}
	for _, tc := range cases {
		got, ok := ParseShareURL(tc.raw)
		if ok != tc.ok {
			t.Fatalf("%s: ok=%v want %v", tc.raw, ok, tc.ok)
		}
		if !tc.ok {
			continue
		}
		if got.ListLabel != tc.listLabel || got.Kind != tc.kind || got.ID != tc.id {
			t.Fatalf("%s: got %+v want kind=%q id=%q list=%q", tc.raw, got, tc.kind, tc.id, tc.listLabel)
		}
	}
}

func TestFormatTitle(t *testing.T) {
	t.Parallel()
	if got := FormatTitle(KindRequirement, "Nacos集群拆分"); got != "[需求] Nacos集群拆分" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindBug, "  "); got != "[BUG]" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindMission, "临时排期"); got != "[任务] 临时排期" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindProject, "现货"); got != "[项目] 现货" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindTopic, "排期讨论"); got != "[话题] 排期讨论" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindView, "全部需求"); got != "[视图] 全部需求" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindResourceCalendar, "Q1排期"); got != "[资源日历] Q1排期" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindIteration, "Q3迭代"); got != "[迭代] Q3迭代" {
		t.Fatalf("got %q", got)
	}
	if got := FormatTitle(KindSpace, "默认空间"); got != "[空间] 默认空间" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatListTitle(t *testing.T) {
	t.Parallel()
	if got := FormatListTitle("项目列表"); got != "Codrive 项目列表" {
		t.Fatalf("got %q", got)
	}
	if got := FormatListTitle(""); got != "[Codrive]" {
		t.Fatalf("got %q", got)
	}
}

func TestParseFeedbackShareURL(t *testing.T) {
	for _, raw := range []string{
		"https://gate-codriver-test.gatexsecurity.com/project-space/feedbacks?spaceId=s1&viewId=feedback_system_all&feedbackId=fb-1",
		"https://x.test/project-space/feedbacks/fb-1?spaceId=s1",
		"https://x.test/project-space/feedbacks?viewId=6c0b6bee-3423-4520-9d61-9b1e643f81c1&feedbackId=fb-1",
	} {
		got, ok := ParseShareURL(raw)
		if !ok || string(got.Kind) != "feedback" || got.ID != "fb-1" {
			t.Fatalf("%s: got=%+v ok=%v", raw, got, ok)
		}
	}
}
