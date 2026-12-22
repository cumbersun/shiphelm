package review

import (
	"strings"
	"testing"
	"time"
)

func TestCompletionNotificationRulesMatchIndependentTSRules(t *testing.T) {
	t.Parallel()
	confirmedAt := time.Now().UTC()
	confirmation := &CollaborationConfirmation{ConfirmedAt: &confirmedAt, ConfirmedValues: CollaborationDecisionValues{Promotion: CollaborationValueNo, TsNotificationForms: []string{CollaborationValueGroupMessage, CollaborationValueAnnouncement}, SeoAcceptance: CollaborationValueNo, RiskAcceptance: CollaborationValueNo, SecurityAcceptance: CollaborationValueNo, GatepayContractChange: CollaborationValueNotInvolved}}
	rules, ok := CompletionNotificationRulesWithConfig(confirmation, CompletionRequirement{ID: "req-1", Title: "需求"}, []CompletionNotificationRuleConfig{
		{RuleCode: CollaborationRuleTSCustomerService, TagCodes: []string{CollaborationTagTSAnnouncement}, ChatID: "oc_customer_service", Enabled: true},
		{RuleCode: CollaborationRuleTSGroupMessage, TagCodes: []string{CollaborationTagTSGroup}, ChatID: "oc_ts_group", Enabled: true},
	})
	if !ok || len(rules) != 2 {
		t.Fatalf("rules=%+v ok=%v", rules, ok)
	}
	if rules[0].RuleCode != CollaborationRuleTSCustomerService || rules[1].RuleCode != CollaborationRuleTSGroupMessage {
		t.Fatalf("rule order/content=%+v", rules)
	}
	if !strings.Contains(string(rules[0].Payload), `"ruleCode":"ts_customer_service"`) || !strings.Contains(string(rules[1].Payload), `"ruleCode":"ts_group_message"`) {
		t.Fatalf("payloads=%s %s", rules[0].Payload, rules[1].Payload)
	}
}

func TestCompletionNotificationRulesRejectUnconfirmedOrPending(t *testing.T) {
	t.Parallel()
	if rules, ok := CompletionNotificationRules(nil, CompletionRequirement{}); ok || rules != nil {
		t.Fatalf("nil confirmation produced rules=%+v", rules)
	}
	confirmedAt := time.Now().UTC()
	confirmation := &CollaborationConfirmation{ConfirmedAt: &confirmedAt, ConfirmedValues: CollaborationDecisionValues{Promotion: CollaborationValueNo, TsNotificationForms: []string{CollaborationValueNone}, SeoAcceptance: CollaborationValueNo, RiskAcceptance: CollaborationValueNo, SecurityAcceptance: CollaborationValuePending, GatepayContractChange: CollaborationValueNotInvolved}}
	if rules, ok := CompletionNotificationRules(confirmation, CompletionRequirement{}); ok || rules != nil {
		t.Fatalf("pending confirmation produced rules=%+v", rules)
	}
}

func TestCompletionNotificationPayloadCopy(t *testing.T) {
	t.Parallel()
	original := []byte(`{"x":1}`)
	copied := CompletionNotificationPayloadCopy(original)
	copied[0] = '{'
	if string(original) != `{"x":1}` {
		t.Fatalf("copy shares backing storage: %s", original)
	}
}

func TestCompletionNotificationRulesUseConfiguredTagCodes(t *testing.T) {
	t.Parallel()
	confirmedAt := time.Now().UTC()
	confirmation := &CollaborationConfirmation{ConfirmedAt: &confirmedAt, ConfirmedValues: CollaborationDecisionValues{Promotion: CollaborationValueNo, TsNotificationForms: []string{CollaborationValueGroupMessage}, SeoAcceptance: CollaborationValueNo, RiskAcceptance: CollaborationValueNo, SecurityAcceptance: CollaborationValueNo, GatepayContractChange: CollaborationValueNotInvolved}}
	rules, ok := CompletionNotificationRulesWithConfig(confirmation, CompletionRequirement{ID: "req-1"}, []CompletionNotificationRuleConfig{{RuleCode: "custom_ts", TagCodes: []string{CollaborationTagTSGroup}, ChatID: "oc_custom", Enabled: true}})
	if !ok || len(rules) != 1 || rules[0].RuleCode != "custom_ts" || rules[0].TargetConfigKey != "oc_custom" {
		t.Fatalf("configured rules=%+v ok=%v", rules, ok)
	}
}

func TestValidateCompletionNotificationRuleConfigsRejectsUnknownTagCode(t *testing.T) {
	t.Parallel()
	err := ValidateCompletionNotificationRuleConfigs([]CompletionNotificationRuleConfig{{RuleCode: "x", TagCodes: []string{"unknown"}, ChatID: "oc_chat", Enabled: true}})
	if err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown tag code error=%v", err)
	}
}
func TestCompletionNotificationRulesForTagCodes(t *testing.T) {
	t.Parallel()
	rules, ok := CompletionNotificationRulesForTagCodes(CompletionRequirement{ID: "req-1"}, []string{CollaborationTagTSGroup, CollaborationTagTSAnnouncement}, []CompletionNotificationRuleConfig{
		{RuleCode: CollaborationRuleTSCustomerService, TagCodes: []string{CollaborationTagTSAnnouncement}, ChatID: "oc_customer_service", Enabled: true},
		{RuleCode: CollaborationRuleTSGroupMessage, TagCodes: []string{CollaborationTagTSGroup}, ChatID: "oc_ts_group", Enabled: true},
	})
	if !ok || len(rules) != 2 {
		t.Fatalf("rules=%+v ok=%v", rules, ok)
	}
	if rules[0].TargetConfigKey != "oc_customer_service" || rules[1].TargetConfigKey != "oc_ts_group" {
		t.Fatalf("targets=%+v", rules)
	}
	if !strings.Contains(string(rules[0].Payload), `"tsNotificationForms":["group_message","announcement"]`) {
		t.Fatalf("payload=%s", rules[0].Payload)
	}
}
