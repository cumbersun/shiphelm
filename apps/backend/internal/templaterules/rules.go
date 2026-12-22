// Package templaterules defines default task definitions, not work item instances.
package templaterules

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"strings"
)

type Rule struct {
	WorkflowID            string `json:"workflowId,omitempty"`
	WorkflowPublicationID string `json:"workflowPublicationId,omitempty"`
	PublicationVersion    int    `json:"publicationVersion,omitempty"`
	RuleKey               string `json:"ruleKey"`
	Title                 string `json:"title"`
	RoleID                string `json:"roleId"`
	TaskKind              string `json:"taskKind"`
	TaskSubType           string `json:"taskSubType,omitempty"`
}

func Parse(raw json.RawMessage) ([]Rule, error) {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return nil, nil
	}
	var rules []Rule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return nil, fmt.Errorf("defaultTaskRules must be an array: %w", err)
	}
	seen := map[string]bool{}
	for i := range rules {
		r := &rules[i]
		for _, id := range []string{r.WorkflowID, r.WorkflowPublicationID} {
			if id != "" {
				if _, err := uuid.Parse(id); err != nil {
					return nil, fmt.Errorf("workflow reference must be a UUID")
				}
			}
		}
		if strings.TrimSpace(r.RuleKey) == "" || len(r.RuleKey) > 64 || seen[r.RuleKey] {
			return nil, fmt.Errorf("defaultTaskRules ruleKey must be nonempty, unique and at most 64 characters")
		}
		seen[r.RuleKey] = true
		if strings.TrimSpace(r.Title) == "" || len([]rune(r.Title)) > 255 {
			return nil, fmt.Errorf("defaultTaskRules title must contain 1–255 characters")
		}
		if _, err := uuid.Parse(r.RoleID); err != nil {
			return nil, fmt.Errorf("defaultTaskRules roleId must be a UUID")
		}
		if r.TaskKind != "delivery" && r.TaskKind != "operation" {
			return nil, fmt.Errorf("taskKind must be delivery or operation")
		}
		if r.TaskKind == "operation" && r.TaskSubType == "" {
			r.TaskSubType = "default"
		}
		if r.TaskKind == "delivery" && r.TaskSubType != "" {
			return nil, fmt.Errorf("delivery task cannot have taskSubType")
		}
		if r.TaskKind == "operation" && r.TaskSubType != "default" && r.TaskSubType != "review" && r.TaskSubType != "release" {
			return nil, fmt.Errorf("taskSubType must be default, review or release")
		}
	}
	return rules, nil
}
func TaskID(node, key, user string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(node+"\x00"+key+"\x00"+user)).String()
}
