package productacceptance

import "testing"

func TestConfiguredTemplateKeyScope(t *testing.T) {
	keys := []string{"new_prd", "new_prd_2"}
	for _, key := range keys {
		if !templateKeyAllowed(key, keys) {
			t.Fatalf("configured key rejected: %s", key)
		}
	}
	for _, key := range []string{"", "常规需求", "新产品需求", "quick_opt_0825"} {
		if templateKeyAllowed(key, keys) {
			t.Fatalf("unconfigured identity admitted: %s", key)
		}
	}
	if templateKeyAllowed("new_prd", []string{}) {
		t.Fatal("empty configuration must not admit templates")
	}
}
