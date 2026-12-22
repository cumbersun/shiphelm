package config

import (
	"reflect"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestWorkbenchExcludedSpaceIDsLoadsFromNacosYAMLShape(t *testing.T) {
	var cfg Config
	err := conf.LoadFromYamlBytes([]byte(`
Name: test
Host: 127.0.0.1
Port: 8080
Inner:
  Name: test-inner
  Host: 127.0.0.1
  Port: 8081
Workbench:
  ExcludedSpaceIDs:
    - 11111111-1111-4111-8111-111111111111
    - 22222222-2222-4222-8222-222222222222
`), &cfg)
	if err != nil {
		t.Fatalf("load Nacos YAML shape: %v", err)
	}
	want := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
	}
	if got := cfg.WorkbenchExcludedSpaceIDs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("WorkbenchExcludedSpaceIDs() = %v, want %v", got, want)
	}
}

func TestWorkbenchExcludedSpaceIDsTrimsAndDeduplicates(t *testing.T) {
	cfg := &Config{Workbench: WorkbenchConf{ExcludedSpaceIDs: []string{
		" 11111111-1111-4111-8111-111111111111 ",
		"",
		"22222222-2222-4222-8222-222222222222",
		"11111111-1111-4111-8111-111111111111",
	}}}

	want := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
	}
	if got := cfg.WorkbenchExcludedSpaceIDs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("WorkbenchExcludedSpaceIDs() = %v, want %v", got, want)
	}
}

func TestWorkbenchExcludedSpaceIDsDefaultsToEmpty(t *testing.T) {
	var nilConfig *Config
	if got := nilConfig.WorkbenchExcludedSpaceIDs(); len(got) != 0 {
		t.Fatalf("nil WorkbenchExcludedSpaceIDs() = %v, want empty", got)
	}
	if got := (&Config{}).WorkbenchExcludedSpaceIDs(); len(got) != 0 {
		t.Fatalf("empty WorkbenchExcludedSpaceIDs() = %v, want empty", got)
	}
}
