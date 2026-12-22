package templaterules

import (
	"encoding/json"
	"testing"
)

func TestWorkflowRuleRoundTrip(t *testing.T) {
	raw := json.RawMessage(`[{"ruleKey":"pd","title":"设计","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery","workflowId":"22222222-2222-4222-8222-222222222222","workflowPublicationId":"33333333-3333-4333-8333-333333333333","publicationVersion":2}]`)
	rules, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(rules)
	var got []map[string]any
	json.Unmarshal(out, &got)
	if got[0]["workflowPublicationId"] != "33333333-3333-4333-8333-333333333333" || got[0]["workflowId"] != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("workflow binding lost: %s", out)
	}
}
