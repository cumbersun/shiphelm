package review

import (
	"fmt"
	"strings"
)

func ValidateConfirmValues(values ConfirmValues) error {
	if strings.TrimSpace(values.Title) == "" {
		return fmt.Errorf("title is required")
	}
	if strings.TrimSpace(values.Description) == "" {
		return fmt.Errorf("description is required")
	}
	if !contains(Priorities, values.Priority) {
		return fmt.Errorf("priority is invalid")
	}
	if err := ValidateComplexity(values.Complexity); err != nil {
		return err
	}
	if err := ValidateRequirementType(values.RequirementType); err != nil {
		return err
	}
	return ValidateClientTypes(values.ClientTypes)
}

// These classification rules also apply to ordinary requirement field updates.
func ValidateComplexity(value string) error {
	if !contains(Complexities, value) {
		return fmt.Errorf("complexity is invalid")
	}
	return nil
}

func ValidateRequirementType(value string) error {
	if !contains(RequirementTypes, value) {
		return fmt.Errorf("requirementType is invalid")
	}
	return nil
}

func ValidateClientTypes(values []string) error {
	if len(values) == 0 {
		return fmt.Errorf("clientTypes is required")
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !contains(ClientTypes, value) {
			return fmt.Errorf("clientTypes contains invalid value %q", value)
		}
		if _, ok := seen[value]; ok {
			return fmt.Errorf("clientTypes contains duplicate value %q", value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

// Independent edits allow historical missing values to stay empty. The complete
// information-review confirmation retains its existing required-field checks.
func ValidateInfoFieldsPatch(requirementType, complexity *string, clientTypes *[]string) error {
	if requirementType != nil && *requirementType != "" && !contains(RequirementTypes, *requirementType) {
		return fmt.Errorf("requirementType is invalid")
	}
	if complexity != nil && *complexity != "" && !contains(Complexities, *complexity) {
		return fmt.Errorf("complexity is invalid")
	}
	if clientTypes != nil {
		seen := make(map[string]struct{}, len(*clientTypes))
		for _, value := range *clientTypes {
			if !contains(ClientTypes, value) {
				return fmt.Errorf("clientTypes contains invalid value %q", value)
			}
			if _, ok := seen[value]; ok {
				return fmt.Errorf("clientTypes contains duplicate value %q", value)
			}
			seen[value] = struct{}{}
		}
	}
	return nil
}

func NormalizeRequirementInfoValues(values RequirementInfoValues) RequirementInfoValues {
	values.Title = strings.TrimSpace(values.Title)
	values.Description = strings.TrimSpace(values.Description)
	values.Priority = strings.TrimSpace(values.Priority)
	values.Complexity = strings.TrimSpace(values.Complexity)
	values.RequirementType = strings.TrimSpace(values.RequirementType)
	values.ClientTypes = normalizeStrings(values.ClientTypes)
	if values.Sites != nil {
		values.Sites = normalizeStrings(values.Sites)
	}
	values.ProjectID = strings.TrimSpace(values.ProjectID)
	values.IterationID = strings.TrimSpace(values.IterationID)
	values.InitiatingBusinessID = strings.TrimSpace(values.InitiatingBusinessID)
	values.LeadBusinessID = strings.TrimSpace(values.LeadBusinessID)
	values.CollaborationBusinessIDs = normalizeUniqueStrings(values.CollaborationBusinessIDs)
	values.CollaborationBusinessIDs = excludeStrings(values.CollaborationBusinessIDs, values.LeadBusinessID)
	values.ActualProposer = strings.TrimSpace(values.ActualProposer)
	values.FollowerUserIDs = normalizeUniqueStrings(values.FollowerUserIDs)
	values.RelatedVersionsText = strings.TrimSpace(values.RelatedVersionsText)
	values.FeedbackTicketsText = strings.TrimSpace(values.FeedbackTicketsText)
	values.InternalRequirementsText = strings.TrimSpace(values.InternalRequirementsText)
	values.ExternalRequirementsText = strings.TrimSpace(values.ExternalRequirementsText)
	values.TestCaseSetsText = strings.TrimSpace(values.TestCaseSetsText)
	values.TestPlansText = strings.TrimSpace(values.TestPlansText)
	return values
}

func ValidateRequirementInfoValues(values RequirementInfoValues) error {
	if err := ValidateConfirmValues(values.AIValues()); err != nil {
		return err
	}
	if values.ProjectID == "" {
		return fmt.Errorf("projectId is required")
	}
	if values.LeadBusinessID == "" {
		return fmt.Errorf("leadBusinessId is required")
	}
	return nil
}

func normalizeUniqueStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func normalizeStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strings.TrimSpace(value))
	}
	return out
}

func excludeStrings(values []string, excluded ...string) []string {
	excludedSet := make(map[string]struct{}, len(excluded))
	for _, value := range excluded {
		if value = strings.TrimSpace(value); value != "" {
			excludedSet[value] = struct{}{}
		}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, skip := excludedSet[value]; !skip {
			out = append(out, value)
		}
	}
	return out
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// ValidateSites applies the shared PATCH/confirmation contract. Historical empty
// values remain editable; only confirming information review requires a choice.
func ValidateSites(values []string, required bool) error {
	if required && len(values) == 0 {
		return fmt.Errorf("sites is required")
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !contains(Sites, value) {
			return fmt.Errorf("sites contains invalid value %q", value)
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("sites contains duplicate value %q", value)
		}
		seen[value] = struct{}{}
	}
	if _, none := seen["NONE"]; none && len(values) > 1 {
		return fmt.Errorf("NONE cannot be combined with other sites")
	}
	return nil
}
