package versioncheck

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/pkg/version"

	goversion "github.com/hashicorp/go-version"
)

// Checker 定期检查版本状态，并在本地缓存结果
type Checker struct {
	backendClient *client.BackendClient
	checkInterval time.Duration

	mu            sync.RWMutex
	fatalVersion  string
	isTooLow      bool
	updateCommand string
	lastCheckedAt time.Time

	stop chan struct{}
	once sync.Once
}

// NewChecker 创建版本检查器
func NewChecker(backendClient *client.BackendClient, checkInterval time.Duration) *Checker {
	return &Checker{
		backendClient: backendClient,
		checkInterval: checkInterval,
		stop:          make(chan struct{}),
	}
}

// Start 启动定期版本检查（在 goroutine 中运行）
func (c *Checker) Start(ctx context.Context) {
	c.once.Do(func() {
		// 立即检查一次
		c.checkOnce(ctx)

		// 启动后台定期检查
		go c.runPeriodic(ctx)
	})
}

// Stop 停止定期检查
func (c *Checker) Stop() {
	close(c.stop)
}

func (c *Checker) runPeriodic(ctx context.Context) {
	ticker := time.NewTicker(c.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-c.stop:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.checkOnce(ctx)
		}
	}
}

func (c *Checker) checkOnce(ctx context.Context) {
	if c.backendClient == nil {
		return
	}

	info, err := c.backendClient.GetLatestVersion(ctx)
	if err != nil {
		// 获取失败不改变现有状态，只记录日志
		log.Printf("[versioncheck] 获取版本信息失败: %v", err)
		return
	}

	if info == nil {
		return
	}

	// 判断版本是否过低
	localVer := version.LocalVersion()
	localV, localErr := goversion.NewVersion(localVer)
	fatalV, fatalErr := goversion.NewVersion(info.FatalVersion)

	isTooLow := false
	if localErr == nil && fatalErr == nil && !localV.GreaterThan(fatalV) {
		isTooLow = true
		log.Printf("[versioncheck] 版本过低 | local=%s fatal=%s", localVer, info.FatalVersion)
	}

	// 将模版变量替换为实际本地版本号（与 gateway.go replaceVersionPlaceholder 保持一致）
	updateMsg := strings.ReplaceAll(info.FatalMessageZH, "${current_version}", localVer)
	updateMsg = strings.ReplaceAll(updateMsg, "${gateway_version}", localVer)

	// 更新缓存
	c.mu.Lock()
	c.fatalVersion = info.FatalVersion
	c.updateCommand = updateMsg
	c.isTooLow = isTooLow
	c.lastCheckedAt = time.Now()
	c.mu.Unlock()
}

// IsVersionTooLow 返回当前版本是否过低（低于 fatal_version）
func (c *Checker) IsVersionTooLow() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.isTooLow
}

// GetUpdateCommand 返回更新提示命令
func (c *Checker) GetUpdateCommand() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.updateCommand
}

// GetFatalVersion 返回致命版本号
func (c *Checker) GetFatalVersion() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.fatalVersion
}

// LastCheckedAt 返回上次检查时间
func (c *Checker) LastCheckedAt() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastCheckedAt
}
