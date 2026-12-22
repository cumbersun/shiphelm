package config

import (
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestInternalAdminConfigurationLoadsWithoutRequiringUnrelatedServices(t *testing.T) {
	for _, tc := range []struct{ name, extra, want string }{
		{"omitted", "", ""},
		{"empty token", "InternalAdmin:\n  ServiceToken: \"\"\n", ""},
		{"configured", "InternalAdmin:\n  ServiceToken: synthetic-admin-token\n", "synthetic-admin-token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg Config
			raw := "Name: backend\nHost: 127.0.0.1\nPort: 8000\nInner:\n  Name: inner\n  Host: 127.0.0.1\n  Port: 8001\n" + tc.extra
			if err := conf.LoadFromYamlBytes([]byte(raw), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.InternalAdmin.ServiceToken != tc.want {
				t.Fatal("internal admin config was not decoded")
			}
		})
	}
}
