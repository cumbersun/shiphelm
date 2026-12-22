package handler

import "testing"

func TestCosignalTargetQueryLinks(t *testing.T) {
	origin := "https://codrive.example"
	for _, raw := range []string{origin + "/project-space/requirements/r1/work-items/w1", origin + "/project-space/requirements-v2?requirementId=r1&workItemId=w1"} {
		q, err := parseCosignalTargetQuery(raw, origin)
		if err != nil || q.RequirementID != "r1" || q.WorkItemID != "w1" {
			t.Fatalf("%+v %v", q, err)
		}
	}
	q, err := parseCosignalTargetQuery("测试", origin)
	if err != nil || q.Text != "测试" {
		t.Fatal(q, err)
	}
	for _, raw := range []string{"https://evil.example/project-space/requirements/r1", origin + "/unrelated", origin + "/project-space/requirements/r1?requirementId=r2", origin + "/project-space/requirements-v2"} {
		if _, err := parseCosignalTargetQuery(raw, origin); err == nil {
			t.Fatal("invalid link accepted", raw)
		}
	}
}

func TestCosignalTargetQueryFullUserLink(t *testing.T) {
	raw := "http://localhost:5173/project-space/requirements-v2?spaceId=82bc37e3-5f27-43aa-9b42-834bc46c3501&viewId=requirements_system_mine_created&task_tab=execution&requirementId=019f5b33-a2fc-46e7-ab96-de934b6204a8&workItemId=7cb9bc5a-7f71-5f03-8fcd-c06a4d867a60&cardId=research_1"
	q, err := parseCosignalTargetQuery(raw, "http://localhost:5173")
	if err != nil || q.RequirementID != "019f5b33-a2fc-46e7-ab96-de934b6204a8" || q.WorkItemID != "7cb9bc5a-7f71-5f03-8fcd-c06a4d867a60" {
		t.Fatalf("%+v %v", q, err)
	}
}
