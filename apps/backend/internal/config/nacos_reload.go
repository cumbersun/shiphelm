package config

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

// ValidateHotReload 热更新前的校验。失败就保留上一份配置，不退出进程。
// 数据库连接、Redis、监听端口不在这里重建，改这几项仍要重启。
func ValidateHotReload(c *Config) error {
	if c == nil {
		return errors.New("nacos hot reload config is nil")
	}
	if err := validateNacosConfig(c); err != nil {
		return err
	}
	if err := c.ValidateAgentMCP(); err != nil {
		return err
	}
	if err := c.ValidateContextSync(); err != nil {
		return err
	}
	if err := c.ValidateTaskProgress(); err != nil {
		return err
	}
	if err := c.ValidateLarkNotify(); err != nil {
		return err
	}
	if err := c.RequirementInteractionPolicy.Validate(); err != nil {
		return err
	}
	if err := c.CompetitorMonitor.Validate(); err != nil {
		return err
	}
	if err := c.ProductAcceptanceReview.Validate(); err != nil {
		return err
	}
	return c.ValidateReleaseDashboard()
}

// StartHotReload applies validated snapshots from the upstream watch.
func (s *NacosSource) StartHotReload(apply func(*Config)) {
	if apply == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		runConfigReload(apply, s.Read, ticker.C, s.done)
	}()
}

// Keep polling/decoding at the dependency boundary so update delivery can be
// verified without an external Nacos server or wall-clock sleeps.
func runNacosHotReload(apply func(*Config), read func() (*Config, error), ticks <-chan time.Time) {
	runConfigReload(apply, read, ticks, nil)
}

func runConfigReload(apply func(*Config), read func() (*Config, error), ticks <-chan time.Time, done <-chan struct{}) {
	fingerprint := ""
	// The service's startup copy may predate this source read. Do not mark
	// any source snapshot as applied until the callback has received it.
	for {
		select {
		case <-done:
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
		}
		next, err := read()
		if err != nil {
			logx.Errorf("nacos hot reload scan: %v", err)
			continue
		}
		raw, err := json.Marshal(next)
		if err != nil {
			logx.Errorf("nacos hot reload encode: %v", err)
			continue
		}
		sum := string(raw)
		if sum == fingerprint {
			continue
		}
		// 与启动时同一套补齐：空字段从环境变量兜底，避免热更新把已补齐的存储/Mongo 配置冲掉。
		next.NormalizeObjectStorage()
		next.NormalizeMongo()
		next.NormalizeImageBed()
		if err := ValidateHotReload(next); err != nil {
			logx.Errorf("nacos hot reload rejected, keep previous config: %v", err)
			continue
		}
		apply(next)
		fingerprint = sum
		logx.Infof("nacos business config reloaded")
	}
}
