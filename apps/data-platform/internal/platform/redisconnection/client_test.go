package redisconnection

import (
	"crypto/tls"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"github.com/redis/go-redis/v9"
)

func TestNewSelectsModeAndPreservesConnectionOptions(t *testing.T) {
	for _, mode := range []string{"", "node", "cluster", " CLUSTER "} {
		for _, secure := range []bool{false, true} {
			t.Run(mode+map[bool]string{false: "/plain", true: "/TLS"}[secure], func(t *testing.T) {
				cfg := config.RedisConfig{Addr: " seed.test:6379 ", Type: mode, TLS: secure, Username: "user", Password: "secret", DB: 0}
				client, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = client.Close() })
				var tlsConfig *tls.Config
				switch c := client.(type) {
				case *redis.Client:
					if mode != "" && mode != "node" {
						t.Fatal("cluster seed produced standalone client")
					}
					o := c.Options()
					if o.Addr != "seed.test:6379" || o.Username != "user" || o.Password != "secret" || o.DB != 0 || o.MaxRetries != 0 || !o.ContextTimeoutEnabled || o.DialTimeout != 3*time.Second || o.ReadTimeout != 3*time.Second || o.WriteTimeout != 3*time.Second {
						t.Fatal("standalone connection options changed")
					}
					tlsConfig = o.TLSConfig
				case *redis.ClusterClient:
					if mode == "" || mode == "node" {
						t.Fatal("standalone config produced cluster client")
					}
					o := c.Options()
					if !reflect.DeepEqual(o.Addrs, []string{"seed.test:6379"}) || o.Username != "user" || o.Password != "secret" || o.MaxRetries != -1 || o.MaxRedirects <= 0 || !o.ContextTimeoutEnabled || o.DialTimeout != 3*time.Second || o.ReadTimeout != 3*time.Second || o.WriteTimeout != 3*time.Second {
						t.Fatal("cluster connection options changed")
					}
					tlsConfig = o.TLSConfig
				default:
					t.Fatalf("unexpected client %T", client)
				}
				if secure && (tlsConfig == nil || tlsConfig.InsecureSkipVerify) {
					t.Fatal("TLS must verify certificates")
				}
				if !secure && tlsConfig != nil {
					t.Fatal("TLS unexpectedly enabled")
				}
			})
		}
	}
}

func TestNewSupportsSeedsAndStandaloneDatabase(t *testing.T) {
	client, err := New(config.RedisConfig{Type: "cluster", Addr: " a:6379, , b:6379, "})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if !reflect.DeepEqual(client.(*redis.ClusterClient).Options().Addrs, []string{"a:6379", "b:6379"}) {
		t.Fatal("seed list not normalized")
	}
	node, err := New(config.RedisConfig{Addr: "a:6379", DB: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	if node.(*redis.Client).Options().DB != 3 {
		t.Fatal("standalone DB lost")
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	for _, cfg := range []config.RedisConfig{
		{Type: "sentinel", Addr: "a:6379"},
		{Type: "cluster", Addr: "a:6379", DB: 1},
		{Type: "cluster", Addr: " , , "},
		{Addr: " "},
		{Addr: "a:6379,b:6379"},
		{Addr: "a:6379", DB: -1},
	} {
		if client, err := New(cfg); err == nil || client != nil {
			t.Fatalf("invalid configuration accepted: %+v", cfg)
		}
	}
}
