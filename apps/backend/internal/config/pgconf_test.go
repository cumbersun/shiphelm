package config

import (
	"encoding/json"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestPGConf_UnmarshalJSON_DurationStrings(t *testing.T) {
	const j = `{
  "Sources": [{"Path": "127.0.0.1", "Port": 5432, "Dbname": "x", "Username": "u", "Password": "p", "Driver": "postgres"}],
  "ConnMaxIdleTime": "5m",
  "ConnMaxLifetime": 1800000000000,
  "MaxOpenConns": 10
}`
	var p PGConf
	if err := json.Unmarshal([]byte(j), &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got := time.Duration(p.ConnMaxIdleTime); got != 5*time.Minute {
		t.Fatalf("ConnMaxIdleTime: got %v want 5m", got)
	}
	if got := time.Duration(p.ConnMaxLifetime); got != 30*time.Minute {
		t.Fatalf("ConnMaxLifetime: got %v want 30m", got)
	}

}

func TestPGConf_UnmarshalJSON_LowercaseSourcesAndDSNKeys(t *testing.T) {
	const j = `{
  "sources": [
    {
      "path": "127.0.0.1",
      "port": 5432,
      "dbname": "mydb",
      "username": "u",
      "password": "p",
      "sslmode": "disable"
    }
  ],
  "ConnMaxIdleTime": "5m"
}`
	var p PGConf
	if err := json.Unmarshal([]byte(j), &p); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(p.Sources) != 1 {
		t.Fatalf("Sources len: got %d want 1", len(p.Sources))
	}
	s := p.Sources[0]
	if s.Path != "127.0.0.1" || s.Dbname != "mydb" || s.Username != "u" {
		t.Fatalf("DSN: %#v", s)
	}
}

func TestPostgresSingleSource(t *testing.T) {
	source := PGSource{Path: "localhost", Dbname: "demo/name", Username: "demo:user", Password: "space ? secret", Port: 5432}
	for _, tt := range []struct {
		name   string
		config PGConf
		valid  bool
	}{
		{"single", PGConf{Sources: []PGSource{source}}, true},
		{"none", PGConf{}, false},
		{"multiple", PGConf{Sources: []PGSource{source, source}}, false},
		{"replica", PGConf{Sources: []PGSource{source}, Replicas: []PGSource{source}}, false},
		{"invalid pool", PGConf{Sources: []PGSource{source}, MaxOpenConns: -1}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.config.Validate(); (err == nil) != tt.valid {
				t.Fatalf("Validate returned %v, want validity %v", err, tt.valid)
			}
		})
	}
}

func TestPostgresYAMLAndEscapedDSN(t *testing.T) {
	const yaml = `
Sources:
  - Path: 127.0.0.1
    Dbname: demo/name
    Username: demo:user
    Password: "space ? secret"
    SslMode: disable
MaxIdleConns: 3
MaxOpenConns: 5
ConnMaxIdleTime: 5m
`
	var config PGConf
	if err := conf.LoadFromYamlBytes([]byte(yaml), &config); err != nil {
		t.Fatal(err)
	}
	if config.ConnMaxIdleTime != 5*time.Minute || config.MaxIdleConns != 3 || config.MaxOpenConns != 5 {
		t.Fatalf("unexpected connection pool settings")
	}
	dsn, err := config.ConnectionString()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "127.0.0.1" || parsed.Port != 5432 || parsed.Database != "demo/name" || parsed.User != "demo:user" || parsed.Password != "space ? secret" {
		t.Fatal("DSN components did not round trip")
	}
}

func TestPostgresSourceValidation(t *testing.T) {
	for _, tt := range []struct {
		name   string
		source PGSource
	}{
		{"empty host", PGSource{Dbname: "demo", Username: "demo"}},
		{"multiple hosts", PGSource{Path: "host1,host2", Dbname: "demo", Username: "demo"}},
		{"invalid port", PGSource{Path: "localhost", Port: 65536, Dbname: "demo", Username: "demo"}},
		{"invalid driver", PGSource{Path: "localhost", Driver: "mysql", Dbname: "demo", Username: "demo"}},
		{"invalid SSL mode", PGSource{Path: "localhost", SslMode: "other", Dbname: "demo", Username: "demo"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := (PGConf{Sources: []PGSource{tt.source}}).Validate(); err == nil {
				t.Fatal("expected invalid PostgreSQL source")
			}
		})
	}
}

func TestPostgresSocketDSN(t *testing.T) {
	socket := "/tmp/shiphelm pg"
	config := PGConf{Sources: []PGSource{{Path: socket, Dbname: "demo", Username: "demo", SslMode: "disable"}}}
	dsn, err := config.ConnectionString()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != socket || parsed.Port != 5432 {
		t.Fatal("socket directory and port did not round trip")
	}
}

func TestPostgresConnect(t *testing.T) {
	target := os.Getenv("SHIPHELM_TEST_POSTGRES_DSN")
	if target == "" {
		t.Skip("set SHIPHELM_TEST_POSTGRES_DSN to use an isolated PostgreSQL test database")
	}
	endpoint, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pgx.ParseConfig(target)
	if err != nil {
		t.Fatal(err)
	}
	config := PGConf{
		Sources:      []PGSource{{Path: parsed.Host, Port: int(parsed.Port), Dbname: parsed.Database, Username: parsed.User, Password: parsed.Password, SslMode: endpoint.Query().Get("sslmode")}},
		MaxIdleConns: 1,
		MaxOpenConns: 3,
	}
	db, err := config.Connect()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if stats := pool.Stats(); stats.MaxOpenConnections != 3 || stats.Idle != 1 {
		t.Fatalf("pool settings not applied: %+v", stats)
	}
	var database string
	if err := db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database != parsed.Database {
		t.Fatalf("database = %q, error = %v", database, err)
	}
}
