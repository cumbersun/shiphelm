package review

import (
	"strings"
	"testing"
)

func TestValidateCollaborationConfirmValuesRejectsNonePlusOtherTS(t *testing.T) {
	t.Parallel()
	values := validConfirmValues()
	values.TsNotificationForms = []string{"none", "group_message"}
	err := ValidateCollaborationConfirmValues(values)
	if err == nil {
		t.Fatal("expected tsNotificationForms none+other to fail")
	}
	if !strings.Contains(err.Error(), "tsNotificationForms") {
		t.Fatalf("error should name tsNotificationForms, got %v", err)
	}
}

func TestValidateCollaborationConfirmValuesRejectsMissingItem(t *testing.T) {
	t.Parallel()
	values := validConfirmValues()
	values.SeoAcceptance = ""
	err := ValidateCollaborationConfirmValues(values)
	if err == nil {
		t.Fatal("expected missing seoAcceptance to fail")
	}
	if !strings.Contains(err.Error(), "seoAcceptance") {
		t.Fatalf("error should name seoAcceptance, got %v", err)
	}
}

func TestValidateCollaborationConfirmValuesRejectsPending(t *testing.T) {
	t.Parallel()
	values := validConfirmValues()
	values.SecurityAcceptance = CollaborationValuePending
	err := ValidateCollaborationConfirmValues(values)
	if err == nil {
		t.Fatal("PD confirm must reject pending")
	}
	if !strings.Contains(err.Error(), "securityAcceptance") {
		t.Fatalf("error should name securityAcceptance, got %v", err)
	}
}

func TestValidateCollaborationConfirmValuesAcceptsLegalSix(t *testing.T) {
	t.Parallel()
	if err := ValidateCollaborationConfirmValues(validConfirmValues()); err != nil {
		t.Fatalf("legal confirm values: %v", err)
	}
}

func TestValidateCollaborationAIDecisionsAllowsSecurityPending(t *testing.T) {
	t.Parallel()
	decisions := validAIDecisions()
	decisions.SecurityAcceptance = CollaborationDecisionItem{Value: CollaborationValuePending, TagCode: nil, Reason: "材料不足"}
	if err := ValidateCollaborationAIDecisions(decisions); err != nil {
		t.Fatalf("AI pending on securityAcceptance should pass: %v", err)
	}
}

func TestValidateCollaborationAIDecisionsRejectsTagCodeMismatch(t *testing.T) {
	t.Parallel()
	decisions := validAIDecisions()
	wrong := "promo"
	decisions.SeoAcceptance.TagCode = &wrong
	err := ValidateCollaborationAIDecisions(decisions)
	if err == nil {
		t.Fatal("expected tagCode mismatch to fail")
	}
	if !strings.Contains(err.Error(), "tagCode") {
		t.Fatalf("error should mention tagCode, got %v", err)
	}
}

func TestTagCodeMapping(t *testing.T) {
	t.Parallel()
	assertTag := func(field, value, want string) {
		t.Helper()
		got := TagCodeFor(field, value)
		if want == "" {
			if got != nil {
				t.Fatalf("%s=%s tagCode=%v, want nil", field, value, *got)
			}
			return
		}
		if got == nil || *got != want {
			t.Fatalf("%s=%s tagCode=%v, want %s", field, value, got, want)
		}
	}
	assertTag(CollaborationFieldPromotion, CollaborationValueYes, "promo")
	assertTag(CollaborationFieldPromotion, CollaborationValueNo, "")
	assertTag(CollaborationFieldSEO, CollaborationValueYes, "seo_acceptance")
	assertTag(CollaborationFieldRisk, CollaborationValueYes, "risk_acceptance")
	assertTag(CollaborationFieldSecurity, CollaborationValueYes, "security_acceptance")
	assertTag(CollaborationFieldSecurity, CollaborationValuePending, "")
	assertTag(CollaborationFieldGatepay, CollaborationValueL0, "gatepay_l0_no_impact")
	assertTag(CollaborationFieldGatepay, CollaborationValueL1, "gatepay_l1_potential_impact")
	assertTag(CollaborationFieldGatepay, CollaborationValueL2, "gatepay_l2_needs_change")
	assertTag(CollaborationFieldGatepay, CollaborationValueNotInvolved, "")
}

func TestTSTagCodesSkipNone(t *testing.T) {
	t.Parallel()
	got := TagCodesForTS([]string{"group_message", "announcement", "help_center_doc", "special_training"})
	want := []string{"ts_group_message", "ts_announcement", "ts_help_center_doc", "ts_special_training"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("tagCodes=%v want %v", got, want)
	}
	if codes := TagCodesForTS([]string{CollaborationValueNone}); len(codes) != 0 {
		t.Fatalf("none should yield empty tagCodes, got %v", codes)
	}
}

func validConfirmValues() CollaborationDecisionValues {
	return CollaborationDecisionValues{
		Promotion:             CollaborationValueNo,
		TsNotificationForms:   []string{CollaborationValueNone},
		SeoAcceptance:         CollaborationValueNo,
		RiskAcceptance:        CollaborationValueNo,
		SecurityAcceptance:    CollaborationValueNo,
		GatepayContractChange: CollaborationValueNotInvolved,
	}
}

func validAIDecisions() CollaborationAIDecisions {
	return CollaborationAIDecisions{
		Promotion:             CollaborationDecisionItem{Value: CollaborationValueNo, Reason: "不涉及宣发"},
		TsNotificationForms:   CollaborationTSDecision{Values: []string{"group_message"}, TagCodes: []string{"ts_group_message"}, Reason: "需群消息"},
		SeoAcceptance:         CollaborationDecisionItem{Value: CollaborationValueNo, Reason: "非公开页"},
		RiskAcceptance:        CollaborationDecisionItem{Value: CollaborationValueNo, Reason: "无资金"},
		SecurityAcceptance:    CollaborationDecisionItem{Value: CollaborationValueNo, Reason: "无权限变更"},
		GatepayContractChange: CollaborationDecisionItem{Value: CollaborationValueNotInvolved, Reason: "不涉及"},
	}
}
