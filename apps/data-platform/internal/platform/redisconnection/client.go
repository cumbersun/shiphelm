// Package redisconnection constructs the shared TaskEngine Redis client.
package redisconnection

import (
	"crypto/tls"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"gateai_aicp/apps/data-platform/internal/config"
)

func New(c config.RedisConfig) (redis.UniversalClient, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	var tlsConfig *tls.Config
	if c.TLS {
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	// Select explicitly: a managed cluster can expose only one seed endpoint.
	if strings.EqualFold(strings.TrimSpace(c.Type), "cluster") {
		return redis.NewClusterClient(&redis.ClusterOptions{
			Addrs: c.Addresses(), Username: c.Username, Password: c.Password, TLSConfig: tlsConfig,
			DialTimeout: 3 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second,
			ContextTimeoutEnabled: true, MaxRetries: -1,
		}), nil
	}
	return redis.NewClient(&redis.Options{
		Addr: strings.TrimSpace(c.Addr), Username: c.Username, Password: c.Password, DB: c.DB, TLSConfig: tlsConfig,
		DialTimeout: 3 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second,
		ContextTimeoutEnabled: true, MaxRetries: -1,
	}), nil
}
