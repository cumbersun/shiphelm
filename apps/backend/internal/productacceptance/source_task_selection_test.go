package productacceptance

import (
	"reflect"
	"testing"
)

func TestSelectTestPDTasks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tasks []sourceTask
		want  []string
	}{
		{"named task takes priority over other PD tasks", []sourceTask{{ID: "named", Title: "PD验收", NodeTitle: "测试验证"}, {ID: "other", Title: "其他任务", NodeTitle: "测试验证", IsPDAssignee: true}}, []string{"named"}},
		{"named task outside testing does not qualify", []sourceTask{{ID: "wrong", Title: "PD验收", NodeTitle: "需求设计"}}, nil},
		{"all fallback PD tasks are required", []sourceTask{{ID: "pd-a", Title: "验收A", NodeTitle: "测试验证", IsPDAssignee: true}, {ID: "pd-b", Title: "验收B", NodeTitle: "测试验证", IsPDAssignee: true}, {ID: "qc", Title: "QC测试", NodeTitle: "测试验证"}}, []string{"pd-a", "pd-b"}},
		{"other node named task does not suppress fallback", []sourceTask{{ID: "other", Title: "PD验收", NodeTitle: "预发验证"}, {ID: "pd", Title: "自定义验收", NodeTitle: "测试验证", IsPDAssignee: true}}, []string{"pd"}},
		{"no named task or PD assignee", []sourceTask{{ID: "qc", Title: "测试", NodeTitle: "测试验证"}}, nil},
		{"multiple named tasks all required", []sourceTask{{ID: "a", Title: "PD验收", NodeTitle: "测试验证"}, {ID: "b", Title: "PD验收", NodeTitle: "测试验证"}}, []string{"a", "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, task := range selectTestPDTasks(tc.tasks) {
				got = append(got, task.ID)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestNonProductRequirementCannotEnterPool(t *testing.T) {
	for _, kind := range []string{"QUICK_OPT", "", "OTHER"} {
		got := EvaluateEligibility(EligibilityInput{RequirementType: kind})
		if got.State != "excluded" || got.Reason != "requirement_type_not_product" {
			t.Fatalf("type=%q eligibility=%+v", kind, got)
		}
	}
}
