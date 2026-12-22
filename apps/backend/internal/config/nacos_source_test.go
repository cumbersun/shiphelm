package config

import (
	"testing"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

type fakeNacosClient struct {
	initial string
	listen  func(string, string, string, string)
	closed  bool
}

func (f *fakeNacosClient) GetConfig(vo.ConfigParam) (string, error) {
	return f.initial, nil
}

func (f *fakeNacosClient) ListenConfig(param vo.ConfigParam) error {
	f.listen = param.OnChange
	return nil
}

func (f *fakeNacosClient) CloseClient() { f.closed = true }

func TestNacosSourceReadsStartupAndWatchedSnapshots(t *testing.T) {
	fixture := "Name: startup\nPort: 8080\nInner:\n  Name: inner\n  Port: 8081\nBugResolutionSynonyms:\n  fixed: [resolved]\n"
	client := &fakeNacosClient{initial: fixture}
	source, startup, err := startNacosSource(client, vo.ConfigParam{}, "yaml")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(source.Close)
	if startup.Name != "startup" || len(startup.BugResolutionSynonyms["fixed"]) != 1 {
		t.Fatalf("startup configuration incomplete: %s", startup.Name)
	}
	client.listen("", "", "", "Name: tolerant\nPort: 8080\nInner:\n  Name: inner\n  Port: 8081\nBugResolutionSynonyms: invalid\n")
	next, err := source.Read()
	if err != nil || next.Name != "tolerant" || next.BugResolutionSynonyms != nil {
		t.Fatalf("invalid optional alias table should fall back to baseline: %v", err)
	}
	client.listen("", "", "", "broken: [")
	if _, err := source.Read(); err == nil {
		t.Fatal("invalid update was accepted")
	}
	client.listen("", "", "", fixture+"Host: 127.0.0.1\n")
	if next, err := source.Read(); err != nil || next.Host != "127.0.0.1" {
		t.Fatalf("valid update not read: %v", err)
	}
}

func TestNacosSourceRejectsMissingStartupConfig(t *testing.T) {
	client := &fakeNacosClient{initial: ""}
	_, _, err := startNacosSource(client, vo.ConfigParam{}, "yaml")
	if err == nil || !client.closed {
		t.Fatalf("expected startup error and client cleanup, got %v %v", err, client.closed)
	}
}

func TestNacosEnabledDefaultsAndOverride(t *testing.T) {
	t.Setenv("NACOS_ENABLED", "")
	if local, err := NacosEnabled(false); err != nil || local {
		t.Fatalf("full local config default: enabled=%v, err=%v", local, err)
	}
	if legacy, err := NacosEnabled(true); err != nil || !legacy {
		t.Fatalf("explicit bootstrap file default: enabled=%v, err=%v", legacy, err)
	}
	t.Setenv("NACOS_ENABLED", "true")
	if local, err := NacosEnabled(false); err != nil || !local {
		t.Fatalf("explicit enable: enabled=%v, err=%v", local, err)
	}
	t.Setenv("NACOS_ENABLED", "false")
	if legacy, err := NacosEnabled(true); err != nil || legacy {
		t.Fatalf("explicit disable: enabled=%v, err=%v", legacy, err)
	}
	t.Setenv("NACOS_ENABLED", "invalid")
	if _, err := NacosEnabled(false); err == nil {
		t.Fatal("invalid operator override was accepted")
	}
}

func TestNacosJSONIgnoresMalformedOptionalAliases(t *testing.T) {
	data := `{"Name":"nacos","Port":8080,"Inner":{"Name":"inner","Port":8081},"BugResolutionSynonyms":{"fixed":true}}`
	c, err := decodeNacosConfig(data, "json")
	if err != nil || c.BugResolutionSynonyms != nil {
		t.Fatalf("configuration should use baseline aliases: %v", err)
	}
}
