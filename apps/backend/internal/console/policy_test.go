package console

import "testing"

func TestValidateMutation(t *testing.T) {
	cases := []struct {
		name  string
		input Mutation
		valid bool
	}{
		{"harness module", Mutation{Role: "member", Status: "active", ModuleKeys: []string{"harness"}}, true},
		{"valid", Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}}, true},
		{"zero modules", Mutation{Role: "member", Status: "active", ModuleKeys: []string{}}, true},
		{"product admin rejected", Mutation{Role: "SYSTEM_ADMIN", Status: "active"}, false},
		{"unknown module", Mutation{Role: "admin", Status: "active", ModuleKeys: []string{"access"}}, false},
		{"duplicate module", Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help", "help"}}, false},
		{"invalid status", Mutation{Role: "member", Status: "ACTIVE"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.input.Validate(); (err == nil) != c.valid {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestEffectiveModules(t *testing.T) {
	if got := EffectiveModules("admin", nil); len(got) != 7 {
		t.Fatalf("admin modules=%v", got)
	}
	if got := EffectiveModules("member", []string{"help"}); len(got) != 1 || got[0] != "help" {
		t.Fatalf("member modules=%v", got)
	}
	if got := EffectiveModules("member", nil); got == nil || len(got) != 0 {
		t.Fatalf("empty modules=%v", got)
	}
}
