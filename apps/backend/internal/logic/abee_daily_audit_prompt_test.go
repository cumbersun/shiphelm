package logic

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDailyAuditPromptSharesFullSourcesWithoutChangingEvidenceIndexes(t *testing.T) {
	full := strings.Repeat("完整来源中的条件、负责人和截止时间必须保留。", 200)
	units := []abeeDailyAuditUnit{
		{ID: 0, SourceMessageID: "om_a", Text: "条件", SourceTexts: []string{full, "关联回复"}},
		{ID: 1, SourceMessageID: "om_a", Text: "负责人", SourceTexts: []string{full, "关联回复"}},
		{ID: 2, SourceMessageID: "om_a", Text: "截止时间", SourceTexts: []string{full, "关联回复"}},
		// Preserve distinct ordered evidence even if the message identity matches.
		{ID: 3, SourceMessageID: "om_a", Text: "另一个语境", SourceTexts: []string{"关联回复", full}},
		{ID: 4, SourceMessageID: "om_b", Text: "直接可引用正文"},
	}
	claims := []abeeDailyAuditClaim{{ID: "a:0", FactKey: "a", Text: "条件", SourceUnitIDs: []int{0, 1, 2}}}
	prompt := abeeDailyAuditInstruction(units, claims)
	if !strings.Contains(prompt, "AUDIT_SOURCE_TEXTS=") {
		t.Fatal("audit repeats full source arrays per clause instead of sharing them")
	}
	var shared map[string][]string
	if err := json.NewDecoder(strings.NewReader(strings.SplitN(prompt, "AUDIT_SOURCE_TEXTS=", 2)[1])).Decode(&shared); err != nil {
		t.Fatal(err)
	}
	var encoded []struct {
		abeeDailyAuditUnit
		SourceTextsRef string `json:"source_texts_ref"`
	}
	if err := json.NewDecoder(strings.NewReader(strings.SplitN(prompt, "AUDIT_UNITS=", 2)[1])).Decode(&encoded); err != nil {
		t.Fatal(err)
	}
	if len(shared) != 2 || len(encoded) != len(units) {
		t.Fatalf("source tables or coverage lost: shared=%d units=%d", len(shared), len(encoded))
	}
	for i, unit := range encoded {
		if len(unit.SourceTexts) != 0 {
			t.Fatal("full source remained duplicated inside audit units")
		}
		unit.SourceTexts = shared[unit.SourceTextsRef]
		if !reflect.DeepEqual(unit.abeeDailyAuditUnit, units[i]) {
			t.Fatalf("unit %d changed source identity, array order or indexes", i)
		}
	}
	var decodedClaims []abeeDailyAuditClaim
	if err := json.NewDecoder(strings.NewReader(strings.SplitN(prompt, "AUDIT_CLAIMS=", 2)[1])).Decode(&decodedClaims); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedClaims, claims) || units[0].SourceTexts[0] != full {
		t.Fatal("claim indexes or original validation evidence mutated")
	}
	if !strings.Contains(prompt, "source_texts_ref") || !strings.Contains(prompt, "source_text_index") {
		t.Fatal("reviewer cannot resolve the original source text index")
	}
}
