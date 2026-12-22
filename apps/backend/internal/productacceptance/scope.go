package productacceptance

import "strings"

// BusinessScope follows the lead business only. Level1IDs inherit through the
// hierarchy; Level2IDs match only the specified business itself.
type BusinessScope struct {
	Level1IDs []string
	Level2IDs []string
}

func (s BusinessScope) Matches(id string, path []string) bool {
	for _, configured := range s.Level2IDs {
		if id == configured {
			return true
		}
	}
	if len(path) > 0 {
		root := path[len(path)-1]
		for _, configured := range s.Level1IDs {
			if root == configured {
				return true
			}
		}
	}
	return false
}

func reviewScopeAllowed(template, businessID string, path []string, excluded BusinessScope) bool {
	return strings.TrimSpace(template) == "常规需求" && !excluded.Matches(businessID, path)
}

// Template keys are stable identities. An explicit empty whitelist admits nothing.
func templateKeyAllowed(key string, allowed []string) bool {
	if key == "" {
		return false
	}
	for _, candidate := range allowed {
		if key == candidate {
			return true
		}
	}
	return false
}
