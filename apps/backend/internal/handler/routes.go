/*
 * @file internal/handler/routes.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner Jory, Jory-AI, Snow-Web3-BE, Steve-Tools-FE, beckham-be, black-fe, hankin, jory, miquel-fe, rock, totoro-wbe
 */
package handler

import (
	"gateai_aicp/apps/backend/internal/mcpstats"
	"net/http"
	"time"

	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest"
)

func RegisterOuterRoutes(server *rest.Server, svcCtx *svc.ServiceContext) {
	registerConsoleRoutes(server, svcCtx)
	// REQ-8592: key-authenticated management, never personal auth or body capture.
	server.AddRoutes([]rest.Route{
		{Method: http.MethodPost, Path: "/api/agent/bug-read-credentials", Handler: BugReadCredentialManagementHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/bug-read-credentials", Handler: BugReadCredentialManagementHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/agent/bug-read-credentials/:id", Handler: BugReadCredentialManagementHandler(svcCtx)},
	})
	authMw := middleware.NewAuthMiddleware(svcCtx)
	permMw := middleware.NewPermissionMiddleware(svcCtx)
	agentPermMw := middleware.NewAgentMCPPermissionMiddleware(svcCtx)
	agentUserAuthMw := middleware.NewAgentMCPUserAuthMiddleware(svcCtx)
	agentCredentialScopeMw := middleware.NewAgentMCPAPICredentialScopeMiddleware()
	executionHandler := NewExecutionHandler(svcCtx.LocalConversationRepo)
	artifactRegistry := localconversation.NewArtifactRegistry(svcCtx.DefaultDB, svcCtx.LocalConversationEvents)
	if svcCtx.PlatformGatewayHub != nil {
		executionHandler = NewExecutionHandler(svcCtx.LocalConversationRepo, svcCtx.PlatformGatewayHub)
	}

	executionHandler.materialsLoader = platformTaskMaterials(svcCtx)

	if svcCtx.PlatformGatewayHub != nil {
		svcCtx.PlatformGatewayHub.SetMaterialValidator(executionHandler.validateDispatchMaterials)
	}

	// GET /ping、公开认证探测与登录回调（/api/auth/providers、/api/auth/github/*、/api/auth/login/local、/api/auth/login/sso）、飞书 OAuth 回调免鉴权、不挂会话中间件；其余走 authMw。
	executionHandler.workflowSC = svcCtx
	executionHandler.contextResolver = func(r *http.Request, userID string) localconversation.InstructionResolver {
		return platformInstructionResolver(r, svcCtx, userID)
	}
	server.AddRoutes(
		withRouteMetrics("outer", []rest.Route{
			{Method: http.MethodGet, Path: "/ping", Handler: PingHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/api/desktop/releases/latest", Handler: GetDesktopReleaseLatestHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/api/auth/providers", Handler: AuthProvidersHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/api/auth/github/login", Handler: GitHubOAuthLoginHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/api/auth/github/callback", Handler: GitHubOAuthCallbackHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/api/auth/login/local", Handler: LoginLocalHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/api/auth/login/sso", Handler: LoginSSOHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/api/quality-review/lark/oauth/callback", Handler: QualityReviewLarkOAuthCallbackHandler(svcCtx)},
		}),
	)
	server.AddRoutes(
		withRouteMetrics("outer", []rest.Route{
			{Method: http.MethodGet, Path: "/api/desktop/releases/download", Handler: DownloadDesktopReleaseHandler(svcCtx)},
		}),
		rest.WithTimeout(0),
	)

	// 合并认证、权限、审计和请求事件中间件
	requestEventMw := middleware.NewRequestEventMiddleware(svcCtx)
	auditMw := middleware.NewAuditMiddleware(svcCtx)
	agentServiceMw := middleware.NewAgentMCPServiceAuthMiddleware(svcCtx)
	contextCombinedMw := composeContextRouteMiddlewares(agentUserAuthMw, agentCredentialScopeMw, agentPermMw)
	combinedMw, agentCombinedMw := composeOuterRouteMiddlewares(authMw, agentUserAuthMw, permMw, agentPermMw, auditMw, agentServiceMw, agentCredentialScopeMw, requestEventMw)
	transflowCallbackMw := middleware.NewTransflowCallbackAuthMiddleware(svcCtx)
	contextBackfillMw := composeContextBackfillRouteMiddlewares(authMw, auditMw, requestEventMw)
	agentSessionMw := func(next http.HandlerFunc) http.HandlerFunc {
		return agentUserAuthMw(agentServiceMw(next))
	}
	server.AddRoutes(rest.WithMiddleware(
		authMw,
		rest.Route{Method: http.MethodGet, Path: "/api/execution/work-items/:work_item_id/materials", Handler: executionHandler.Materials},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/conversations/:conversation_id/queue", Handler: executionHandler.Queue},
		rest.Route{Method: http.MethodPatch, Path: "/api/execution/conversations/:conversation_id/queue", Handler: executionHandler.Queue},
		rest.Route{Method: http.MethodPatch, Path: "/api/execution/runs/:run_id", Handler: executionHandler.EditQueuedRun},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/skills", Handler: ExecutionCatalogHandler(svcCtx, "skills")},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/agents", Handler: ExecutionCatalogHandler(svcCtx, "agents")},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/skills/:skill_id/package", Handler: executionHandler.SkillPackage},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/agents/:agent_id/context", Handler: executionHandler.AgentContext},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/message-receipts/:client_request_id", Handler: executionHandler.SendReceipt},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/conversations", Handler: executionHandler.CreateConversation},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/conversations", Handler: executionHandler.ListConversations},
		rest.Route{Method: http.MethodDelete, Path: "/api/execution/work-items/:work_item_id/artifacts/:artifact_id", Handler: ExecutionArtifactsHandler(artifactRegistry, "remove")},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/work-items/:work_item_id/artifacts", Handler: ExecutionArtifactsHandler(artifactRegistry, "list")},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/work-items/:work_item_id/artifacts/sync", Handler: ExecutionArtifactsHandler(artifactRegistry, "sync")},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/work-items/:work_item_id/artifact-runs", Handler: ExecutionArtifactsHandler(artifactRegistry, "runs")},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/conversations/:conversation_id", Handler: executionHandler.GetConversation},
		rest.Route{Method: http.MethodPatch, Path: "/api/execution/conversations/:conversation_id", Handler: executionHandler.PatchConversation},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/conversations/:conversation_id/title", Handler: executionHandler.SaveGeneratedTitle},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/conversations/:conversation_id/archive", Handler: executionHandler.SetArchived(true)},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/conversations/:conversation_id/restore", Handler: executionHandler.SetArchived(false)},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/conversations/:conversation_id/history", Handler: executionHandler.History},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/conversations/:conversation_id/sync", Handler: executionHandler.History},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/conversations/:conversation_id/messages", Handler: executionHandler.ListMessages},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/conversations/:conversation_id/messages", Handler: executionHandler.PostMessage},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/conversations/:conversation_id/runs", Handler: executionHandler.ListRuns},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/runs/:run_id", Handler: executionHandler.GetRun},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/runs/:run_id/events", Handler: executionHandler.ListEvents},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/runs/:run_id/cancel", Handler: executionHandler.CancelRun},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/local-gateway/status", Handler: GetLocalGatewayStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/local-gateway/install-token", Handler: PostLocalGatewayInstallTokenHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/local-gateway/setup-ticket", Handler: PostLocalGatewaySetupTicketHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/execution/local-gateway/devices", Handler: ListLocalGatewayDevicesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/execution/local-gateway/devices/:device_id/revoke", Handler: RevokeLocalGatewayDeviceHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/execution/local-gateway/devices/:device_id", Handler: RevokeLocalGatewayDeviceHandler(svcCtx)},
		// Credential management is an authenticated self-service surface.
		// It must not depend on permission-group grants or Agent route mappings.
		rest.Route{Method: http.MethodPost, Path: "/api/agent/api-credentials", Handler: CreateAgentAPICredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/agent/api-credentials", Handler: ListAgentAPICredentialsHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/agent/api-credentials/:id/name", Handler: RenameAgentAPICredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/agent/api-credentials/:id/disable", Handler: DisableAgentAPICredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/agent/api-credentials/:id/enable", Handler: EnableAgentAPICredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/agent/api-credentials/:id/rotate", Handler: RotateAgentAPICredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/agent/api-credentials/:id", Handler: DeleteAgentAPICredentialHandler(svcCtx)},
		// Personal MCP tokens for Inner /internal/v1/* tool authentication (TD-05 / S3-1).
		// Authenticated self-service via verified Web session only; excluded from request_events.
		rest.Route{Method: http.MethodGet, Path: "/api/mcp/tokens", Handler: ListMCPPersonalTokensHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/mcp/tokens", Handler: CreateMCPPersonalTokenHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/mcp/tokens/:id/rotate", Handler: RotateMCPPersonalTokenHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/mcp/tokens/:id/revoke", Handler: RevokeMCPPersonalTokenHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/mcp/tokens/:id", Handler: RevokeMCPPersonalTokenHandler(svcCtx)},
		// 接入中心的两个只读接口：地址与工具目录都由服务端下发，登录即可读，不需要凭证。
		rest.Route{Method: http.MethodGet, Path: "/api/agent/mcp-connection", Handler: GetAgentMCPConnectionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/agent/mcp-tools", Handler: ListAgentMCPToolsHandler(svcCtx)},
	))
	if abeeDailyManualRouteEnabled(svcCtx) {
		manualMw := func(next http.HandlerFunc) http.HandlerFunc { return authMw(auditMw(next)) }
		server.AddRoutes(rest.WithMiddleware(manualMw,
			rest.Route{Method: http.MethodPost, Path: "/api/abee/daily-summary/test-runs", Handler: PostAbeeDailyManualTestRunHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/abee/daily-summary/test-runs", Handler: GetAbeeDailyManualTestRunHandler(svcCtx)},
		))
	}

	migrationMw := func(next http.HandlerFunc) http.HandlerFunc {
		return authMw(permMw(next))
	}

	// 历史评论全量迁移可能耗时较长，单独注册 API 入口并关闭请求超时。
	// 保留 /internal/v1/migrate/activity-comments 供现有运维调用。
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(migrationMw,
			rest.Route{Method: http.MethodPost, Path: "/api/migrate/activity-comments", Handler: RunActivityCommentMigrationHandler(svcCtx)},
		)),
		rest.WithTimeout(0),
	)

	// Readiness probe authenticates only the private MCP channel. It deliberately
	// does not require an end-user token and exposes no business data.
	server.AddRoutes(rest.WithMiddleware(
		agentServiceMw,
		rest.Route{Method: http.MethodGet, Path: "/api/agent/health/ready", Handler: AgentMCPReadyHandler(svcCtx)},
	))
	// Background MCP telemetry uses the existing backend origin and service credential.
	server.AddRoutes(rest.WithMiddleware(agentServiceMw,
		rest.Route{Method: http.MethodPost, Path: "/api/agent/mcp-statistics", Handler: mcpstats.Ingest(svcCtx.McpStatsDB)},
	), rest.WithMaxBytes(1<<20))
	// Session validation proves both the end-user login and the private MCP
	// channel before the MCP transport exposes its catalog. It deliberately has
	// no RBAC permission item: successful user authentication is the capability.
	server.AddRoutes(rest.WithMiddleware(
		agentSessionMw,
		rest.Route{Method: http.MethodGet, Path: "/api/agent/session", Handler: AgentMCPSessionHandler(svcCtx)},
	))
	server.AddRoutes(rest.WithMiddleware(contextCombinedMw, contextRoutes(svcCtx)...))
	server.AddRoutes(rest.WithMiddleware(agentCombinedMw, agentMCPUserAuthenticatedRoutes(svcCtx)...))
	// Uploading raw bytes uses the short-lived signature issued by the authenticated
	// prepare route. Bug registration still goes through the authenticated complete route.
	server.AddRoutes(withRouteMetrics("outer", []rest.Route{
		{Method: http.MethodPut, Path: logic.AgentBugAttachmentUploadPath + ":uploadId", Handler: ReceiveAgentBugAttachmentHandler(svcCtx)},
	}), rest.WithMaxBytes(logic.ProjectMaterialMaxUploadBytes()))
	// Transflow callbacks deliberately bypass SSO and use their own rotatable
	// Bearer token. Keep this route group separate from combinedMw.
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(transflowCallbackMw,
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/transflow/v1/business-lines", Handler: ListTransflowBusinessLinesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/transflow/v1/requirements/:id", Handler: GetTransflowRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/integrations/transflow/v1/translation-orders", Handler: PostTransflowTranslationOrderHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/integrations/transflow/v1/translation-orders/status", Handler: PostTransflowTranslationOrderStatusHandler(svcCtx)},
	)))

	// Abee→limen 薄代理：只做前缀转发+身份头注入，不接权限/审计中间件（同 TopicStream
	// 的理由——长连接不能被中间件缓冲/掐断）；白名单为 SDK 使用的 threads/runs
	// 端点，逐条显式登记，不开通配。
	// 挂在 /api 前缀下：测试/生产环境的边缘网关只转发 /api 等注册过的前缀,
	// 独立的 /abee 前缀在网关层无路由(2026-08-13 test 环境实测),借道 /api 免网关改动。
	limenHandler := LimenProxyHandler(svcCtx)
	limenTimeout := time.Duration(0)
	if svcCtx.Conf().Limen.ProxyTimeoutSeconds > 0 {
		limenTimeout = time.Duration(svcCtx.Conf().Limen.ProxyTimeoutSeconds) * time.Second
	}
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(authMw,
			// 助手隔离 hotfix：Abee 前端运行时配置（limen 助手 id 由 Nacos 下发，不再烤进构建参数）。
			rest.Route{Method: http.MethodGet, Path: "/api/abee/config", Handler: GetAbeeConfigHandler(svcCtx)},
			rest.Route{Method: http.MethodPost, Path: "/api/abee/limen/threads", Handler: limenHandler},
			rest.Route{Method: http.MethodPost, Path: "/api/abee/limen/threads/search", Handler: limenHandler},
			rest.Route{Method: http.MethodPatch, Path: "/api/abee/limen/threads/:id", Handler: limenHandler},
			rest.Route{Method: http.MethodPost, Path: "/api/abee/limen/threads/:id/runs/stream", Handler: limenHandler},
			rest.Route{Method: http.MethodPost, Path: "/api/abee/limen/threads/:id/runs/:runId/cancel", Handler: limenHandler},
			rest.Route{Method: http.MethodGet, Path: "/api/abee/limen/threads/:id/state", Handler: limenHandler},
			rest.Route{Method: http.MethodGet, Path: "/api/abee/limen/threads/:id/runs", Handler: limenHandler},
			// T63：SDK joinStream——run 还活着但本地 SSE 断了时重新挂上事件流（配合前端
			// 停滞看门狗的"先探测 run 状态再决定"，避免误报中断诱导用户重发消息）。
			rest.Route{Method: http.MethodGet, Path: "/api/abee/limen/threads/:id/runs/:runId/stream", Handler: limenHandler},
			// T10：附件上传。multipart body 原样透传（ReverseProxy 不缓冲整包），
			// 不需要新增代理逻辑；config 端点公开只读，仍走同一鉴权中间件（同域低成本）。
			rest.Route{Method: http.MethodPost, Path: "/api/abee/limen/uploads", Handler: limenHandler},
			rest.Route{Method: http.MethodGet, Path: "/api/abee/limen/uploads/config", Handler: limenHandler},
			// T13：对话气泡内图片缩略图。limen 侧按 thread 归属校验后返回
			// {content(base64), encoding, size, truncated}，超 1MB 截断（前端回退文件名 chip）。
			rest.Route{Method: http.MethodGet, Path: "/api/abee/limen/threads/:id/files/content", Handler: limenHandler},
		)),
		rest.WithTimeout(limenTimeout),
	)

	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
			rest.Route{Method: http.MethodPost, Path: "/api/metrics/diagnosis", Handler: PostMetricsDiagnosisHandler(svcCtx)},
		)),
		rest.WithTimeout(90*time.Second),
	)
	// Metrics aggregates can scan a large requirement/node cohort. Keep these
	// read-only routes out of the default 30s request timeout; the frontend
	// applies its own bounded 120s deadline as well.
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/task-delivery", Handler: GetTaskDeliveryMetricsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/overview/summary", Handler: GetMetricsOverviewHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/overview", Handler: GetMetricsOverviewHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/platform-usage", Handler: GetMetricsPlatformUsageHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/platform-usage/details", Handler: GetMetricsPlatformUsageDetailsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/skill-coverage/details", Handler: GetSkillCoverageDetailsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/business-delivery", Handler: GetMetricsBusinessDeliveryHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/business-delivery/details", Handler: GetMetricsBusinessDeliveryDetailsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/delivery-cycle/details", Handler: GetDeliveryCycleDetailsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/delivery-cycle/exclusions", Handler: GetDeliveryCycleExclusionsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/node-dwell/details", Handler: GetNodeDwellDetailsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/quality-review/details", Handler: GetQualityReviewDetailsHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/meegle-baseline", Handler: GetMeegleBaselineHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/api/metrics/meegle-baseline/details", Handler: GetMeegleBaselineDetailsHandler(svcCtx)},
		)),
		rest.WithTimeout(120*time.Second),
	)
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/stakeholder-analysis", Handler: ProjectStakeholderAnalysisHandler(svcCtx, "analyze")},
	)), rest.WithTimeout(120*time.Second))

	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(contextBackfillMw,
		rest.Route{Method: http.MethodPost, Path: schedulingBackfillPath, Handler: schedulingBackfillHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: schedulingBackfillPath + "/:id", Handler: schedulingBackfillHandler(svcCtx)},
	)))
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(contextBackfillMw, contextBackfillAdminRoutes(svcCtx)...)))
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(contextBackfillMw, contextManualConsumeAdminRoutes(svcCtx)...)),
		rest.WithTimeout(0),
	)

	// VibeCoding endpoints require authentication; VibeShareLogic owns all topic/space authorization.
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(authMw,
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/topics", Handler: ListVibeShareTopicsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/topics", Handler: CreateVibeShareTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/vibe-share/topics/:id", Handler: PatchVibeShareTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/topics/drafts", Handler: ListVibeShareDraftsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/topics/:id", Handler: GetVibeShareTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/topics/:id/submit", Handler: SubmitVibeShareTopicHandler(svcCtx)},
	)))
	// Importing a full historical export performs one transaction per topic and may exceed the default 30s request timeout.
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(authMw,
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/topics:import-file", Handler: ImportVibeShareTopicsFileHandler(svcCtx)},
	)), rest.WithTimeout(0))
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(authMw,
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/materials/resolve", Handler: ResolveVibeShareMaterialHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/topics/:id/attachments", Handler: UploadVibeShareAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/attachments:pre-upload", Handler: UploadVibeShareAttachmentPreUploadHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/attachments/:id", Handler: GetVibeShareAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/attachments/:id/download", Handler: DownloadVibeShareAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/vibe-share/attachments/:id", Handler: DeleteVibeShareAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/statistics", Handler: GetVibeShareStatisticsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/sessions", Handler: ListVibeShareSessionsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/sessions/:id", Handler: GetVibeShareSessionHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/vibe-share/sessions/:id/order", Handler: PatchVibeShareSessionOrderHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/vibe-share/sessions/:id/meeting-video", Handler: PatchVibeShareMeetingVideoHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/vibe-share/sessions/:id/archive", Handler: ArchiveVibeShareSessionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-share/sessions/:id/copywriting", Handler: GetVibeShareCopywritingHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/vibe-share/sessions/:id/copywriting", Handler: PatchVibeShareCopywritingHandler(svcCtx)},
	)))
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
		rest.Route{Method: http.MethodPost, Path: "/api/auth/logout", Handler: LogoutHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/auth/logout-all", Handler: LogoutAllHandler(svcCtx)},

		// ---- Mutica integration (REQ-1490) ----
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/connection", Handler: GetMulticaConnectionHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/integrations/multica/credential", Handler: PutMulticaCredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/integrations/multica/credential", Handler: DeleteMulticaCredentialHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/workspaces", Handler: GetMulticaWorkspacesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/workspaces/:id/projects", Handler: GetMulticaProjectsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/workspaces/:id/agents", Handler: GetMulticaAgentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/work-items/:id/binding", Handler: GetMulticaBindingHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/integrations/multica/work-items/:id/issues", Handler: PostMulticaIssueHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/missions/:id/binding", Handler: GetMulticaMissionBindingHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/integrations/multica/missions/:id/issues", Handler: PostMulticaMissionIssueHandler(svcCtx)},

		rest.Route{Method: http.MethodGet, Path: "/api/integrations/multica/bugs/:id/binding", Handler: getMulticaBindingHandler(svcCtx, (*logic.MulticaService).BugBinding)},
		rest.Route{Method: http.MethodPost, Path: "/api/integrations/multica/bugs/:id/issues", Handler: postMulticaIssueHandler(svcCtx, (*logic.MulticaService).CreateBugIssue)},

		// Read-only output contract verification; does not execute nodes or save results.
		rest.Route{Method: http.MethodPost, Path: "/api/workflows/output-contract:validate", Handler: ValidateWorkflowOutputResultsHandler()},

		// ---- Users：人员目录 + 当前登录用户 ----
		rest.Route{Method: http.MethodGet, Path: "/api/users", Handler: ListLifecycleUsersHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/scheduled-users", Handler: ListScheduledUsersHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/roles", Handler: ListRolesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user/me", Handler: UserMeHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user/workbench-onboarding", Handler: WorkbenchOnboardingHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/user/workbench-onboarding", Handler: WorkbenchOnboardingHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/agents", Handler: ListAgentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/agents/skill-options", Handler: ListAgentSkillOptionsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/agents", Handler: CreateAgentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/agents/:id", Handler: GetAgentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/agents/:id", Handler: PatchAgentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/agents/:id", Handler: DeleteAgentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/agents/:id/skills", Handler: ListAgentSkillsHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/agents/:id/skills", Handler: PutAgentSkillsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/platform-agents", Handler: ListPlatformAgentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/platform-agents/added", Handler: ListPlatformAddedHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/platform-agents/:id/add", Handler: AddPlatformAgentHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/user/agent-favorites/:agentId", Handler: SetAgentFavoriteHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/user/agent-favorites/:agentId", Handler: SetAgentFavoriteHandler(svcCtx, false)},
		rest.Route{Method: http.MethodGet, Path: "/api/work-items/:id/workflow", Handler: WorkflowExecutionHandler(svcCtx, "task")},
		rest.Route{Method: http.MethodGet, Path: "/api/work-items/:id/workflow/manual-completion", Handler: WorkflowExecutionHandler(svcCtx, "manual-view")},
		rest.Route{Method: http.MethodPost, Path: "/api/work-items/:id/workflow/manual-completion", Handler: WorkflowExecutionHandler(svcCtx, "manual-complete")},
		rest.Route{Method: http.MethodPost, Path: "/api/work-items/:id/workflow/restart", Handler: WorkflowExecutionHandler(svcCtx, "restart")},
		rest.Route{Method: http.MethodPost, Path: "/api/work-items/:id/workflow/instances", Handler: WorkflowExecutionHandler(svcCtx, "create")},
		rest.Route{Method: http.MethodGet, Path: "/api/workflow-instances/:id", Handler: WorkflowExecutionHandler(svcCtx, "instance")},
		rest.Route{Method: http.MethodGet, Path: "/api/workflow-instances/:id/steps/:stepId", Handler: WorkflowExecutionHandler(svcCtx, "step")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/form/init", Handler: WorkflowExecutionHandler(svcCtx, "init")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/reprocess", Handler: WorkflowExecutionHandler(svcCtx, "reprocess")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/form/save", Handler: WorkflowExecutionHandler(svcCtx, "save")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/form/adopt", Handler: WorkflowExecutionHandler(svcCtx, "adopt")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/form/refresh", Handler: WorkflowExecutionHandler(svcCtx, "refresh")},
		rest.Route{Method: http.MethodPatch, Path: "/api/workflow-instances/:id/steps/:stepId/form", Handler: WorkflowExecutionHandler(svcCtx, "patch")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/confirm", Handler: WorkflowExecutionHandler(svcCtx, "confirm")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/documents/init", Handler: WorkflowExecutionHandler(svcCtx, "init")},
		rest.Route{Method: http.MethodPatch, Path: "/api/workflow-instances/:id/steps/:stepId/documents/selection", Handler: WorkflowExecutionHandler(svcCtx, "document-select")},
		rest.Route{Method: http.MethodPatch, Path: "/api/workflow-instances/:id/steps/:stepId/review/selection", Handler: WorkflowExecutionHandler(svcCtx, "review-select")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/documents/revoke", Handler: WorkflowExecutionHandler(svcCtx, "document-revoke")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/documents/publication", Handler: WorkflowExecutionHandler(svcCtx, "document-publication")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/documents/add", Handler: WorkflowExecutionHandler(svcCtx, "document-add")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/documents/register", Handler: WorkflowExecutionHandler(svcCtx, "document-register")},
		rest.Route{Method: http.MethodPost, Path: "/api/workflow-instances/:id/steps/:stepId/documents/confirm", Handler: WorkflowExecutionHandler(svcCtx, "document-confirm")},
		rest.Route{Method: http.MethodGet, Path: "/api/workflow-instances/:id/steps/:stepId/documents/content", Handler: WorkflowExecutionHandler(svcCtx, "document-content")},
		rest.Route{Method: http.MethodGet, Path: "/api/workflows", Handler: ListWorkflowsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/workflows/business-lines", Handler: ListWorkflowBusinessLinesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/workflows/form-fields", Handler: WorkflowFormFieldsHandler()},
		rest.Route{Method: http.MethodGet, Path: "/api/workflows/binding-targets", Handler: ListWorkflowBindingTargetsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workflows", Handler: CreateWorkflowHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/workflows/:id", Handler: GetWorkflowHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/workflows/:id", Handler: PutWorkflowHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/workflows/:id", Handler: DeleteWorkflowHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workflows/:id/publish", Handler: PublishWorkflowHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/user/workflow-favorites/:workflowId", Handler: SetWorkflowFavoriteHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/user/workflow-favorites/:workflowId", Handler: SetWorkflowFavoriteHandler(svcCtx, false)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-role-scopes", Handler: ListUserRoleScopesHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/user-role-scopes:batch", Handler: BatchPutUserRoleScopesHandler(svcCtx)},

		// ---- 需求发布看板（系统管理员 / 空间管理员） ----
		rest.Route{Method: http.MethodGet, Path: "/api/release-dashboard", Handler: GetReleaseDashboardHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/release-dashboard/days/:date/requirements", Handler: GetReleaseDashboardDayHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/release-dashboard/anomalies", Handler: GetReleaseDashboardAnomaliesHandler(svcCtx)},

		// ---- Frontend Lifecycle API (/api/*) ----
		rest.Route{Method: http.MethodGet, Path: "/api/global-search", Handler: GlobalSearchHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/navigation/capabilities", Handler: GetNavigationCapabilitiesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/navigation/favorites", Handler: ListNavigationFavoritesHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/navigation/favorites", Handler: PutNavigationFavoriteHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/navigation/favorites/:id", Handler: DeleteNavigationFavoriteHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/navigation/favorites/:id/touch", Handler: TouchNavigationFavoriteHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/spaces", Handler: ListSpacesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/spaces", Handler: CreateSpaceHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/spaces/:id", Handler: GetSpaceHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/spaces/:id", Handler: PatchSpaceHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/spaces/:id", Handler: DeleteSpaceHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/businesses", Handler: ListBusinessesHandler(svcCtx)},
		// 包含 space 的业务线层级树
		rest.Route{Method: http.MethodGet, Path: "/api/businesses-tree", Handler: ListBusinessesTreeHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/businesses/configurable", Handler: ListConfigurableBusinessesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/businesses", Handler: CreateBusinessHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/businesses/:id", Handler: GetBusinessHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/businesses/:id/delete-check", Handler: GetBusinessDeleteCheckHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/businesses/:id", Handler: PatchBusinessHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/businesses/:id", Handler: DeleteBusinessHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/businesses/:id/repositories", Handler: AddBusinessRepositoriesHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/businesses/:id/repositories/:repositoryId", Handler: DeleteBusinessRepositoryHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/businesses/:businessId/modules", Handler: ListBusinessModulesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/businesses/:businessId/modules", Handler: CreateBusinessModuleHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/businesses/:businessId/modules/:moduleId", Handler: PatchBusinessModuleHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/businesses/:businessId/modules/:moduleId/status", Handler: StatusBusinessModuleHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/businesses/:businessId/modules/:moduleId/status", Handler: StatusBusinessModuleHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/businesses/:businessId/modules/:moduleId", Handler: DeleteBusinessModuleHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/businesses/:businessId/modules/:moduleId/delete-check", Handler: CheckDeleteBusinessModuleHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects", Handler: ListLifecycleProjectsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/projects", Handler: CreateProjectHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/summary", Handler: GetProjectSummaryHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/statistics/metrics", Handler: ProjectStatisticsMetricsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/statistics/boards", Handler: ProjectStatisticsBoardsHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/projects/:id/statistics/boards", Handler: ProjectStatisticsBoardsHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/projects/:id/statistics/boards", Handler: ProjectStatisticsBoardsHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/projects/:id/statistics/boards/:boardId", Handler: ProjectStatisticsBoardsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id", Handler: GetProjectHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/projects/:id", Handler: PatchProjectHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/projects/:id", Handler: DeleteProjectHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/members", Handler: ListProjectMembersHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/collaboration-businesses", Handler: ProjectCollaborationHandler(svcCtx, "list")},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/stakeholder-analysis", Handler: ProjectStakeholderAnalysisHandler(svcCtx, "latest")},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/stakeholder-analysis/apply", Handler: ProjectStakeholderAnalysisHandler(svcCtx, "apply")},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/collaboration-businesses/:businessId/candidates", Handler: ProjectCollaborationHandler(svcCtx, "candidates")},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/collaboration-businesses/:businessId", Handler: ProjectCollaborationHandler(svcCtx, "add")},
		rest.Route{Method: http.MethodDelete, Path: "/api/projects/:id/collaboration-businesses/:businessId", Handler: ProjectCollaborationHandler(svcCtx, "delete")},
		rest.Route{Method: http.MethodPut, Path: "/api/projects/:id/collaboration-businesses/:businessId/roles/:roleKey", Handler: ProjectCollaborationHandler(svcCtx, "role")},
		rest.Route{Method: http.MethodDelete, Path: "/api/projects/:id/collaboration-businesses/:businessId/roles/:roleKey", Handler: ProjectCollaborationHandler(svcCtx, "delete-role")},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/members", Handler: AddProjectMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/projects/:id/members", Handler: PatchProjectMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/projects/:id/members/:userId", Handler: DeleteProjectMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/projects/:id/tags", Handler: PutProjectTagsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/related-projects", Handler: ListRelatedProjectsHandler(svcCtx)},
		// 服务于甘特图的项目排期
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:projectId/schedule", Handler: ListProjectScheduleHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/risks", Handler: ListProjectRisksHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/risks", Handler: CreateProjectRiskHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/projects/:id/risks/:riskId", Handler: DeleteProjectRiskHandler(svcCtx)},

		// ---- 菜单管理 ----
		rest.Route{Method: http.MethodGet, Path: "/api/menus", Handler: GetMenusHandler(svcCtx)},

		// ---- 用户组管理 ----
		rest.Route{Method: http.MethodGet, Path: "/api/user-groups", Handler: ListUserGroupsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/user-groups", Handler: CreateUserGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-groups/:id", Handler: GetUserGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/user-groups/:id", Handler: UpdateUserGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/user-groups/:id", Handler: DeleteUserGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-groups/:id/members", Handler: ListUserGroupMembersHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/user-groups/:id/members", Handler: AddUserGroupMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/user-groups/:id/members/:userId", Handler: RemoveUserGroupMemberHandler(svcCtx)},

		// ---- 权限管理 ----
		rest.Route{Method: http.MethodGet, Path: "/api/permission-groups", Handler: ListPermissionGroupsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/permission-groups", Handler: CreatePermissionGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/permission-groups/:id", Handler: GetPermissionGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/permission-groups/:id", Handler: UpdatePermissionGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/permission-groups/:id", Handler: DeletePermissionGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/permission-items", Handler: ListPermissionItemsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/permission-groups/:id/permissions", Handler: AddPermissionItemToGroupHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/permission-groups/:id/permissions/:permissionItemId", Handler: RemovePermissionItemFromGroupHandler(svcCtx)},

		// ---- 角色授权 ----
		rest.Route{Method: http.MethodGet, Path: "/api/role-assignments", Handler: ListRoleAssignmentsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/role-assignments", Handler: CreateRoleAssignmentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/role-assignments/:id", Handler: DeleteRoleAssignmentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/users/:id/roles", Handler: ListUserRoleAssignmentsHandler(svcCtx)},

		// ---- Frontend Lifecycle API (/api/*) ----
		rest.Route{Method: http.MethodGet, Path: "/api/skills", Handler: ListSkillsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/skills/:skill_id/content", Handler: GetSkillContentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user/skills", Handler: ListUserSkillsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirement-templates", Handler: ListLifecycleRequirementTemplatesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirement-templates/options", Handler: ListLifecycleRequirementTemplateOptionsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirement-templates", Handler: CreateLifecycleRequirementTemplateHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirement-templates/:id", Handler: GetLifecycleRequirementTemplateHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirement-templates/:id", Handler: PatchLifecycleRequirementTemplateHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirement-templates/:id", Handler: DeleteLifecycleRequirementTemplateHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-tools", Handler: ListVibeToolsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/vibe-tools/landscape", Handler: GetVibeToolsLandscapeHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/workbench/requirements", Handler: ListWorkbenchRequirementsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/workbench/my-requirements", Handler: ListWorkbenchMyRequirementsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workbench/work-items/query", Handler: QueryWorkbenchWorkItemsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workbench/work-items/counts", Handler: CountWorkbenchWorkItemsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workbench/board/query", Handler: QueryWorkbenchBoardHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workbench/work-items/:id/transition", Handler: TransitionWorkbenchBoardItemHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/announcements/banner", Handler: AnnouncementBannerHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/announcements/:id/banner-dismiss", Handler: DismissAnnouncementBannerHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/notifications", Handler: ListNotificationsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/notifications/summary", Handler: ListNotificationsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/notifications/unread-indicator", Handler: NotificationUnreadIndicatorHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/notifications/actions", Handler: NotificationActionsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/notifications/:id/attachments/:attachmentId", Handler: NotificationAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/notifications/:id/reports", Handler: NotificationReportsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/notifications/:id", Handler: GetNotificationHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/notifications/:id/replies", Handler: ReplyNotificationHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/workbench/mentions", Handler: ListWorkbenchMentionsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workbench/mentions/:commentId/read", Handler: MarkWorkbenchMentionReadHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/task-progress/comments/:commentId/feedback", Handler: PutTaskProgressFeedbackHandler(svcCtx)},
		// 工作台自定义分类（保存的筛选视图，个人私有）
		rest.Route{Method: http.MethodGet, Path: "/api/workbench/views", Handler: ListWorkbenchViewsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/workbench/views", Handler: CreateWorkbenchViewHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/workbench/views/:id", Handler: PatchWorkbenchViewHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/workbench/views/:id", Handler: DeleteWorkbenchViewHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements", Handler: ListLifecycleRequirementsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/summary", Handler: GetLifecycleRequirementsSummaryHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user/recent-selections", Handler: GetRecentRequirementLeadBusinessHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/my-nodes/weekly", Handler: GetMyNodesWeeklyHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/my-nodes/calendar", Handler: GetMyNodeCalendarHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/my-activity", Handler: GetMyActivityFeedHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements", Handler: CreateLifecycleRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/bulk", Handler: PatchLifecycleRequirementsBulkHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id", Handler: GetLifecycleRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/task-urges", Handler: ListRequirementTaskUrgesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/type-switch/preview", Handler: PreviewLifecycleRequirementTypeSwitchHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/type-switch", Handler: SwitchLifecycleRequirementTypeHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/interaction-policy", Handler: GetRequirementInteractionPolicyHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/requirements/:id/tags", Handler: PutRequirementTagsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/translation-orders", Handler: ListTranslationOrdersHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/requirements/:id/translation-orders/:orderId", Handler: LinkTranslationOrderHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirements/:id/translation-orders/:orderId", Handler: UnlinkTranslationOrderHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/lark-chats", Handler: CreateLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/lark-chats", Handler: GetLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/lark-chats", Handler: UnbindLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/lark-chats/bind", Handler: BindLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/lark-chats/bind", Handler: RebindLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/lark-chats/search", Handler: SearchLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/lark-chats/chat", Handler: GetLarkChatInfoHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/lark-chats/objects", Handler: LarkChatObjectsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/lark/documents/resolve", Handler: ResolveLarkDocumentTitleHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/lark-chats/members", Handler: SyncLarkChatMembersHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/lark-chats/repair", Handler: RepairLarkChatHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/members", Handler: ListRequirementMembersHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/members", Handler: AddRequirementMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/:id/members", Handler: PatchRequirementMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirements/:id/members/:userId", Handler: DeleteRequirementMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/documents", Handler: GetLifecycleRequirementDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/artifacts", Handler: UploadRequirementArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/artifacts/links", Handler: CreateRequirementArtifactLinkHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/artifacts", Handler: ListRequirementArtifactsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/artifacts/by-file/content", Handler: GetLifecycleRequirementArtifactContentByFileNameHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/artifacts/:artifactId/content", Handler: GetLifecycleRequirementArtifactContentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/:id/artifacts/:artifactId", Handler: PatchRequirementArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/artifacts/:artifactId/finalization", Handler: UpdateRequirementArtifactFinalizationHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirements/:id/artifacts/:artifactId", Handler: DeleteLifecycleRequirementArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirements/:id/documents/:documentId", Handler: DeleteLifecycleRequirementDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/task-management", Handler: GetLifecycleRequirementTaskManagementHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/node-schedules", Handler: GetLifecycleRequirementNodeSchedulesHandler(svcCtx)},
		// REQ-3774 C-2：SSE 断线时的兜底探针。返回四类协作数据各自的最后变更时刻，
		// 整个返回体不到 200 字节——它存在的意义就是便宜到可以每 30 秒问一次。
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/version", Handler: GetRequirementVersionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/users/:userId/schedule-busy-dates", Handler: GetUserScheduleBusyDatesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/cards/:cardId", Handler: GetLifecycleRequirementCardHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/cards/:cardId/member-progress", Handler: GetLifecycleRequirementCardMemberProgressHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/cards/:cardId/tasks", Handler: CreateLifecycleRequirementTaskHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/cards/:cardId/my-part/complete", Handler: CompleteLifecycleRequirementCardOwnPartHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/cards/:cardId/complete", Handler: CompleteLifecycleRequirementCardHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/:id/cards/:cardId/documents/:documentId", Handler: PatchLifecycleRequirementCardDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/tasks", Handler: CreateTaskHandler(svcCtx)},
		// ---- Requirement information review ----
		// ---- PD acceptance reports ----
		rest.Route{Method: http.MethodGet, Path: "/api/acceptance-work-items/:workItemId/report", Handler: GetAcceptanceReportHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/acceptance-work-items/:workItemId/report", Handler: SaveAcceptanceReportHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/acceptance-reports", Handler: ListRequirementAcceptanceReportsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/acceptance-review-context", Handler: GetAcceptanceReviewContextHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/acceptance-snapshots", Handler: ListAcceptanceSnapshotsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/acceptance-snapshots/:snapshotId", Handler: GetAcceptanceSnapshotHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/acceptance-snapshots/:snapshotId/attachments/:attachmentId/content", Handler: GetAcceptanceSnapshotAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/review-work-items/:workItemId", Handler: GetRequirementReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/review-work-items/:workItemId/retry", Handler: RetryRequirementReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/review-work-items/:workItemId/confirm", Handler: ConfirmRequirementReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/review-work-items/:workItemId/rounds", Handler: ListRequirementReviewRoundsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/review-work-items/:workItemId/rounds/:roundId", Handler: GetRequirementReviewRoundHandler(svcCtx)},
		// ---- Requirement PRD quality review ----
		rest.Route{Method: http.MethodGet, Path: "/api/quality-review-work-items/:workItemId", Handler: GetRequirementQualityReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/start", Handler: StartRequirementQualityReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/retry", Handler: RetryRequirementQualityReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/reselect", Handler: ReselectRequirementQualityReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/confirm-failure", Handler: ConfirmRequirementQualityFailureHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/confirm-all", Handler: ConfirmAllRequirementQualityIssuesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/quality-review-work-items/:workItemId/rounds/:roundId", Handler: GetRequirementQualityReviewRoundHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/findings/:findingId/apply", Handler: ApplyRequirementQualityIssueHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/findings/:findingId/manual-edit", Handler: SaveManualRequirementQualityIssueHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/findings/:findingId/confirm-external-edit", Handler: ConfirmExternalQualityIssueHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/findings/:findingId/not-applicable", Handler: NotApplicableRequirementQualityIssueHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/quality-review-work-items/:workItemId/lark/oauth/start", Handler: StartQualityReviewLarkOAuthHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/quality-review-work-items/:workItemId/lark/auth-status", Handler: GetQualityReviewLarkAuthStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/collaboration-assessment-work-items/:workItemId", Handler: GetCollaborationAssessmentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/collaboration-assessment-work-items/:workItemId/retry", Handler: RetryCollaborationAssessmentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/collaboration-assessment-work-items/:workItemId/confirm", Handler: ConfirmCollaborationAssessmentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/collaboration-assessment-work-items/:workItemId/confirm-manually", Handler: ConfirmFailedCollaborationManuallyHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/collaboration-assessment-work-items/:workItemId/cycles/:cycleId", Handler: GetCollaborationAssessmentCycleHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/tasks", Handler: ListTasksByWorkItemHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/tasks/:task_id", Handler: GetTaskHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/tasks/:task_id/status", Handler: UpdateLifecycleRequirementTaskStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/nexus/wikis", Handler: ListNexusWikisHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/nexus/wikis", Handler: CreateNexusWikiHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/nexus/wikis/:wikiId", Handler: DeleteNexusWikiHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/nexus/wikis/:wikiId/context-document", Handler: GetNexusContextDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/nexus/wikis/:wikiId/documents", Handler: ListNexusDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/nexus/wikis/:wikiId/document", Handler: GetNexusDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/nexus/wikis/:wikiId/materials", Handler: UploadNexusMaterialsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/nexus/wikis/:wikiId/users", Handler: ListNexusWikiUsersHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/nexus/wikis/:wikiId/permissions/users", Handler: GrantNexusWikiUsersHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/nexus/wikis/:wikiId/permissions/business-lines", Handler: GrantNexusWikiBusinessLinesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/nexus/users", Handler: SearchNexusUsersHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/nexus-mapping", Handler: GetProjectNexusMappingHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/projects/:id/nexus-mapping", Handler: PatchProjectNexusMappingHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/nexus-wiki:ensure", Handler: EnsureProjectNexusWikiHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/businesses/:id/nexus-wiki:ensure", Handler: EnsureBusinessNexusWikiHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/nexus/cli-login-token", Handler: CreateNexusCLILoginTokenHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/materials-export", Handler: ExportProjectMaterialsHandler(svcCtx)},
		// 2026-06-09 通用物料上传（无 :id）：富文本编辑器插图/插文件走这里，登录即可，不绑项目。
		// 老的 :id 版本保留，供需要"按项目归档物料"的旧接口继续用。
		// Dynamic attachments use the separate two-phase route so existing rich-text
		// and bug uploads remain immediately active.
		rest.Route{Method: http.MethodPost, Path: "/api/activity/attachments:pre-upload", Handler: UploadProjectMaterialStandaloneDraftHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/materials", Handler: UploadProjectMaterialStandaloneHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/projects/:id/materials", Handler: UploadProjectMaterialHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/:id", Handler: PatchLifecycleRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/requirements/:id/start", Handler: StartLifecycleRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/requirements/:id/terminate", Handler: TerminateLifecycleRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirements/:id", Handler: DeleteLifecycleRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/:id/cards/:cardId", Handler: PatchLifecycleRequirementCardHandler(svcCtx)},

		// ---- AI 助手结构化查询 ----
		rest.Route{Method: http.MethodPost, Path: "/api/query", Handler: AIQueryHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/batch", Handler: AIQueryBatchHandler(svcCtx)},

		// ---- 动态区（Moments）----
		rest.Route{Method: http.MethodGet, Path: "/api/activity/timeline", Handler: ListActivityTimelineHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/activity/comments", Handler: CreateActivityCommentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/activity/comments/:commentId", Handler: PatchActivityCommentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/activity/comments/:commentId", Handler: DeleteActivityCommentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/activity/topics", Handler: CreateActivityTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/activity/topics/:topicId", Handler: PatchActivityTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/activity/topics/:topicId", Handler: DeleteActivityTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/activity/items/:parentItemType/:itemId/replies", Handler: CreateActivityReplyHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/activity/items/:parentItemType/:itemId/collab-sync", Handler: SyncActivityCollabCommentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/activity/items/:parentItemType/:itemId/replies", Handler: ListActivityRepliesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/activity/attachments/:attachmentId/download-url", Handler: GetActivityAttachmentDownloadURLHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/activity/attachments/:attachmentId/content", Handler: GetActivityAttachmentContentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/activity/storage-objects/:storageObjectId", Handler: GetActivityStorageObjectStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/activity/replies/:replyId", Handler: PatchActivityReplyHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/activity/replies/:replyId", Handler: DeleteActivityReplyHandler(svcCtx)},

		// ---- 评论/备注 ----
		rest.Route{Method: http.MethodGet, Path: "/api/comments", Handler: ListCommentsV2Handler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/comments", Handler: CreateCommentV2Handler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/comments/:commentId", Handler: PatchCommentV2Handler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/comments/:commentId", Handler: DeleteCommentV2Handler(svcCtx)},

		// ----历史评论实现方式【废弃】
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/comments", Handler: ListCommentsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/comments", Handler: CreateCommentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/requirements/:id/comments/:commentId", Handler: PatchCommentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/requirements/:id/comments/:commentId", Handler: DeleteCommentHandler(svcCtx)},

		// ---- 网关配置管理 ----
		rest.Route{Method: http.MethodGet, Path: "/api/gateway/config", Handler: GetGatewayConfigHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/gateway/config", Handler: UpdateGatewayConfigHandler(svcCtx)},

		// ---- 卡片回滚与审计 ----
		rest.Route{Method: http.MethodPost, Path: "/api/requirements/:id/cards/:cardId/rollback", Handler: RollbackCardHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/cards/:cardId/rollback-preview", Handler: RollbackCardPreviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/requirements/:id/terminate-and-create", Handler: TerminateAndCreateRequirementHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/audit-logs", Handler: GetAuditLogsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/feedbacks", Handler: CreateFeedbackHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/feedbacks/:id/history", Handler: GetFeedbackHistoryHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/feedbacks/:id", Handler: GetFeedbackDetailHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/feedbacks/:id", Handler: SaveFeedbackDraftHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/feedbacks/:id", Handler: DeleteFeedbackHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/feedbacks/:id/actions", Handler: ExecuteFeedbackActionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/feedbacks/:id/links", Handler: ChangeFeedbackLinkHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/feedbacks/:id/bugs", Handler: CreateFeedbackBugHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/feedbacks/:id/links/:linkId", Handler: ChangeFeedbackLinkHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/admin/audit-logs", Handler: ListAdminAuditLogsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/admin/audit-logs/:id", Handler: GetAdminAuditLogHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/admin/activity/items/:parentItemType/:itemId/collab-reconcile", Handler: ReconcileActivityCollabHandler(svcCtx)},

		// ---- Skill 管理 ----
		rest.Route{Method: http.MethodGet, Path: "/api/spaces/:spaceId/skill-management/cards", Handler: ListSpaceSkillCardsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/spaces/:spaceId/skill-management/skills", Handler: ListSpaceSkillsHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/spaces/:spaceId/skill-management/skills", Handler: PatchSpaceSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/spaces/:spaceId/skill-management/skills/:skillId/visibility", Handler: PatchSpaceSkillVisibilityHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/spaces/:spaceId/skill-management/skills", Handler: CreateSpaceSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/spaces/:spaceId/skill-management/skills/import", Handler: ImportSpaceSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/spaces/:spaceId/skill-management/skills/upload", Handler: UploadSpaceSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/spaces/:spaceId/skill-management/skills/:skillId", Handler: GetSpaceSkillDetailHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/spaces/:spaceId/skill-management/skills/:skillId/favorite", Handler: SetSpaceSkillFavoriteHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/spaces/:spaceId/skill-management/skills/:skillId/favorite", Handler: SetSpaceSkillFavoriteHandler(svcCtx, false)},
		rest.Route{Method: http.MethodPatch, Path: "/api/spaces/:spaceId/skill-management/skills/:skillId/disable", Handler: DisableSpaceSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/spaces/:spaceId/skill-management/skills/:skillId", Handler: DeleteSpaceSkillHandler(svcCtx)},

		// ---- Skill 管理（全局，不关联空间） ----
		rest.Route{Method: http.MethodPut, Path: "/api/user/skill-favorites/:skillId", Handler: SetSkillFavoriteHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/user/skill-favorites/:skillId", Handler: SetSkillFavoriteHandler(svcCtx, false)},
		rest.Route{Method: http.MethodGet, Path: "/api/skill-management/cards", Handler: ListGlobalSkillCardsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/skill-management/skills", Handler: ListGlobalSkillsHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/skill-management/skills", Handler: PatchGlobalSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/skill-management/skills/:skillId/visibility", Handler: PatchGlobalSkillVisibilityHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/skill-management/skills", Handler: CreateGlobalSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/skill-management/skills/import", Handler: ImportGlobalSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/skill-management/skills/upload", Handler: UploadGlobalSkillHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/skill-management/skills/:skillId", Handler: GetGlobalSkillDetailHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/skill-management/skills/:skillId/favorite", Handler: SetGlobalSkillFavoriteHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/skill-management/skills/:skillId/favorite", Handler: SetGlobalSkillFavoriteHandler(svcCtx, false)},
		rest.Route{Method: http.MethodDelete, Path: "/api/skill-management/skills/:skillId", Handler: DeleteGlobalSkillHandler(svcCtx)},

		// ---- GitLab 连通性测试 ----
		rest.Route{Method: http.MethodPost, Path: "/api/gitlab/test-connection", Handler: GitLabTestConnectionHandler(svcCtx)},

		// ---- 项目知识库 ----
		rest.Route{Method: http.MethodPatch, Path: "/api/projects/:id/knowledge-source", Handler: SetKnowledgeSourceHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/knowledge-source", Handler: GetKnowledgeSourceHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/knowledge/overview", Handler: GetKnowledgeOverviewHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/knowledge/documents", Handler: ListKnowledgeDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/knowledge/documents/:docId", Handler: GetKnowledgeDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/knowledge/traces", Handler: ListKnowledgeTracesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/projects/:id/knowledge/traces/:traceId", Handler: GetKnowledgeTraceHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/knowledge-bases", Handler: ListKnowledgeBasesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/knowledge-bases", Handler: CreateKnowledgeBaseHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/knowledge-bases/:id", Handler: GetKnowledgeBaseHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/knowledge-bases/:id", Handler: PatchKnowledgeBaseHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/knowledge-bases/:id", Handler: DeleteKnowledgeBaseHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/knowledge-bases/:id/overview", Handler: GetKnowledgeBaseOverviewHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/knowledge-bases/:id/documents", Handler: ListKnowledgeBaseDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/knowledge-bases/:id/documents/:docId", Handler: GetKnowledgeBaseDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/projects/:id/knowledge-base", Handler: PatchProjectKnowledgeBaseHandler(svcCtx)},

		// ---- 协作(Topic)：频道 ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/rooms", Handler: ListTopicRoomsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/rooms", Handler: CreateTopicRoomHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/rooms/:roomId", Handler: GetTopicRoomHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/topic/rooms/:roomId", Handler: PatchTopicRoomHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/rooms/:roomId", Handler: DeleteTopicRoomHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/rooms/:roomId/pin", Handler: PinTopicRoomHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/rooms/:roomId/pin", Handler: PinTopicRoomHandler(svcCtx, false)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/rooms/:roomId/members", Handler: AddTopicMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/topic/rooms/:roomId/members/:agentId", Handler: PatchTopicMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/rooms/:roomId/members/:agentId", Handler: DeleteTopicMemberHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/rooms/:roomId/collaborators/candidates", Handler: SearchTopicCollaboratorCandidatesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/rooms/:roomId/collaborators", Handler: AddTopicCollaboratorHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/rooms/:roomId/collaborators/:userId", Handler: DeleteTopicCollaboratorHandler(svcCtx)},

		// ---- 协作(Topic)：话题 ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/rooms/:roomId/topics", Handler: ListTopicThreadsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/rooms/:roomId/topics", Handler: CreateTopicThreadHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId", Handler: GetTopicThreadHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/topic/topics/:topicId", Handler: PatchTopicThreadHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/topics/:topicId", Handler: DeleteTopicThreadHandler(svcCtx)},

		// ---- 协作(Topic)：需求工作站联动（Requirement × Topic MVP） ----
		rest.Route{Method: http.MethodPost, Path: "/api/topic/requirement-cards/workstation", Handler: EnsureRequirementWorkstationHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/requirement-cards/:nodeId/workstation", Handler: GetRequirementWorkstationLinkHandler(svcCtx)},

		// ---- 协作(Topic)：消息 / 编排 / 回灌 ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId/messages", Handler: ListTopicMessagesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/messages", Handler: SendTopicMessageHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/system-messages", Handler: AppendTopicSystemMessageHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/abort", Handler: AbortTopicTurnHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/messages/:messageId/thread", Handler: ListTopicThreadRepliesHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/messages/:messageId/reactions", Handler: ToggleTopicReactionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/turns/:roundId/agent", Handler: CreateTopicAgentPlaceholderHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/turns/:roundId/agent/:messageId/events", Handler: IngestTopicEventsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/turns/:roundId/plan", Handler: PublishTopicPlanHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/turns/:roundId/pause", Handler: PauseTopicRoundHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/turns/:roundId/complete", Handler: CompleteTopicRoundHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/turns/:roundId/next", Handler: NextTopicTurnsHandler(svcCtx)},

		// ---- 协作(Topic)：Autopilot 自治任务（Auto Mission） ----
		rest.Route{Method: http.MethodPost, Path: "/api/topic/missions", Handler: CreateTopicMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/missions/:missionId", Handler: GetTopicMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/missions/:missionId/events", Handler: ListTopicMissionEventsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/missions/:missionId/events", Handler: AppendTopicMissionEventsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/missions/:missionId/checkpoint", Handler: CheckpointTopicMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/missions/:missionId/finish", Handler: FinishTopicMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/missions/:missionId/kill", Handler: KillTopicMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/missions/:missionId/turn", Handler: BuildTopicMissionTurnHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/missions/:missionId/report", Handler: GetTopicMissionReportHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId/mission", Handler: GetTopicMissionByTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId/missions", Handler: ListTopicMissionsByTopicHandler(svcCtx)},

		// ---- 协作(Topic)：开发会话（DevSession，Mode A 元数据） ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId/dev-session", Handler: GetTopicDevSessionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/dev-session", Handler: EnsureTopicDevSessionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/dev-session/units", Handler: AddTopicDevUnitHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/dev/:devSessionId/units/:unitId/upsert", Handler: UpsertTopicDevUnitHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/dev/:devSessionId/units/:unitId/mode", Handler: SwitchTopicDevUnitModeHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/dev/:devSessionId/units/:unitId/status", Handler: SetTopicDevUnitStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/dev/:devSessionId/units/:unitId", Handler: RemoveTopicDevUnitHandler(svcCtx)},

		// ---- 协作(Topic)：文档 ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId/documents", Handler: ListTopicDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/rooms/:roomId/documents", Handler: ListRoomDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/documents", Handler: CreateTopicDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/topic/documents/:docId", Handler: PatchTopicDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/documents/:docId", Handler: DeleteTopicDocumentHandler(svcCtx)},

		// ---- 协作(Topic)：HTML 产物 ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/artifacts/by-topic/:topicId", Handler: ListTopicArtifactsByTopicHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/artifacts/by-room/:roomId", Handler: ListTopicArtifactsByRoomHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/artifacts/:artifactId", Handler: GetTopicArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/artifacts/:artifactId/source", Handler: GetTopicArtifactSourceHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/artifacts/:artifactId/versions", Handler: ListTopicArtifactVersionsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/topics/:topicId/artifacts", Handler: CreateTopicArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/topic/artifacts/:artifactId", Handler: PatchTopicArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/artifacts/:artifactId", Handler: DeleteTopicArtifactHandler(svcCtx)},

		// ---- 协作(Topic)：角色定义 ----
		rest.Route{Method: http.MethodGet, Path: "/api/topic/roles", Handler: ListTopicRolesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/topic/roles/:roleDefId", Handler: GetTopicRoleHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/roles", Handler: CreateTopicRoleHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/topic/roles/:roleDefId/fork", Handler: ForkTopicRoleHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/topic/roles/:roleDefId", Handler: PatchTopicRoleHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/topic/roles/:roleDefId", Handler: DeleteTopicRoleHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/knowledge-bases/:id/permissions/business-lines", Handler: GrantKnowledgeBaseBusinessLinesHandler(svcCtx)},

		// ---- 工作项 (Work Items) ----
		rest.Route{Method: http.MethodPost, Path: "/api/work-items", Handler: CreateWorkItemHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/work-items", Handler: ListWorkItemsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/work-items/:id", Handler: GetWorkItemHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/work-items/:id/urges", Handler: CreateTaskUrgeHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/work-items/:id/context", Handler: GetWorkItemContextHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/work-items/:id", Handler: PatchWorkItemHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/work-items/:id", Handler: DeleteWorkItemHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/work-items/:id/skills", Handler: GetWorkItemSkillsHandler(svcCtx)},

		// ---- 产品验收复核管理（管理身份由领域服务二次校验） ----
		rest.Route{Method: http.MethodGet, Path: "/api/product-acceptance-review/reviewers", Handler: ListAcceptanceReviewersHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/product-acceptance-review/testbench", Handler: GetAcceptanceTestBenchHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/product-acceptance-review/capabilities", Handler: GetAcceptanceCapabilitiesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/product-acceptance-review/runs/recoverable", Handler: ListRecoverableAcceptanceRunsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/product-acceptance-review/missed-schedules", Handler: ListMissedAcceptanceSchedulesHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/product-acceptance-review/missed-schedules/:id/handling", Handler: ResolveMissedAcceptanceScheduleHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/product-acceptance-review/diagnostics", Handler: ListAcceptanceDiagnosticsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/product-acceptance-review/manual", Handler: CreateManualAcceptanceReviewHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/product-acceptance-review/selections/:selectionId/assignee", Handler: OverrideAcceptanceAssigneeHandler(svcCtx)},
		// ---- 临时任务 (Missions) ----
		rest.Route{Method: http.MethodPost, Path: "/api/missions", Handler: CreateMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/missions", Handler: ListMissionsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/missions/:id", Handler: GetMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/missions/:id", Handler: PatchMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/missions/:id/acceptance", Handler: GetMissionAcceptanceHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/missions/:id/acceptance/result", Handler: SaveMissionAcceptanceResultHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/missions/:id/acceptance/history", Handler: ListMissionAcceptanceHistoryHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/missions/:id", Handler: DeleteMissionHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/missions/:id/tasks", Handler: CreateMissionTaskHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/missions/:id/artifacts", Handler: ListMissionArtifactsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/missions/:id/artifacts", Handler: UploadMissionArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/missions/:id/artifacts/links", Handler: CreateMissionArtifactLinkHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/missions/:id/artifacts/:artifactId/content", Handler: GetMissionArtifactContentHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/missions/:id/artifacts/:artifactId", Handler: PatchMissionArtifactHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/missions/:id/artifacts/:artifactId", Handler: DeleteMissionArtifactHandler(svcCtx)},

		// ---- Bug 管理 ----
		rest.Route{Method: http.MethodPost, Path: "/api/bugs", Handler: CreateBugHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/bugs", Handler: ListBugsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/bugs/summary", Handler: GetBugSummaryHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/bugs/:id", Handler: GetBugHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/bugs/:id", Handler: UpdateBugHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/bugs/:id/tags", Handler: PutBugTagsHandler(svcCtx)},
		rest.Route{Method: http.MethodPut, Path: "/api/bugs/:id/status", Handler: UpdateBugStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/bugs/:id", Handler: DeleteBugHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/bugs/:id/remind", Handler: RemindBugHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/bugs/:id/documents", Handler: ListBugDocumentsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/bugs/:id/documents", Handler: UploadBugDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/bugs/:id/documents/links", Handler: CreateBugDocumentLinkHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/bugs/:id/documents/:documentId/content", Handler: GetBugDocumentContentHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/bugs/:id/documents/:documentId", Handler: DeleteBugDocumentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/requirements/:id/bugs", Handler: ListRequirementBugsHandler(svcCtx)},

		// ---- 附件管理（通用） ----
		rest.Route{Method: http.MethodGet, Path: "/api/attachments", Handler: ListAttachmentsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/attachments", Handler: CreateAttachmentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/attachments/:id/content", Handler: GetAttachmentContentHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/attachments/:id/download-url", Handler: GetAttachmentDownloadURLHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/attachments/:id", Handler: DeleteAttachmentHandler(svcCtx)},

		// ---- 枚举配置（通用） ----
		rest.Route{Method: http.MethodGet, Path: "/api/enums", Handler: ListEnumsHandler(svcCtx)},

		// ---- 产物管理 ----
		// 个人 Webhook（REQ-3732）。挂在 outer 组，沿用平台登录态与权限中间件；
		// 范围由 logic 从 ctx 取当前用户，路由上不接受任何 scope 参数。
		// catalog 放在 :id 之前注册：否则 "catalog" 会被当成一个推送 id 去查。
		rest.Route{Method: http.MethodGet, Path: "/api/user-webhooks/catalog", Handler: GetUserWebhookCatalogHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-webhooks", Handler: ListUserWebhooksHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/user-webhooks", Handler: CreateUserWebhookHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-webhooks/:id", Handler: GetUserWebhookHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/user-webhooks/:id", Handler: PatchUserWebhookHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/user-webhooks/:id", Handler: DeleteUserWebhookHandler(svcCtx)},
		// 动作一律用**独立路径段**，不用 ":id:动作" 那种冒号后缀。
		//
		// 2026-09-15 实测踩到：go-zero 的路由把一个路径段整体当成参数，
		// ":id:resume" / ":id:test" / ":id:rotate-secret" 在它眼里是同一条路由，
		// 三条注册互相覆盖，同一个请求命中哪个 handler 是不确定的——
		// 实测 POST …:test 返回的是 webhook 本体，POST …:resume 反而返回投递记录。
		// 冒号后缀只有在"整段是字面量"时才安全（如 /api/agent/entities:resolve），
		// 参数后面跟冒号后缀不行。
		rest.Route{Method: http.MethodPost, Path: "/api/user-webhooks/:id/resume", Handler: ResumeUserWebhookHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/user-webhooks/:id/test", Handler: TestUserWebhookHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/user-webhooks/:id/rotate-secret", Handler: RotateUserWebhookSecretHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-webhooks/:id/deliveries", Handler: ListUserWebhookDeliveriesHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/user-webhooks/:id/deliveries/:deliveryId", Handler: GetUserWebhookDeliveryHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/user-webhooks/:id/deliveries/:deliveryId/replay", Handler: ReplayUserWebhookDeliveryHandler(svcCtx)},

		rest.Route{Method: http.MethodGet, Path: "/api/artifacts", Handler: ListArtifactsByWorkItemHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/artifacts/:artifact_id/content", Handler: GetArtifactContentOuterHandler(svcCtx)},

		// ---- 查询引擎 ----
		rest.Route{Method: http.MethodGet, Path: "/api/query/schema", Handler: GetQuerySchemaHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/query/options", Handler: GetQueryOptionsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/search", Handler: SearchQueryHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/groups", Handler: GroupsQueryHandler(svcCtx)},

		rest.Route{Method: http.MethodGet, Path: "/api/query/view-management", Handler: QueryViewManagementHandler(svcCtx, "catalog")},
		rest.Route{Method: http.MethodPost, Path: "/api/query/view-folders", Handler: QueryViewManagementHandler(svcCtx, "create-folder")},
		rest.Route{Method: http.MethodPatch, Path: "/api/query/view-folders/:id", Handler: QueryViewManagementHandler(svcCtx, "rename-folder")},
		rest.Route{Method: http.MethodDelete, Path: "/api/query/view-folders/:id", Handler: QueryViewManagementHandler(svcCtx, "delete-folder")},
		rest.Route{Method: http.MethodPost, Path: "/api/query/view-folders/:id/copy", Handler: QueryViewManagementHandler(svcCtx, "copy-folder")},
		rest.Route{Method: http.MethodPost, Path: "/api/query/view-favorites", Handler: QueryViewManagementHandler(svcCtx, "favorite")},
		rest.Route{Method: http.MethodPatch, Path: "/api/query/views/:id/settings", Handler: QueryViewManagementHandler(svcCtx, "settings")},
		rest.Route{Method: http.MethodPost, Path: "/api/query/views/:id/copy", Handler: QueryViewManagementHandler(svcCtx, "copy-view")},
		rest.Route{Method: http.MethodPost, Path: "/api/query/views", Handler: CreateQueryViewHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/query/views", Handler: ListQueryViewsHandler(svcCtx)},
		// 快捷筛选：更具体路径放在 /views/:id 之前，避免路由歧义
		rest.Route{Method: http.MethodGet, Path: "/api/query/views/:viewId/quick-filters", Handler: ListQueryViewQuickFiltersHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/views/:viewId/quick-filters", Handler: CreateQueryViewQuickFilterHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/views/:viewId/quick-filters/:id/duplicate", Handler: DuplicateQueryViewQuickFilterHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/query/views/:viewId/quick-filters/:id", Handler: GetQueryViewQuickFilterHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/query/views/:viewId/quick-filters/:id", Handler: PatchQueryViewQuickFilterHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/query/views/:viewId/quick-filters/:id", Handler: DeleteQueryViewQuickFilterHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/views/:viewId/save-as", Handler: SaveAsQueryViewHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/query/views/:id", Handler: GetQueryViewHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/query/views/:id", Handler: PatchQueryViewHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/query/views/:id", Handler: DeleteQueryViewHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/query/views/:id/pin", Handler: PinQueryViewHandler(svcCtx, true)},
		rest.Route{Method: http.MethodDelete, Path: "/api/query/views/:id/pin", Handler: PinQueryViewHandler(svcCtx, false)},

		// ---- 迭代管理（日历）----
		rest.Route{Method: http.MethodPost, Path: "/api/iteration-calendars/preview", Handler: PreviewIterationCalendarsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/iteration-calendars/batch", Handler: BatchCreateIterationCalendarsHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/iteration-calendars", Handler: ListIterationCalendarsHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/iteration-calendars/:iterationId", Handler: PatchIterationCalendarHandler(svcCtx)},

		// ---- 标签字典 ----
		rest.Route{Method: http.MethodGet, Path: "/api/tags", Handler: ListTagsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/tags", Handler: CreateTagHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/tags/:id", Handler: GetTagHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/tags/:id", Handler: PatchTagHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/tags/:id", Handler: DeleteTagHandler(svcCtx)},

		// ---- 迭代管理（Iteration CRUD）----
		rest.Route{Method: http.MethodGet, Path: "/api/iterations", Handler: ListIterationsHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/iterations", Handler: CreateIterationHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/iterations/:id", Handler: PatchIterationHandler(svcCtx)},
		rest.Route{Method: http.MethodDelete, Path: "/api/iterations/:id", Handler: DeleteIterationHandler(svcCtx)},

		// ---- Resource pool personnel snapshot sync (REQ-5211) ----
		rest.Route{Method: http.MethodPost, Path: "/api/resource-pool/sync-runs", Handler: ResourcePoolSyncTriggerHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/resource-pool/sync-runs/latest", Handler: ResourcePoolLatestSyncRunHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/resource-pool/sync-runs/:runId", Handler: ResourcePoolSyncRunStatusHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/resource-pool/people", Handler: ResourcePoolPeopleHandler(svcCtx)},
		rest.Route{Method: http.MethodPatch, Path: "/api/resource-pool/people/:userId", Handler: ResourcePoolPersonPatchHandler(svcCtx)},
		rest.Route{Method: http.MethodGet, Path: "/api/resource-pool/options", Handler: ResourcePoolOptionsHandler(svcCtx)},
	)))

	// Manual console batches can scan many candidates. Every transaction
	// retains its normal cancellation and lease fences within this timeout.
	server.AddRoutes(withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
		rest.Route{Method: http.MethodPost, Path: "/api/product-acceptance-review/testbench/actions", Handler: RunAcceptanceTestBenchHandler(svcCtx)},
		rest.Route{Method: http.MethodPost, Path: "/api/product-acceptance-review/runs/resume", Handler: ResumeAcceptanceRunHandler(svcCtx)},
	)), rest.WithTimeout(120*time.Second))

	// AI Skill 分析允许模型推理超过默认 30 秒；具体上游超时由 MetricsAI 配置控制。
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
			rest.Route{Method: http.MethodPost, Path: "/api/spaces/:spaceId/skill-management/skills/analyze", Handler: AnalyzeSkillHandler(svcCtx)},
			rest.Route{Method: http.MethodPost, Path: "/api/skill-management/skills/analyze", Handler: AnalyzeSkillHandler(svcCtx)},
		)),
		rest.WithTimeout(120*time.Second),
	)

	// 实时 SSE：长连必须避开 timeout 与 audit body 缓冲，仅挂 auth+permission。
	sseMw := func(next http.HandlerFunc) http.HandlerFunc {
		return authMw(permMw(next))
	}
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(sseMw,
			rest.Route{Method: http.MethodGet, Path: "/api/topic/topics/:topicId/stream", Handler: TopicStreamHandler(svcCtx)},
			rest.Route{Method: http.MethodPost, Path: "/api/metrics/diagnosis/stream", Handler: PostMetricsDiagnosisStreamHandler(svcCtx)},
			// REQ-3774 C-3：页面停着不动时，外部写入（别人或 Agent）的变更信号从这里推给浏览器。
			rest.Route{Method: http.MethodGet, Path: "/api/realtime/stream", Handler: RealtimeStreamHandler(svcCtx)},
		)),
		rest.WithTimeout(0),
	)

	// 用例管理平台（技术方案 §7）：combinedMw 之内再挂 case 域访问中间件——
	// 放量门禁（未放量 404）、对象级 extractor（含软删解析）、试点业务线校验（§4.0）。
	// 权限键由 permMw 的用例域映射承担（强制前缀表保证 GET 不吃 `/* GET` 白名单）。
	caseAccessMw := middleware.NewCaseAccessMiddleware(svcCtx)
	server.AddRoutes(
		withRouteMetrics("outer", rest.WithMiddleware(combinedMw,
			rest.WithMiddleware(caseAccessMw, caseManagementRoutes(svcCtx)...)...,
		)),
	)
}

// caseManagementRoutes 用例域全部 Web 路由（动作独立路径段，§7）。
func caseManagementRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		// 模块树
		{Method: http.MethodGet, Path: "/api/case-modules", Handler: CaseModuleListHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-modules", Handler: CaseModuleCreateHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/case-modules/:id", Handler: CaseModulePatchHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/case-modules/:id", Handler: CaseModuleDeleteHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-modules/:id/move", Handler: CaseModuleMoveHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-modules/:id/delete-check", Handler: CaseModuleDeleteCheckHandler(svcCtx)},
		// 用例集
		{Method: http.MethodGet, Path: "/api/case-sets", Handler: CaseSetListHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets", Handler: CaseSetCreateHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id", Handler: CaseSetGetHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/case-sets/:id", Handler: CaseSetPatchHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/case-sets/:id", Handler: CaseSetDeleteHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/move", Handler: CaseSetMoveHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/archive", Handler: CaseSetArchiveHandler(svcCtx, true)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/unarchive", Handler: CaseSetArchiveHandler(svcCtx, false)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/restore", Handler: CaseSetRestoreHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/unblock", Handler: CaseSetUnblockHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/link-requirement", Handler: CaseSetLinkRequirementHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/graph", Handler: CaseGraphHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/changes", Handler: CaseSetChangesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/publish", Handler: CaseSetPublishHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/versions", Handler: CaseSetVersionsHandler(svcCtx)},
		// md 真源集合（§21.5）：脑图编辑保存与回滚，都追加新版本。
		{Method: http.MethodPost, Path: "/api/case-sets/:id/markdown/ops", Handler: CaseMarkdownOpsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/markdown/rollback", Handler: CaseMarkdownRollbackHandler(svcCtx)},
		// 评审结论（2026-11-25）：不改正文、不出版本，记下谁对哪个版本给了通过 / 需修改。
		{Method: http.MethodPost, Path: "/api/case-sets/:id/markdown/review", Handler: CaseMarkdownReviewHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/markdown/reviews", Handler: CaseMarkdownReviewsHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/markdown/content", Handler: CaseMarkdownContentHandler(svcCtx)},
		{Method: http.MethodPut, Path: "/api/case-sets/:id/markdown/content", Handler: CaseMarkdownReplaceHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/markdown/xmind", Handler: CaseMarkdownDownloadXMindHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-sets/:id/markdown/draft", Handler: CaseMarkdownDraftGetHandler(svcCtx)},
		{Method: http.MethodPut, Path: "/api/case-sets/:id/markdown/draft", Handler: CaseMarkdownDraftPutHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/case-sets/:id/markdown/draft", Handler: CaseMarkdownDraftDeleteHandler(svcCtx)},
		// 草稿与提交
		{Method: http.MethodGet, Path: "/api/case-sets/:id/draft", Handler: CaseDraftGetHandler(svcCtx)},
		{Method: http.MethodPut, Path: "/api/case-sets/:id/draft", Handler: CaseDraftPutHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/case-sets/:id/draft", Handler: CaseDraftDeleteHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/draft/merge", Handler: CaseDraftMergeHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-sets/:id/draft/commit", Handler: CaseDraftCommitHandler(svcCtx)},
		// 用例
		{Method: http.MethodGet, Path: "/api/cases", Handler: CaseBatchGetHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/cases/:id", Handler: CaseGetHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/cases/:id/versions", Handler: CaseVersionsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/cases/:id/rollback", Handler: CaseRollbackHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/cases/:id/move", Handler: CaseMoveHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/cases/:id/restore", Handler: CaseRestoreHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/cases/:id/deprecate", Handler: CaseLifecycleHandler(svcCtx, "DEPRECATED")},
		{Method: http.MethodPost, Path: "/api/cases/:id/reactivate", Handler: CaseLifecycleHandler(svcCtx, "ACTIVE")},
		// 分组
		{Method: http.MethodGet, Path: "/api/case-groups/:id/delete-check", Handler: CaseGroupDeleteCheckHandler(svcCtx)},
		// 既有分组改名 / 删除（2026-11-25）：立即生效的结构操作，不进草稿。
		{Method: http.MethodPatch, Path: "/api/case-groups/:id", Handler: CaseGroupPatchHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/case-groups/:id", Handler: CaseGroupDeleteHandler(svcCtx)},
		// 提案（批次二 A）
		{Method: http.MethodGet, Path: "/api/case-sets/:id/proposals", Handler: CaseProposalListHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-proposals/:id", Handler: CaseProposalDetailHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-proposals/:id/accept", Handler: CaseProposalAcceptHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-proposals/:id/reject", Handler: CaseProposalRejectHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-proposals/:id/items/:idx/revert", Handler: CaseProposalItemRevertHandler(svcCtx)},
		// 回收站 / 转化 / 导入
		{Method: http.MethodGet, Path: "/api/case-recycle", Handler: CaseRecycleHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-converts/preview", Handler: CaseConvertPreviewHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-converts/commit", Handler: CaseConvertCommitHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-imports", Handler: CaseImportCreateHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-imports/:id", Handler: CaseImportGetHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-imports/:id/preview", Handler: CaseImportPreviewHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-imports/:id/confirm", Handler: CaseImportConfirmHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-imports/:id/revert", Handler: CaseImportRevertHandler(svcCtx)},
		// 用例文档（md 真源，§21）：集合级 POST=导入/推送（脚本带 Bearer 巡检凭证走同一链）；对象段 uuid 或 doc_key 均可
		// md 真源集合（§21）：推送脚本 / 导入弹窗走 POST；下载脚本按 doc_key 取原文（路径段 uuid 或 doc_key）。
		{Method: http.MethodPost, Path: "/api/case-docs", Handler: CaseMarkdownImportHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-docs/:id/download-markdown", Handler: CaseMarkdownDownloadHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-docs/:id/cases", Handler: CaseMarkdownCasesHandler(svcCtx)},
		// 同步状态（批次三启用 worker；只读口先行）
		{Method: http.MethodGet, Path: "/api/case-sets/:id/sync-state", Handler: CaseSyncStateHandler(svcCtx)},
		// 导出（批次二 A，MD）
		{Method: http.MethodPost, Path: "/api/case-sets/:id/exports", Handler: CaseExportCreateHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-exports/:id", Handler: CaseExportGetHandler(svcCtx)},
		// 评审（批次二 A）
		{Method: http.MethodGet, Path: "/api/case-sets/:id/reviews", Handler: CaseReviewListBySetHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-reviews", Handler: CaseReviewCreateHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-reviews/:id", Handler: CaseReviewGetHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-reviews/:id/comments", Handler: CaseReviewCommentsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-reviews/:id/comments", Handler: CaseReviewCommentHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-reviews/:id/marks", Handler: CaseReviewMarkHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-reviews/:id/close", Handler: CaseReviewCloseHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-reviews/:id/withdraw", Handler: CaseReviewWithdrawHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-reviews/:id/participants/:userId/done", Handler: CaseReviewParticipantDoneHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/case-reviews/:id/participants", Handler: CaseReviewParticipantsPatchHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-reviews/:id/summary", Handler: CaseReviewSummaryHandler(svcCtx)},
		// 配置（CASE_CONFIG）
		{Method: http.MethodGet, Path: "/api/case-tags", Handler: CaseTagListHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-tags", Handler: CaseTagCreateHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/case-tags/:id", Handler: CaseTagPatchHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-tags/:id/disable", Handler: CaseTagDisableHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-tags/:id/merge", Handler: CaseTagMergeHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-tags/:id/approve", Handler: CaseTagApproveHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-field-defs", Handler: CaseFieldDefListHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/case-field-defs", Handler: CaseFieldDefCreateHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/case-field-defs/:id", Handler: CaseFieldDefPatchHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/case-field-defs/:id", Handler: CaseFieldDefDeleteHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/case-business-settings/:businessId", Handler: CaseBusinessSettingsGetHandler(svcCtx)},
		{Method: http.MethodPut, Path: "/api/case-business-settings/:businessId", Handler: CaseBusinessSettingsPutHandler(svcCtx)},
	}
}

func contextBackfillAdminRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodPost, Path: "/api/admin/context/backfill-jobs", Handler: CreateContextBackfillJobHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/admin/context/backfill-jobs", Handler: ListContextBackfillJobsHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/admin/context/backfill-jobs/:id", Handler: GetContextBackfillJobHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/admin/context/file-failures", Handler: ListContextFileFailuresHandler(svcCtx)},
	}
}

func contextManualConsumeAdminRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodPost, Path: "/api/admin/context/consume", Handler: ContextManualConsumeHandler(svcCtx)},
	}
}

// agentMCPRoutes is the complete permission mapping catalog for Agent-prefixed
// APIs. Registration is split below: Context V1/V2 are HTTP-first read APIs
// using the ordinary platform user session plus the Agent permission scope,
// while the existing private Agent routes retain user-auth -> service-auth ->
// permission. Neither chain uses the generic asynchronous audit middleware
// because the Context routes are read-only and Agent writes persist their final
// action audit explicitly. MCP readiness intentionally uses only
// agentMCPUserAuthenticatedRoutes so an HTTP-first Context seed cannot make the
// existing MCP service unhealthy.
func agentMCPRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	routes := append([]rest.Route(nil), contextRoutes(svcCtx)...)
	return append(routes, agentMCPUserAuthenticatedRoutes(svcCtx)...)
}

func contextRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	routes := append([]rest.Route(nil), contextV1Routes(svcCtx)...)
	return append(routes, contextV2Routes(svcCtx)...)
}

func contextV1Routes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodPost, Path: "/api/agent/context/v1/browse", Handler: BrowseContextV1Handler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/context/v1/read", Handler: ReadContextV1Handler(svcCtx)},
	}
}

func contextV2Routes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		{Method: http.MethodPost, Path: "/api/agent/context/v2/search", Handler: SearchContextV2Handler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/context/v2/read", Handler: ReadContextV2Handler(svcCtx)},
	}
}

func agentMCPUserAuthenticatedRoutes(svcCtx *svc.ServiceContext) []rest.Route {
	return []rest.Route{
		// 用例管理（§8）：save 直写/提案；get 已发布/working；写请求幂等查询；字段规则。
		{Method: http.MethodGet, Path: "/api/agent/case-sets", Handler: caseAgentScoped(svcCtx, CaseSetListHandler(svcCtx))},
		{Method: http.MethodGet, Path: "/api/agent/case-sets/:id/markdown/content", Handler: caseAgentScoped(svcCtx, CaseMarkdownContentHandler(svcCtx))},
		{Method: http.MethodPost, Path: "/api/agent/case-docs", Handler: caseAgentCommand(svcCtx, "case_markdown.import")},
		{Method: http.MethodGet, Path: "/api/agent/case-sets/:id/reviews", Handler: caseAgentScoped(svcCtx, CaseReviewListBySetHandler(svcCtx))},
		{Method: http.MethodGet, Path: "/api/agent/case-reviews/:id", Handler: caseAgentScoped(svcCtx, CaseReviewGetHandler(svcCtx))},
		{Method: http.MethodPost, Path: "/api/agent/case-reviews", Handler: caseAgentCommand(svcCtx, "case_review.create")},
		{Method: http.MethodPost, Path: "/api/agent/case-reviews/:id/marks", Handler: caseAgentCommand(svcCtx, "case_review.mark")},
		{Method: http.MethodPost, Path: "/api/agent/case-reviews/:id/close", Handler: caseAgentCommand(svcCtx, "case_review.close")},
		{Method: http.MethodPost, Path: "/api/agent/case-reviews/:id/participants/:userId/done", Handler: caseAgentCommand(svcCtx, "case_review.done")},
		{Method: http.MethodPost, Path: "/api/agent/case-reviews/:id/comments", Handler: caseAgentCommand(svcCtx, "case_review.comment")},
		{Method: http.MethodGet, Path: "/api/agent/case-reviews/:id/comments", Handler: caseAgentScoped(svcCtx, CaseReviewCommentsHandler(svcCtx))},
		{Method: http.MethodPost, Path: "/api/agent/case-sets/:id/move", Handler: caseAgentCommand(svcCtx, "case_set.move")},
		{Method: http.MethodPost, Path: "/api/agent/case-sets/:id/delete", Handler: caseAgentCommand(svcCtx, "case_set.delete")},
		{Method: http.MethodPost, Path: "/api/agent/case-sets/:id/publish", Handler: caseAgentCommand(svcCtx, "case_set.publish")},
		{Method: http.MethodPost, Path: "/api/agent/case-sets/:id/archive", Handler: caseAgentCommand(svcCtx, "case_set.archive")},
		{Method: http.MethodPost, Path: "/api/agent/case-sets/:id/unarchive", Handler: caseAgentCommand(svcCtx, "case_set.unarchive")},
		// save 精确路径必须先于 case-sets/:id 通配注册。
		{Method: http.MethodPost, Path: "/api/agent/case-sets/save", Handler: AgentCaseSetSaveHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/case-sets/:id", Handler: AgentCaseSetGetHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/case-write-requests/:requestId", Handler: AgentCaseWriteRequestGetHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/case-field-rules", Handler: AgentCaseFieldRulesHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/feedbacks/:id", Handler: GetAgentFeedbackHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks:search", Handler: SearchAgentFeedbacksHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/work-items/:ownerId/artifacts", Handler: SaveAgentArtifactHandler(svcCtx, "work_item", "create_text")},
		{Method: http.MethodPost, Path: "/api/agent/work-items/:ownerId/artifacts/links", Handler: SaveAgentArtifactHandler(svcCtx, "work_item", "create_link")},
		{Method: http.MethodPatch, Path: "/api/agent/work-items/:ownerId/artifacts/:artifactId", Handler: SaveAgentArtifactHandler(svcCtx, "work_item", "update")},
		{Method: http.MethodPost, Path: "/api/agent/work-items/:ownerId/artifacts/:artifactId/finalization", Handler: SaveAgentArtifactHandler(svcCtx, "work_item", "finalize")},
		{Method: http.MethodPost, Path: "/api/agent/missions/:ownerId/artifacts", Handler: SaveAgentArtifactHandler(svcCtx, "mission", "create_text")},
		{Method: http.MethodPost, Path: "/api/agent/missions/:ownerId/artifacts/links", Handler: SaveAgentArtifactHandler(svcCtx, "mission", "create_link")},
		{Method: http.MethodPatch, Path: "/api/agent/missions/:ownerId/artifacts/:artifactId", Handler: SaveAgentArtifactHandler(svcCtx, "mission", "update")},
		{Method: http.MethodPost, Path: "/api/agent/missions/:ownerId/artifacts/:artifactId/finalization", Handler: SaveAgentArtifactHandler(svcCtx, "mission", "finalize")},
		{Method: http.MethodPost, Path: "/api/agent/bugs/:ownerId/documents/links", Handler: SaveAgentArtifactHandler(svcCtx, "bug", "create_link")},
		{Method: http.MethodGet, Path: "/api/agent/bugs/:ownerId/documents/:documentId", Handler: GetNativeAgentDocumentHandler(svcCtx, "bug")},
		{Method: http.MethodGet, Path: "/api/agent/projects/:ownerId/materials/:documentId", Handler: GetNativeAgentDocumentHandler(svcCtx, "project")},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks", Handler: WriteAgentFeedbackHandler(svcCtx, "create")},
		{Method: http.MethodPatch, Path: "/api/agent/feedbacks/:id/draft", Handler: WriteAgentFeedbackHandler(svcCtx, "save")},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks/:id/delete", Handler: WriteAgentFeedbackHandler(svcCtx, "delete")},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks/:id/actions", Handler: WriteAgentFeedbackHandler(svcCtx, "act")},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks/:id/links", Handler: WriteAgentFeedbackHandler(svcCtx, "link")},
		{Method: http.MethodDelete, Path: "/api/agent/feedbacks/:id/links/:linkId", Handler: WriteAgentFeedbackHandler(svcCtx, "unlink")},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks/:id/bugs", Handler: WriteAgentFeedbackHandler(svcCtx, "create_bug")},
		{Method: http.MethodPost, Path: "/api/agent/feedbacks/:id/requirements", Handler: WriteAgentFeedbackHandler(svcCtx, "create_requirement")},
		{Method: http.MethodPost, Path: "/api/agent/iteration-calendars:preview", Handler: PreviewAgentIterationCalendarHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/iterations", Handler: SaveAgentIterationHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/agent/iterations/:id", Handler: SaveAgentIterationHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/iteration-calendars:batch", Handler: SaveAgentIterationHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/nodes/:nodeId/rollback", Handler: AgentNodeActionHandler(svcCtx, "rollback")},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/nodes/:nodeId/own-part", Handler: AgentNodeActionHandler(svcCtx, "complete_own_part")},
		{Method: http.MethodPatch, Path: "/api/agent/iteration-calendars/:id", Handler: SaveAgentIterationCalendarHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/topic/rooms", Handler: AgentTopicReadHandler(svcCtx, "rooms", false)},
		{Method: http.MethodGet, Path: "/api/agent/topic/rooms/:roomId/topics", Handler: AgentTopicReadHandler(svcCtx, "topics", false)},
		{Method: http.MethodGet, Path: "/api/agent/topic/topics/:topicId/messages", Handler: AgentTopicReadHandler(svcCtx, "messages", false)},
		{Method: http.MethodGet, Path: "/api/agent/topic/topics/:topicId/documents", Handler: AgentTopicReadHandler(svcCtx, "documents", false)},
		{Method: http.MethodGet, Path: "/api/agent/topic/topics/:topicId/artifacts", Handler: AgentTopicReadHandler(svcCtx, "artifacts", false)},
		{Method: http.MethodGet, Path: "/api/agent/topic/topics/:topicId", Handler: AgentTopicReadHandler(svcCtx, "topics", true)},
		{Method: http.MethodGet, Path: "/api/agent/topic/documents/:id", Handler: AgentTopicReadHandler(svcCtx, "documents", true)},
		{Method: http.MethodGet, Path: "/api/agent/topic/artifacts/:id", Handler: AgentTopicReadHandler(svcCtx, "artifacts", true)},
		{Method: http.MethodPost, Path: "/api/agent/topic/rooms/:roomId/topics", Handler: AgentTopicWriteHandler(svcCtx, "topic")},
		{Method: http.MethodPatch, Path: "/api/agent/topic/topics/:topicId", Handler: AgentTopicWriteHandler(svcCtx, "topic")},
		{Method: http.MethodPost, Path: "/api/agent/topic/topics/:topicId/documents", Handler: AgentTopicWriteHandler(svcCtx, "document")},
		{Method: http.MethodPatch, Path: "/api/agent/topic/documents/:id", Handler: AgentTopicWriteHandler(svcCtx, "document")},
		{Method: http.MethodPost, Path: "/api/agent/topic/topics/:topicId/discussions", Handler: AgentTopicWriteHandler(svcCtx, "message")},
		{Method: http.MethodPost, Path: "/api/agent/releases:query", Handler: QueryAgentReleasesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/workload:query", Handler: QueryAgentWorkloadHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/missions:search", Handler: SearchAgentMissionsHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/missions/:id", Handler: GetAgentMissionHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/missions", Handler: WriteAgentMissionHandler(svcCtx, "create")},
		{Method: http.MethodPatch, Path: "/api/agent/missions/:id", Handler: WriteAgentMissionHandler(svcCtx, "update")},
		{Method: http.MethodDelete, Path: "/api/agent/missions/:id", Handler: WriteAgentMissionHandler(svcCtx, "delete")},
		{Method: http.MethodGet, Path: "/api/agent/artifacts/:artifactId", Handler: GetAgentArtifactHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/work-items/:workItemId/artifact-uploads:prepare", Handler: PrepareAgentArtifactUploadHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/missions/:ownerId/artifact-uploads:prepare", Handler: PrepareAgentArtifactTargetUploadHandler(svcCtx, "mission")},
		{Method: http.MethodPost, Path: "/api/agent/missions/:ownerId/artifact-uploads/:uploadId:complete", Handler: CompleteAgentArtifactTargetUploadHandler(svcCtx, "mission")},
		{Method: http.MethodPost, Path: "/api/agent/bugs/:ownerId/artifact-uploads:prepare", Handler: PrepareAgentArtifactTargetUploadHandler(svcCtx, "bug")},
		{Method: http.MethodPost, Path: "/api/agent/bugs/:ownerId/artifact-uploads/:uploadId:complete", Handler: CompleteAgentArtifactTargetUploadHandler(svcCtx, "bug")},
		{Method: http.MethodPost, Path: "/api/agent/projects/:ownerId/artifact-uploads:prepare", Handler: PrepareAgentArtifactTargetUploadHandler(svcCtx, "project")},
		{Method: http.MethodPost, Path: "/api/agent/projects/:ownerId/artifact-uploads/:uploadId:complete", Handler: CompleteAgentArtifactTargetUploadHandler(svcCtx, "project")},
		{Method: http.MethodPost, Path: "/api/agent/artifact-uploads/:uploadId:complete", Handler: CompleteAgentArtifactUploadHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/requirements/:id/context", Handler: GetAgentRequirementContextHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/entities:resolve", Handler: ResolveAgentEntitiesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/users:search", Handler: SearchAgentUsersHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirement-nodes:search", Handler: SearchAgentRequirementNodesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/work-items:search", Handler: SearchAgentWorkItemsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/audit-logs:search", Handler: SearchAgentAuditLogsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/enums:search", Handler: ListAgentEnumsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/iterations:search", Handler: ListAgentIterationsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirement-artifacts:search", Handler: ListAgentRequirementArtifactsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/lark-document-blocks:search", Handler: ListAgentLarkDocumentBlocksHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/lark-spreadsheet-sheets:search", Handler: ListAgentLarkSpreadsheetSheetsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/lark-spreadsheet-values:search", Handler: ReadAgentLarkSpreadsheetValuesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/lark-bitable-records:search", Handler: SearchAgentLarkBitableRecordsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/lark-wiki-nodes:get", Handler: GetAgentLarkWikiNodeHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/bugs:search", Handler: SearchAgentBugsHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/bugs/batches/:id", Handler: GetAgentBugBatchHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/requirements/batches/:id", Handler: GetAgentRequirementBatchHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/bugs/remind-candidates:search", Handler: ListAgentBugRemindCandidatesHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/bugs/:id", Handler: GetAgentBugHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/projects:search", Handler: SearchAgentProjectsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/projects", Handler: CreateAgentProjectHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/agent/projects/:id", Handler: UpdateAgentProjectHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/projects/:id/requirements:link", Handler: LinkAgentProjectRequirementsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/templates:search", Handler: ListAgentTemplatesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/spaces:search", Handler: ListAgentSpacesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/businesses:search", Handler: ListAgentBusinessesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements:search", Handler: SearchAgentRequirementsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements", Handler: CreateAgentRequirementHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements:batch", Handler: CreateAgentRequirementBatchHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/agent/requirements/:id", Handler: UpdateAgentRequirementHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:ownerId/documents/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "requirement", "document", false)},
		{Method: http.MethodGet, Path: "/api/agent/requirements/:ownerId/documents/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "requirement", "document", true)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:ownerId/artifacts/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "requirement", "artifact", false)},
		{Method: http.MethodGet, Path: "/api/agent/requirements/:ownerId/artifacts/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "requirement", "artifact", true)},
		{Method: http.MethodPost, Path: "/api/agent/missions/:ownerId/artifacts/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "mission", "artifact", false)},
		{Method: http.MethodGet, Path: "/api/agent/missions/:ownerId/artifacts/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "mission", "artifact", true)},
		{Method: http.MethodPost, Path: "/api/agent/bugs/:ownerId/documents/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "bug", "document", false)},
		{Method: http.MethodGet, Path: "/api/agent/bugs/:ownerId/documents/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "bug", "document", true)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:ownerId/attachments/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "requirement", "attachment", false)},
		{Method: http.MethodGet, Path: "/api/agent/requirements/:ownerId/attachments/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "requirement", "attachment", true)},
		{Method: http.MethodPost, Path: "/api/agent/projects/:ownerId/attachments/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "project", "attachment", false)},
		{Method: http.MethodGet, Path: "/api/agent/projects/:ownerId/attachments/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "project", "attachment", true)},
		{Method: http.MethodPost, Path: "/api/agent/bugs/:ownerId/attachments/:childId/remove", Handler: agentChildRemoveHandler(svcCtx, "bug", "attachment", false)},
		{Method: http.MethodGet, Path: "/api/agent/bugs/:ownerId/attachments/:childId/remove-preview", Handler: agentChildRemoveHandler(svcCtx, "bug", "attachment", true)},
		{Method: http.MethodGet, Path: "/api/agent/projects/:id/delete-preview", Handler: agentPageDeletePreview(svcCtx, "project")},
		{Method: http.MethodDelete, Path: "/api/agent/projects/:id", Handler: agentPageDelete(svcCtx, "project")},
		{Method: http.MethodGet, Path: "/api/agent/bugs/:id/delete-preview", Handler: agentPageDeletePreview(svcCtx, "bug")},
		{Method: http.MethodDelete, Path: "/api/agent/bugs/:id", Handler: agentPageDelete(svcCtx, "bug")},
		{Method: http.MethodDelete, Path: "/api/agent/requirements/:id", Handler: deleteAgentRequirementHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/type-switch", Handler: switchAgentRequirementTypeHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/requirements/:id/type-switch/preview", Handler: agentRequirementSwitchPreviewHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/nodes:assign", Handler: AssignAgentNodesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/work-items", Handler: CreateAgentWorkItemHandler(svcCtx)},
		{Method: http.MethodDelete, Path: "/api/agent/work-items/:id", Handler: DeleteAgentWorkItemHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/bugs", Handler: CreateAgentBugHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/bugs:batch", Handler: CreateAgentBugBatchHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/comments:search", Handler: SearchAgentCommentsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/activity:list", Handler: ListAgentActivityHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/activity/attachments/:attachmentId/download-url", Handler: GetAgentActivityAttachmentURLHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/activity/items", Handler: SaveAgentActivityHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/images:upload", Handler: UploadAgentImageHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/comments", Handler: SaveAgentCommentHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/agent/bugs/:id", Handler: UpdateAgentBugHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/bugs/:id/remind", Handler: RemindAgentBugHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/api/agent/work-items/:id", Handler: UpdateAgentWorkItemHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/nodes/:nodeId:complete", Handler: CompleteAgentNodeHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/stages:advance", Handler: AdvanceAgentStageHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/requirements/:id/gates/:nodeId:pass", Handler: PassAgentGateHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/actions/:actionId/result", Handler: GetAgentActionResultHandler(svcCtx)},
		// REQ-3774 G-1：Agent 读能力补齐第一批。三条都只读，挂 codrive:read。
		{Method: http.MethodGet, Path: "/api/agent/work-items/:id", Handler: GetAgentWorkItemHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/projects/:id", Handler: GetAgentProjectHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/missions/:id/acceptance/result", Handler: SaveAgentMissionResultHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/missions/:id/acceptance/actions", Handler: ActAgentMissionHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/lark-chats", Handler: GetAgentLarkChatHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/abee-daily-summaries", Handler: GetAgentAbeeDailySummariesHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/abee-todos", Handler: GetAgentAbeeTodosHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/lark-chats", Handler: SaveAgentLarkChatHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/workbench/board:query", Handler: QueryAgentWorkbenchBoardHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/api/agent/workbench/mentions", Handler: ListAgentWorkbenchMentionsHandler(svcCtx)},
		// REQ-3774 E：需求审查读与处理。act 的路径末段是 "<workItemId>:act"，
		// 与 nodes/:nodeId:complete 同族的既有形状。
		{Method: http.MethodGet, Path: "/api/agent/reviews/:workItemId", Handler: GetAgentReviewHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/reviews/:workItemId:act", Handler: ActOnAgentReviewHandler(svcCtx)},
		// REQ-3774 F：按保存视图拉列表（晨会看板）。两条都只读。
		{Method: http.MethodPost, Path: "/api/agent/query-views:search", Handler: SearchAgentViewsHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/query-views/:id:run", Handler: RunAgentViewHandler(svcCtx)},
		// REQ-3774 G-2：任务执行记录与统一排期查询，两条都只读。
		{Method: http.MethodPost, Path: "/api/agent/tasks:search", Handler: SearchAgentTasksHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/api/agent/schedules:query", Handler: QueryAgentSchedulesHandler(svcCtx)},
	}
}

func composeOuterRouteMiddlewares(
	authMw rest.Middleware,
	agentUserAuthMw rest.Middleware,
	permMw rest.Middleware,
	agentPermMw rest.Middleware,
	auditMw rest.Middleware,
	agentServiceMw rest.Middleware,
	agentCredentialScopeMw rest.Middleware,
	requestEventMw rest.Middleware,
) (rest.Middleware, rest.Middleware) {
	activityOpMw := middleware.NewActivityOperationMiddleware()
	combinedMw := func(next http.HandlerFunc) http.HandlerFunc {
		reqEventNext := requestEventMw(next)
		return activityOpMw(authMw(auditMw(permMw(reqEventNext))))
	}
	// Agent writes persist their action audit synchronously with the business transaction.
	// Keeping the generic async audit middleware off all Agent routes prevents duplicate action rows.
	//
	// requestEventMw 不在上面这条"避免重复审计"的理由之内：它一行审计都不写，只把请求
	// 捕获进 request_events，供 event-consumer 推导下游事件。REQ-3774 之前它没挂到 Agent
	// 链上，导致 Agent 写入的对象不产生任何下游事件、进不了 Nexus，而人工做同样的操作会
	// 产生——同一张表的同一次变更，下游表现按调用方分叉。事件是"状态变了"的推论，与谁
	// 发起的无关，所以两条链在这一层必须一致。
	agentCombinedMw := func(next http.HandlerFunc) http.HandlerFunc {
		return activityOpMw(agentUserAuthMw(agentServiceMw(agentCredentialScopeMw(agentPermMw(requestEventMw(next))))))
	}
	return combinedMw, agentCombinedMw
}

func composeContextBackfillRouteMiddlewares(
	authMw rest.Middleware,
	auditMw rest.Middleware,
	requestEventMw rest.Middleware,
) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return authMw(auditMw(requestEventMw(next)))
	}
}

// Context V1/V2 are exposed as HTTP-first platform APIs. They accept the same
// platform session or API credential user identity as the MCP catalog, applies
// credential scope when relevant, then derives roles and data scope from Backend.
// It deliberately does not require the private MCP service credential.
func composeContextRouteMiddlewares(
	agentUserAuthMw rest.Middleware,
	agentCredentialScopeMw rest.Middleware,
	agentPermMw rest.Middleware,
) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return agentUserAuthMw(agentCredentialScopeMw(agentPermMw(next)))
	}
}

func RegisterInnerRoutes(server *rest.Server, svcCtx *svc.ServiceContext) {
	server.AddRoutes([]rest.Route{{Method: http.MethodPost, Path: "/internal/v1/mcp-statistics", Handler: middleware.NewAgentMCPServiceAuthMiddleware(svcCtx)(mcpstats.Ingest(svcCtx.McpStatsDB))}}, rest.WithMaxBytes(1<<20))

	internalAdminMw := middleware.NewInternalAdminAuthMiddleware(svcCtx)
	server.AddRoutes(withRouteMetrics("inner", []rest.Route{
		{Method: http.MethodGet, Path: "/gateway/install.sh", Handler: GetGatewayBootstrapHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/gateway/update.sh", Handler: GetGatewayUpdateBootstrapHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/local-gateways/bind", Handler: PostLocalGatewayBindHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/local-gateways/setup-ticket/consume", Handler: PostLocalGatewaySetupTicketConsumeHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/local-gateways/ws", Handler: LocalGatewayPlatformWSHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/local-gateways/nexus-config", Handler: GetLocalGatewayNexusConfigHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/local-gateways/nexus-config", Handler: PostLocalGatewayNexusConfigHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/local-gateways/workflow-tool-config", Handler: WorkflowToolConfigHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/workflow-artifacts/mcp", Handler: WorkflowArtifactMCPHandler(svcCtx)},
		// 用例管理内部自检 / 哈希迁移：与其他内部管理接口一样暂不加 internalAdminMw（REQ-11906 只先护住巡检凭证接口），放开时一并处理。
		{Method: http.MethodGet, Path: "/case-health", Handler: CaseHealthHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/case-hash-migrate", Handler: CaseHashMigrateHandler(svcCtx)},
	}), rest.WithPrefix("/internal/v1"))
	// 首批仅启用巡检管理鉴权；以下接口继续沿用原有 Inner 访问方式。
	managementRoutes := wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation([]rest.Route{
		{Method: http.MethodPost, Path: "/activity/events", Handler: CreateInternalActivityEventHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/audit-logs", Handler: CreateInternalAuditLogHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/review-work-items/:work_item_id/execution-times", Handler: GetInnerReviewExecutionTimesHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/review-work-items/:work_item_id/recover", Handler: RecoverInnerInformationReviewHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/migrate/work-items", Handler: RunWorkItemMigrationHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/migrate/work-items/status", Handler: CheckWorkItemMigrationHandler(svcCtx)},
		{Method: http.MethodPost, Path: "/migrate/requirement-data", Handler: DataCleanHandler(svcCtx)},
	})), svcCtx)
	// TODO(REQ-11906): 巡检上线验证通过且调用方就绪后，再启用下面的鉴权。
	// managementRoutes = rest.WithMiddleware(internalAdminMw, managementRoutes...)
	server.AddRoutes(managementRoutes, rest.WithPrefix("/internal/v1"))
	// Credential responses must not enter request_events/audit response-body capture.
	// Management calls require a separate service credential, not a platform session.
	server.AddRoutes(rest.WithMiddleware(internalAdminMw, withRouteMetrics("inner", []rest.Route{
		{Method: http.MethodPut, Path: "/inspection/users/:key", Handler: PutInspectionUserHandler(svcCtx)},
		{Method: http.MethodGet, Path: "/inspection/credentials", Handler: ListInspectionCredentialsHandler(svcCtx)},
		{Method: http.MethodPatch, Path: "/inspection/credentials/:id", Handler: UpdateInspectionCredentialHandler(svcCtx)},
	})...), rest.WithPrefix("/internal/v1"))
	// Independent personal MCP token authentication for the four MCP tool routes (TD-05 / S3-1).
	// Runs outside wrapInnerRequestEvent so Authorization/Cookie headers are redacted first
	// and verified user_id is injected into context before downstream handlers or event capture.
	innerMCPTokenAuthMw := middleware.NewInnerMCPTokenAuthMiddleware(svcCtx)
	server.AddRoutes(
		rest.WithMiddleware(innerMCPTokenAuthMw, wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation([]rest.Route{
			{Method: http.MethodGet, Path: "/tasks/:task_id", Handler: GetInnerTaskHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/tasks/:task_id/status", Handler: UpdateInnerTaskStatusHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/tasks/:task_id/result", Handler: SubmitInnerTaskResultHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/skills/:skill_id/content", Handler: GetInnerSkillContentHandler(svcCtx)},
		})), svcCtx)...),
		rest.WithPrefix("/internal/v1"),
	)
	server.AddRoutes(
		wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation([]rest.Route{
			{Method: http.MethodGet, Path: "/ping", Handler: InnerPingHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/integrations/multica/webhooks/issue-status", Handler: PostMulticaStatusWebhookHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/tasks/:task_id/artifacts", Handler: ListTaskArtifactsHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/tasks/:task_id/artifacts", Handler: UploadTaskArtifactHandler(svcCtx)},
			{Method: http.MethodPatch, Path: "/tasks/:task_id/artifacts/:artifact_id", Handler: PatchTaskArtifactHandler(svcCtx)},
			{Method: http.MethodPost, Path: "/tasks/:task_id/artifacts/resolve", Handler: ResolveTaskArtifactRefsHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/tasks/:task_id/artifacts/:artifact_id/url", Handler: GetTaskArtifactURLHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/tasks/:task_id/artifacts/by-file/content", Handler: GetTaskArtifactContentByFileNameHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/tasks/:task_id/artifacts/:artifact_id/content", Handler: GetTaskArtifactContentHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/artifacts/:artifact_id/content", Handler: GetArtifactContentHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/nodes/:node_id/artifacts", Handler: ListNodeArtifactsHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/tasks/:task_id/components", Handler: GetInnerTaskComponentsHandler(svcCtx)},
			// ---- 网关版本检查（local-gateway 调用，无需 SSO） ----
			{Method: http.MethodGet, Path: "/gateway/version/latest", Handler: GetGatewayVersionLatestHandler(svcCtx)},
			{Method: http.MethodGet, Path: "/gateway/config", Handler: GetInternalGatewayConfigHandler(svcCtx)},

			// ---- 飞书链接预览（开放平台回调，无需 SSO；鉴权靠 Verification Token / Encrypt Key） ----
			{Method: http.MethodPost, Path: "/lark/callbacks", Handler: LarkCallbackHandler(svcCtx)},
			// ---- 飞书云文档事件（drive.file.edit_v1；与 callbacks 分开，避免拖垮 3 秒预览） ----
			{Method: http.MethodPost, Path: "/lark/events", Handler: LarkEventHandler(svcCtx)},
		})), svcCtx),
		rest.WithPrefix("/internal/v1"),
	)

	server.AddRoutes(
		wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation([]rest.Route{
			{Method: http.MethodGet, Path: "/activity/attachments/:attachmentId/download-url", Handler: GetActivityAttachmentDownloadURLHandler(svcCtx)},
		})), svcCtx),
		rest.WithPrefix("/internal/v1"),
	)

	taskProgressServiceMw := middleware.NewTaskProgressServiceAuthMiddleware(svcCtx)
	server.AddRoutes(
		wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation(rest.WithMiddleware(
			taskProgressServiceMw, bugProgressRoutes(svcCtx)...,
		))), svcCtx),
		rest.WithPrefix("/internal/v1"),
	)
	server.AddRoutes(
		wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation(rest.WithMiddleware(taskProgressServiceMw,
			rest.Route{Method: http.MethodGet, Path: "/task-progress/work-items/:workItemId/context", Handler: GetTaskProgressWorkItemContextHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/task-progress/requirements/:requirementId/context", Handler: GetTaskProgressRequirementContextHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/task-progress/work-items/daily-refresh", Handler: GetTaskProgressDailyRefreshHandler(svcCtx)},
			rest.Route{Method: http.MethodPost, Path: "/task-progress/work-items/:workItemId/replay", Handler: PostTaskProgressManualReplayHandler(svcCtx)},
			rest.Route{Method: http.MethodPut, Path: "/task-progress/work-items/:workItemId/result", Handler: PutTaskProgressResultHandler(svcCtx)},
		))), svcCtx),
		rest.WithPrefix("/internal/v1"),
	)
	server.AddRoutes(
		wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation(rest.WithMiddleware(
			taskProgressServiceMw,
			taskProgressDailyScanRoutes(svcCtx)...,
		))), svcCtx),
		rest.WithPrefix("/internal/v1"),
	)

	// Transflow callbacks sit on Inner like Lark: no SSO. Auth is the rotatable Callback Bearer.
	transflowCallbackMw := middleware.NewTransflowCallbackAuthMiddleware(svcCtx)
	server.AddRoutes(
		wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation(rest.WithMiddleware(transflowCallbackMw,
			rest.Route{Method: http.MethodGet, Path: "/integrations/transflow/v1/business-lines", Handler: ListTransflowBusinessLinesHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/integrations/transflow/v1/spaces", Handler: ListTransflowSpacesHandler(svcCtx)},
			rest.Route{Method: http.MethodGet, Path: "/integrations/transflow/v1/requirements", Handler: GetTransflowRequirementHandler(svcCtx)},
			rest.Route{Method: http.MethodPost, Path: "/integrations/transflow/v1/translation-orders", Handler: PostTransflowTranslationOrderHandler(svcCtx)},
			rest.Route{Method: http.MethodPost, Path: "/integrations/transflow/v1/translation-orders/status", Handler: PostTransflowTranslationOrderStatusHandler(svcCtx)},
		))), svcCtx),
		rest.WithPrefix("/internal/v1"),
	)

	// 历史评论全量迁移可能超过 Inner REST 默认超时，单独关闭该运维接口的请求超时。
	commentMigrationRoutes := wrapInnerRequestEvent(withRouteMetrics("inner", withActivityOperation([]rest.Route{
		{Method: http.MethodPost, Path: "/migrate/activity-comments", Handler: RunActivityCommentMigrationHandler(svcCtx)},
	})), svcCtx)
	// TODO(REQ-11906): 同上，首批暂不启用评论迁移的管理鉴权。
	// commentMigrationRoutes = rest.WithMiddleware(internalAdminMw, commentMigrationRoutes...)
	server.AddRoutes(
		commentMigrationRoutes,
		rest.WithPrefix("/internal/v1"),
		rest.WithTimeout(0),
	)

}

func withActivityOperation(routes []rest.Route) []rest.Route {
	mw := middleware.NewActivityOperationMiddleware()
	out := make([]rest.Route, 0, len(routes))
	for _, route := range routes {
		route.Handler = mw(route.Handler)
		out = append(out, route)
	}
	return out
}
