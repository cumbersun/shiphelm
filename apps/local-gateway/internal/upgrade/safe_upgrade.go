package upgrade

import (
	"context"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"gateai_aicp/apps/local-gateway/pkg/version"
	goversion "github.com/hashicorp/go-version"
)

// SafeUpgradeManager 管理标准化升级流程
type SafeUpgradeManager struct {
	backendClient *client.BackendClient
}

// NewSafeUpgradeManager 创建安全升级管理器
func NewSafeUpgradeManager(backendClient *client.BackendClient) *SafeUpgradeManager {
	return &SafeUpgradeManager{
		backendClient: backendClient,
	}
}

// ShouldAutoUpgrade 检查是否应该自动升级（本地版本 < fatal_version 且 DownloadDir 存在）
func (m *SafeUpgradeManager) ShouldAutoUpgrade(ctx context.Context) (bool, *client.VersionInfo, error) {
	if m.backendClient == nil {
		return false, nil, nil
	}

	info, err := m.backendClient.GetLatestVersion(ctx)
	if err != nil {
		return false, nil, fmt.Errorf("获取版本信息失败: %w", err)
	}
	if info == nil {
		return false, nil, nil
	}

	// DownloadDir 不存在时不走 SafeUpgrade
	if info.DownloadDir == "" {
		return false, info, nil
	}

	localVer := version.LocalVersion()
	localV, localErr := goversion.NewVersion(localVer)
	fatalV, fatalErr := goversion.NewVersion(info.FatalVersion)

	if localErr != nil || fatalErr != nil {
		return false, info, nil
	}

	return !localV.GreaterThan(fatalV), info, nil
}

// Execute shares the same worker as the Web and CLI entry points.
func (m *SafeUpgradeManager) Execute(ctx context.Context, info *client.VersionInfo) error {
	_, err := maintenance.Start(maintenance.Request{Action: "update"})
	return err
}
