package config

import (
	"os"
	"testing"
)

func TestDecodeNacosProductionConfig(t *testing.T) {
	data, err := os.ReadFile("../../etc/event-consumer-production.nacos.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := decodeNacosConfig(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := normalizeProductionDatabase(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Database.DSN == "" || cfg.Database.ConnMaxLifetime <= 0 {
		t.Fatal("database endpoint and lifetime were not decoded")
	}
	if cfg.Consumer.BatchSize <= 0 || cfg.Topology.ResourceDir == "" {
		t.Fatal("consumer settings were not decoded")
	}
}

func TestDecodeNacosRejectsEmptyAndMalformedConfiguration(t *testing.T) {
	for _, content := range []string{" ", "worker: ["} {
		if _, err := decodeNacosConfig(content); err == nil {
			t.Fatal("expected invalid configuration to fail")
		}
	}
}
