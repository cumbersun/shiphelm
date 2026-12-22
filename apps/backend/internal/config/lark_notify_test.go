package config

import (
	"strings"
	"testing"
)

func TestLarkNotifyCollaborationRulesValidateRequiredFields(t *testing.T) {
	t.Parallel()
	err := (LarkNotifyConf{CollaborationRules: []LarkNotifyCollaborationRuleConf{{RuleCode: "r", TagCodes: []string{"ts_group_message"}}}}).ValidateCollaborationRules()
	if err == nil || !strings.Contains(err.Error(), "ChatID") {
		t.Fatalf("validation error=%v", err)
	}
}

func TestConfigValidateLarkNotifySkipsDisabledNotifications(t *testing.T) {
	t.Parallel()
	err := (&Config{LarkNotify: LarkNotifyConf{
		Enabled: false,
		CollaborationRules: []LarkNotifyCollaborationRuleConf{{
			RuleCode: "r",
			TagCodes: []string{"ts_group_message"},
		}},
	}}).ValidateLarkNotify()
	if err != nil {
		t.Fatalf("disabled notification config should not require a chat id: %v", err)
	}
}

func TestLarkNotifyCollaborationRulesRejectDuplicateCodes(t *testing.T) {
	t.Parallel()
	err := (LarkNotifyConf{CollaborationRules: []LarkNotifyCollaborationRuleConf{
		{RuleCode: "r", TagCodes: []string{"ts_group_message"}, ChatID: "oc_a"},
		{RuleCode: "r", TagCodes: []string{"ts_announcement"}, ChatID: "oc_b"},
	}}).ValidateCollaborationRules()
	if err == nil || !strings.Contains(err.Error(), "duplicates") {
		t.Fatalf("validation error=%v", err)
	}
}
func TestRequirementTypeGroupsMissingWebHookDoesNotBlockStartup(t *testing.T) {
	t.Parallel()
	enabled := true
	err := (&Config{LarkNotify: LarkNotifyConf{
		Enabled: true,
		CollaborationRules: []LarkNotifyCollaborationRuleConf{{
			RuleCode: "ts_group_message", TagCodes: []string{"ts_group_message"}, ChatID: "oc_ts",
		}},
		RequirementTypeGroups: []LarkNotifyRequirementTypeGroupConf{
			{Enabled: &enabled, Name: "PRCM PD", WebHook: "https://example.test/hook/prcm"},
			{Enabled: &enabled, Name: "未配置群", ChatID: "oc_missing"},
		},
	}}).ValidateLarkNotify()
	if err != nil {
		t.Fatalf("missing requirement type webhook blocked config: %v", err)
	}
}

func TestRequirementInteractionPolicyRejectsUnknownTagCode(t *testing.T) {
	t.Parallel()
	err := (RequirementInteractionPolicyConf{
		ControlledBusinessLineID: "business-line-a",
		RestrictedTagCodes:       []string{"unknown_tag"},
	}).Validate()
	if err == nil || !strings.Contains(err.Error(), "unknown TagCode") {
		t.Fatalf("validation error=%v", err)
	}
}

func TestRequirementInteractionPolicyAllowsKnownTagCodes(t *testing.T) {
	t.Parallel()
	err := (RequirementInteractionPolicyConf{
		ControlledBusinessLineID:                 " business-line-a ",
		RestrictedTagCodes:                       []string{"promo", "gatepay_l2_needs_change"},
		HideGatePayOutsideControlledBusinessLine: true,
	}).Validate()
	if err != nil {
		t.Fatalf("validation error=%v", err)
	}
}
