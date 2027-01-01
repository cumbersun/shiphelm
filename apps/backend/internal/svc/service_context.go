package svc

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/cache"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentmcpcatalog"
	"gateai_aicp/apps/backend/internal/pkg/auth"
	"gateai_aicp/apps/backend/internal/pkg/contextsync"
	"gateai_aicp/apps/backend/internal/pkg/gitlab"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/pkg/larkavatar"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/pkg/mcptoken"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/pkg/realtimehub"
	"gateai_aicp/apps/backend/internal/pkg/sso"
	"gateai_aicp/apps/backend/internal/pkg/topichub"
	webhookpkg "gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/platformws"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/transflow"
	"gateai_aicp/packages/local-conversation-contract/protocol"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"go.mongodb.org/mongo-driver/mongo"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"sync/atomic"
)

// LarkDocEditQueue 已订阅文档的编辑入队，供 /lark/events 与改写 worker 对接。
type LarkDocEditQueue interface {
	Enqueue(fileToken, fileType, eventID string)
}

// LarkDocEventInbox 云文档编辑事件落库。只给 /lark/events 用，不影响聊天预览回调。
type LarkDocEventInbox interface {
	Accept(fileToken, fileType, eventID string) error
}

// ResourcePoolSyncService is implemented by the snapshot synchronizer. Keeping
// this narrow lets HTTP handlers and the scheduled worker share one path.
type ResourcePoolSyncService interface {
	Trigger(ctx context.Context, trigger repo.ResourcePoolSyncTrigger) (uuid.UUID, error)
	GetRun(ctx context.Context, id uuid.UUID) (repo.ResourcePoolSyncRun, error)
}

type ServiceContext struct {
	// Config 只是启动时的快照，Nacos 热更新不会改它。
	// 禁止使用 .Config 读取配置。必须使用 Conf()，否则改了 Nacos 也不生效，必须重启。
	Config        config.Config
	liveConfig    atomic.Pointer[config.Config]
	liveConfigRef *atomic.Pointer[config.Config]
	// DefaultDB GORM；与 ModelStores 共用底层 *sql.DB 连接池。
	DefaultDB  *gorm.DB
	McpStatsDB *gorm.DB
	ModelStores
	SpaceRepo                     repo.SpaceRepository
	BusinessRepo                  repo.BusinessRepository
	BusinessRepositoryBindingRepo repo.BusinessRepositoryBindingRepository
	BusinessModuleRepo            repo.BusinessModuleRepository
	ProjectRepo                   repo.ProjectRepository
	ProjectRiskRepo               repo.ProjectRiskRepository
	BusinessLinkRepo              repo.BusinessLinkRepository
	// 用例管理平台（§5/§7）：模块树、集合、用例仓储。提交/发布引擎在 logic 层按需构造。
	CaseModuleRepo repo.CaseModuleRepository
	CaseSetRepo    repo.CaseSetRepository
	CaseRepo       repo.CaseRepository
	// AgentMCPCatalog 只读工具目录客户端；未配置 AgentMCP 地址时为 nil，
	// 对应接口据此返回稳定错误码而不是拼一份错目录。
	AgentMCPCatalog *agentmcpcatalog.Client
	// AuthCenter / SSOVerifier / GitHub OAuth / Local Auth：仅当配置启用 Redis 且已初始化默认库时按需装配。
	AuthCenter              auth.Center
	SSOVerifier             *sso.Verifier
	AuthWhitelist           *auth.WhiteList
	OAuthStateStore         auth.OAuthStateStore
	GitHubOAuthClient       auth.GitHubOAuthClient
	LocalLoginRateLimiter   auth.LoginRateLimiter
	UserIdentityRepo        repo.UserIdentityRepository
	UserLocalCredentialRepo repo.UserLocalCredentialRepository
	MCPPersonalTokenRepo    mcptoken.MCPPersonalTokenRepository
	SystemAdminBootstrapper repo.SystemAdminBootstrapper
	// Redis 客户端
	Redis                 *redis.Redis
	InspectionCredentials *inspectionauth.Service
	// RealtimeHub 把"某对象变了"的信号扇给正在看页面的浏览器（REQ-3774 C-3）。
	// 恒非 nil：Redis 不可用时它退化成"只在本副本内扇出"，功能不塌，
	// 跨副本的实时性由前端 30 秒探针兜底。
	RealtimeHub *realtimehub.Hub
	// 空间 ID 查询 Repo
	SpaceIDQueryRepo repo.SpaceIDQueryRepo
	// 角色授权 Model
	RoleAssignmentsModel model.RoleAssignmentsModel
	// 项目关联 Model
	ProjectRelationsModel model.ProjectRelationsModel
	// 用户组 Repo
	UserGroupRepo repo.UserGroupRepository
	// 业务线 × 用户组 × 权限组（business_user_group_permissions）
	BusinessUserGroupPermissionRepo repo.BusinessUserGroupPermissionRepository
	// 权限 Repo
	PermissionRepo repo.PermissionRepository
	// 角色授权 Repo
	RoleAssignmentRepo repo.RoleAssignmentRepository
	// 业务线范围 Repo
	BusinessScopeRepo repo.BusinessScopeRepo
	// 知识库相关 Repo
	KnowledgeSourceRepo         repo.KnowledgeSourceRepository
	KnowledgeDocRepo            repo.KnowledgeDocumentRepository
	KnowledgeTraceRepo          repo.KnowledgeTraceRepository
	KnowledgeBaseRepo           repo.KnowledgeBaseRepository
	KnowledgeBasePermissionRepo repo.KnowledgeBasePermissionRepository
	KnowledgeBaseIdentityRepo   repo.KnowledgeBasePermissionIdentityRepository
	KnowledgeMappingRepo        repo.KnowledgeMappingRepository
	TagRepo                     repo.TagRepository
	RequirementTagRepo          repo.RequirementTagRepository
	BugTagRepo                  repo.BugTagRepository
	ProjectTagRepo              repo.ProjectTagRepository
	// 标签-业务线映射 Model
	TagBusinessMappingModel model.TagBusinessMappingModel
	// 跨空间权限缓存
	CrossSpaceCache *cache.CrossSpaceCache
	// LarkOpenAPIClient nil 表示未配置 Lark Open API
	LarkOpenAPIClient *larkopenapi.Client
	// LarkDocumentOpenAPIClient 负责飞书文档标题识别和项目相关方分析的正文读取。
	LarkDocumentOpenAPIClient *larkopenapi.Client
	// LarkDocEditQueue 云文档改写入队；Enabled 时由 StartLarkDocUnfurlWorker 注入。
	LarkDocEditQueue LarkDocEditQueue
	// LarkDocEventInbox 云文档编辑事件 Inbox；无 DefaultDB 时为 nil，事件仍只走内存队列。
	LarkDocEventInbox LarkDocEventInbox
	// LarkAbeeOpenAPIClient 使用当前环境 Abee 身份读取群历史和授权资料。
	LarkAbeeOpenAPIClient *larkopenapi.Client
	// MCP 资料读取复用 LarkAbee；应用身份与凭据只在 LarkAbee 配置。
	LarkMcpOpenAPIClient *larkopenapi.Client
	// 资源池同步/人员读写依赖（REQ-5211）
	ResourcePoolSyncService      ResourcePoolSyncService
	ResourcePoolPeopleRepo       repo.ResourcePoolPeopleRepository
	ResourcePoolPeopleEditorRepo repo.ResourcePoolPeopleEditorRepository
	// LarkAvatarClient nil 表示未配置 Lark 插件头像查询 API
	LarkAvatarClient *larkavatar.Client
	// GitLabClient nil 表示未配置 GitLab
	GitLabClient *gitlab.Client
	// NexusClient nil 表示未配置 Nexus
	NexusClient *nexus.Client
	// StorageClient nil 表示对象存储未启用
	StorageClient storage.Client
	// ImageBed is an **independent** S3 pipeline dedicated to the
	// "image bed" feature (local file refs in task artifacts). It has
	// its own bucket, region, and credentials so it can be hosted on
	// a separate, internally-accessible S3 account. nil means the
	// feature is disabled; the ref-replace pipeline falls back to a
	// no-op (every ref is recorded as Skipped) in that case.
	ImageBed         *storage.ImageBedClient
	TaskArtifactRepo repo.TaskArtifactRepository
	WebhookRepo      repo.WebhookRepository
	// ContextSyncDispatcher enqueues committed business changes for asynchronous
	// Kafka delivery. The repository is touched only on delivery fallback/failure
	// and by the retry worker.
	ContextSyncPublisher      contextsync.Publisher
	ContextSyncPublishRepo    repo.ContextSyncPublishRepository
	ContextSyncDispatcher     contextsync.FileChangeDispatcher
	ActivityOutboxRepo        repo.ActivityOutboxRepository
	LocalConversationRepo     localconversation.Repository
	LocalConversationEvents   localconversation.EventStore
	GatewayDeviceRepo         *gatewaydevice.SQLRepository
	GatewayDevices            *gatewaydevice.Service
	GatewaySetupTickets       *gatewaydevice.SetupTicketService
	PlatformGatewayHub        *platformws.Hub
	FeedbackRepo              repo.FeedbackRepository
	TaskProgress              *taskprogress.Service
	TaskProgressAbeeWorker    *taskprogress.AbeeWorker
	TaskProgressTriggerWorker *taskprogress.TriggerWorker
	BugProgressTriggerWorker  *taskprogress.BugTriggerWorker
	BugProgressAbeeWorker     *taskprogress.BugAbeeWorker

	// ───── MongoDB 模块（Topic + 工作台分类），仅当 c.MongoEnabled() 时非 nil ─────
	MongoClient       *mongo.Client
	MongoDB           *mongo.Database
	TopicHub          *topichub.Hub
	AgentTopicRepo    repo.AgentTopicRepository
	RoomRepo          repo.TopicRoomRepository
	ThreadRepo        repo.TopicThreadRepository
	TopicMessageRepo  repo.TopicMessageRepository
	RoleDefRepo       repo.TopicRoleDefRepository
	TopicDocRepo      repo.TopicDocumentRepository
	TopicArtifactRepo repo.TopicArtifactRepository
	TopicDevRepo      repo.TopicDevSessionRepository
	TopicRoundRepo    repo.TopicRoundRepository
	// Autopilot 自治任务（Auto Mission）
	MissionRepo      repo.MissionRepository
	MissionEventRepo repo.MissionEventRepository
	// 评论 Repo
	CommentRepo repo.CommentRepository
	// Transflow client/store are nil when the integration or database is unavailable.
	TransflowClient  *transflow.Client
	TranslationStore *transflow.Store
}

func (s *ServiceContext) liveConfigSlot() *atomic.Pointer[config.Config] {
	if s.liveConfigRef != nil {
		return s.liveConfigRef
	}
	return &s.liveConfig
}

// Clone 派生一份可安全替换事务局部仓储/连接的 ServiceContext 副本。
// 不按值复制 liveConfig（atomic.Pointer 含 noCopy），而是通过 liveConfigRef 共享根实例的热配置槽位，
// 既消除并发数据竞争与 go vet -copylocks 告警，又保证派生实例持续感知配置热更新。
func (s *ServiceContext) Clone() *ServiceContext {
	if s == nil {
		return nil
	}
	return &ServiceContext{
		Config:                          s.Config,
		liveConfigRef:                   s.liveConfigSlot(),
		DefaultDB:                       s.DefaultDB,
		McpStatsDB:                      s.McpStatsDB,
		ModelStores:                     s.ModelStores,
		SpaceRepo:                       s.SpaceRepo,
		BusinessRepo:                    s.BusinessRepo,
		BusinessRepositoryBindingRepo:   s.BusinessRepositoryBindingRepo,
		BusinessModuleRepo:              s.BusinessModuleRepo,
		ProjectRepo:                     s.ProjectRepo,
		ProjectRiskRepo:                 s.ProjectRiskRepo,
		BusinessLinkRepo:                s.BusinessLinkRepo,
		CaseModuleRepo:                  s.CaseModuleRepo,
		CaseSetRepo:                     s.CaseSetRepo,
		CaseRepo:                        s.CaseRepo,
		AgentMCPCatalog:                 s.AgentMCPCatalog,
		AuthCenter:                      s.AuthCenter,
		SSOVerifier:                     s.SSOVerifier,
		AuthWhitelist:                   s.AuthWhitelist,
		OAuthStateStore:                 s.OAuthStateStore,
		GitHubOAuthClient:               s.GitHubOAuthClient,
		LocalLoginRateLimiter:           s.LocalLoginRateLimiter,
		UserIdentityRepo:                s.UserIdentityRepo,
		UserLocalCredentialRepo:         s.UserLocalCredentialRepo,
		MCPPersonalTokenRepo:            s.MCPPersonalTokenRepo,
		SystemAdminBootstrapper:         s.SystemAdminBootstrapper,
		Redis:                           s.Redis,
		InspectionCredentials:           s.InspectionCredentials,
		RealtimeHub:                     s.RealtimeHub,
		SpaceIDQueryRepo:                s.SpaceIDQueryRepo,
		RoleAssignmentsModel:            s.RoleAssignmentsModel,
		ProjectRelationsModel:           s.ProjectRelationsModel,
		UserGroupRepo:                   s.UserGroupRepo,
		BusinessUserGroupPermissionRepo: s.BusinessUserGroupPermissionRepo,
		PermissionRepo:                  s.PermissionRepo,
		RoleAssignmentRepo:              s.RoleAssignmentRepo,
		BusinessScopeRepo:               s.BusinessScopeRepo,
		KnowledgeSourceRepo:             s.KnowledgeSourceRepo,
		KnowledgeDocRepo:                s.KnowledgeDocRepo,
		KnowledgeTraceRepo:              s.KnowledgeTraceRepo,
		KnowledgeBaseRepo:               s.KnowledgeBaseRepo,
		KnowledgeBasePermissionRepo:     s.KnowledgeBasePermissionRepo,
		KnowledgeBaseIdentityRepo:       s.KnowledgeBaseIdentityRepo,
		KnowledgeMappingRepo:            s.KnowledgeMappingRepo,
		TagRepo:                         s.TagRepo,
		RequirementTagRepo:              s.RequirementTagRepo,
		BugTagRepo:                      s.BugTagRepo,
		ProjectTagRepo:                  s.ProjectTagRepo,
		TagBusinessMappingModel:         s.TagBusinessMappingModel,
		CrossSpaceCache:                 s.CrossSpaceCache,
		LarkOpenAPIClient:               s.LarkOpenAPIClient,
		LarkDocumentOpenAPIClient:       s.LarkDocumentOpenAPIClient,
		LarkDocEditQueue:                s.LarkDocEditQueue,
		LarkDocEventInbox:               s.LarkDocEventInbox,
		LarkAbeeOpenAPIClient:           s.LarkAbeeOpenAPIClient,
		LarkMcpOpenAPIClient:            s.LarkMcpOpenAPIClient,
		ResourcePoolSyncService:         s.ResourcePoolSyncService,
		ResourcePoolPeopleRepo:          s.ResourcePoolPeopleRepo,
		ResourcePoolPeopleEditorRepo:    s.ResourcePoolPeopleEditorRepo,
		LarkAvatarClient:                s.LarkAvatarClient,
		GitLabClient:                    s.GitLabClient,
		NexusClient:                     s.NexusClient,
		StorageClient:                   s.StorageClient,
		ImageBed:                        s.ImageBed,
		TaskArtifactRepo:                s.TaskArtifactRepo,
		WebhookRepo:                     s.WebhookRepo,
		ContextSyncPublisher:            s.ContextSyncPublisher,
		ContextSyncPublishRepo:          s.ContextSyncPublishRepo,
		ContextSyncDispatcher:           s.ContextSyncDispatcher,
		ActivityOutboxRepo:              s.ActivityOutboxRepo,
		LocalConversationRepo:           s.LocalConversationRepo,
		LocalConversationEvents:         s.LocalConversationEvents,
		GatewayDeviceRepo:               s.GatewayDeviceRepo,
		GatewayDevices:                  s.GatewayDevices,
		GatewaySetupTickets:             s.GatewaySetupTickets,
		PlatformGatewayHub:              s.PlatformGatewayHub,
		FeedbackRepo:                    s.FeedbackRepo,
		TaskProgress:                    s.TaskProgress,
		TaskProgressAbeeWorker:          s.TaskProgressAbeeWorker,
		TaskProgressTriggerWorker:       s.TaskProgressTriggerWorker,
		BugProgressTriggerWorker:        s.BugProgressTriggerWorker,
		BugProgressAbeeWorker:           s.BugProgressAbeeWorker,
		MongoClient:                     s.MongoClient,
		MongoDB:                         s.MongoDB,
		TopicHub:                        s.TopicHub,
		AgentTopicRepo:                  s.AgentTopicRepo,
		RoomRepo:                        s.RoomRepo,
		ThreadRepo:                      s.ThreadRepo,
		TopicMessageRepo:                s.TopicMessageRepo,
		RoleDefRepo:                     s.RoleDefRepo,
		TopicDocRepo:                    s.TopicDocRepo,
		TopicArtifactRepo:               s.TopicArtifactRepo,
		TopicDevRepo:                    s.TopicDevRepo,
		TopicRoundRepo:                  s.TopicRoundRepo,
		MissionRepo:                     s.MissionRepo,
		MissionEventRepo:                s.MissionEventRepo,
		CommentRepo:                     s.CommentRepo,
		TransflowClient:                 s.TransflowClient,
		TranslationStore:                s.TranslationStore,
	}
}

// SetLiveConfig 换成一份新的配置对象。正在处理的请求仍拿着旧指针，不会读到写了一半的结构体。
func (s *ServiceContext) SetLiveConfig(c *config.Config) {
	if s == nil || c == nil {
		return
	}
	copied := *c
	s.liveConfigSlot().Store(&copied)
}

// Conf 返回当前生效配置的指针。热更新会换成新对象，调用方只读，不要改里面的字段。
func (s *ServiceContext) Conf() *config.Config {
	return s.ConfPtr()
}

// ConfPtr 返回当前生效配置的指针，给通知这类需要 *config.Config 的调用。
func (s *ServiceContext) ConfPtr() *config.Config {
	if s == nil {
		return &config.Config{}
	}
	if current := s.liveConfigSlot().Load(); current != nil {
		return current
	}
	return &s.Config
}

func NewServiceContext(c config.Config) *ServiceContext {
	c.NormalizeObjectStorage()
	c.NormalizeMongo()
	svcCtx := &ServiceContext{
		Config:          c,
		AgentMCPCatalog: newAgentMCPCatalogClient(c),
	}
	if c.TransflowIntegration.Enabled {
		if err := transflow.ValidateInboundTokens(c.TransflowIntegration.Inbound.Tokens); err != nil {
			log.Fatalf("transflow callback auth config: %v", err)
		}
	}
	if c.NimbusIntegration.Enabled && strings.TrimSpace(c.NimbusIntegration.Inbound.Token) == "" {
		log.Fatal("nimbus inbound token is required when NimbusIntegration.Enabled")
	}

	// MongoDB 存储与 PostgreSQL 解耦，故在 PG 初始化前装配；即便未配置 PG 也能启用 Mongo-backed 模块。
	initTopicMongo(svcCtx, c)

	if !c.HasDefaultDatabase() {
		return svcCtx
	}

	pgConf := c.Databases[config.DefaultDBKey]
	db, err := pgConf.Connect()
	if err != nil {
		log.Fatalf("database connect: %v", err)
	}
	svcCtx.DefaultDB = db
	// Statistics has a small independent pool. Opening it is lazy so analytics cannot block startup.
	if dsn, err := pgConf.ConnectionString(); err == nil {
		stats, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableAutomaticPing: true})
		if err == nil {
			if pool, e := stats.DB(); e == nil {
				pool.SetMaxOpenConns(4)
				pool.SetMaxIdleConns(1)
				pool.SetConnMaxIdleTime(time.Minute)
				svcCtx.McpStatsDB = stats
				proc.AddShutdownListener(func() { _ = pool.Close() })
			}
		}
	}
	svcCtx.ContextSyncPublishRepo = repo.NewContextSyncPublishRepository(db)
	svcCtx.ResourcePoolPeopleRepo = repo.NewResourcePoolPeopleRepository(db)
	svcCtx.ResourcePoolPeopleEditorRepo = repo.NewResourcePoolPeopleEditorRepository(db)
	if c.TransflowIntegration.Enabled {
		baseURL, parseErr := url.Parse(strings.TrimSpace(c.TransflowIntegration.APIBaseURL))
		if parseErr != nil || baseURL.Hostname() == "" {
			log.Fatalf("transflow APIBaseURL invalid: %v", parseErr)
		}
		client, clientErr := transflow.NewClient(transflow.ClientConfig{
			BaseURL:     c.TransflowIntegration.APIBaseURL,
			AccessToken: c.TransflowIntegration.Outbound.AccessToken,
		})
		if clientErr != nil {
			log.Fatalf("transflow client init: %v", clientErr)
		}
		svcCtx.TransflowClient = client
		svcCtx.TranslationStore = transflow.NewStore(db, baseURL.Hostname())
	}

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("database sql.DB: %v", err)
	}
	proc.AddShutdownListener(func() { _ = sqlDB.Close() })
	conn := sqladapter.ModelConnFromDB(sqlDB)

	if c.ContextSync.Enabled {
		preflightCtx, cancelPreflight := context.WithTimeout(context.Background(), 5*time.Second)
		preflightErr := svcCtx.ContextSyncPublishRepo.CheckReady(preflightCtx)
		cancelPreflight()
		if preflightErr != nil {
			log.Fatalf("Context sync database preflight failed: %v", preflightErr)
		}
		publisher, publisherErr := contextsync.NewKafkaPublisher(c.ContextSync.Brokers, c.ContextSync.FileTopic)
		if publisherErr != nil {
			log.Fatalf("Context sync Kafka publisher init failed: %v", publisherErr)
		}
		dispatcher, dispatcherErr := contextsync.NewAsyncDispatcher(
			c.ContextSyncNamespaceID(),
			publisher,
			svcCtx.ContextSyncPublishRepo,
			time.Duration(c.ContextSyncPublishTimeoutSeconds())*time.Second,
			time.Duration(c.ContextSyncRetryBaseSeconds())*time.Second,
			c.ContextSyncQueueSize(),
		)
		if dispatcherErr != nil {
			log.Fatalf("Context sync async dispatcher init failed: %v", dispatcherErr)
		}
		svcCtx.ContextSyncPublisher = publisher
		svcCtx.ContextSyncDispatcher = dispatcher
	}

	// Keep Context sync shutdown ordered. go-zero invokes separate shutdown
	// listeners concurrently, so the dispatcher, Kafka writer, and SQL pool must
	// be closed by one listener to prevent queued failures from racing DB close.
	proc.AddShutdownListener(func() {
		if svcCtx.BugProgressAbeeWorker != nil {
			if err := svcCtx.BugProgressAbeeWorker.Stop(context.Background()); err != nil {
				log.Printf("BugProgress Abee shutdown: %v", err)
			}
		}
		if svcCtx.BugProgressTriggerWorker != nil {
			if err := svcCtx.BugProgressTriggerWorker.Stop(context.Background()); err != nil {
				log.Printf("BugProgress trigger shutdown: %v", err)
			}
		}
		// Persist in-memory Task Progress work before closing the shared SQL pool.
		if svcCtx.TaskProgressTriggerWorker != nil {
			if err := svcCtx.TaskProgressTriggerWorker.Stop(context.Background()); err != nil {
				log.Printf("TaskProgress trigger shutdown: %v", err)
			}
		}
		if svcCtx.TaskProgressAbeeWorker != nil {
			if err := svcCtx.TaskProgressAbeeWorker.Stop(context.Background()); err != nil {
				log.Printf("TaskProgress Abee shutdown: %v", err)
			}
		}
		if runner, ok := svcCtx.ContextSyncDispatcher.(contextsync.DispatcherRunner); ok {
			// Keep the resources open until the queue is drained. The process-level
			// graceful-stop deadline remains the final bound if a dependency hangs.
			if err := runner.Shutdown(context.Background()); err != nil {
				log.Printf("Context sync async dispatcher shutdown: %v", err)
			}
		}
		if svcCtx.ContextSyncPublisher != nil {
			if err := svcCtx.ContextSyncPublisher.Close(); err != nil {
				log.Printf("Context sync Kafka publisher close: %v", err)
			}
		}
		if err := sqlDB.Close(); err != nil {
			log.Printf("database close: %v", err)
		}
	})

	svcCtx.ModelStores = NewModelStores(conn, db, c.WorkbenchExcludedSpaceIDs()...)
	svcCtx.TaskRepo = repo.WithTaskContextSyncDispatcher(svcCtx.TaskRepo, svcCtx.ContextSyncDispatcher)
	svcCtx.TaskArtifactRepo = repo.WithTaskArtifactContextSyncDispatcher(
		repo.NewModelTaskArtifactRepository(conn, svcCtx.StorageObjectsModel, svcCtx.TaskArtifactsModel),
		svcCtx.ContextSyncDispatcher,
	)
	// webhook schema 不再在启动时自动迁移：DDL 由 db/webhook_outbox_and_governance.sql
	// 交 DBA/迁移流水线执行（运行账号通常无 owner 权限，启动期跑 ALTER 会 42501）。
	// 无匹配事件的回收上限来自 Nacos（Webhook.UserSubscriptions.StaleEventAfterHours），
	// 缺省 24 小时；不配也有安全默认值，不会退回"永不放弃"。
	svcCtx.WebhookRepo = repo.NewWebhookRepositoryWithStaleAfter(db,
		time.Duration(c.Webhook.UserSubscriptions.ResolvedStaleEventAfterHours())*time.Hour)
	svcCtx.ActivityOutboxRepo = repo.NewActivityOutboxRepository(db)
	eventCtx, eventCancel := context.WithTimeout(context.Background(), 10*time.Second)
	eventStore, eventErr := localconversation.NewMongoEventStore(eventCtx, svcCtx.MongoDB)
	eventCancel()
	if eventErr != nil {
		log.Printf("[execution] Mongo event store unavailable: %v", eventErr)
	}
	svcCtx.LocalConversationEvents = eventStore
	svcCtx.LocalConversationRepo = localconversation.NewRepository(db, eventStore)
	svcCtx.GatewayDeviceRepo = gatewaydevice.NewRepository(db)
	svcCtx.FeedbackRepo = repo.NewFeedbackRepository(db)
	svcCtx.TaskProgress = taskprogress.NewService(db, svcCtx.MongoDB)
	if c.TaskProgress.BugEnabled {
		publisher, err := taskprogress.NewKafkaTriggerPublisher(c.TaskProgress.Brokers, c.TaskProgress.BugTopic)
		if err != nil {
			log.Fatalf("BugProgress Kafka publisher init failed: %v", err)
		}
		svcCtx.BugProgressTriggerWorker = taskprogress.NewBugTriggerWorker(db, publisher, c.TaskProgressPublishTimeout())
		svcCtx.BugProgressTriggerWorker.Start()
		if c.TaskProgress.BugAbeeEnabled {
			svcCtx.TaskProgress.EnableBugAbee()
			svcCtx.BugProgressAbeeWorker = taskprogress.NewBugAbeeWorker(db, svcCtx.MongoDB)
			svcCtx.BugProgressAbeeWorker.Start()
		}
	}
	deliveryOptions := taskprogress.DeliveryOptions{QueueSize: c.TaskProgress.QueueSize,
		RetryInterval: time.Duration(c.TaskProgress.RetryIntervalSeconds) * time.Second}
	if c.TaskProgress.Enabled {
		publisher, err := taskprogress.NewKafkaTriggerPublisher(c.TaskProgress.Brokers, c.TaskProgress.Topic)
		if err != nil {
			log.Fatalf("TaskProgress Kafka publisher init failed: %v", err)
		}
		svcCtx.TaskProgress.EnableTriggers()
		svcCtx.TaskProgressTriggerWorker = taskprogress.NewTriggerWorker(db, publisher, c.TaskProgressPublishTimeout(), deliveryOptions)
		svcCtx.TaskProgressTriggerWorker.Start()
	}
	if c.TaskProgress.Enabled {
		svcCtx.TaskProgressAbeeWorker = taskprogress.NewAbeeWorker(db, svcCtx.MongoDB, deliveryOptions)
		svcCtx.TaskProgressAbeeWorker.Start()
	}
	svcCtx.TaskProgress.SetWorkers(svcCtx.TaskProgressTriggerWorker, svcCtx.TaskProgressAbeeWorker)
	// webhook 总开关：关闭时所有 outbox 写入直接 no-op（业务变更不再写 webhook_events）。
	repo.SetWebhookPublishEnabled(c.WebhookPublishEnabled())
	if c.ObjectStorageEnabled() {
		var storageClient storage.Client
		if strings.EqualFold(strings.TrimSpace(c.ObjectStorage.Provider), "local") {
			storageClient = storage.NewLocalClient(c.ObjectStorage.LocalRoot, c.ObjectStorage.Bucket)
		} else {
			client, err := storage.NewS3Client(storage.S3Config{
				Provider:  c.ObjectStorage.Provider,
				Bucket:    c.ObjectStorage.Bucket,
				Region:    c.ObjectStorage.Region,
				Endpoint:  c.ObjectStorage.Endpoint,
				BaseURL:   c.ObjectStorage.BaseURL,
				AccessKey: c.ObjectStorage.AccessKey,
				SecretKey: c.ObjectStorage.SecretKey,
				BasePath:  c.ObjectStorage.BasePath,
			})
			if err != nil {
				log.Printf("object storage init failed, continue without object storage: %v", err)
			} else {
				storageClient = client
			}
		}
		if storageClient != nil {
			svcCtx.StorageClient = storageClient
			svcCtx.TaskRepo = repo.WithTaskContextSyncDispatcher(repo.NewModelTaskRepositoryWithStorage(
				conn,
				svcCtx.RequirementTasksModel,
				svcCtx.RequirementsModel,
				svcCtx.RequirementPhasesModel,
				svcCtx.RequirementNodesModel,
				svcCtx.SkillsModel,
				svcCtx.DocumentsModel,
				svcCtx.DocumentHistoriesModel,
				svcCtx.RequirementAssetsModel,
				svcCtx.StorageObjectsModel,
				storageClient,
				c.StorageMigration.DocumentWriteObjectEnabled,
				c.ObjectStorage.Bucket,
			), svcCtx.ContextSyncDispatcher)
		}
	}
	// Build the image-bed client using the AWS SDK default credential chain
	// for S3. Bucket and key-prefix isolation are configured through ImageBed
	// or IMAGE_BED_* env vars. Failure to init is logged but non-fatal:
	// the ref-replace pipeline returns a no-op result.
	if c.ImageBedEnabled() {
		c.NormalizeImageBed()
		imageBed, err := storage.NewImageBedClient(
			c.ImageBed,
			c.ImageBedBucket(),
			c.ImageBedRegion(),
			c.ImageBedAccessKey(),
			c.ImageBedSecretKey(),
			c.ImageBedPublicURLTemplate(),
		)
		if err != nil {
			log.Printf("image bed init failed, continue without ref-replace: %v", err)
		} else {
			svcCtx.ImageBed = imageBed
		}
	}
	svcCtx.SpaceRepo = repo.NewSpaceRepository(db)
	svcCtx.BusinessRepo = repo.NewBusinessRepository(db)
	svcCtx.BusinessRepositoryBindingRepo = repo.NewBusinessRepositoryBindingRepository(db)
	svcCtx.BusinessModuleRepo = repo.NewBusinessModuleRepository(db)
	svcCtx.ProjectRepo = repo.NewProjectRepository(db)
	svcCtx.ProjectRiskRepo = repo.NewProjectRiskRepository(db)
	svcCtx.CaseModuleRepo = repo.NewCaseModuleRepository(db)
	svcCtx.CaseSetRepo = repo.NewCaseSetRepository(db)
	svcCtx.CaseRepo = repo.NewCaseRepository(db)
	// Nexus provider webhook subscriptions are scoped by Codrive space, so they
	// must be synced after SpaceRepo is ready. 总开关关闭时跳过，连订阅都不碰。
	if c.WebhookPublishEnabled() {
		if err := syncConfiguredWebhookSubscriptions(context.Background(), svcCtx); err != nil {
			log.Printf("webhook config sync failed, continue without configured nexus webhook: %v", err)
		}
	}
	svcCtx.BusinessLinkRepo = repo.NewBusinessLinkRepository(db)
	svcCtx.CommentRepo = repo.NewCommentRepository(db)
	svcCtx.UserIdentityRepo = repo.NewUserIdentityRepository(db)
	svcCtx.UserLocalCredentialRepo = repo.NewUserLocalCredentialRepository(db)
	svcCtx.MCPPersonalTokenRepo = mcptoken.NewMCPPersonalTokenRepository(db)
	svcCtx.SystemAdminBootstrapper = repo.NewSystemAdminBootstrapper(db)

	if c.RedisEnabled() {
		rds := redis.MustNewRedis(c.Redis.RedisConf)
		svcCtx.Redis = rds
		core := c.Auth.AuthCore()
		svcCtx.AuthWhitelist = auth.NewWhiteList(core.APIWhiteList)
		store := repo.NewAuthUserStore(svcCtx.UsersModel)
		svcCtx.AuthCenter = auth.NewAuthCenter(rds, c.Redis.Key, core, store)
		svcCtx.OAuthStateStore = auth.NewRedisOAuthStateStore(rds, c.Redis.Key)
		svcCtx.LocalLoginRateLimiter = auth.NewRedisLoginRateLimiter(rds, c.Redis.Key)
		if c.LocalAuthEnabled() && c.Auth.Local.HasBootstrapAdmin() {
			adminUser := c.Auth.Local.ResolvedBootstrapAdminUsername()
			adminPass := c.Auth.Local.ResolvedBootstrapAdminPassword()
			bound, granted, bootErr := repo.BootstrapLocalAdmin(
				context.Background(),
				svcCtx.UserLocalCredentialRepo,
				svcCtx.SystemAdminBootstrapper,
				adminUser,
				adminPass,
			)
			if bootErr != nil {
				log.Printf("[auth/local] bootstrap local admin failed: %v", auth.SanitizeError(bootErr, adminPass))
			} else {
				log.Printf("[auth/local] bootstrap local admin ready: user_id=%s created=%t system_admin_granted=%t", bound.UserID, bound.Created, granted)
			}
		}
		if c.SSOEnabled() {
			svcCtx.SSOVerifier = sso.NewVerifier(c.Auth.SSO)
		}
		if c.GitHubOAuthEnabled() {
			ghClient, ghErr := auth.NewGitHubOAuthClient(auth.GitHubOAuthConfig{
				ClientID:         c.Auth.GitHub.ResolvedClientID(),
				ClientSecret:     c.Auth.GitHub.ResolvedClientSecret(),
				RedirectURL:      c.Auth.GitHub.ResolvedRedirectURL(),
				Scopes:           c.Auth.GitHub.ResolvedScopes(),
				AuthorizeBaseURL: c.Auth.GitHub.ResolvedAuthorizeBaseURL(),
				TokenBaseURL:     c.Auth.GitHub.ResolvedTokenBaseURL(),
				APIBaseURL:       c.Auth.GitHub.ResolvedAPIBaseURL(),
				Timeout:          c.Auth.GitHub.EffectiveTimeout(),
			})
			if ghErr != nil {
				log.Printf("github oauth client disabled: %v", ghErr)
			} else {
				svcCtx.GitHubOAuthClient = ghClient
			}
		}
		tokenStore := gatewaydevice.NewRedisTokenStore(rds, c.Redis.Key)
		gatewayDevices, gatewayErr := gatewaydevice.NewService(c.Auth.JWT.HmacSecret, tokenStore, svcCtx.GatewayDeviceRepo)
		if gatewayErr != nil {
			log.Printf("local gateway device service disabled: %v", gatewayErr)
		} else {
			svcCtx.GatewayDevices = gatewayDevices
			svcCtx.GatewaySetupTickets = gatewaydevice.NewSetupTicketService(gatewaydevice.NewRedisSetupTicketStore(rds, c.Redis.Key), svcCtx.GatewayDeviceRepo)
			platformBackend := platformws.NewSQLBackend(db, gatewayDevices, svcCtx.LocalConversationRepo)
			platformBackend.SetSkillPackageResolver(svcCtx.SignExecutionSkillPackage)
			platformBackend.SetSkillResolver(func(ctx context.Context, request protocol.SkillResolvePayload) ([]byte, error) {
				skill, err := svcCtx.SkillsModel.FindOne(ctx, request.SkillID)
				if err != nil {
					return nil, err
				}
				if skill.Version != request.Version || svcCtx.StorageClient == nil || svcCtx.StorageObjectsModel == nil {
					return nil, errors.New("requested skill version is unavailable")
				}
				objectID := strings.TrimSpace(skill.CurrentStorageObjectId.String)
				if objectID == "" && strings.HasPrefix(strings.TrimSpace(skill.SkillResourceUrl.String), "storage://") {
					objectID = strings.TrimPrefix(strings.TrimSpace(skill.SkillResourceUrl.String), "storage://")
				}
				if objectID == "" {
					return nil, errors.New("requested skill content is unavailable")
				}
				object, err := svcCtx.StorageObjectsModel.FindOne(ctx, objectID)
				if err != nil {
					return nil, err
				}
				return svcCtx.StorageClient.Get(ctx, object.ObjectKey)
			})
			platformBackend.StartOfflineSweeper(context.Background())
			svcCtx.PlatformGatewayHub = platformws.NewHub(platformBackend)
			svcCtx.GatewayDevices.SetRevokeNotifier(svcCtx.PlatformGatewayHub)
			routeBridge := platformws.NewRedisRouteBridge(newRealtimeBridgeClient(c), c.Redis.Key, uuid.NewString())
			svcCtx.PlatformGatewayHub.SetRouteBridge(routeBridge)
			routeBridge.Start(context.Background(), svcCtx.PlatformGatewayHub)
		}
	}

	initInspectionCredentials(svcCtx)
	// REQ-3774 C-3：实时信号扇出。Hub 本身总是建起来——同副本内的信号照常送达；
	// 跨副本要靠 Redis 桥，连不上就退化成单副本，功能不塌只是实时性降级。
	svcCtx.RealtimeHub = realtimehub.NewHub()
	svcCtx.RealtimeHub.StartRedisBridge(context.Background(), newRealtimeBridgeClient(c))

	// 初始化空间 ID 查询 Repo
	svcCtx.SpaceIDQueryRepo = repo.NewSpaceIDQueryRepo(db)

	// 初始化角色授权 Model
	svcCtx.RoleAssignmentsModel = model.NewRoleAssignmentsModel(conn)
	svcCtx.ProjectRelationsModel = model.NewProjectRelationsModel(conn)

	// 初始化用户组 Repo
	svcCtx.UserGroupRepo = repo.NewUserGroupRepository(db)
	svcCtx.BusinessUserGroupPermissionRepo = repo.NewBusinessUserGroupPermissionRepository(db)

	// 初始化权限 Repo
	svcCtx.PermissionRepo = repo.NewPermissionRepository(db)

	// 初始化角色授权 Repo
	svcCtx.RoleAssignmentRepo = repo.NewRoleAssignmentRepository(db)

	// 初始化业务线范围 Repo
	svcCtx.BusinessScopeRepo = repo.NewBusinessScopeRepo(db)

	// 初始化知识库 Repo
	svcCtx.KnowledgeSourceRepo = repo.NewKnowledgeSourceRepository(db)
	svcCtx.KnowledgeDocRepo = repo.NewKnowledgeDocumentRepository(db)
	svcCtx.KnowledgeTraceRepo = repo.NewKnowledgeTraceRepository(db)
	svcCtx.KnowledgeBaseRepo = repo.NewKnowledgeBaseRepository(db)
	svcCtx.KnowledgeBasePermissionRepo = repo.NewKnowledgeBasePermissionRepository(db)
	svcCtx.KnowledgeBaseIdentityRepo = repo.NewKnowledgeBasePermissionIdentityRepository(db)
	svcCtx.KnowledgeMappingRepo = repo.NewKnowledgeMappingRepository(db)
	svcCtx.TagRepo = repo.NewTagRepository(db)
	svcCtx.RequirementTagRepo = repo.NewRequirementTagRepository(db)
	svcCtx.BugTagRepo = repo.NewBugTagRepository(db)
	svcCtx.ProjectTagRepo = repo.NewProjectTagRepository(db)
	svcCtx.TaskRepo = repo.WithTaskKnowledgeMappingRepository(svcCtx.TaskRepo, svcCtx.KnowledgeMappingRepo)

	// 初始化标签-业务线映射 Model
	svcCtx.TagBusinessMappingModel = model.NewTagBusinessMappingModel(conn)

	// 初始化跨空间权限缓存
	svcCtx.CrossSpaceCache = cache.NewCrossSpaceCache(db)

	svcCtx.initLarkOpenAPIClients(c)
	if c.LarkPlugin.Enabled {
		svcCtx.LarkAvatarClient = larkavatar.NewClient(larkavatar.Config{
			Enabled:            c.LarkPlugin.Enabled,
			BaseURL:            c.LarkPlugin.BaseURL,
			PluginID:           c.LarkPlugin.PluginID,
			PluginSecret:       c.LarkPlugin.PluginSecret,
			TimeoutSeconds:     c.LarkPlugin.TimeoutSeconds,
			RenewBeforeSeconds: c.LarkPlugin.RenewBeforeSeconds,
		})
	}

	// 初始化 GitLab 客户端（配置完整时）
	if c.GitLabEnabled() {
		svcCtx.GitLabClient = gitlab.NewClient(c.GitLab.BaseURL, c.GitLab.Token, c.GitLab.TimeoutSeconds)
	}

	nexusClientConfig, nexusClientConfigured := resolveNexusClientConfig(c)
	if nexusClientConfigured {
		svcCtx.NexusClient = nexus.NewClient(nexusClientConfig)
	}

	logx.Infof("[knowledge/gitlab] enabled=%v client_ready=%v base_url=%q token_configured=%v timeout_seconds=%d",
		c.GitLabEnabled(),
		svcCtx.GitLabClient != nil,
		strings.TrimSpace(c.GitLab.BaseURL),
		strings.TrimSpace(c.GitLab.Token) != "",
		c.GitLab.TimeoutSeconds,
	)

	logx.Infof("[knowledge/nexus] enabled=%v client_ready=%v base_url=%q api_prefix=%q api_key=%q api_token=%q timeout_seconds=%d",
		nexusClientConfigured,
		svcCtx.NexusClient != nil,
		strings.TrimSpace(nexusClientConfig.BaseURL),
		strings.TrimSpace(nexusClientConfig.APIPrefix),
		redactConfiguredSecret(nexusClientConfig.APIKey),
		redactConfiguredSecret(nexusClientConfig.APIToken),
		nexusClientConfig.TimeoutSeconds,
	)

	return svcCtx
}

func (s *ServiceContext) initLarkOpenAPIClients(c config.Config) {
	// 初始化 Lark Open API 客户端（配置启用时）
	if c.LarkOpenAPI.Enabled {
		s.LarkOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{
			Enabled:            c.LarkOpenAPI.Enabled,
			BaseURL:            c.LarkOpenAPI.BaseURL,
			AppID:              c.LarkOpenAPI.AppID,
			AppSecret:          c.LarkOpenAPI.AppSecret,
			TimeoutSeconds:     c.LarkOpenAPI.TimeoutSeconds,
			RenewBeforeSeconds: c.LarkOpenAPI.RenewBeforeSeconds,
			DefaultDeptIDType:  c.LarkOpenAPI.DefaultDeptIDType,
			DefaultUserIDType:  c.LarkOpenAPI.DefaultUserIDType,
			MaxPageSize:        c.LarkOpenAPI.MaxPageSize,
		})
	}
	if c.LarkDocumentOpenAPI.Enabled {
		s.LarkDocumentOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{
			Enabled:            c.LarkDocumentOpenAPI.Enabled,
			BaseURL:            c.LarkDocumentOpenAPI.BaseURL,
			AppID:              c.LarkDocumentOpenAPI.AppID,
			AppSecret:          c.LarkDocumentOpenAPI.AppSecret,
			TimeoutSeconds:     c.LarkDocumentOpenAPI.TimeoutSeconds,
			RenewBeforeSeconds: c.LarkDocumentOpenAPI.RenewBeforeSeconds,
			DefaultDeptIDType:  c.LarkDocumentOpenAPI.DefaultDeptIDType,
			DefaultUserIDType:  c.LarkDocumentOpenAPI.DefaultUserIDType,
			MaxPageSize:        c.LarkDocumentOpenAPI.MaxPageSize,
		})
	}
	s.LarkAbeeOpenAPIClient = newLarkAbeeOpenAPIClient(c.LarkAbee)
	s.LarkMcpOpenAPIClient = s.LarkAbeeOpenAPIClient
}

func newLarkAbeeOpenAPIClient(conf config.LarkAbeeConf) *larkopenapi.Client {
	if !conf.Enabled {
		return nil
	}
	return larkopenapi.NewClient(larkopenapi.Config{
		Enabled:                  conf.Enabled,
		BaseURL:                  conf.OpenBaseURL,
		AppID:                    conf.AppID,
		AppSecret:                conf.AppSecret,
		TaskReadIntervalMillis:   conf.TaskReadIntervalMillis,
		TaskCreateIntervalMillis: conf.TaskCreateIntervalMillis,
	})
}

func resolveNexusClientConfig(c config.Config) (nexus.Config, bool) {
	if c.NexusEnabled() {
		return nexus.Config{
			BaseURL:        firstConfiguredNexusString(c.Nexus.BaseURL, c.Nexus.URL),
			APIKey:         firstConfiguredNexusString(c.Nexus.APIKey, c.Nexus.Auth.APIKey),
			APIToken:       firstConfiguredNexusString(c.Nexus.APIToken, bearerTokenValue(c.Nexus.Auth.Authorization)),
			APIPrefix:      strings.TrimSpace(c.Nexus.APIPrefix),
			TimeoutSeconds: c.Nexus.TimeoutSeconds,
		}, true
	}
	return nexus.Config{}, false
}

func bearerTokenValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= len("Bearer ") && strings.EqualFold(raw[:len("Bearer ")], "Bearer ") {
		return strings.TrimSpace(raw[len("Bearer "):])
	}
	return raw
}

func firstConfiguredNexusString(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !strings.HasPrefix(value, "${") {
			return value
		}
	}
	return ""
}

func syncConfiguredWebhookSubscriptions(ctx context.Context, svcCtx *ServiceContext) error {
	if svcCtx == nil || svcCtx.WebhookRepo == nil {
		return nil
	}
	records, enabled, err := configuredNexusWebhookSubscriptions(ctx, svcCtx)
	if err != nil {
		return err
	}
	if !enabled {
		logx.Infof("[webhook/nexus] config_enabled=false configured_subscriptions=0 skip_sync=true existing_subscriptions_unchanged=true")
		return nil
	}
	if err := svcCtx.WebhookRepo.SyncConfiguredSubscriptions(ctx, records); err != nil {
		return err
	}
	recovered, err := svcCtx.WebhookRepo.RecoverOrphanedDispatchedEvents(ctx, 100)
	if err != nil {
		return err
	}
	if recovered > 0 {
		logx.Infof("[webhook/nexus] recovered_orphaned_dispatched_events=%d", recovered)
	}
	logx.Infof("[webhook/nexus] config_enabled=%v configured_subscriptions=%d", enabled, len(records))
	return nil
}

func configuredNexusWebhookSubscriptions(ctx context.Context, svcCtx *ServiceContext) ([]repo.WebhookSubscriptionRecord, bool, error) {
	c := svcCtx.Conf()
	enabled, reason := NexusWebhookSubscriptionReady(*c)
	if !enabled {
		if reason != "" {
			logx.Infof("[webhook/nexus] skip configured subscriptions: %s", reason)
		}
		return nil, false, nil
	}
	if svcCtx.SpaceRepo == nil {
		return nil, true, nil
	}
	spaces, _, err := svcCtx.SpaceRepo.List(ctx, repo.SpaceListFilter{Status: "ACTIVE", Limit: 1000})
	if err != nil {
		return nil, true, err
	}
	records := make([]repo.WebhookSubscriptionRecord, 0, len(spaces))
	for _, space := range spaces {
		rec, err := ConfiguredNexusWebhookSubscriptionForSpace(*c, space)
		if err != nil {
			return nil, true, err
		}
		records = append(records, rec)
	}
	return records, true, nil
}

func NexusWebhookSubscriptionReady(c config.Config) (bool, string) {
	conf := c.Webhook.Nexus
	if conf.Enabled == nil || !*conf.Enabled {
		return false, "Webhook.Nexus.Enabled is not true"
	}
	if strings.TrimSpace(conf.URL) == "" {
		return false, "Webhook.Nexus.URL is empty"
	}
	if _, err := NexusProviderWebhookURL(conf.URL, firstNonEmptyString(conf.Provider, "Codrive")); err != nil {
		return false, err.Error()
	}
	if strings.TrimSpace(conf.Auth.APIKey) == "" {
		return false, "Webhook.Nexus.Auth.APIKey is empty"
	}
	if strings.TrimSpace(conf.Auth.Authorization) == "" {
		return false, "Webhook.Nexus.Auth.Authorization is empty"
	}
	return true, ""
}

func ConfiguredNexusWebhookSubscriptionForSpace(c config.Config, space repo.SpaceRecord) (repo.WebhookSubscriptionRecord, error) {
	conf := c.Webhook.Nexus
	spaceID := strings.TrimSpace(space.ID)
	if spaceID == "" {
		return repo.WebhookSubscriptionRecord{}, fmt.Errorf("space id is required")
	}
	provider := firstNonEmptyString(conf.Provider, "Codrive")
	targetURL, err := NexusProviderWebhookURL(conf.URL, provider)
	if err != nil {
		return repo.WebhookSubscriptionRecord{}, err
	}
	payloadTemplate := map[string]any{
		"provider":  provider,
		"transform": "nexus-codrive-v1",
	}
	if externalBaseURL := strings.TrimRight(strings.TrimSpace(conf.ExternalBaseURL), "/"); externalBaseURL != "" {
		payloadTemplate["externalBaseUrl"] = externalBaseURL
		payloadTemplate["artifactBaseUrl"] = externalBaseURL
		payloadTemplate["codriveBaseUrl"] = externalBaseURL
	}
	for key, value := range conf.ExtraPayloadTemplate {
		if key == "connectionId" || key == "workspaceId" {
			continue
		}
		payloadTemplate[key] = value
	}
	timeoutSeconds := conf.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	signatureAlgo := ""
	signatureHeader := ""
	if strings.TrimSpace(conf.Secret) != "" {
		signatureAlgo = "hmac-sha256"
		signatureHeader = firstNonEmptyString(conf.SignatureHeader, "X-Codrive-Signature")
	}
	return repo.WebhookSubscriptionRecord{
		ID:                   configuredNexusWebhookSubscriptionID(spaceID),
		Name:                 firstNonEmptyString(conf.Name, "Nexus platform preset: "+spaceID),
		ScopeType:            "space",
		ScopeID:              spaceID,
		Preset:               repo.WebhookPresetNexusPlatform,
		URL:                  targetURL,
		Method:               "POST",
		TimeoutSeconds:       timeoutSeconds,
		Events:               repo.MustJSON(nexusWebhookEventTypes()),
		Filters:              repo.MustJSON(conf.Filters),
		Headers:              repo.MustJSON(nexusDeliveryHeaders(conf)),
		SecretRef:            strings.TrimSpace(conf.Secret),
		SignatureAlgo:        signatureAlgo,
		SignatureHeader:      signatureHeader,
		PayloadMode:          repo.WebhookPayloadModeTransformed,
		PayloadTemplate:      repo.MustJSON(payloadTemplate),
		MaxConcurrency:       conf.MaxConcurrency,
		MaxRequestsPerMinute: conf.MaxRequestsPerMinute,
		Enabled:              true,
		CreatedBy:            "config",
		UpdatedBy:            "config",
	}, nil
}

func nexusWebhookEventTypes() []string {
	events := webhookpkg.SupportedEventTypes()
	filtered := make([]string, 0, len(events))
	for _, event := range events {
		switch strings.TrimSpace(event) {
		case "artifact.created", "artifact.updated", "artifact.deleted":
			continue
		default:
			filtered = append(filtered, event)
		}
	}
	return filtered
}

func configuredNexusWebhookSubscriptionID(scopeID string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("nexus-platform:"+strings.TrimSpace(scopeID))).String()
}

func NexusProviderWebhookURL(base string, provider string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("Webhook.Nexus.URL is invalid")
	}
	provider = firstNonEmptyString(provider, "Codrive")
	parsed.Path = strings.TrimRight(parsed.EscapedPath(), "/") + "/webhook/integration/providers/" + url.PathEscape(provider)
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func nexusDeliveryHeaders(conf config.NexusWebhookConf) map[string]string {
	return map[string]string{
		"x-api-key":     strings.TrimSpace(conf.Auth.APIKey),
		"Authorization": strings.TrimSpace(conf.Auth.Authorization),
	}
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func redactConfiguredSecret(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return "***"
}

// GetSkillDownloadURL generates a signed download URL for a skill package.
// Prefer the latest version package, but fall back to skills.package_storage_object_id
// for legacy rows that were uploaded before skill_versions became the source of truth.
func (s *ServiceContext) GetSkillDownloadURL(ctx context.Context, skillID string) string {
	skillID = strings.TrimSpace(skillID)
	if skillID == "" || s.DefaultDB == nil || s.StorageObjectsModel == nil || s.StorageClient == nil {
		return ""
	}

	var packageObjectID sql.NullString
	err := s.DefaultDB.WithContext(ctx).
		Raw(`select coalesce(
			(select package_object_id::text
			 from public.skill_versions
			 where skill_id = ? and package_object_id is not null
			 order by version_no desc
			 limit 1),
			(select package_storage_object_id::text
			 from public.skills
			 where id = ? and package_storage_object_id is not null
			 limit 1)
		) as package_object_id`, skillID, skillID).
		Scan(&packageObjectID).Error
	if err != nil || !packageObjectID.Valid || strings.TrimSpace(packageObjectID.String) == "" {
		return ""
	}

	objectRow, err := s.StorageObjectsModel.FindOne(ctx, packageObjectID.String)
	if err != nil {
		return ""
	}

	ttl := s.skillDownloadURLTTL()
	signedURL, err := s.StorageClient.SignURL(ctx, objectRow.ObjectKey, ttl)
	if err != nil {
		return ""
	}
	return signedURL
}

func (s *ServiceContext) skillDownloadURLTTL() int {
	if s.Conf().ObjectStorage.SignURLTTLSeconds <= 0 {
		return 300
	}
	return s.Conf().ObjectStorage.SignURLTTLSeconds
}

// newAgentMCPCatalogClient 地址缺省时返回 nil：宁可让工具目录明确不可用，
// 也不猜一个地址去连。
func newAgentMCPCatalogClient(c config.Config) *agentmcpcatalog.Client {
	baseURL := c.AgentMCPCatalogBaseURL()
	if baseURL == "" {
		return nil
	}
	return agentmcpcatalog.New(baseURL)
}

// newRealtimeBridgeClient 为实时信号桥单开一个 Redis 客户端。
//
// 不复用 svcCtx.Redis：go-zero 的 redis.Redis 是面向命令的封装，没有暴露 PSubscribe，
// 而 PSUBSCRIBE 会长期占住一条连接——挂在会话/SSO 共用的那个池子上，
// 一条订阅连接卡住就可能拖累登录。单开一个客户端，各管各的。
//
// Redis 未启用时返回 nil，桥直接不起（见 Hub.StartRedisBridge）。
//
// 按既有 Redis 配置的 Type/Tls 选客户端：pre 与 prod 是 AWS ElastiCache 集群
// （Type=cluster、Tls=true），单机客户端连集群配置端点会收到 MOVED 重定向且不处理，
// TLS 握手也会直接失败——2026-09-14 发 pre 时发现。test 是单机无 TLS，所以最初没暴露。
// 这两个字段都取自 c.Redis（go-zero 的 RedisConf 本来就有），不新增任何配置项。
//
// 返回类型是接口：未启用时必须返回字面量 nil，不能返回"类型非空、值为 nil"的
// *goredis.Client，否则接口 != nil，桥会带着一个空客户端起来。
func newRealtimeBridgeClient(c config.Config) goredis.UniversalClient {
	if !c.RedisEnabled() {
		return nil
	}
	var tlsConfig *tls.Config
	if c.Redis.Tls {
		// 与 go-zero 的 getClient/getCluster 同款：托管 Redis 的证书域名常与
		// 连接用的配置端点对不上，校验会直接连不上。
		tlsConfig = &tls.Config{InsecureSkipVerify: true}
	}
	if strings.EqualFold(strings.TrimSpace(c.Redis.Type), goredisClusterType) {
		return goredis.NewClusterClient(&goredis.ClusterOptions{
			Addrs:     splitRedisAddrs(c.Redis.Host),
			Username:  c.Redis.User,
			Password:  c.Redis.Pass,
			TLSConfig: tlsConfig,
		})
	}
	return goredis.NewClient(&goredis.Options{
		Addr:      c.Redis.Host,
		Username:  c.Redis.User,
		Password:  c.Redis.Pass,
		TLSConfig: tlsConfig,
	})
}

// goredisClusterType 与 go-zero 的 redis.ClusterType 同值。
const goredisClusterType = "cluster"

// splitRedisAddrs 支持逗号分隔的多个种子节点；空白项丢弃。
func splitRedisAddrs(host string) []string {
	parts := strings.Split(host, ",")
	addrs := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			addrs = append(addrs, trimmed)
		}
	}
	return addrs
}
