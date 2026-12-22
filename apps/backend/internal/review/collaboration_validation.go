package review

import "fmt"

type CollaborationDecisionValues struct {
	Promotion             string
	TsNotificationForms   []string
	SeoAcceptance         string
	RiskAcceptance        string
	SecurityAcceptance    string
	GatepayContractChange string
}

type CollaborationDecisionItem struct {
	Value    string  `json:"value"`
	TagCode  *string `json:"tagCode"`
	Reason   string  `json:"reason,omitempty"`
	Evidence []any   `json:"evidence,omitempty"`
}

type CollaborationTSDecision struct {
	Values   []string `json:"values"`
	TagCodes []string `json:"tagCodes"`
	Reason   string   `json:"reason,omitempty"`
	Evidence []any    `json:"evidence,omitempty"`
}

type CollaborationAIDecisions struct {
	Promotion             CollaborationDecisionItem `json:"promotion"`
	TsNotificationForms   CollaborationTSDecision   `json:"tsNotificationForms"`
	SeoAcceptance         CollaborationDecisionItem `json:"seoAcceptance"`
	RiskAcceptance        CollaborationDecisionItem `json:"riskAcceptance"`
	SecurityAcceptance    CollaborationDecisionItem `json:"securityAcceptance"`
	GatepayContractChange CollaborationDecisionItem `json:"gatepayContractChange"`
}

var (
	collaborationYesNo        = []string{CollaborationValueYes, CollaborationValueNo}
	collaborationYesNoPending = []string{CollaborationValueYes, CollaborationValueNo, CollaborationValuePending}
	collaborationTSForms      = []string{
		CollaborationValueNone,
		CollaborationValueGroupMessage,
		CollaborationValueAnnouncement,
		CollaborationValueHelpCenterDoc,
		CollaborationValueSpecialTraining,
	}
	collaborationGatepay = []string{
		CollaborationValueNotInvolved,
		CollaborationValueL0,
		CollaborationValueL1,
		CollaborationValueL2,
	}
)

func ValidateCollaborationConfirmValues(values CollaborationDecisionValues) error {
	return validateCollaborationValues(values, false)
}

func ValidateCollaborationAIDecisions(decisions CollaborationAIDecisions) error {
	values := CollaborationDecisionValues{
		Promotion:             decisions.Promotion.Value,
		TsNotificationForms:   decisions.TsNotificationForms.Values,
		SeoAcceptance:         decisions.SeoAcceptance.Value,
		RiskAcceptance:        decisions.RiskAcceptance.Value,
		SecurityAcceptance:    decisions.SecurityAcceptance.Value,
		GatepayContractChange: decisions.GatepayContractChange.Value,
	}
	if err := validateCollaborationValues(values, true); err != nil {
		return err
	}
	if err := assertTagCode(CollaborationFieldPromotion, decisions.Promotion.Value, decisions.Promotion.TagCode); err != nil {
		return err
	}
	if err := assertTagCode(CollaborationFieldSEO, decisions.SeoAcceptance.Value, decisions.SeoAcceptance.TagCode); err != nil {
		return err
	}
	if err := assertTagCode(CollaborationFieldRisk, decisions.RiskAcceptance.Value, decisions.RiskAcceptance.TagCode); err != nil {
		return err
	}
	if err := assertTagCode(CollaborationFieldSecurity, decisions.SecurityAcceptance.Value, decisions.SecurityAcceptance.TagCode); err != nil {
		return err
	}
	if err := assertTagCode(CollaborationFieldGatepay, decisions.GatepayContractChange.Value, decisions.GatepayContractChange.TagCode); err != nil {
		return err
	}
	wantCodes := TagCodesForTS(decisions.TsNotificationForms.Values)
	if !equalStringSlice(wantCodes, decisions.TsNotificationForms.TagCodes) {
		return fmt.Errorf("tsNotificationForms tagCodes mismatch")
	}
	return nil
}

func validateCollaborationValues(values CollaborationDecisionValues, allowPending bool) error {
	if err := validateYesNoField(CollaborationFieldPromotion, values.Promotion, allowPending); err != nil {
		return err
	}
	if err := ValidateTSNotificationForms(values.TsNotificationForms); err != nil {
		return err
	}
	if err := validateYesNoField(CollaborationFieldSEO, values.SeoAcceptance, allowPending); err != nil {
		return err
	}
	if err := validateYesNoField(CollaborationFieldRisk, values.RiskAcceptance, allowPending); err != nil {
		return err
	}
	if err := validateYesNoField(CollaborationFieldSecurity, values.SecurityAcceptance, allowPending); err != nil {
		return err
	}
	if values.GatepayContractChange == "" {
		return fmt.Errorf("%s is required", CollaborationFieldGatepay)
	}
	if !contains(collaborationGatepay, values.GatepayContractChange) {
		return fmt.Errorf("%s is invalid", CollaborationFieldGatepay)
	}
	return nil
}

func validateYesNoField(field, value string, allowPending bool) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	allowed := collaborationYesNo
	if allowPending {
		allowed = collaborationYesNoPending
	}
	if !contains(allowed, value) {
		return fmt.Errorf("%s is invalid", field)
	}
	return nil
}

// ValidateTSNotificationForms is shared by full confirmation and partial AI suggestions.
func ValidateTSNotificationForms(values []string) error {
	if len(values) == 0 {
		return fmt.Errorf("%s is required", CollaborationFieldTS)
	}
	seen := make(map[string]struct{}, len(values))
	hasNone := false
	for _, value := range values {
		if !contains(collaborationTSForms, value) {
			return fmt.Errorf("%s contains invalid value %q", CollaborationFieldTS, value)
		}
		if _, ok := seen[value]; ok {
			return fmt.Errorf("%s contains duplicate value %q", CollaborationFieldTS, value)
		}
		seen[value] = struct{}{}
		if value == CollaborationValueNone {
			hasNone = true
		}
	}
	if hasNone && len(values) > 1 {
		return fmt.Errorf("%s none is exclusive", CollaborationFieldTS)
	}
	return nil
}

func TagCodeFor(field, value string) *string {
	var code string
	switch field {
	case CollaborationFieldPromotion:
		if value == CollaborationValueYes {
			code = CollaborationTagPromo
		}
	case CollaborationFieldSEO:
		if value == CollaborationValueYes {
			code = CollaborationTagSEO
		}
	case CollaborationFieldRisk:
		if value == CollaborationValueYes {
			code = CollaborationTagRisk
		}
	case CollaborationFieldSecurity:
		if value == CollaborationValueYes {
			code = CollaborationTagSecurity
		}
	case CollaborationFieldGatepay:
		switch value {
		case CollaborationValueL0:
			code = CollaborationTagGatepayL0
		case CollaborationValueL1:
			code = CollaborationTagGatepayL1
		case CollaborationValueL2:
			code = CollaborationTagGatepayL2
		}
	case CollaborationFieldTS:
		switch value {
		case CollaborationValueGroupMessage:
			code = CollaborationTagTSGroup
		case CollaborationValueAnnouncement:
			code = CollaborationTagTSAnnouncement
		case CollaborationValueHelpCenterDoc:
			code = CollaborationTagTSHelpCenter
		case CollaborationValueSpecialTraining:
			code = CollaborationTagTSSpecialTraining
		}
	}
	if code == "" {
		return nil
	}
	return &code
}

func TagCodesForTS(values []string) []string {
	codes := make([]string, 0, len(values))
	for _, value := range values {
		if code := TagCodeFor(CollaborationFieldTS, value); code != nil {
			codes = append(codes, *code)
		}
	}
	return codes
}

func assertTagCode(field, value string, got *string) error {
	want := TagCodeFor(field, value)
	if normalizeTagCode(want) != normalizeTagCode(got) {
		return fmt.Errorf("%s tagCode mismatch", field)
	}
	return nil
}

func normalizeTagCode(code *string) string {
	if code == nil {
		return ""
	}
	return *code
}

func equalStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
