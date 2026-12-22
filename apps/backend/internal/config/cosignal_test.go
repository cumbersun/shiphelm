package config

import (
	"github.com/zeromicro/go-zero/core/conf"
	"testing"
)

func TestCosignalYAML(t *testing.T) {
	for _, ttl := range []string{"", "  AuthSessionTTLSeconds: 0\n", "  AuthSessionTTLSeconds: 120\n"} {
		var c Config
		err := conf.LoadFromYamlBytes([]byte("Name: test\nPort: 8080\nInner:\n  Name: inner\n  Port: 8081\nCosignal:\n  OAuthIssuer: https://codrive.example.com\n  AppName: CosignalTest\n  AppProtocol: cosignal-test\n  ServiceSecret: test-secret\n"+ttl+"  Release:\n    Env: test\n    GitLabHost: https://git.example.com\n    GitLabProjectID: group/project\n    GitLabToken: test-token\n"), &c)
		if err != nil {
			t.Fatal(err)
		}
		if c.Cosignal.OAuthIssuer != "https://codrive.example.com" || c.Cosignal.AppName != "CosignalTest" || c.Cosignal.AppProtocol != "cosignal-test" || c.Cosignal.ServiceSecret != "test-secret" || c.Cosignal.Release.Env != "test" || c.Cosignal.Release.GitLabHost != "https://git.example.com" || c.Cosignal.Release.GitLabProjectID != "group/project" || c.Cosignal.Release.GitLabToken != "test-token" {
			t.Fatal("Cosignal YAML fields not loaded")
		}
		want := int64(0)
		if ttl == "  AuthSessionTTLSeconds: 0\n" {
			want = 0
		}
		if ttl == "  AuthSessionTTLSeconds: 120\n" {
			want = 120
		}
		got, err := c.Cosignal.SessionTTLSeconds()
		if err != nil || got != want {
			t.Fatalf("ttl=%d want=%d err=%v", got, want, err)
		}
	}
	for _, invalid := range []int64{-1, 9223372037} {
		c := CosignalConf{AuthSessionTTLSeconds: &invalid}
		if _, err := c.SessionTTLSeconds(); err == nil {
			t.Fatal("invalid TTL accepted")
		}
	}
}

// Exercise the YAML decoder used after a Nacos fetch.
func TestCosignalNacosYAML(t *testing.T) {
	for _, ttl := range []string{"", "  AuthSessionTTLSeconds: 0\n", "  AuthSessionTTLSeconds: 120\n"} {
		source := ("Name: test\nPort: 8080\nInner:\n  Name: inner\n  Port: 8081\nCosignal:\n  OAuthIssuer: https://codrive.example.com\n  AppName: CosignalTest\n  AppProtocol: cosignal-test\n  ServiceSecret: secret\n" + ttl + "  Release:\n    Env: test\n    GitLabHost: https://git.example.com\n    GitLabProjectID: group/project\n    GitLabToken: token\n")
		c, err := decodeNacosConfig(source, "yaml")
		if err != nil {
			t.Fatal(err)
		}
		if c.Cosignal.OAuthIssuer != "https://codrive.example.com" || c.Cosignal.AppName != "CosignalTest" || c.Cosignal.AppProtocol != "cosignal-test" || c.Cosignal.ServiceSecret != "secret" || c.Cosignal.Release.Env != "test" || c.Cosignal.Release.GitLabHost != "https://git.example.com" || c.Cosignal.Release.GitLabProjectID != "group/project" || c.Cosignal.Release.GitLabToken != "token" {
			t.Fatal("Nacos config not loaded")
		}
		want := int64(0)
		if ttl == "  AuthSessionTTLSeconds: 0\n" {
			want = 0
		}
		if ttl == "  AuthSessionTTLSeconds: 120\n" {
			want = 120
		}
		got, err := c.Cosignal.SessionTTLSeconds()
		if err != nil || got != want {
			t.Fatalf("ttl=%d want=%d err=%v", got, want, err)
		}
	}
}
