package workflowoutput

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObsoleteJSONDisplayIsIgnored(t *testing.T) {
	// Previously saved drafts remain readable, but display is no longer configuration.
	var declaration Declaration
	err := json.Unmarshal([]byte(`{"id":"output","name":"结果","type":"JSON","jsonSchema":{"type":"object"},"jsonDisplay":{"mode":"LIST","listField":"old"}}`), &declaration)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateDeclarations([]Declaration{declaration}, true); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(declaration)
	if strings.Contains(string(raw), "jsonDisplay") {
		t.Fatal("obsolete configuration must not be persisted or exposed")
	}
}
