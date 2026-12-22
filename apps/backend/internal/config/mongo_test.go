package config

import "testing"

func TestNormalizeMongoReadsEnvironmentSwitches(t *testing.T) {
	t.Setenv("MONGO_ENABLED", "true")
	t.Setenv("MONGODB_URI", "mongodb://127.0.0.1:27017")
	t.Setenv("MONGO_DB", "gateai_aicp")

	cfg := &Config{}
	cfg.NormalizeMongo()

	if !cfg.Mongo.Enabled {
		t.Fatalf("NormalizeMongo() should enable Mongo from MONGO_ENABLED")
	}
	if cfg.Mongo.URI != "mongodb://127.0.0.1:27017" {
		t.Fatalf("Mongo.URI = %q", cfg.Mongo.URI)
	}
	if cfg.Mongo.Database != "gateai_aicp" {
		t.Fatalf("Mongo.Database = %q", cfg.Mongo.Database)
	}
	if !cfg.MongoEnabled() {
		t.Fatalf("MongoEnabled() = false after MONGO_ENABLED=true and MONGODB_URI set")
	}
}

func TestNormalizeMongoKeepsExplicitEnvironmentDisable(t *testing.T) {
	t.Setenv("MONGO_ENABLED", "false")
	t.Setenv("MONGODB_URI", "mongodb://127.0.0.1:27017")

	cfg := &Config{Mongo: MongoConf{Enabled: true}}
	cfg.NormalizeMongo()

	if cfg.Mongo.Enabled {
		t.Fatalf("NormalizeMongo() should let MONGO_ENABLED=false disable Mongo")
	}
	if cfg.MongoEnabled() {
		t.Fatalf("MongoEnabled() = true after MONGO_ENABLED=false")
	}
}

func TestNormalizeMongoEnablesConfiguredEnvironmentURIByDefault(t *testing.T) {
	t.Setenv("MONGO_ENABLED", "")
	t.Setenv("MONGODB_ENABLED", "")
	t.Setenv("MONGODB_URI", "mongodb://127.0.0.1:27017")
	t.Setenv("MONGO_DB", "gateai_aicp")

	cfg := &Config{}
	cfg.NormalizeMongo()

	if !cfg.Mongo.Enabled {
		t.Fatal("NormalizeMongo() should enable Mongo when an environment URI is explicitly configured")
	}
	if !cfg.MongoEnabled() {
		t.Fatal("MongoEnabled() should be true for an environment URI without a separate enable switch")
	}
}
