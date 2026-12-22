package workflowoutput

import (
	_ "embed"
	"fmt"
	"strings"
)

// ScenarioProfiles is the versioned field catalog shared by configuration UI and
// server. Execution explicitly allowlists supported profiles and uses their fixed
// versions; directory membership alone does not grant business write authority.
//
//go:embed profiles.json
var ScenarioProfiles []byte

func ValidAction(action string) bool {
	switch action {
	case "CONFIRM_OUTPUTS", "SAVE_BASIC_INFO", "CONFIRM_CONTEXT", "CONFIRM_PLAN", "SUBMIT_REVIEW_MATERIALS", "COMPLETE_TASK":
		return true
	}
	return false
}

type ContextConfig struct {
	Categories                 []string `json:"categories"`
	RequireReason              bool     `json:"requireReason"`
	AllowExclude               bool     `json:"allowExclude"`
	RequireVerifiedForCitation bool     `json:"requireVerifiedForCitation"`
}
type ReviewConfig struct {
	Sources                  []string `json:"sources"`
	FinalSelection           string   `json:"finalSelection"`
	AllowEmptyFinalSelection bool     `json:"allowEmptyFinalSelection"`
}

func validUniqueSubset(values []string, allowed ...string) bool {
	if len(values) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, v := range values {
		found := false
		for _, a := range allowed {
			if v == a {
				found = true
			}
		}
		if !found || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func validateListConfig(row Declaration) error {
	if row.ContextConfig != nil {
		if PresentationOf(row) != "CONTEXT_LIST" || !validUniqueSubset(row.ContextConfig.Categories, "BUSINESS_RULE", "HISTORICAL_REQUIREMENT", "PRODUCT_DOCUMENT") {
			return fmt.Errorf("invalid context configuration")
		}
	}
	if row.ReviewConfig != nil {
		if PresentationOf(row) != "REVIEW_MATERIALS" || row.ReviewConfig.FinalSelection != "USER_SELECT" || !validUniqueSubset(row.ReviewConfig.Sources, "GENERATED", "CONTEXT") {
			return fmt.Errorf("invalid review material configuration")
		}
	}
	return nil
}
func validateMaterialMetadata(row Declaration, material Material) error {
	if cfg := row.ContextConfig; cfg != nil {
		found := false
		for _, v := range cfg.Categories {
			if v == material.Category {
				found = true
			}
		}
		if !found || (cfg.RequireReason && strings.TrimSpace(material.Reason) == "") {
			return fmt.Errorf("context material requires allowed category and retrieval reason")
		}
		if material.VerificationStatus != "VERIFIED" && material.VerificationStatus != "PENDING" {
			return fmt.Errorf("context material requires verification status")
		}
	}
	if material.VerificationStatus != "" && material.VerificationStatus != "VERIFIED" && material.VerificationStatus != "PENDING" {
		return fmt.Errorf("invalid verification status")
	}
	if cfg := row.ReviewConfig; cfg != nil {
		found := false
		for _, v := range cfg.Sources {
			if v == material.Source {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("material source not allowed")
		}
	}
	return nil
}
