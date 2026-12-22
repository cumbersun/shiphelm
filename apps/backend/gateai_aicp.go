package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"gateai_aicp/apps/backend/internal/mcpstats"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/lib/pq" // PostgreSQL database/sql driver

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/handler"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/middleware"
	webhookpkg "gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/telemetry"
	"github.com/google/uuid"

	"gateai_aicp/apps/backend/internal/envconfig"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/rest"
)

var configFile = flag.String("f", "etc/aicp-local.yaml", "the config file")

// T127：agent 权限/审计规则 seed 改为启动时自动执行，不再依赖发版时人工 psql。
//
// 背景：该 seed 是纯配置数据（退役旧版 agent 权限项 + upsert 19 条 agent 写接口的
// audit_rules）。审计中间件启动时从 audit_rules 加载规则，agent 写操作留痕、批量创建的
// 幂等重放（replay 查 audit_logs）都依赖它——漏执行的后果不是"少了审计"，而是批量建单
// 防重复执行机制失效。幂等性由 SQL 自身保证（ON CONFLICT DO UPDATE + WHERE NOT EXISTS），
// 每次启动重放无害；文件自带 BEGIN/COMMIT。gorm 无参数 Exec 走 pgx simple protocol，
// 支持一次提交整份多语句脚本。失败不阻断启动——只大声报错：seed 失败通常意味着库不可用
// 或 migration 未跑，那种环境服务也跑不正常。
//
// 注意必须放在本文件里：Dockerfile 按单文件编译（go build ./gateai_aicp.go），同包其它
// 文件不参与编译——独立 seed_agent_audit.go 首版在 CI 直接 undefined（2026-08-27 实踩）。
//
//go:embed sql/seeds/configure_agent_mcp_permissions_and_audit.sql
var agentMCPAuditSeedSQL string

func applyAgentMCPAuditSeed(svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return
	}
	started := time.Now()
	if err := svcCtx.DefaultDB.Exec(agentMCPAuditSeedSQL).Error; err != nil {
		logx.Severef("[seed] ⚠️ agent MCP 权限/审计 seed 执行失败（agent 写操作审计与批量幂等重放依赖它，请尽快人工执行 sql/seeds/configure_agent_mcp_permissions_and_audit.sql）: %v", err)
		return
	}
	var agentRuleCount int64
	if err := svcCtx.DefaultDB.
		Raw("SELECT count(*) FROM public.audit_rules WHERE action_type LIKE 'AGENT_%' AND enabled").
		Scan(&agentRuleCount).Error; err != nil {
		logx.Errorf("[seed] agent MCP audit seed applied in %s, but rule-count probe failed: %v", time.Since(started), err)
		return
	}
	logx.Infof("[seed] agent MCP permissions/audit seed applied in %s (enabled AGENT_* audit_rules: %d)", time.Since(started), agentRuleCount)
	if agentRuleCount == 0 {
		logx.Severef("[seed] ⚠️ audit_rules 里没有任何启用的 AGENT_* 规则——seed 执行了但结果为空，请人工核查")
	}
}

// aicp-api.yaml 约定为「仅 Nacos 连接」文件，不与完整 RestConf 同文件混用。
func isNacosBootstrapYAML(path string) bool {
	return filepath.Base(strings.TrimSpace(path)) == "aicp-api.yaml"
}

// suppressLocalSQLLogs keeps local console output actionable while preserving
// slow-query logs. Nacos-backed environments retain the existing SQLX logging.
func suppressLocalSQLLogs(local bool, disableStmtLog func()) {
	if local {
		disableStmtLog()
	}
}

func configureTelemetryExporterTimeout(c config.Config) {
	if c.TelemetryExporter.TimeoutSeconds <= 0 {
		return
	}

	timeoutMs := fmt.Sprintf("%d", c.TelemetryExporter.TimeoutSeconds*1000)
	setDefaultEnv("OTEL_EXPORTER_OTLP_TRACES_TIMEOUT", timeoutMs)
	setDefaultEnv("OTEL_BSP_EXPORT_TIMEOUT", timeoutMs)
}

func setDefaultEnv(key, value string) {
	if strings.TrimSpace(os.Getenv(key)) != "" {
		return
	}
	if err := os.Setenv(key, value); err != nil {
		log.Printf("set %s: %v", key, err)
	}
}

func main() {
	flag.Parse()

	// 本地从 apps/backend 启动：进程环境变量 > 仓库根目录 .env > 当前目录 .env。
	// 文件不存在允许跳过；格式或读取错误必须在初始化数据库和服务前终止。
	if err := envconfig.LoadOptional(filepath.Join("..", "..", ".env"), ".env"); err != nil {
		log.Fatal(err)
	}

	var c config.Config
	var nacosSource *config.NacosSource
	bootstrapFile := isNacosBootstrapYAML(*configFile)
	useNacos, err := config.NacosEnabled(bootstrapFile)
	if err != nil {
		log.Fatal(err)
	}
	if bootstrapFile && !useNacos {
		log.Fatal("aicp-api.yaml only contains Nacos settings; select a full config file with -f")
	}
	if useNacos {
		var boot config.NacosYAMLBootstrap
		conf.MustLoad(*configFile, &boot, conf.UseEnv())
		source, remote, err := config.OpenNacosConfig(boot.Nacos)
		if err != nil {
			log.Fatalf("load config from Nacos: %v", err)
		}
		defer source.Close()
		nacosSource, c = source, *remote
	} else {
		conf.MustLoad(*configFile, &c, conf.UseEnv())
		if err := config.ValidateDatabases(&c); err != nil {
			log.Fatal(err)
		}
	}

	if err := c.ValidateRedisAndAuth(); err != nil {
		log.Fatal(err)
	}
	if err := c.ValidateAgentMCP(); err != nil {
		log.Fatal(err)
	}
	if err := c.ValidateContextSync(); err != nil {
		log.Fatal(err)
	}
	if err := c.ProductAcceptanceReview.Validate(); err != nil {
		log.Fatalf("invalid product acceptance review config: %v", err)
	}
	if err := c.ValidateResourcePoolSync(); err != nil {
		log.Fatal(err)
	}
	if err := c.CompetitorMonitor.Validate(); err != nil {
		log.Fatal(err)
	}
	if err := c.ValidateTaskProgress(); err != nil {
		log.Fatal(err)
	}
	if err := c.ValidateLarkNotify(); err != nil {
		log.Fatal(err)
	}
	if err := c.RequirementInteractionPolicy.Validate(); err != nil {
		log.Fatal(err)
	}
	if err := c.ValidateReleaseDashboard(); err != nil {
		log.Fatal(err)
	}
	if err := c.ValidateNimbus(); err != nil {
		log.Fatal(err)
	}
	suppressLocalSQLLogs(!useNacos, sqlx.DisableStmtLog)
	// GA-1887：两把 limen 接入令牌缺一把，对应那条路径的 runs/wait|stream 会被 limen 403。只报缺不报值。
	if strings.TrimSpace(c.Limen.BaseURL) != "" && strings.TrimSpace(c.Limen.Token) == "" {
		logx.Errorf("[limen] ⚠️ Limen.Token 为空——Abee 请求不带 X-Limen-Token，limen 启用 Token 校验后会 403 model_token_denied")
	}
	if strings.TrimSpace(c.RequirementReviewAI.BaseURL) != "" && strings.TrimSpace(c.RequirementReviewAI.LimenToken) == "" {
		logx.Errorf("[limen] ⚠️ RequirementReviewAI.LimenToken 为空——需求审查/质量审查/协作评估请求不带 X-Limen-Token，limen 启用 Token 校验后会 403")
	}
	if strings.TrimSpace(c.Limen.DebugToken) != "" {
		logx.Severef("[limen] ⚠️ Limen.DebugToken 非空——代理会用它替换所有用户的 limen 凭证，仅限本地调试，测试环境/生产必须留空！")
	}

	configureTelemetryExporterTimeout(c)

	// 注册 Telemetry（OTLP）、日志等；须在 MustNewServer 之前调用，否则 trace 不会上报。
	c.MustSetUp()

	// 不要用 runtime/trace.IsEnabled()：那是标准库「执行追踪」(go tool trace)，与 OTel/go-zero 无关，未 Start 时恒为 false。
	logx.Infof("[telemetry] from config: service=%q endpoint=%q batcher=%q sampler=%v",
		strings.TrimSpace(c.Telemetry.Name), strings.TrimSpace(c.Telemetry.Endpoint), strings.TrimSpace(c.Telemetry.Batcher), c.Telemetry.Sampler)

	telemetry.MaybeEmitBootstrapSpan(context.Background(), c.Telemetry, c.Name)

	svcCtx := svc.NewServiceContext(c)
	// 请求路径读 Conf()，Nacos 提供的新快照经验证后再生效。
	// 数据库、Redis、端口仍用启动时的连接，改这几项要重启。
	if nacosSource != nil {
		initial := c
		svcCtx.SetLiveConfig(&initial)
		nacosSource.StartHotReload(func(next *config.Config) {
			svcCtx.SetLiveConfig(next)
			webhookpkg.SetLarkWebBaseURL(next.Webhook.UserSubscriptions.WebBaseURL)
		})
	}
	// Lark 群消息里那条"点开看详情"的链接要用站点根地址拼。
	// 它来自 Nacos；热更新回调里会再设一次。没配就只是消息里不带链接，不影响推送。
	webhookpkg.SetLarkWebBaseURL(c.Webhook.UserSubscriptions.WebBaseURL)
	// 状态中文翻译用平台自己的枚举定义（与页面筛选同源），不在 webhook 包里手抄一份。
	webhookpkg.SetStatusLabeler(logic.WebhookStatusLabel)
	// T127：agent 权限/审计规则 seed 随启动自动 upsert（幂等），取代上线清单里的人工 psql。
	applyAgentMCPAuditSeed(svcCtx)
	if svcCtx.ResourcePoolSyncService == nil && svcCtx.LarkOpenAPIClient != nil && svcCtx.ResourcePoolProfilesRepo != nil && svcCtx.ResourcePoolSyncRunsRepo != nil {
		directory := logic.NewLarkDirectoryAdapter(svcCtx.LarkOpenAPIClient)
		svcCtx.ResourcePoolSyncService = logic.NewResourcePoolSyncService(
			svcCtx.ResourcePoolSyncRunsRepo,
			svcCtx.ResourcePoolProfilesRepo,
			directory,
			func(ctx context.Context, user logic.LarkSnapshotUser) (uuid.UUID, error) {
				return logic.ResolveResourcePoolLarkUser(ctx, svcCtx.UsersModel, user)
			},
			logic.ResourcePoolSyncServiceConfig{
				RootDepartmentIDs:               c.ResourcePoolSync.RootDepartmentIDs,
				ExcludedBusinessBindingSpaceIDs: c.ResourcePoolSync.ExcludedBusinessBindingSpaceIDs,
				ResolveRoleCodes: func(ctx context.Context, userID uuid.UUID) ([]string, error) {
					rows, err := svcCtx.UserRolesModel.FindActiveRoleListByUserID(ctx, userID.String())
					if err != nil {
						return nil, fmt.Errorf("load active roles for local user %s: %w", userID, err)
					}
					roleCodes := make([]string, 0, len(rows))
					for _, row := range rows {
						if roleCode := strings.TrimSpace(row.RoleKey); roleCode != "" {
							roleCodes = append(roleCodes, roleCode)
						}
					}
					return roleCodes, nil
				},
				Timeout: time.Duration(c.ResourcePoolSync.ResolvedLockTTLSeconds()) * time.Second,
			},
		)
	}
	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	// Stop background work during go-zero's wrap-up phase, before the ordered
	// Context sync shutdown listener closes Kafka and PostgreSQL.
	proc.AddWrapUpListener(stopWorker)
	if svcCtx.CompetitorMonitor != nil {
		go svcCtx.CompetitorMonitor.Run(workerCtx)
		logic.StartCompetitorMonitorCardWorker(workerCtx, svcCtx)
	}
	logic.StartWebhookWorker(workerCtx, svcCtx)
	logic.StartUserAvatarWorker(workerCtx, svcCtx)
	logic.StartContextSyncPublisherWorker(workerCtx, svcCtx)
	go mcpstats.Run(workerCtx, svcCtx.McpStatsDB)
	logic.StartActivityOutboxWorker(workerCtx, svcCtx)
	logic.StartActivityCollabWorker(workerCtx, svcCtx)
	logic.StartSchedulingBackfillWorker(workerCtx, svcCtx)
	logic.StartFeedbackNotificationWorker(workerCtx, svcCtx)
	logic.StartFeedbackProgressionWorker(workerCtx, svcCtx)
	logic.StartCollaborationAssessmentWorker(workerCtx, svcCtx)
	logic.StartCollaborationNotificationWorker(workerCtx, svcCtx)
	logic.StartActivityAttachmentCleanupWorker(workerCtx, svcCtx)
	logic.StartLarkChatMemberSyncWorker(workerCtx, svcCtx)
	logic.StartTransflowSyncWorker(workerCtx, svcCtx)
	logic.LogAbeeRuntimeConfiguration(svcCtx)
	logic.StartAbeeBackgroundWorkers(workerCtx, svcCtx)
	logic.StartNimbusStatusConsumer(workerCtx, svcCtx)
	logic.StartResourcePoolSyncWorker(workerCtx, svcCtx)
	logic.StartCaseReconcileWorker(workerCtx, svcCtx)
	logic.StartProductAcceptanceWorker(workerCtx, svcCtx)
	logic.StartProductAcceptanceNotificationWorker(workerCtx, svcCtx)

	// Outer server — 处理外部用户请求
	outerConfig := c.RestConf
	outerConfig.Middlewares.Log = false
	outerServer := rest.MustNewServer(outerConfig)
	if c.Middlewares.Log {
		outerServer.Use(middleware.NewAgentSafeHTTPLogMiddleware(c.Verbose))
	}
	defer outerServer.Stop()
	handler.RegisterOuterRoutes(outerServer, svcCtx)

	// Inner server — 处理内部接口
	innerConf := c.Inner
	if strings.TrimSpace(c.Cosignal.OAuthIssuer) != "" {
		innerConf.Middlewares.Log = false
	}
	// Consume management credentials before go-zero logs or rejects a request.
	innerServer := rest.MustNewServer(innerConf,
		rest.WithRouter(middleware.NewInternalAdminRouter()),
		rest.WithNotFoundHandler(nil),
	)
	defer innerServer.Stop()
	handler.RegisterInnerRoutes(innerServer, svcCtx)
	handler.RegisterNimbusRoutes(innerServer, svcCtx)

	logx.Infof("[startup] API servers configured name=%q mode=%q outer=%s:%d inner=%s:%d env=%q default_db=%v request_event_enabled=%v event_consumer_enabled=%v webhook_enabled=%v context_sync_enabled=%v",
		strings.TrimSpace(c.Name), strings.TrimSpace(c.Mode), strings.TrimSpace(c.Host), c.Port,
		strings.TrimSpace(c.Inner.Host), c.Inner.Port, strings.TrimSpace(os.Getenv("AICP_ENV")),
		c.HasDefaultDatabase(), c.RequestEventEnabled(), c.EventConsumerEnabled(), c.WebhookPublishEnabled(), c.ContextSync.Enabled)

	// 使用 goroutine 并行启动两个 server
	go outerServer.Start()
	innerServer.Start()
}
