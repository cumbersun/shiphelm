package config

import (
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestInspectionAuthLoadsGlobalSwitchWithoutCredentials(t *testing.T) {
	for _, extra := range []string{"", "InspectionAuth:\n  Enabled: true\n"} {
		var c Config
		raw := "Name: backend\nHost: 127.0.0.1\nPort: 8000\nInner:\n  Name: inner\n  Host: 127.0.0.1\n  Port: 8001\n" + extra
		if err := conf.LoadFromYamlBytes([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		if c.InspectionAuth.Enabled != (extra != "") {
			t.Fatal("unexpected inspection global switch")
		}
	}
}
