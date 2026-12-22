package columnresolver

import "testing"

func TestStatusLabelsTreatRequirementBugAsBug(t *testing.T) {
	bug := statusLabels("bug")
	got := statusLabels("requirement_bug")
	if len(got) == 0 {
		t.Fatal("requirement_bug status labels empty")
	}
	for value, label := range bug {
		if got[value] != label {
			t.Fatalf("status %q label=%q, want %q", value, got[value], label)
		}
	}
}

func TestEnumLabelsResolveRequirementSites(t *testing.T) {
	got := enumLabels("requirement", "info_review_sites")
	if got["MAIN"] != "主站" || got["AU"] != "AU" || got["NONE"] != "不涉及" {
		t.Fatalf("site labels = %#v", got)
	}
}

func TestEnumLabelsLeaveProjectHealthAndLevelUntranslated(t *testing.T) {
	if got := enumLabels("project", "health_status"); len(got) != 0 {
		t.Fatalf("health_status labels = %#v, want none", got)
	}
	if got := enumLabels("project", "project_level"); len(got) != 0 {
		t.Fatalf("project_level labels = %#v, want none", got)
	}
}

func TestEnumLabelsTreatRequirementBugSeverityAsBug(t *testing.T) {
	bug := enumLabels("bug", "severity")
	got := enumLabels("requirement_bug", "severity")
	if len(got) == 0 {
		t.Fatal("requirement_bug severity labels empty")
	}
	for value, label := range bug {
		if got[value] != label {
			t.Fatalf("severity %q label=%q, want %q", value, got[value], label)
		}
	}
}

func TestEnumLabelsResolveRequirementInformation(t *testing.T) {
	cases := []struct{ field, value, label string }{
		{"info_review_requirement_type", "其它", "其它"},
		{"info_review_complexity", "L3", "L3 跨端/跨系统级"},
		{"info_review_client_types", "BE", "服务端"},
		{"review_result", "unreviewed", "未评审"},
		{"review_result", "passed", "评审通过"},
		{"review_result", "failed", "评审不通过"},
	}
	for _, tt := range cases {
		if got := enumLabels("requirement", tt.field)[tt.value]; got != tt.label {
			t.Errorf("%s/%s=%s want=%s", tt.field, tt.value, got, tt.label)
		}
	}
}
