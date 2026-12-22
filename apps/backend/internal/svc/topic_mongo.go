package svc

import (
	"context"
	"gateai_aicp/apps/backend/internal/notifications"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/mongox"
	"gateai_aicp/apps/backend/internal/pkg/topichub"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
)

// initTopicMongo 装配协作(Topic)模块的 MongoDB 连接与仓储。
// Mongo 不可用或未启用时静默跳过（所有 Topic 字段保持 nil，handler 据此返回 503）。
func initTopicMongo(svcCtx *ServiceContext, c config.Config) {
	if !c.MongoEnabled() {
		logx.Info("[topic] MongoDB disabled; 协作模块未启用")
		return
	}

	ctx := context.Background()
	client, db, err := mongox.Connect(ctx, c.Mongo)
	if err != nil {
		// 不让 Mongo 故障拖垮整个后端（PG 业务仍要可用）；只记录错误并关闭协作模块。
		logx.Errorf("[topic] mongo connect failed, 协作模块禁用: %v", err)
		return
	}
	if err := notifications.EnsureIndexes(ctx, db); err != nil {
		logx.Errorf("[notifications] indexes: %v", err)
	}
	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		logx.Errorf("[topic] mongo ensure indexes: %v", err)
	}
	if err := review.EnsureIndexes(ctx, db); err != nil {
		logx.Errorf("[requirement-review] mongo ensure indexes: %v", err)
	}
	if err := review.EnsureQualityIndexes(ctx, db); err != nil {
		logx.Errorf("[quality-review] mongo ensure indexes: %v", err)
	}
	if err := review.EnsureCollaborationIndexes(ctx, db); err != nil {
		logx.Errorf("[collaboration-assessment] mongo ensure indexes: %v", err)
	}
	if c.Mongo.ShardingEnabled {
		if err := mongox.EnsureSharding(ctx, db); err != nil {
			logx.Errorf("[mongo] ensure activity collection sharding: %v", err)
		}
	}
	proc.AddShutdownListener(func() {
		_ = client.Disconnect(context.Background())
	})

	svcCtx.MongoClient = client
	svcCtx.MongoDB = db
	svcCtx.TopicHub = topichub.NewHub()
	svcCtx.AgentTopicRepo = repo.NewAgentTopicRepository(db)
	svcCtx.RoomRepo = repo.NewMongoTopicRoomRepository(db)
	svcCtx.ThreadRepo = repo.NewMongoTopicThreadRepository(db)
	svcCtx.TopicMessageRepo = repo.NewMongoTopicMessageRepository(db)
	svcCtx.RoleDefRepo = repo.NewMongoTopicRoleDefRepository(db)
	svcCtx.TopicDocRepo = repo.NewMongoTopicDocumentRepository(db)
	svcCtx.TopicArtifactRepo = repo.NewMongoTopicArtifactRepository(db)
	svcCtx.TopicDevRepo = repo.NewMongoTopicDevSessionRepository(db)
	svcCtx.TopicRoundRepo = repo.NewMongoTopicRoundRepository(db)
	svcCtx.MissionRepo = repo.NewMongoMissionRepository(db)
	svcCtx.MissionEventRepo = repo.NewMongoMissionEventRepository(db)

	// 种子内置角色（替代 Pilot 的 BuiltinRolesService.bootstrap）。
	if n, err := seedBuiltinRoles(ctx, svcCtx.RoleDefRepo); err != nil {
		logx.Errorf("[topic] seed builtin roles: %v", err)
	} else if n > 0 {
		logx.Infof("[topic] builtin roles ensured (%d)", n)
	}

	logx.Infof("[topic] MongoDB enabled db=%q bridgeMode=%q", c.Mongo.Database, c.Topic.BridgeMode)
}
