package config

import "testing"

func TestResolveReleaseTagByRoleKey(t *testing.T) {
	cfg := &Config{
		ReleaseTag: ReleaseTagConf{
			RoleKeyMapping: ReleaseTagRoleKeyMappingConf{
				FE:     []string{"FE"},
				APP:    []string{"APP", "ANDROID", "IOS", "FLUTTER"},
				SERVER: []string{"ADMIN", "BE", "WBE"},
			},
		},
	}

	tests := []struct {
		name     string
		roleKeys []string
		tag      string
		ok       bool
	}{
		{name: "hit fe", roleKeys: []string{"FE"}, tag: "FE", ok: true},
		{name: "hit app", roleKeys: []string{"ANDROID"}, tag: "APP", ok: true},
		{name: "hit server", roleKeys: []string{"WBE"}, tag: "SERVER", ok: true},
		{name: "trim and ignore case", roleKeys: []string{"  admin  "}, tag: "SERVER", ok: true},
		{name: "unknown role", roleKeys: []string{"PM"}, tag: "", ok: false},
		{name: "empty role", roleKeys: []string{"   "}, tag: "", ok: false},
		{name: "black admin and fe prefers fe", roleKeys: []string{"Admin", "FE"}, tag: "FE", ok: true},
		{name: "black fe then admin still fe", roleKeys: []string{"FE", "ADMIN"}, tag: "FE", ok: true},
		{name: "hankin pmo and be prefers server", roleKeys: []string{"PMO", "BE"}, tag: "SERVER", ok: true},
		{name: "app beats fe", roleKeys: []string{"FE", "ANDROID"}, tag: "APP", ok: true},
		{name: "app beats server", roleKeys: []string{"ADMIN", "IOS"}, tag: "APP", ok: true},
		{name: "only non-release roles", roleKeys: []string{"PMO", "PD"}, tag: "", ok: false},
		{name: "no keys", roleKeys: nil, tag: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tag, ok := cfg.ResolveReleaseTagByRoleKey(tt.roleKeys...)
			if ok != tt.ok {
				t.Fatalf("ok mismatch: got %v want %v", ok, tt.ok)
			}
			if tag != tt.tag {
				t.Fatalf("tag mismatch: got %q want %q", tag, tt.tag)
			}
		})
	}
}

func TestResolveReleaseTagByRoleKeyNilConfig(t *testing.T) {
	var cfg *Config
	tag, ok := cfg.ResolveReleaseTagByRoleKey("FE")
	if ok {
		t.Fatalf("expected miss for nil config, got ok=true tag=%q", tag)
	}
	if tag != "" {
		t.Fatalf("expected empty tag for nil config, got %q", tag)
	}
}
