package svc

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
)

func initInspectionCredentials(s *ServiceContext) {
	if s.MongoDB == nil || s.Redis == nil {
		return
	}
	repo := inspectionauth.NewMongoRepository(s.MongoDB)
	cache := inspectionauth.NewRedisCache(s.Config.Redis.RedisConf, s.Config.Redis.Key)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := cache.WithLock(ctx, func(ctx context.Context) error {
		if err := cache.Invalidate(ctx); err != nil {
			return err
		}
		if err := repo.EnsureIndexes(ctx); err != nil {
			return err
		}
		rows, err := repo.List(ctx)
		if err != nil {
			return err
		}
		return cache.Write(ctx, rows)
	})
	if err != nil {
		_ = cache.Close()
		logx.Error("[inspection] credential initialization failed; provisioning and authentication disabled")
		return
	}
	proc.AddShutdownListener(func() { _ = cache.Close() })
	s.InspectionCredentials = inspectionauth.NewService(repo, cache)
}
