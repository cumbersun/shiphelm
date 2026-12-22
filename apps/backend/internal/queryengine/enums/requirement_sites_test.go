package enums

import (
	"testing"

	"gateai_aicp/apps/backend/internal/review"
)

func TestRequirementSiteOptionsMatchReviewOrderAndLabels(t *testing.T) {
	opts, ok := GetStaticFieldOptions("requirement", "info_review_sites")
	if !ok {
		t.Fatal("missing requirement.info_review_sites options")
	}
	want := []EnumOption{
		{Value: "MAIN", DisplayName: "主站"},
		{Value: "AU", DisplayName: "AU"},
		{Value: "TR", DisplayName: "TR"},
		{Value: "UK", DisplayName: "UK"},
		{Value: "BS", DisplayName: "BS"},
		{Value: "BR", DisplayName: "BR"},
		{Value: "AE", DisplayName: "AE"},
		{Value: "JP", DisplayName: "JP"},
		{Value: "EU", DisplayName: "EU"},
		{Value: "MG", DisplayName: "MG"},
		{Value: "VN", DisplayName: "VN"},
		{Value: "REGIONAL_GLOBAL", DisplayName: "分站全局"},
		{Value: "NONE", DisplayName: "不涉及"},
	}
	if len(opts) != len(want) {
		t.Fatalf("len=%d want=%d", len(opts), len(want))
	}
	for i := range want {
		if opts[i] != want[i] {
			t.Fatalf("option[%d]=%+v want=%+v", i, opts[i], want[i])
		}
		if opts[i].Value != review.Sites[i] {
			t.Fatalf("option[%d] value=%q review=%q", i, opts[i].Value, review.Sites[i])
		}
	}
}

func TestRequirementInformationOptionsMatchSavedAttributes(t *testing.T) {
	for field, want := range map[string][]string{
		"info_review_requirement_type": review.RequirementTypes,
		"info_review_complexity":       review.Complexities,
		"info_review_client_types":     review.ClientTypes,
		"review_result":                {"unreviewed", "passed", "failed"},
	} {
		got, ok := GetStaticFieldOptions("requirement", field)
		if !ok || len(got) != len(want) {
			t.Errorf("%s options=%v want=%v", field, got, want)
			continue
		}
		for i := range want {
			if got[i].Value != want[i] {
				t.Errorf("%s[%d]=%s want=%s", field, i, got[i].Value, want[i])
			}
		}
	}
}
