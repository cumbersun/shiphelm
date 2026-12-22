package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

type CompletionRequirement struct {
	ID             string `json:"requirementId"`
	RequirementNo  string `json:"requirementNo"`
	Title          string `json:"title"`
	BoardURL       string `json:"boardUrl"`
	ExpectedGoLive string `json:"expectedGoLive"`
	SpaceName      string `json:"spaceName"`
	LeadBusiness   string `json:"leadBusiness"`
}

type CompletionNotificationPayload struct {
	Requirement         CompletionRequirement       `json:"requirement"`
	RuleCode            string                      `json:"ruleCode"`
	TSNotificationForms []string                    `json:"tsNotificationForms"`
	CollaborationValues CollaborationDecisionValues `json:"collaborationValues"`
}

type CompletionNotificationRule struct {
	RuleCode        string
	TargetConfigKey string
	Payload         []byte
}

// CurrentCollaborationConfirmation returns the latest confirmed collaboration
// result for a requirement. Callers must still provide the current PRD guard
// when they have a stronger source-of-truth check available.
func CurrentCollaborationConfirmation(ctx context.Context, db *mongo.Database, requirementID string) (*CollaborationConfirmation, CollaborationSourceSnapshot, bool, error) {
	if db == nil || strings.TrimSpace(requirementID) == "" {
		return nil, CollaborationSourceSnapshot{}, false, nil
	}
	var unit CollaborationAssessmentUnit
	err := db.Collection(CollaborationUnitsCollection).FindOne(ctx, bson.M{
		"requirementId": strings.TrimSpace(requirementID),
		"status":        CollaborationConfirmed,
	}).Decode(&unit)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, CollaborationSourceSnapshot{}, false, nil
	}
	if err != nil {
		return nil, CollaborationSourceSnapshot{}, false, err
	}
	if strings.TrimSpace(unit.CurrentRoundID) == "" {
		return nil, unit.SourceArtifact, false, nil
	}
	var round CollaborationAssessmentRound
	if err := db.Collection(CollaborationRoundsCollection).FindOne(ctx, bson.M{"roundId": unit.CurrentRoundID}).Decode(&round); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, unit.SourceArtifact, false, nil
		}
		return nil, unit.SourceArtifact, false, err
	}
	if round.Confirmation == nil {
		return nil, round.Source, false, nil
	}
	return round.Confirmation, round.Source, true, nil
}

type CompletionNotificationRuleConfig struct {
	RuleCode string
	TagCodes []string
	ChatID   string
	Enabled  bool
}

func DefaultCompletionNotificationRuleConfigs() []CompletionNotificationRuleConfig {
	return nil
}

func ValidateCompletionNotificationRuleConfigs(configs []CompletionNotificationRuleConfig) error {
	known := map[string]struct{}{
		CollaborationTagTSSpecialTraining: {}, CollaborationTagTSHelpCenter: {}, CollaborationTagTSAnnouncement: {}, CollaborationTagTSGroup: {},
		CollaborationTagPromo: {}, CollaborationTagSEO: {}, CollaborationTagRisk: {}, CollaborationTagSecurity: {},
		CollaborationTagGatepayL0: {}, CollaborationTagGatepayL1: {}, CollaborationTagGatepayL2: {},
	}
	seen := make(map[string]struct{}, len(configs))
	for _, config := range configs {
		if strings.TrimSpace(config.RuleCode) == "" || strings.TrimSpace(config.ChatID) == "" || len(config.TagCodes) == 0 {
			return fmt.Errorf("notification rule requires ruleCode, tagCodes and chatID")
		}
		if _, exists := seen[config.RuleCode]; exists {
			return fmt.Errorf("duplicate notification rule %q", config.RuleCode)
		}
		seen[config.RuleCode] = struct{}{}
		for _, code := range config.TagCodes {
			if _, exists := known[strings.TrimSpace(code)]; !exists {
				return fmt.Errorf("unknown collaboration tagCode %q", code)
			}
		}
	}
	return nil
}

func CompletionNotificationRulesWithConfig(confirmation *CollaborationConfirmation, requirement CompletionRequirement, configs []CompletionNotificationRuleConfig) ([]CompletionNotificationRule, bool) {
	if confirmation == nil || confirmation.ConfirmedAt == nil || ValidateCollaborationConfirmValues(confirmation.ConfirmedValues) != nil {
		return nil, false
	}
	if len(configs) == 0 {
		configs = DefaultCompletionNotificationRuleConfigs()
	}
	if ValidateCompletionNotificationRuleConfigs(configs) != nil {
		return nil, false
	}
	projected := ProjectConfirmDecisions(confirmation.ConfirmedValues)
	tagCodes := []string{}
	tagCodes = append(tagCodes, projected.TsNotificationForms.TagCodes...)
	for _, item := range []CollaborationDecisionItem{projected.Promotion, projected.SeoAcceptance, projected.RiskAcceptance, projected.SecurityAcceptance, projected.GatepayContractChange} {
		if item.TagCode != nil {
			tagCodes = append(tagCodes, *item.TagCode)
		}
	}
	has := func(want string) bool {
		for _, code := range tagCodes {
			if strings.TrimSpace(code) == strings.TrimSpace(want) {
				return true
			}
		}
		return false
	}
	result := make([]CompletionNotificationRule, 0, len(configs))
	for _, config := range configs {
		if !config.Enabled {
			continue
		}
		matched := false
		for _, code := range config.TagCodes {
			if has(code) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		payload := CompletionNotificationPayload{Requirement: requirement, RuleCode: config.RuleCode, TSNotificationForms: append([]string(nil), confirmation.ConfirmedValues.TsNotificationForms...), CollaborationValues: confirmation.ConfirmedValues}
		raw, err := json.Marshal(payload)
		if err != nil {
			continue
		}
		result = append(result, CompletionNotificationRule{RuleCode: config.RuleCode, TargetConfigKey: config.ChatID, Payload: append([]byte(nil), raw...)})
	}
	return result, len(result) > 0
}

func CompletionNotificationRules(confirmation *CollaborationConfirmation, requirement CompletionRequirement) ([]CompletionNotificationRule, bool) {
	return CompletionNotificationRulesWithConfig(confirmation, requirement, nil)
}

func CompletionNotificationPayloadCopy(raw []byte) []byte {
	return append([]byte(nil), raw...)
}

// Keep payload creation deterministic and independent from caller-owned slices.
