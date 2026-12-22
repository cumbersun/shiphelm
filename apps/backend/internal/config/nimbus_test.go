package config

import (
	"testing"
)

func TestValidateNimbusSkipsDisabledKafka(t *testing.T) {
	if err := (&Config{}).ValidateNimbus(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateNimbusRequiresKafkaDestinationWhenEnabled(t *testing.T) {
	for _, conf := range []NimbusKafkaConf{
		{Enabled: true, Topic: "deploy.events"},
		{Enabled: true, Brokers: []string{"127.0.0.1:9092"}},
		{Enabled: true, Brokers: []string{""}, Topic: "deploy.events"},
		{Enabled: true, Brokers: []string{"127.0.0.1:9092"}, Topic: "deploy.events"},
	} {
		if err := (&Config{NimbusIntegration: NimbusIntegrationConf{Kafka: conf}}).ValidateNimbus(); err == nil {
			t.Fatalf("configuration unexpectedly valid: %+v", conf)
		}
	}
	valid := &Config{
		Databases: map[string]PGConf{
			DefaultDBKey: {Sources: []PGSource{{Path: "127.0.0.1"}}},
		},
		NimbusIntegration: NimbusIntegrationConf{
			Kafka: NimbusKafkaConf{
				Enabled: true,
				Name:    "tencent-kafka",
				Brokers: []string{"10.57.3.17:9092"},
				Topic:   "deploy.events",
			},
		},
	}
	if err := valid.ValidateNimbus(); err != nil {
		t.Fatal(err)
	}
}

func TestNimbusKafkaGroupIDIsSharedAcrossReplicas(t *testing.T) {
	conf := NimbusKafkaConf{Name: "tencent-kafka"}
	if conf.GroupID() != "codrive-tencent-kafka" {
		t.Fatalf("group=%q", conf.GroupID())
	}
	if conf.ClientID() != "codrive-tencent-kafka" {
		t.Fatalf("client=%q", conf.ClientID())
	}
	if (NimbusKafkaConf{}).GroupID() != "codrive-tencent-kafka" {
		t.Fatalf("default group=%q", (NimbusKafkaConf{}).GroupID())
	}
}
