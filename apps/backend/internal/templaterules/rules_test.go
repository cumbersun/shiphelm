package templaterules

import (
	"encoding/json"
	"testing"
)

func TestRulesContract(t *testing.T) {
	for _, raw := range []string{"null", "[]"} {
		r, err := Parse(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		if (r == nil) != (raw == "null") {
			t.Fatal(raw)
		}
	}
	if _, err := Parse(json.RawMessage(`[{"ruleKey":"a","title":"x","roleId":"bad","taskKind":"other"}]`)); err == nil {
		t.Fatal("invalid rule accepted")
	}
	if _, err := Parse(json.RawMessage(`[{"ruleKey":"a","title":"x","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery","taskSubType":"review"}]`)); err == nil {
		t.Fatal("delivery task accepted a subtype")
	}
	withSubtype, err := Parse(json.RawMessage(`[{"ruleKey":"a","title":"外审","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation","taskSubType":"review"}]`))
	if err != nil || withSubtype[0].TaskSubType != "review" {
		t.Fatalf("operation subtype not parsed: %+v, %v", withSubtype, err)
	}
	for _, subtype := range []string{"default", "release"} {
		rules, parseErr := Parse(json.RawMessage(`[{"ruleKey":"a","title":"任务","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation","taskSubType":"` + subtype + `"}]`))
		if parseErr != nil || rules[0].TaskSubType != subtype {
			t.Fatalf("operation subtype %s not parsed: %+v, %v", subtype, rules, parseErr)
		}
	}
	raw := json.RawMessage(`[{"ruleKey":"a","title":"外审","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation"},{"ruleKey":"b","title":"排期","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation"}]`)
	r, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != 2 {
		t.Fatal(r)
	}
	if r[0].TaskSubType != "default" || r[1].TaskSubType != "default" {
		t.Fatalf("missing operation subtypes must default: %+v", r)
	}
	if TaskID("node", r[0].RuleKey, "user") == TaskID("node", r[1].RuleKey, "user") {
		t.Fatal("different rules collapsed")
	}
	if TaskID("node", "a", "user") != TaskID("node", "a", "user") {
		t.Fatal("not idempotent")
	}
}
