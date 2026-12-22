package config

import (
	"fmt"
	"strings"
)

// Addresses accepts a single endpoint or comma-separated cluster seeds.
func (c RedisConfig) Addresses() []string {
	var addrs []string
	for _, addr := range strings.Split(c.Addr, ",") {
		if addr = strings.TrimSpace(addr); addr != "" {
			addrs = append(addrs, addr)
		}
	}
	return addrs
}

func (c RedisConfig) Validate() error {
	mode := strings.ToLower(strings.TrimSpace(c.Type))
	if mode != "" && mode != "node" && mode != "cluster" {
		return fmt.Errorf("platform.redis.type must be node or cluster")
	}
	if len(c.Addresses()) == 0 {
		return fmt.Errorf("platform.redis.addr is required")
	}
	if mode != "cluster" && strings.Contains(c.Addr, ",") {
		return fmt.Errorf("platform.redis.addr must be a single address in node mode")
	}
	if c.DB < 0 || (mode == "cluster" && c.DB != 0) {
		return fmt.Errorf("platform.redis.db must be non-negative and must be 0 in cluster mode")
	}
	return nil
}
