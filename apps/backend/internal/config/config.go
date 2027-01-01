package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/packages/local-conversation-contract/protocol"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest"
)

// DefaultDBKey 为 Databases 中默认 PostgreSQL 配置的键名，与 YAML 键 default 对应。
const DefaultDBKey = "default"

// ProfileOSS identifies the public self-hosted open-source deployment profile.
const ProfileOSS = "oss"

// LarkUserDetailConf 飞书用户详情网关（lark-user-detail-api），可选；未配置时 userprofile 同步会标记为 disabled。
type LarkUserDetailConf struct {
	BaseURL         string `json:"BaseURL,optional"`
	Token           string `json:"Token,optional"`
	SignatureSecret string `json:"SignatureSecret,optional"`
	// TimeoutSeconds HTTP 超时秒数，默认 15。
	TimeoutSeconds int `json:"TimeoutSeconds,optional"`
}

// LarkPluginConf 飞书插件用户查询配置（用于按 email 同步头像）。
type LarkPluginConf struct {
	Enabled            bool   `json:"Enabled,optional"`
	BaseURL            string `json:"BaseURL,optional"`
	PluginID           string `json:"PluginID,optional"`
	PluginSecret       string `json:"PluginSecret,optional"`
	TimeoutSeconds     int    `json:"TimeoutSeconds,optional"`
	RenewBeforeSeconds int    `json:"RenewBeforeSeconds,optional"`
}

// LarkNotifyConf 飞书通知推送配置。
// 三层开关：Enabled（总开关）→ WebhookEnabled / DMEnabled（子开关）。
// Enabled=false 时所有通道关闭；Enabled=true 时按子开关独立控制。
// 子开关为 *bool：nil（未配置）视为 true，只有显式设为 false 才会关闭对应通道。
type LarkNotifyCollaborationRuleConf struct {
	RuleCode string   `json:"RuleCode,optional"`
	Enabled  *bool    `json:"Enabled,optional"`
	TagCodes []string `json:"TagCodes,optional"`
	ChatID   string   `json:"ChatID,optional"`
}

// LarkNotifyRequirementTypeGroupConf 需求类型通知群。可配置多个；没填 WebHook 的群跳过，不阻断启动。
type LarkNotifyRequirementTypeGroupConf struct {
	Enabled *bool  `json:"Enabled,optional"`
	Name    string `json:"Name,optional"`
	WebHook string `json:"WebHook,optional"`
	ChatID  string `json:"ChatID,optional"`
}

type LarkNotifyConf struct {
	// FeedbackChatGroups maps cex/web3/regional to existing chat IDs. Missing matched routes reject creation.
	FeedbackChatGroups map[string]string `json:"FeedbackChatGroups,optional"`
	// Enabled 总开关；为 false 或未设置时所有通知通道关闭。
	Enabled                       bool                                 `json:"Enabled,optional"`
	WebhookEnabled                *bool                                `json:"WebhookEnabled,optional"`
	DMEnabled                     *bool                                `json:"DMEnabled,optional"`
	EnvLabel                      string                               `json:"EnvLabel,optional"`
	WebHooks                      map[string]string                    `json:"WebHooks,optional"`
	TimeoutSeconds                int                                  `json:"TimeoutSeconds,optional"`
	BoardBaseURL                  string                               `json:"BoardBaseURL,optional"`
	BoardPathFormat               string                               `json:"BoardPathFormat,optional"`
	CollaborationRules            []LarkNotifyCollaborationRuleConf    `json:"CollaborationRules,optional"`
	CollaborationRetryMaxAttempts int                                  `json:"CollaborationRetryMaxAttempts,optional"`
	CollaborationRetryIntervals   []string                             `json:"CollaborationRetryIntervals,optional"`
	RequirementTypeGroups         []LarkNotifyRequirementTypeGroupConf `json:"RequirementTypeGroups,optional"`
}

func (c LarkNotifyConf) ValidateCollaborationRules() error {
	knownTagCodes := map[string]struct{}{
		"promo": {}, "seo_acceptance": {}, "risk_acceptance": {}, "security_acceptance": {},
		"ts_group_message": {}, "ts_announcement": {}, "ts_help_center_doc": {}, "ts_special_training": {},
		"gatepay_l0_no_impact": {}, "gatepay_l1_potential_impact": {}, "gatepay_l2_needs_change": {},
	}
	seen := make(map[string]struct{}, len(c.CollaborationRules))
	for i, rule := range c.CollaborationRules {
		code := strings.TrimSpace(rule.RuleCode)
		chatID := strings.TrimSpace(rule.ChatID)
		if code == "" || chatID == "" || len(rule.TagCodes) == 0 {
			return fmt.Errorf("LarkNotify.CollaborationRules[%d] requires RuleCode, TagCodes and ChatID", i)
		}
		if _, ok := seen[code]; ok {
			return fmt.Errorf("LarkNotify.CollaborationRules[%d] duplicates RuleCode %q", i, code)
		}
		seen[code] = struct{}{}
		for _, tagCode := range rule.TagCodes {
			if _, ok := knownTagCodes[strings.TrimSpace(tagCode)]; !ok {
				return fmt.Errorf("LarkNotify.CollaborationRules[%d] contains unknown TagCode %q", i, tagCode)
			}
		}
	}
	return nil
}

func (c *Config) ValidateLarkNotify() error {
	if c == nil {
		return nil
	}
	if !c.LarkNotify.Enabled {
		return nil
	}
	if err := c.LarkNotify.ValidateCollaborationRules(); err != nil {
		return err
	}
	return nil
}

// LarkChatConf 自动拉群配置。凭证复用 LarkOpenAPI，这里只放拉群本身的开关与参数。
type LarkChatConf struct {
	Enabled bool `json:"Enabled,optional"`
	// CommentSyncEnabled 控制动态评论同步能力，默认关闭。
	CommentSyncEnabled bool `json:"CommentSyncEnabled,optional"`
	// AbeeAppID Abee 机器人的 app_id；留空则建群时不邀请机器人。
	AbeeAppID string `json:"AbeeAppID,optional"`
	// MemberSyncEnabled 成员对账 worker 开关：Codrive 成员变更后自动补进群。
	MemberSyncEnabled         bool `json:"MemberSyncEnabled,optional"`
	MemberSyncIntervalSeconds int  `json:"MemberSyncIntervalSeconds,optional"`
	MemberSyncBatchSize       int  `json:"MemberSyncBatchSize,optional"`
}

type LarkOpenAPIConf struct {
	Enabled   bool   `json:"Enabled,optional"`
	BaseURL   string `json:"BaseURL,optional"`
	AppID     string `json:"AppID,optional"`
	AppSecret string `json:"AppSecret,optional"`
	// Deprecated: MCP 资料读取已统一使用 LarkAbee；仅保留旧配置兼容。
	AppIDMcp           string `json:"AppIDMcp,optional"`
	AppSecretMcp       string `json:"AppSecretMcp,optional"`
	TimeoutSeconds     int    `json:"TimeoutSeconds,optional"`
	RenewBeforeSeconds int    `json:"RenewBeforeSeconds,optional"`
	DefaultDeptIDType  string `json:"DefaultDeptIDType,optional"`
	DefaultUserIDType  string `json:"DefaultUserIDType,optional"`
	MaxPageSize        int    `json:"MaxPageSize,optional"`
	// OAuthRedirectURL is the backend callback for Feishu user write authorization
	// used by PRD quality review docx merge (PrdQualityReview-Lark P1).
	OAuthRedirectURL string `json:"OAuthRedirectURL,optional"`
	// OAuthScopes is a space-separated Feishu OAuth scope list for writeback.
	OAuthScopes string `json:"OAuthScopes,optional"`
	// OAuthFrontendReturnURL is where the OAuth callback redirects the browser
	// after exchanging the code (defaults to a relative Codrive path).
	OAuthFrontendReturnURL string `json:"OAuthFrontendReturnURL,optional"`
}

// LarkAbeeConf configures the Backend-owned Abee bot channel. The same shape
// can be loaded from local YAML and Nacos.
type LarkAbeeConf struct {
	// Two UTC+8 daily collection cutoffs and corresponding earliest send clocks.
	// Both omitted uses 00:00/12:00 and 08:40/13:00; partial configuration is invalid.
	TodoBatchCollectAt []string `json:"TodoBatchCollectAt,optional"`
	TodoBatchSendAt    []string `json:"TodoBatchSendAt,optional"`
	// Test formal scheduling uses the production path, bounded by these absolute times.
	TodoBatchTestStart string `json:"TodoBatchTestStart,optional"`
	TodoBatchTestEnd   string `json:"TodoBatchTestEnd,optional"`

	// Metadata only; full original messages are read after semantic selection. Zero uses 200.
	// Independent review packs preserve thread/supplement families and full read-only context.
	TodoExpertCallsPerRun        int `json:"TodoExpertCallsPerRun,optional"`
	TodoReviewMaxSources         int `json:"TodoReviewMaxSources,optional"`
	TodoReviewConcurrency        int `json:"TodoReviewConcurrency,optional"`
	TodoTaskContextMaxSources    int `json:"TodoTaskContextMaxSources,optional"`
	TodoInferenceMaxAttempts     int `json:"TodoInferenceMaxAttempts,optional"`
	TodoResourceRetryMaxAttempts int `json:"TodoResourceRetryMaxAttempts,optional"`
	// TodoThinkingDisabled sends thinking_enabled=false to the TODO extract and
	// review experts (text and multimodal) only. False keeps the model default.
	TodoThinkingDisabled bool `json:"TodoThinkingDisabled,optional"`
	// Dedicated read-only inference only; zero uses bounded service defaults.
	InferenceMaxModelCalls     int `json:"InferenceMaxModelCalls,optional"`
	InferenceMaxToolCalls      int `json:"InferenceMaxToolCalls,optional"`
	InferenceMaxReportedTokens int `json:"InferenceMaxReportedTokens,optional"`

	Enabled bool `json:"Enabled,optional"`
	// Reaction evidence collection is independent of TODO creation/completion.
	// Apply the reaction migration before opting in; non-prod requires pinned chats.
	TodoDoneEnabled                        bool     `json:"TodoDoneEnabled,optional"`
	TodoDoneChatIDs                        []string `json:"TodoDoneChatIDs,optional"`
	TodoDoneActivationTime                 string   `json:"TodoDoneActivationTime,optional"`
	TodoDoneDebugRunID                     string   `json:"TodoDoneDebugRunID,optional"`
	TodoDoneWindowEnd                      string   `json:"TodoDoneWindowEnd,optional"`
	TodoTaskStatusSyncEnabled              bool     `json:"TodoTaskStatusSyncEnabled,optional"`
	TodoTaskStatusReconcileIntervalSeconds int      `json:"TodoTaskStatusReconcileIntervalSeconds,optional"`
	TodoTaskStatusReconcileBatchSize       int      `json:"TodoTaskStatusReconcileBatchSize,optional"`
	MessageReactionsEnabled                bool     `json:"MessageReactionsEnabled,optional"`
	MessageReactionsChatIDs                []string `json:"MessageReactionsChatIDs,optional"`
	MessageReactionsMaxItems               int      `json:"MessageReactionsMaxItems,optional"`
	MessageReactionsBatchSize              int      `json:"MessageReactionsBatchSize,optional"`
	MessageReactionsPollIntervalSeconds    int      `json:"MessageReactionsPollIntervalSeconds,optional"`
	// TodoEnabled controls the formal group TODO worker separately from daily summaries.
	TodoEnabled bool `json:"TodoEnabled,optional"`
	// TodoLarkQueryEnabled allows verified Lark-only actors to query TODOs without a platform session.
	TodoLarkQueryEnabled bool `json:"TodoLarkQueryEnabled,optional"`
	// TodoContractDigest pins the reviewed extract/review expert contract for
	// durable runs. A new deployed contract needs an explicit config revision.
	TodoContractDigest string `json:"TodoContractDigest,optional"`
	// Explicit reviewed predecessor contracts compatible with single-owner evidence only.
	TodoCompatibleSingleOwnerContractDigests []string `json:"TodoCompatibleSingleOwnerContractDigests,optional"`
	// Explicit predecessors whose frozen single/shared-owner receipts retain the same semantics.
	TodoCompatibleReviewedContractDigests []string `json:"TodoCompatibleReviewedContractDigests,optional"`
	// TodoMembershipRefreshMinutes controls full joined-chat snapshots while TODO
	// mode is enabled; 0 defaults to five minutes (valid explicit range 1..60).
	TodoMembershipRefreshMinutes int `json:"TodoMembershipRefreshMinutes,optional"`
	// TodoGroupConcurrency bounds formal and rolling QC group processing. Zero preserves two workers; explicit range 1..64.
	TodoGroupConcurrency int `json:"TodoGroupConcurrency,optional"`
	// TodoGroupTimeoutSeconds bounds each extraction/audit stage; total group time is at most twice this value. Zero uses eight minutes per stage.
	TodoGroupTimeoutSeconds int `json:"TodoGroupTimeoutSeconds,optional"`
	TodoTaskConcurrency     int `json:"TodoTaskConcurrency,optional"`
	TodoTaskTimeoutSeconds  int `json:"TodoTaskTimeoutSeconds,optional"`
	// TodoDebug* describes one test-only bounded run. The worker must validate the
	// entire group allowlist against chats joined by the configured Abee-dev app.
	// TodoDebugRollingEnabled enables bounded configurable QC batches in test only.
	// Zero preserves five-minute campaigns; cadence start changes only future slots.
	TodoDebugIntervalMinutes         int      `json:"TodoDebugIntervalMinutes,optional"`
	TodoDebugBufferMinutes           int      `json:"TodoDebugBufferMinutes,optional"`
	TodoDebugPreviousIntervalMinutes int      `json:"TodoDebugPreviousIntervalMinutes,optional"`
	TodoDebugPreviousBufferMinutes   int      `json:"TodoDebugPreviousBufferMinutes,optional"`
	TodoDebugCadenceStart            string   `json:"TodoDebugCadenceStart,optional"`
	TodoDebugRollingEnabled          bool     `json:"TodoDebugRollingEnabled,optional"`
	TodoDebugEnabled                 bool     `json:"TodoDebugEnabled,optional"`
	TodoDebugRunID                   string   `json:"TodoDebugRunID,optional"`
	TodoDebugChatIDs                 []string `json:"TodoDebugChatIDs,optional"`
	TodoDebugWindowStart             string   `json:"TodoDebugWindowStart,optional"`
	TodoDebugWindowEnd               string   `json:"TodoDebugWindowEnd,optional"`
	TodoDebugCreateAfter             string   `json:"TodoDebugCreateAfter,optional"`
	// Task dispatch and cancellation compensation are separate so disabling new
	// creates does not strand already-created tasks after source recall.
	TodoTaskDispatchEnabled      bool   `json:"TodoTaskDispatchEnabled,optional"`
	TodoTaskCleanupEnabled       bool   `json:"TodoTaskCleanupEnabled,optional"`
	TodoTaskRecoveryTasklistGUID string `json:"TodoTaskRecoveryTasklistGUID,optional"`
	TodoTaskAppLinkHost          string `json:"TodoTaskAppLinkHost,optional"`
	TodoTaskDebugDispatchEnd     string `json:"TodoTaskDebugDispatchEnd,optional"`
	// Source recall recovery is independent of new task dispatch. Zero uses 60s/20.
	TodoSourceRecheckIntervalSeconds int `json:"TodoSourceRecheckIntervalSeconds,optional"`
	TodoSourceRecheckBatchSize       int `json:"TodoSourceRecheckBatchSize,optional"`
	// Same-item Task editing is an explicit, separately migrated opt-in. The
	// activation boundary survives restarts and excludes historical edits.
	TodoSourceEditEnabled        bool   `json:"TodoSourceEditEnabled,optional"`
	TodoSourceEditActivationTime string `json:"TodoSourceEditActivationTime,optional"`
	// DailySummaryEnabled 启用 Backend 持久日报任务处理器；默认关闭。
	DailySummaryEnabled bool `json:"DailySummaryEnabled,optional"`
	// DailySummaryTodoStatusEnabled enables the separately migrated read-only TODO
	// status section; keep it off until the daily TODO snapshot SQL is deployed.
	DailySummaryTodoStatusEnabled bool `json:"DailySummaryTodoStatusEnabled,optional"`
	// Explicit bounded opt-in; disabled until the object snapshot migration is applied.
	DailySummaryObjectStatusEnabled   bool   `json:"DailySummaryObjectStatusEnabled,optional"`
	DailySummaryObjectDebugCampaignID string `json:"DailySummaryObjectDebugCampaignID,optional"`
	DailySummaryObjectTrackDays       int    `json:"DailySummaryObjectTrackDays,optional"`
	DailySummarySourceMaxMessages     int    `json:"DailySummarySourceMaxMessages,optional"`
	// Source recheck cap; zero uses 30s, explicit values 6..30s.
	DailySummarySourceCheckMaxSeconds int `json:"DailySummarySourceCheckMaxSeconds,optional"`
	// One pass that restores summaries withheld on one exact date. Empty date
	// disables it; mode is update or replace; chats limit the pass.
	DailySummaryCardRepairDate      string   `json:"DailySummaryCardRepairDate,optional"`
	DailySummaryCardRepairMode      string   `json:"DailySummaryCardRepairMode,optional"`
	DailySummaryCardRepairChatIDs   []string `json:"DailySummaryCardRepairChatIDs,optional"`
	DailySummaryObjectMaxReferences int      `json:"DailySummaryObjectMaxReferences,optional"`
	// Ordinary publication is opt-in, independent of the prefill-only flag.
	DailySummaryOrdinaryEnabled bool `json:"DailySummaryOrdinaryEnabled,optional"`
	// Test-only prefill discovers ordinary-group topics without publishing cards.
	DailySummaryOrdinaryPrefillEnabled bool `json:"DailySummaryOrdinaryPrefillEnabled,optional"`
	// Formal all-joined-group rollout. Separate from all test/debug campaigns.
	DailySummaryAllChatsEnabled bool `json:"DailySummaryAllChatsEnabled,optional"`
	// Complete inventory budget; zero uses 10000. Overflow fails, never truncates.
	DailySummaryAllChatsMaxGroups int `json:"DailySummaryAllChatsMaxGroups,optional"`
	// Pinned rollout groups when formal all-group discovery is disabled.
	DailySummaryOrdinaryTestChatIDs []string `json:"DailySummaryOrdinaryTestChatIDs,optional"`
	// DailySummaryConcurrency caps simultaneous formal group summaries per app; 0 keeps the historical single-worker default.
	DailySummaryConcurrency int `json:"DailySummaryConcurrency,optional"`
	// Positive-only receipt reconciliation for an explicitly bounded test campaign.
	DailySummaryUnknownReconcileEnabled bool `json:"DailySummaryUnknownReconcileEnabled,optional"`
	// DailySummaryGroupTimeoutSeconds bounds preparation/editing; a persisted, validated editor checkpoint permits one independently bounded factual audit. Each stage defaults to ten minutes; one claim never exceeds two stages.
	DailySummaryGroupTimeoutSeconds int `json:"DailySummaryGroupTimeoutSeconds,optional"`
	// Concurrent remote Task status GETs per delivery; zero uses four, range 1..16.
	DailySummaryTaskCheckConcurrency int `json:"DailySummaryTaskCheckConcurrency,optional"`
	// DailySummaryTaskCheckMaxSeconds bounds remote status reads within preflight; zero uses 8s, range 1..10s.
	DailySummaryTaskCheckMaxSeconds int `json:"DailySummaryTaskCheckMaxSeconds,optional"`
	// Optional discovery and delegated-reference stages each reserve the main draft budget.
	// Zero uses 60 seconds; explicit values are 1..120, capped at 20% of remaining time.
	DailySummaryEnrichmentMaxSeconds int `json:"DailySummaryEnrichmentMaxSeconds,optional"`
	// TaskReadIntervalMillis is shared by Abee task GET callers, not writes.
	// Zero uses 200ms. Nacos can reduce request rate without changing workers.
	TaskReadIntervalMillis int `json:"TaskReadIntervalMillis,optional"`
	// TaskCreateIntervalMillis spaces Abee Task create POSTs. Zero keeps the existing behavior.
	TaskCreateIntervalMillis int `json:"TaskCreateIntervalMillis,optional"`
	// DailySummarySendTime delays formal card delivery until this UTC+08:00 HH:MM time; empty keeps immediate delivery.
	DailySummarySendTime string `json:"DailySummarySendTime,optional"`
	// DailySummaryAutoChatMaxAgeMonths stops formal jobs for one-click groups older than this many calendar months; 0 disables the limit.
	DailySummaryAutoChatMaxAgeMonths int `json:"DailySummaryAutoChatMaxAgeMonths,optional"`
	// DailySummaryCollectEnabled 启用未 @ 群消息/撤回坐标观察；日报 worker 要求同时开启。
	DailySummaryCollectEnabled bool `json:"DailySummaryCollectEnabled,optional"`
	// DailySummaryTestChatID limits formal daily collection and delivery to one chat in test or pre.
	DailySummaryTestChatID string `json:"DailySummaryTestChatID,optional"`
	// DailySummaryTestAllAutoChatsEnabled explicitly allows formal daily runs for all one-click requirement chats in test.
	DailySummaryTestAllAutoChatsEnabled bool `json:"DailySummaryTestAllAutoChatsEnabled,optional"`
	// DailySummaryDebug* enables test-only bounded runs without normal scheduling or passive collection.
	DailySummaryDebugEnabled bool `json:"DailySummaryDebugEnabled,optional"`
	// Test-only dynamic expansion; ordinary and active auto requirement groups.
	DailySummaryDebugAllChatsEnabled bool `json:"DailySummaryDebugAllChatsEnabled,optional"`
	// Explicit future-aligned expansion boundary; historical pinned scopes remain intact.
	DailySummaryDebugAllChatsStart string `json:"DailySummaryDebugAllChatsStart,optional"`
	// Fan out each recurring test window to joined, active one-click requirement groups.
	DailySummaryDebugAllAutoChatsEnabled bool `json:"DailySummaryDebugAllAutoChatsEnabled,optional"`
	// An explicit test-only subset of active one-click chats for one-shot queue rehearsal.
	DailySummaryDebugChatIDs        []string `json:"DailySummaryDebugChatIDs,optional"`
	DailySummaryDebugRunID          string   `json:"DailySummaryDebugRunID,optional"`
	DailySummaryDebugChatName       string   `json:"DailySummaryDebugChatName,optional"`
	DailySummaryDebugCreatorUserKey string   `json:"DailySummaryDebugCreatorUserKey,optional"`
	DailySummaryDebugWindowStart    string   `json:"DailySummaryDebugWindowStart,optional"`
	DailySummaryDebugWindowEnd      string   `json:"DailySummaryDebugWindowEnd,optional"`
	// A positive interval enables recurring bounded test runs; RunID becomes a stable prefix.
	// With TODO status enabled, recurring QC requires explicit
	// start/end bounds, pinned auto chats and the TODO campaign ID + "-daily".
	DailySummaryDebugIntervalMinutes int `json:"DailySummaryDebugIntervalMinutes,optional"`
	DailySummaryDebugWindowMinutes   int `json:"DailySummaryDebugWindowMinutes,optional"`
	DailySummaryDebugBufferMinutes   int `json:"DailySummaryDebugBufferMinutes,optional"`
	// Test-only manual queue mode replaces recurring debug enqueue while enabled.
	DailySummaryManualTriggerEnabled  bool     `json:"DailySummaryManualTriggerEnabled,optional"`
	DailySummaryManualTriggerUserKeys []string `json:"DailySummaryManualTriggerUserKeys,optional"`
	OpenBaseURL                       string   `json:"OpenBaseURL,optional"`
	// BoardBaseURL is the current environment's Codrive frontend origin for links in Lark replies.
	BoardBaseURL string `json:"BoardBaseURL,optional"`
	AppID        string `json:"AppID,optional"`
	AppSecret    string `json:"AppSecret,optional"`
	// SpaceID/SpaceName define the fixed Codrive scope used only by the current local worker.
	// Production must replace this with a per-user, permission-checked Lark scope binding.
	SpaceID   string `json:"SpaceID,optional"`
	SpaceName string `json:"SpaceName,optional"`
	// SessionTTLSeconds 为 @ 者本人签发的委托会话有效期；<=0 取 auth.DefaultDelegatedSessionTTL（15 分钟）。
	SessionTTLSeconds int `json:"SessionTTLSeconds,optional"`
}

// LarkCallbackConf 飞书链接预览回调（url.preview.get）。
// 与 LarkOpenAPI 共用同一企业自建应用；VerificationToken / EncryptKey 来自开发者后台「事件与回调 > 加密策略」。
type LarkCallbackConf struct {
	Enabled           bool   `json:"Enabled,optional"`
	VerificationToken string `json:"VerificationToken,optional"`
	EncryptKey        string `json:"EncryptKey,optional"`
	// ImageKey 链接解析前缀图标，来自 im/v1/images 上传返回的 image_key。
	ImageKey string `json:"ImageKey,optional"`
}

// LarkDocUnfurlConf 云文档 Codrive 链接自动改写。事件入口 /internal/v1/lark/events 用本开关；
// 验签复用 LarkCallback 的 VerificationToken / EncryptKey（同一应用）。
// AppID / AppSecret 只给订阅和改写换租户令牌。两者都空时回退 LarkOpenAPI，不改群和通知用的客户端。
type LarkDocUnfurlConf struct {
	// Enabled 总闸。false：/lark/events 404，爬虫和改写队列都不启动。
	Enabled bool `json:"Enabled,optional"`
	// IncrementalSyncSeconds 增量搜索间隔（秒），默认 15。只扫最近 5 分钟新建页，不走全树。
	// 未配置时不要用 6，搜索接口联调出过 99991400。
	IncrementalSyncSeconds int `json:"IncrementalSyncSeconds,optional"`
	// SyncIntervalMinutes 全量游标每拍间隔（分钟），默认 1。每拍只列 FullStepParents 个父节点。
	SyncIntervalMinutes int `json:"SyncIntervalMinutes,optional"`
	// SubscribeQPS 单篇 subscribe 本地上限，默认 50，对齐飞书 50 次/秒。
	SubscribeQPS int `json:"SubscribeQPS,optional"`
	// RewriteDebounceMs 同一 file_token 的编辑事件合并等待，默认 1500。
	RewriteDebounceMs int `json:"RewriteDebounceMs,optional"`
	// FullStepParents 全量每拍最多列几个父节点，默认 5。生产不要配 0（worker 会当成 5）。
	FullStepParents int `json:"FullStepParents,optional"`
	// SpaceIDs 订阅扫描白名单。空 = 应用可见的全部团队空间；非空只扫这些 id。
	// 列表没返回的 id 仍会扫。事件入口不读它。不是开通入口。
	SpaceIDs []string `json:"SpaceIDs,optional"`
	// AppID / AppSecret 订阅和改写用的应用。都空则回退 LarkOpenAPI。只填一个视为不可用。
	AppID     string `json:"AppID,optional"`
	AppSecret string `json:"AppSecret,optional"`
}

// GitLabConf GitLab 实例配置（自托管 + 全局 PAT）
type GitLabConf struct {
	BaseURL        string `json:"BaseURL,optional"`
	Token          string `json:"Token,optional"`
	TimeoutSeconds int    `json:"TimeoutSeconds,optional"`
}

// DesktopReleaseSourceConf describes where the backend should fetch a desktop
// release manifest for one app environment.
type DesktopReleaseSourceConf struct {
	LatestURL   string `json:"LatestURL,optional"`
	Token       string `json:"Token,optional"`
	TokenHeader string `json:"TokenHeader,optional"`
}

// DesktopReleaseConf controls backend-owned desktop update discovery/downloads.
type DesktopReleaseConf struct {
	Enabled                bool                                `json:"Enabled,optional"`
	PublicBaseURL          string                              `json:"PublicBaseURL,optional"`
	TimeoutSeconds         int                                 `json:"TimeoutSeconds,optional"`
	DownloadTimeoutSeconds int                                 `json:"DownloadTimeoutSeconds,optional"`
	Environments           map[string]DesktopReleaseSourceConf `json:"Environments,optional"`
}

// NexusConf configures backend access to Nexus Wiki Open API.
type NexusConf struct {
	// MCPURL overrides the public MCP endpoint; defaults to BaseURL (or URL) + /mcp.
	MCPURL         string               `json:"MCPURL,optional"`
	Enabled        *bool                `json:"Enabled,optional"`
	URL            string               `json:"URL,optional"`
	Auth           NexusWebhookAuthConf `json:"Auth,optional"`
	BaseURL        string               `json:"BaseURL,optional"`
	APIPrefix      string               `json:"APIPrefix,optional"`
	APIKey         string               `json:"APIKey,optional"`
	APIToken       string               `json:"APIToken,optional"`
	TimeoutSeconds int                  `json:"TimeoutSeconds,optional"`
	WorkspaceID    string               `json:"WorkspaceID,optional"`
	CLILogin       NexusCLILoginConf    `json:"CLILogin,optional"`
	// MaterialUploadEnabled 已废弃。物料上传现在统一跟随 Nexus.Enabled，避免与
	// Nexus 总开关形成互相冲突的双开关。
	MaterialUploadEnabled *bool `json:"MaterialUploadEnabled,optional"`
}

// NexusCLILoginConf holds RS256 signing credentials for Nexus CLI login token generation.
// Values are sourced from Nacos. The private key must never be exposed to frontend or logs.
type NexusCLILoginConf struct {
	KID         string `json:"KID,optional"`
	Audience    string `json:"Audience,optional"`
	PrivateKey  string `json:"PrivateKey,optional"`
	TTLSeconds  int    `json:"TTLSeconds,optional"`  // default 604800 (7 days)
	Issuer      string `json:"Issuer,optional"`      // default "codrive"
	EmailSuffix string `json:"EmailSuffix,optional"` // optional email suffix
}

type WebhookScopeConf struct {
	Type string `json:"Type,optional"`
	ID   string `json:"ID,optional"`
}

type NexusWebhookAuthConf struct {
	APIKey        string `json:"APIKey,optional"`
	Authorization string `json:"Authorization,optional"`
}

type NexusWebhookConf struct {
	Enabled              *bool                `json:"Enabled,optional"`
	ID                   string               `json:"ID,optional"`
	Name                 string               `json:"Name,optional"`
	URL                  string               `json:"URL,optional"`
	ExternalBaseURL      string               `json:"ExternalBaseURL,optional"`
	APIPrefix            string               `json:"APIPrefix,optional"`
	Auth                 NexusWebhookAuthConf `json:"Auth,optional"`
	Secret               string               `json:"Secret,optional"`
	SignatureHeader      string               `json:"SignatureHeader,optional"`
	Provider             string               `json:"Provider,optional"`
	Scope                WebhookScopeConf     `json:"Scope,optional"`
	Events               []string             `json:"Events,optional"` // Nexus preset subscriptions use the canonical webhook event allowlist.
	Filters              map[string]any       `json:"Filters,optional"`
	TimeoutSeconds       int                  `json:"TimeoutSeconds,optional"`
	MaxConcurrency       int                  `json:"MaxConcurrency,optional"`
	MaxRequestsPerMinute int                  `json:"MaxRequestsPerMinute,optional"`
	// MaterialUploadEnabled 已废弃。保留字段仅用于兼容旧配置解析。
	MaterialUploadEnabled *bool          `json:"MaterialUploadEnabled,optional"`
	ExtraPayloadTemplate  map[string]any `json:"ExtraPayloadTemplate,optional"`
}

// WebhookConf controls DB outbox dispatch and delivery worker loops.
// WebhookUserSubscriptionsConf 个人推送的配置块（Nacos: Webhook.UserSubscriptions）。
//
// 全部字段可缺省，缺省值由 config 包的 Resolved* 方法给出——**不要在业务代码里
// 就地写 magic number**，否则 Nacos 改了值而某处没跟上就会两边不一致。
// ArtifactConf 产物相关的开关。
type ArtifactConf struct {
	// EnforceContentVisibility 需求产物人工正文路径的兼容可见性开关。
	// Mission 文档及无有效归属的独立文档仍强制校验，不受该开关影响。
	// nil/缺省 = 开启。
	//
	// 为什么要留这个开关：这是一条**收紧型**改动，而"拦了不该拦的人"在生产上
	// 出过 P0。真出问题时，改 Nacos 关掉它 + 重启 api 就能立刻恢复到改动前的行为，
	// 不必等回滚镜像。关掉期间路由权限那层照常生效。
	EnforceContentVisibility *bool `json:"EnforceContentVisibility,optional"`
}

// ResolvedEnforceContentVisibility 缺省开启。
func (c ArtifactConf) ResolvedEnforceContentVisibility() bool {
	return c.EnforceContentVisibility == nil || *c.EnforceContentVisibility
}

type WebhookUserSubscriptionsConf struct {
	// Enabled 个人推送总开关。nil/缺省 = 关闭（新能力默认不开，上线时显式打开）。
	// 关闭时：HTTP 路由返回 FEATURE_DISABLED，扇出循环不启动；已建订阅原样留着不投递。
	Enabled *bool `json:"Enabled,optional"`
	// MaxPerUser 每人最多几条，缺省 3（REQ-3732 D2）。
	MaxPerUser int `json:"MaxPerUser,optional"`
	// AutoPauseAfterFailures 连续失败多少次自动暂停，缺省 10（≈ 两轮完整重试）。
	AutoPauseAfterFailures int `json:"AutoPauseAfterFailures,optional"`
	// FanoutIntervalSeconds 扇出循环间隔秒数，缺省 5。
	FanoutIntervalSeconds int `json:"FanoutIntervalSeconds,optional"`
	// FanoutBatchSize 每轮最多读多少条 nexus_outbox，缺省 200。
	FanoutBatchSize int `json:"FanoutBatchSize,optional"`
	// DeliveryRetentionDays 投递记录保留天数，缺省 7（D8/Q3）。
	DeliveryRetentionDays int `json:"DeliveryRetentionDays,optional"`
	// DeliveryHistoryLimit 页面上每条订阅最多展示多少条投递记录，缺省 50（D8/Q3）。
	DeliveryHistoryLimit int `json:"DeliveryHistoryLimit,optional"`
	// StaleEventAfterHours 老路径"无匹配事件"多久后标记 stale 不再回收，缺省 24（A8/Q4）。
	StaleEventAfterHours int `json:"StaleEventAfterHours,optional"`
	// WebBaseURL 前端根地址（如 https://shiphelm.example.com），
	// 用来在推送消息里拼"在平台中打开"的链接。**没有缺省值**：各环境域名不同，
	// 猜一个只会给出打不开的链接。留空时消息照发，只是不带链接。
	WebBaseURL string `json:"WebBaseURL,optional"`
}

const (
	defaultWebhookUserMaxPerUser             = 3
	defaultWebhookUserAutoPauseAfterFailures = 10
	defaultWebhookUserFanoutIntervalSeconds  = 5
	defaultWebhookUserFanoutBatchSize        = 200
	defaultWebhookUserDeliveryRetentionDays  = 7
	defaultWebhookUserDeliveryHistoryLimit   = 50
	defaultWebhookUserStaleEventAfterHours   = 24
)

// ResolvedEnabled 个人推送是否开启。缺省关闭。
func (c WebhookUserSubscriptionsConf) ResolvedEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

func (c WebhookUserSubscriptionsConf) ResolvedMaxPerUser() int {
	return positiveOrDefault(c.MaxPerUser, defaultWebhookUserMaxPerUser)
}

func (c WebhookUserSubscriptionsConf) ResolvedAutoPauseAfterFailures() int {
	return positiveOrDefault(c.AutoPauseAfterFailures, defaultWebhookUserAutoPauseAfterFailures)
}

func (c WebhookUserSubscriptionsConf) ResolvedFanoutIntervalSeconds() int {
	return positiveOrDefault(c.FanoutIntervalSeconds, defaultWebhookUserFanoutIntervalSeconds)
}

func (c WebhookUserSubscriptionsConf) ResolvedFanoutBatchSize() int {
	return positiveOrDefault(c.FanoutBatchSize, defaultWebhookUserFanoutBatchSize)
}

func (c WebhookUserSubscriptionsConf) ResolvedDeliveryRetentionDays() int {
	return positiveOrDefault(c.DeliveryRetentionDays, defaultWebhookUserDeliveryRetentionDays)
}

func (c WebhookUserSubscriptionsConf) ResolvedDeliveryHistoryLimit() int {
	return positiveOrDefault(c.DeliveryHistoryLimit, defaultWebhookUserDeliveryHistoryLimit)
}

func (c WebhookUserSubscriptionsConf) ResolvedStaleEventAfterHours() int {
	return positiveOrDefault(c.StaleEventAfterHours, defaultWebhookUserStaleEventAfterHours)
}

// positiveOrDefault 只把 >0 当作"配了"，0 与负数一律走缺省。
// Nacos 里漏配某一项时拿到的是零值，不能当成"配成 0"。
func positiveOrDefault(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

type WebhookConf struct {
	// AllowedPrivateOrigins permits only exact deployment-owned HTTP(S) origins on private networks.
	AllowedPrivateOrigins []string `json:"AllowedPrivateOrigins,optional"`
	// Enabled 是 webhook 总开关：nil/缺省=开启（向后兼容）；显式 false 时彻底关闭
	// webhook —— 不写 outbox 事件、不跑投递 worker、不同步订阅（业务变更不再触发任何
	// webhook 逻辑，避免无权限/无消费方时仍写 webhook_events）。
	Enabled                   *bool            `json:"Enabled,optional"`
	WorkerEnabled             *bool            `json:"WorkerEnabled,optional"`
	InitialDelaySeconds       int              `json:"InitialDelaySeconds,optional"`
	DispatchIntervalSeconds   int              `json:"DispatchIntervalSeconds,optional"`
	DeliveryIntervalSeconds   int              `json:"DeliveryIntervalSeconds,optional"`
	RetentionIntervalSeconds  int              `json:"RetentionIntervalSeconds,optional"`
	EventRetentionDays        int              `json:"EventRetentionDays,optional"`
	AttemptRetentionDays      int              `json:"AttemptRetentionDays,optional"`
	MaxConcurrency            int              `json:"MaxConcurrency,optional"`
	MaxRequestsPerMinute      int              `json:"MaxRequestsPerMinute,optional"`
	DeliveryWorkerConcurrency int              `json:"DeliveryWorkerConcurrency,optional"`
	MaxRetries                int              `json:"MaxRetries,optional"`
	BatchSize                 int              `json:"BatchSize,optional"`
	SecretEncryptionKey       string           `json:"SecretEncryptionKey,optional"`
	Nexus                     NexusWebhookConf `json:"Nexus,optional"`
	// UserSubscriptions 个人推送（REQ-3732）：面向每个人的 Webhook。
	// 与上面那些字段服务的"预置/管理员范围订阅"是两套语义，所以单独成块。
	UserSubscriptions WebhookUserSubscriptionsConf `json:"UserSubscriptions,optional"`
	// DeprecatedRoutes 老路径下线名单：按 HTTP 接口维度配置。
	// 命中此名单的接口不再写 webhook_events（即使 Enabled=true）。
	// 灰度时按接口逐个加入，全部接口加完后即可关闭 Webhook.Enabled。
	DeprecatedRoutes []WebhookDeprecatedRoute `json:"DeprecatedRoutes,optional"`
}

// WebhookDeprecatedRoute 标识已迁移到新路径、可停止写老 outbox 的接口。
type WebhookDeprecatedRoute struct {
	// Method HTTP 方法，如 "POST"、"PATCH"；"*" 匹配所有方法。
	Method string `json:"Method,optional"`
	// Path HTTP 路径，支持单级通配符后缀，如 "/api/requirements/*"。
	Path string `json:"Path,optional"`
}

// RealtimeConf 控制界面对"外部写入"的感知（REQ-3774 子需求 C）。
//
// 两档都可以单独关：SSE 关掉就退回纯探针，探针间隔设 0 就退回只有聚焦刷新。
// 三档互不依赖，任何一档出问题都不会让页面比改动之前更差。
type RealtimeConf struct {
	SSE   RealtimeSSEConf   `json:"SSE,optional"`
	Probe RealtimeProbeConf `json:"Probe,optional"`
}

type RealtimeSSEConf struct {
	// Enabled nil/缺省=开启。显式 false 时 /api/realtime/stream 直接返回 503，
	// 前端据此退回探针模式。
	Enabled *bool `json:"Enabled,optional"`
	// MaxObjectsPerConnection 单条连接最多订阅多少个对象，默认 20。
	MaxObjectsPerConnection int `json:"MaxObjectsPerConnection,optional"`
	// MaxConnectionSeconds 单条连接最长存活秒数，默认 600；到点服务端主动断开，
	// 浏览器的 EventSource 会自己重连。这是名额泄漏的兜底：网关把上游连接攥着不放、
	// 或客户端断开而服务端没感知时，连接会一直挂着，名额永不归还——
	// 2026-09-10 test 实测 5 次之后该用户永久 429，直到 pod 重启。有了上限，
	// 任何一种"服务端没感知到断开"最多占名额这么久。设 0 表示不限（不建议）。
	MaxConnectionSeconds int `json:"MaxConnectionSeconds,optional"`
	// PaddingBytes 每次连接与每个信号帧后面附带的 SSE 注释填充字节数，默认 8192，0 = 不填充。
	// 对付中间层"攒满一块才放"的缓冲：2026-09-10 test 实测，Abee 的高吞吐流被放成
	// "一次多个字"，而实时信号流一帧才 ~100 字节、之后沉默，连首帧都攒不出来。
	// 注释行（冒号开头）浏览器一律忽略，只多几 KB 空字节；网关将来配了放行也无副作用。
	PaddingBytes *int `json:"PaddingBytes,optional"`
	// MaxConnectionsPerUser 单用户最多几条连接，默认 5。挡的是"页面漏关连接"
	// 把单副本的连接数吃光。
	MaxConnectionsPerUser int `json:"MaxConnectionsPerUser,optional"`
}

type RealtimeProbeConf struct {
	// IntervalSeconds 前端在 SSE 未连接时的版本探针间隔，默认 30 秒。
	// 依据是协作动作的人类感知阈值 10–30 秒；设 0 表示不探。
	IntervalSeconds int `json:"IntervalSeconds,optional"`
}

// RealtimeSSEEnabled 返回 SSE 主通道是否启用（**nil/缺省 = 关闭**）。
//
// 2026-09-16 由 fail-open 改为 fail-closed，起因是一次生产 P0：
// 这条通道能不能用，取决于**外层网关有没有给 /api/realtime/ 放行流式响应**——
// 那是进程之外的环境配置，代码无从确认。此前缺省即开启，于是在网关尚未放行的环境里
// 它自动上线：连接建立后首帧被网关缓冲扣住，既不成功也不失败，长期占着
// 每用户连接名额与浏览器的每域名连接数，最终把同域名下的正常接口一起饿死
// （现象是开到第 6 个需求页签就"加载用户信息失败"，连重新登录都发不出去）。
//
// 一个依赖外部环境配置才能成立的功能，不该在没人显式开启时自己上线。
// 现在必须显式配 true 才开；且按约定，**配 true 就代表网关侧已经放行并验证过**
// （判据：curl -N 打这条流能立刻收到首帧）。
func (c *Config) RealtimeSSEEnabled() bool {
	if c == nil || c.Realtime.SSE.Enabled == nil {
		return false
	}
	return *c.Realtime.SSE.Enabled
}

// RealtimeMaxObjectsPerConnection 单连接对象数上限。
func (c *Config) RealtimeMaxObjectsPerConnection() int {
	if c == nil || c.Realtime.SSE.MaxObjectsPerConnection <= 0 {
		return 20
	}
	return c.Realtime.SSE.MaxObjectsPerConnection
}

// RealtimeMaxConnectionsPerUser 单用户连接数上限。
func (c *Config) RealtimeMaxConnectionsPerUser() int {
	if c == nil || c.Realtime.SSE.MaxConnectionsPerUser <= 0 {
		return 5
	}
	return c.Realtime.SSE.MaxConnectionsPerUser
}

// RealtimePaddingBytes 返回每次连接 / 每个信号帧附带的注释填充大小。
// 没配 = 8192；显式配 0 = 关闭；负数按 0 处理。用指针是为了区分"没写"和"写了 0"，
// 与同结构里 Enabled *bool 一个道理。
func (c *Config) RealtimePaddingBytes() int {
	if c == nil || c.Realtime.SSE.PaddingBytes == nil {
		return 8192
	}
	if *c.Realtime.SSE.PaddingBytes < 0 {
		return 0
	}
	return *c.Realtime.SSE.PaddingBytes
}

// RealtimeMaxConnectionLifetime 返回单条 SSE 连接的最长存活时间（默认 10 分钟，0 = 不限）。
func (c *Config) RealtimeMaxConnectionLifetime() time.Duration {
	if c == nil || c.Realtime.SSE.MaxConnectionSeconds < 0 {
		return 10 * time.Minute
	}
	if c.Realtime.SSE.MaxConnectionSeconds == 0 {
		return 10 * time.Minute
	}
	return time.Duration(c.Realtime.SSE.MaxConnectionSeconds) * time.Second
}

// RealtimeProbeIntervalSeconds 前端探针间隔（秒）。
func (c *Config) RealtimeProbeIntervalSeconds() int {
	if c == nil || c.Realtime.Probe.IntervalSeconds < 0 {
		return 30
	}
	if c.Realtime.Probe.IntervalSeconds == 0 {
		return 30
	}
	return c.Realtime.Probe.IntervalSeconds
}

// RequestEventConf controls the request_events logging middleware.
type RequestEventConf struct {
	// Enabled 总开关：nil/缺省=关闭；显式 true 时启用请求事件记录。
	Enabled *bool `json:"Enabled,optional"`
	// InnerArtifactEnabled 已废弃，仅保留用于兼容旧配置。内部任务物料写
	// 接口与其他写接口统一跟随 RequestEvent.Enabled。
	InnerArtifactEnabled *bool `json:"InnerArtifactEnabled,optional"`
	// IgnoreList 忽略名单，命中的路由不记录 request_events。
	IgnoreList []AuthAPI `json:"IgnoreList,optional"`
}

// RequestEventEnabled 返回 request_events 中间件是否启用。
func (c *Config) RequestEventEnabled() bool {
	if c == nil {
		return false
	}
	if c.RequestEvent.Enabled != nil {
		return *c.RequestEvent.Enabled
	}
	return false
}

// InnerArtifactRequestEventEnabled 返回内部任务物料写接口是否启用请求事件采集。
// artifact 已切换到 request_events → event-consumer → nexus_outbox 单通道，
// 因此不再允许旧的独立灰度开关关闭这条链路。
func (c *Config) InnerArtifactRequestEventEnabled() bool {
	return c != nil && c.RequestEventEnabled()
}

// EventConsumerConf controls the new event-consumer path (request_events polling
// → route matching → payload building → nexus outbox → webhook dispatch).
type EventConsumerConf struct {
	// Enabled 新路径总开关：nil/缺省=关闭；显式 true 时启用新路径。
	// 灰度建议：先在测试环境开启，确认 payload 与 Nexus 消费正常后再切生产。
	Enabled *bool `json:"Enabled,optional"`
	// Routes 新路径路由列表（对应拓扑 YAML 中的 route 定义）。
	// 为空时按拓扑 YAML 自动发现；显式配置时可精确控制哪些 route 参与匹配。
	Routes []string `json:"Routes,optional"`
	// BatchSize 每次从 request_events 拉取的批次大小，默认 50。
	BatchSize int `json:"BatchSize,optional"`
	// PollIntervalSeconds 轮询 request_events 的间隔秒数，默认 5。
	PollIntervalSeconds int `json:"PollIntervalSeconds,optional"`
}

// ActivityConf controls system-event outbox delivery. It is independent from
// webhook publishing: activity events remain internal MongoDB timeline data.
type ActivityConf struct {
	Enabled                 *bool `json:"Enabled,optional"`
	WorkerEnabled           *bool `json:"WorkerEnabled,optional"`
	DispatchIntervalSeconds int   `json:"DispatchIntervalSeconds,optional"`
	BatchSize               int   `json:"BatchSize,optional"`
}

// AvatarSyncConf controls periodic sync of users.avatar_url from Lark plugin API.
type AvatarSyncConf struct {
	Enabled             *bool `json:"Enabled,optional"`
	WorkerEnabled       *bool `json:"WorkerEnabled,optional"`
	IntervalSeconds     int   `json:"IntervalSeconds,optional"`
	InitialDelaySeconds int   `json:"InitialDelaySeconds,optional"`
	BatchSize           int   `json:"BatchSize,optional"`
}

// ObjectStorageConf configures the backend-owned object storage client.
type ObjectStorageConf struct {
	Enabled           bool   `json:"Enabled,optional"`
	Provider          string `json:"Provider,optional"`
	Bucket            string `json:"Bucket,optional"`
	Endpoint          string `json:"Endpoint,optional"`
	BaseURL           string `json:"BaseURL,optional"`
	Region            string `json:"Region,optional"`
	AccessKey         string `json:"AccessKey,optional"` // Legacy COS only; S3 uses the AWS default credential chain.
	SecretKey         string `json:"SecretKey,optional"` // Legacy COS only.
	LocalRoot         string `json:"LocalRoot,optional"`
	BasePath          string `json:"BasePath,optional"`
	SignURLTTLSeconds int    `json:"SignURLTTLSeconds,optional"`
	// UploadEnv 富文本物料上传 S3 路径中的 env 段（artifact/{env}/{projectId}/...）。
	// 为空时按 RestConf.Mode 归一化为 dev/prod/pre/test；Mode 也为空时回退 dev。
	UploadEnv string `json:"UploadEnv,optional"`
	// S3BaseUrl 富文本物料上传响应里拼的公网域名前缀（与 ObjectStorage.BaseURL 区别：BaseURL
	// 同时充当 SDK Endpoint 兜底，而 S3BaseUrl 只用于拼响应 URL，避免 BaseURL 被 Endpoint 占用）。
	// 为空时回退到 BaseURL；都为空时 UploadProjectMaterial 返回 503。
	S3BaseUrl string `json:"S3BaseUrl,optional"`
}

// ImageBedConf configures the public-readable "image bed" bucket used for
// replacing local file references in task artifacts with persistent URLs.
// Reuses the same S3 SDK pipeline as ObjectStorage; isolated via BasePath
// (default "image-bed") and PublicURLTemplate.
type ImageBedConf struct {
	Enabled             bool     `json:"Enabled,optional"`
	Provider            string   `json:"Provider,optional"`
	Bucket              string   `json:"Bucket,optional"`
	Region              string   `json:"Region,optional"`
	Endpoint            string   `json:"Endpoint,optional"`
	BaseURL             string   `json:"BaseURL,optional"`
	AccessKey           string   `json:"AccessKey,optional"` // Legacy COS only; S3 uses the AWS default credential chain.
	SecretKey           string   `json:"SecretKey,optional"` // Legacy COS only.
	BasePath            string   `json:"BasePath,optional"`
	PublicURLTemplate   string   `json:"PublicURLTemplate,optional"`
	AllowedMimePrefixes []string `json:"AllowedMimePrefixes,optional"`
	MaxBytes            int      `json:"MaxBytes,optional"`
	SignURLTTLSeconds   int      `json:"SignURLTTLSeconds,optional"`
	UploadEnv           string   `json:"UploadEnv,optional"`
}

// StorageMigrationConf contains feature flags for object-storage rollout.
type StorageMigrationConf struct {
	DocumentWriteObjectEnabled bool `json:"DocumentWriteObjectEnabled,optional"`
	DocumentReadObjectEnabled  bool `json:"DocumentReadObjectEnabled,optional"`
	SkillUploadObjectEnabled   bool `json:"SkillUploadObjectEnabled,optional"`
	SkillReadObjectEnabled     bool `json:"SkillReadObjectEnabled,optional"`
}

// RequirementInteractionPolicyConf controls requirement-detail restrictions by lead business line.
// Empty values preserve the existing unrestricted behavior.
type RequirementTypeSwitchConf struct {
	RegularTemplateID string `json:"RegularTemplateID,optional"`
	QuickTemplateID   string `json:"QuickTemplateID,optional"`
}

type RequirementInteractionPolicyConf struct {
	ControlledBusinessLineID                 string   `json:"ControlledBusinessLineID,optional"`
	RestrictedTagCodes                       []string `json:"RestrictedTagCodes,optional"`
	HideGatePayOutsideControlledBusinessLine bool     `json:"HideGatePayOutsideControlledBusinessLine,optional"`
}

func (c RequirementInteractionPolicyConf) Validate() error {
	knownTagCodes := map[string]struct{}{
		"promo": {}, "seo_acceptance": {}, "risk_acceptance": {}, "security_acceptance": {},
		"ts_group_message": {}, "ts_announcement": {}, "ts_help_center_doc": {}, "ts_special_training": {},
		"gatepay_l0_no_impact": {}, "gatepay_l1_potential_impact": {}, "gatepay_l2_needs_change": {},
	}
	seen := make(map[string]struct{}, len(c.RestrictedTagCodes))
	for _, rawCode := range c.RestrictedTagCodes {
		code := strings.TrimSpace(rawCode)
		if code == "" {
			return errors.New("RequirementInteractionPolicy.RestrictedTagCodes contains an empty TagCode")
		}
		if _, ok := knownTagCodes[code]; !ok {
			return fmt.Errorf("RequirementInteractionPolicy.RestrictedTagCodes contains unknown TagCode %q", code)
		}
		if _, ok := seen[code]; ok {
			return fmt.Errorf("RequirementInteractionPolicy.RestrictedTagCodes duplicates TagCode %q", code)
		}
		seen[code] = struct{}{}
	}
	return nil
}

func (c RequirementInteractionPolicyConf) NormalizedControlledBusinessLineID() string {
	return strings.TrimSpace(c.ControlledBusinessLineID)
}

// WorkbenchConf controls personal-workbench data visibility.
type FeatureFlagsConf struct {
	// ShowMcpSkillMenu 是否展示"MCP&Skill配置"页面菜单；nil 时默认 true（向后兼容）。
	ShowMcpSkillMenu *bool `json:"ShowMcpSkillMenu,optional"`
	// ResourcePoolExcludeTestSpace 为 true 时，资源池选项去掉名为「测试空间」或指定 ID 的空间。未配置时默认 false。
	ResourcePoolExcludeTestSpace *bool `json:"ResourcePoolExcludeTestSpace,optional"`
	// CaseManagement 用例管理平台配置（仅 qc-infra 地址；灰度开关已下线，无放量配置项）。
	CaseManagement CaseManagementConf `json:"CaseManagement,optional"`
}

// CaseManagementConf 用例管理平台配置。灰度开关（Enabled / PilotBusinessIDs）已下线：
// 用例域与 BUG/需求管理一致无功能开关，可见性与数据访问仅由用户业务线授权收敛。
type CaseManagementConf struct {
	// QCInfraBaseURL 可选外部 QC 代理服务地址；留空时禁用远端 QC 拉取，不影响本地 Markdown 用例导入。
	QCInfraBaseURL string `json:"QCInfraBaseURL,optional"`
}

// WorkbenchConf controls personal-workbench data visibility.
type WorkbenchConf struct {
	// ExcludedSpaceIDs lists spaces whose cards and mention comments must not appear on the personal workbench.
	// It is empty by default so existing environments keep their current behavior.
	ExcludedSpaceIDs []string `json:"ExcludedSpaceIDs,optional"`
}

// WorkbenchExcludedSpaceIDs returns a stable, sanitized exclusion list for SQL queries.
func (c *Config) WorkbenchExcludedSpaceIDs() []string {
	if c == nil || len(c.Workbench.ExcludedSpaceIDs) == 0 {
		return nil
	}
	result := make([]string, 0, len(c.Workbench.ExcludedSpaceIDs))
	seen := make(map[string]struct{}, len(c.Workbench.ExcludedSpaceIDs))
	for _, value := range c.Workbench.ExcludedSpaceIDs {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// ReleaseTagRoleKeyMappingConf 配置角色 key 到发布端的分组映射。
// 配置来源为 Nacos：ReleaseTag.RoleKeyMapping.FE/APP/SERVER。
type ReleaseTagRoleKeyMappingConf struct {
	FE     []string `json:"FE,optional"`
	APP    []string `json:"APP,optional"`
	SERVER []string `json:"SERVER,optional"`
}

// ReleaseTagConf 配置需求发布端推荐规则。
type ReleaseTagConf struct {
	RoleKeyMapping ReleaseTagRoleKeyMappingConf `json:"RoleKeyMapping,optional"`
}

// MigrationConf 工作项数据迁移配置
type MigrationConf struct {
	// Enabled 是否启用迁移接口，默认 false
	Enabled bool `json:"Enabled,optional"`
	// BatchSize 单次迁移批量大小，默认 100
	BatchSize int `json:"BatchSize,optional"`
}

// MeegleMetricConf 配置 Meegle 效能度量同步服务。
//
// BaseURL 形如：http://10.1.1.46:8080，不含末尾斜杠；后端会请求
// /api/meegle/baseline 拉取传统模式交付周期基线。
type MeegleMetricConf struct {
	BaseURL        string `json:"BaseURL,optional"`
	TimeoutSeconds int    `json:"TimeoutSeconds,optional"`
}

func (m MeegleMetricConf) Enabled() bool {
	return strings.TrimSpace(m.BaseURL) != ""
}

// MetricsAIConf 配置指标页 AI 诊断网关。APIKey 应通过环境变量注入，不要写入前端。
type MetricsAIConf struct {
	BaseURL        string `json:"BaseURL,optional"`
	APIKey         string `json:"APIKey,optional"`
	Rule           string `json:"Rule,optional"`
	AppID          string `json:"AppID,optional"`
	Model          string `json:"Model,optional"`
	TimeoutSeconds int    `json:"TimeoutSeconds,optional"`
}

func (m MetricsAIConf) Enabled() bool {
	return strings.TrimSpace(m.BaseURL) != "" &&
		strings.TrimSpace(m.APIKey) != "" &&
		strings.TrimSpace(m.Model) != ""
}

// RequirementBatchDefaultsConf 配置批量建需求的服务端缺省值（T30，PD 拍板）。
//
// PD 要求批量建需求不再追问项目/模板/业务线：项目与业务线落"无"占位（见
// RequirementPlaceholderConf），优先级默认 P2（REQ-9756）。
//
// 模板不在这里配置：T64 起 agent-mcp 建需求（单条与批量）都不再单独解析模板，template_id
// 留空时直接透传给 createRequirementInTx，和手动创建走同一个 resolvePublishedTemplate 回落
// （is_default=true 的那条）。此前用独立的 TemplateKey 精确匹配，实测反而制造了"AI 建的需求
// 和手动建的需求模板不一样"的分裂（is_default 指向「产品需求」，TemplateKey 配的是「产研需求」）
// ——2026-08-24 PD 改口径：线上本来就只有一个默认模板，两条路径必须用同一个，不需要
// 也不应该有第二套配置。
type RequirementBatchDefaultsConf struct {
	// Priority 批量建需求缺省优先级；留空回落 P2（REQ-9756）。
	// 单独一项而不是复用工作项的 agentDefaultWorkItemPriority：那个常量工作项也在用，
	// 动它会把工作项默认优先级一起改掉。
	Priority string `json:"Priority,optional"`
}

// LimenWebConf pins the Web Abee identity, upstream and workload token together.
type LimenWebConf struct {
	BaseURL            string   `json:"BaseURL"`
	AssistantID        string   `json:"AssistantID"`
	Token              string   `json:"Token"`
	LegacyAssistantIDs []string `json:"LegacyAssistantIDs,optional"`
}

// LimenConf 配置 Abee→limen 薄代理（/api/abee/limen/* 转发）。
// 方案见 docs/jory/codriver-ai/方案-Abee切换limen后端-端到端技术方案-v3-2026-08-12.md 第三章。
type LimenConf struct {
	// Web optionally gives the Codrive Web proxy its own runtime. Lark and
	// background workers continue to read the top-level Limen settings.
	Web *LimenWebConf `json:"Web,optional"`
	// SandboxBaseURL 按环境在 Nacos 配置 Sandbox 服务根地址；不能使用 Limen 网关地址。
	// Abee/日报/逐作者核实/需求审查在业务调用结束并读取结果后回收预热 Pod。
	// 留空不发删除请求；配置后重启 Backend 使各服务端 client 生效。
	SandboxBaseURL string `json:"SandboxBaseURL,optional"`
	// BaseURL limen 网关地址，例如 https://limen.example.com；转发目标 = BaseURL + "/limen/api/v1"。
	BaseURL string `json:"BaseURL,optional"`
	// AssistantID Codrive 自己的 limen 助手 id。经 GET /api/abee/config 下发给前端，前端每次
	// run 与会话历史过滤都用它；limen 按它隔离会话历史，必须是 Codrive 专用助手，不能借用
	// 别的业务的助手（会双向污染）。代理本身不消费；改动后重启 api 生效。
	AssistantID string `json:"AssistantID,optional"`
	// ModelName and ExpertKey configure server-side Abee channels and must stay aligned with Web.
	ModelName             string `json:"ModelName,optional"`
	ExpertKey             string `json:"ExpertKey,optional"`
	DailySummaryExpertKey string `json:"DailySummaryExpertKey,optional"`
	// Empty keeps the existing generation path; set only after quality regression.
	DailySummaryEditorExpertKey string `json:"DailySummaryEditorExpertKey,optional"`
	// Optional read_file-only preset for turns without uploads; empty preserves legacy routing.
	DailySummaryOrdinaryTextExpertKey string `json:"DailySummaryOrdinaryTextExpertKey,optional"`
	// ProjectStakeholderExpertKey selects the tool-free ISH expert for project document analysis.
	ProjectStakeholderExpertKey string `json:"ProjectStakeholderExpertKey,optional"`

	// DailySummaryOrdinaryExpertKey is an isolated no-Codrive-session summary
	// expert for joined ordinary groups. It is never a fallback identity.
	DailySummaryOrdinaryExpertKey string `json:"DailySummaryOrdinaryExpertKey,optional"`
	DailyVerifyExpertKey          string `json:"DailyVerifyExpertKey,optional"`
	TodoExtractExpertKey          string `json:"TodoExtractExpertKey,optional"`
	TodoReviewExpertKey           string `json:"TodoReviewExpertKey,optional"`
	TodoExtractTextExpertKey      string `json:"TodoExtractTextExpertKey,optional"`
	TodoReviewTextExpertKey       string `json:"TodoReviewTextExpertKey,optional"`
	TodoQueryExpertKey            string `json:"TodoQueryExpertKey,optional"`
	// LegacyAssistantIDs 迁移期兼容：切到 Codrive 专用助手之前，Abee 借用的是别的业务的
	// 助手，那批老会话的 metadata.assistant_id 停留在旧 id 上，只按 AssistantID 过滤会让
	// 用户"历史全没了"。这里配上该环境被借用过的旧助手 id，前端会额外拉一路旧会话
	// （并按 metadata.source=="abee" 二次过滤，避免把同一旧助手下别的业务的会话混进来）。
	// 老会话自然迁移完之后清空本项即可，前端那路查询随之关闭，无需改代码。
	LegacyAssistantIDs []string `json:"LegacyAssistantIDs,optional"`
	// Token limen 平台给「Codriver Abee」这条业务发放的接入令牌（GA-1887 Token 空间隔离）。
	// 代理转发时以 X-Limen-Token 头带上；它绑定了允许的模型名单（gateway-codriveAbee-*），
	// 不带或带错，limen 对 runs/stream、runs/wait 回 403 model_token_denied。
	// 三个环境各一把，只写 Nacos；为空时不发该头（limen 未启用校验前行为不变），启动打警告。
	Token string `json:"Token,optional"`
	// DebugToken 仅本地调试：非空时代理用它替代用户 cookie 注入 x-limen-codrive-token
	// （本地登录态是假身份，其 cookie token 在测试环境 agent-mcp 上无效）。
	// 测试环境/生产必须留空——非空时启动会打一条 Severe 级警告日志。
	DebugToken string `json:"DebugToken,optional"`
	// LarkDebugToken 仅供 Backend 内置 Lark Worker 调用 Limen；不影响 Web Cookie/DebugToken。
	// 留空时 Lark 不发送 Token 头，也不回退到 DebugToken。修改后重启 Backend 生效。
	LarkDebugToken string `json:"LarkDebugToken,optional"`
	// ProxyTimeoutSeconds 代理路由超时（秒）；<=0 表示不限时，适配 SSE 长连接。
	ProxyTimeoutSeconds int `json:"ProxyTimeoutSeconds,optional"`
}

// MigrationEnabled 是否启用工作项迁移功能
func (c *Config) MigrationEnabled() bool {
	if c == nil {
		return false
	}
	return c.Migration.Enabled
}

// MigrationBatchSize 返回迁移批量大小，默认 100
func (c *Config) MigrationBatchSize() int {
	if c == nil || c.Migration.BatchSize <= 0 {
		return 100
	}
	return c.Migration.BatchSize
}

// MCPConfigTarget 定义一个 MCP 配置文件目标（如 cursor、claude-cli、claude-gui 等）。
type MCPConfigTarget struct {
	// Type 配置目标类型，与平台注册表命名一致，如 "cursor"、"claude-cli"、"claude-gui"、"codex-cli"、"codex-gui"。
	Type string `json:"Type,optional"`
	// Paths 配置文件路径列表，支持多个路径（如 Claude Desktop 的 Claude/ 和 Claude-3p/），路径中的 ~ 由 local-gateway 展开。
	Paths []string `json:"Paths,optional"`
}

// PluginTarget 定义一个 Plugin 安装目标。
type PluginTarget struct {
	// Type 平台类型，如 "cursor"、"claude-cli"、"claude-gui"、"codex-cli"、"codex-gui"。
	Type string `json:"Type,optional"`
	// InstallPath 插件安装目录，支持 {{version}} 占位符。
	InstallPath string `json:"InstallPath,optional"`
	// Paths 需要同步更新的配置文件路径列表（Cursor 为空表示不改配置）。
	Paths []string `json:"Paths,optional"`
}

// MCPConf MCP 配置目标管理。
type MCPConf struct {
	// ConfigTargets 配置文件目标列表，由 Nacos 下发，local-gateway 据此安装/检查 MCP。
	// 已废弃：请使用 InstallTargets.MCP 替代。
	ConfigTargets []MCPConfigTarget `json:"ConfigTargets,optional"`
}

// InstallTargetsConf 统一组件安装目标配置，由 Nacos 下发。
type InstallTargetsConf struct {
	// MCP MCP 配置文件目标列表。
	MCP []MCPConfigTarget `json:"MCP,optional"`
	// Plugin Plugin 安装目标列表。
	Plugin []PluginTarget `json:"Plugin,optional"`
	// DeprecatedPaths 按 platform 分组的过期目录清理列表。
	DeprecatedPaths map[string][]string `json:"DeprecatedPaths,optional"`
}

// MongoConf 配置 MongoDB 连接（独立于 PostgreSQL），供 Topic/协作 与工作台分类等模块使用。
type MongoConf struct {
	// Enabled 为 true 且 URI 非空时才连接；默认关闭，保证旧部署不受影响。
	Enabled bool `json:"Enabled,optional"`
	// URI MongoDB 连接串；为空时回退环境变量 MONGODB_URI。
	URI string `json:"URI,optional"`
	// Database 库名，默认 ai_product（与 Pilot 一致）。
	Database string `json:"Database,optional"`
	// TimeoutSeconds 连接/ping 超时秒数，默认 10。
	TimeoutSeconds int `json:"TimeoutSeconds,optional"`
	// MaxPoolSize 连接池上限，默认 50。
	MaxPoolSize uint64 `json:"MaxPoolSize,optional"`
	// MinPoolSize 连接池下限，默认 0。
	MinPoolSize uint64 `json:"MinPoolSize,optional"`
	// ShardingEnabled enables shard-key bootstrap through a mongos endpoint.
	// Leave false for standalone and replica-set deployments.
	ShardingEnabled bool `json:"ShardingEnabled,optional"`
}

// RequirementReviewAIConf 配置需求信息审查和 PRD 质量审查调用的 Limen AI 服务。
// 配置由 YAML/Nacos 下发；AI 不可用时有效 PRD 的质量审查标记失败并允许重试。
type RequirementReviewAIConf struct {
	// InfoReviewSkipUserIDs 跳过自动信息审查的触发用户 UUID，沿用 AI 失败后的人工确认流程。
	InfoReviewSkipUserIDs []string `json:"InfoReviewSkipUserIDs,optional"`
	// LimenToken limen 平台给「Codriver Agent」这条业务发放的接入令牌（GA-1887）。
	// 需求信息审查 / PRD 质量审查 / 协作评估三处共用；绑定模型名单 gateway-codriveAgent-*，
	// 与 Abee 那把（Limen.Token）不是同一个。为空时不发该头，启动打警告。
	LimenToken  string `json:"LimenToken,optional"`
	Enabled     bool   `json:"Enabled,optional"`
	BaseURL     string `json:"BaseURL,optional"`
	AssistantID string `json:"AssistantID,optional"`
	ModelName   string `json:"ModelName,optional"`
	// GateUserID 已废弃，仅为兼容旧 Nacos 配置保留；审查调用使用触发用户 UUID。
	GateUserID     string `json:"GateUserID,optional"`
	TimeoutSeconds int    `json:"TimeoutSeconds,optional"`
	// QualityTimeoutSeconds 独立控制 PRD 质量审查超时，默认 600 秒。
	QualityTimeoutSeconds int `json:"QualityTimeoutSeconds,optional"`
	// DebugLogPayloads 仅用于调试 Limen 请求；会输出完整需求快照和 AI 原始响应。
	// 生产/Nacos 默认 false，需要时显式开启。
	DebugLogPayloads bool `json:"DebugLogPayloads,optional"`
}

func (c RequirementReviewAIConf) ShouldSkipInfoReview(actorID string) bool {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return false
	}
	for _, userID := range c.InfoReviewSkipUserIDs {
		if strings.TrimSpace(userID) == actorID {
			return true
		}
	}
	return false
}

// TopicConf 协作(Topic)模块开关与 Bridge 接入参数。
type TopicConf struct {
	// Enabled 为 true 且 Mongo 可用时启用协作模块。
	Enabled bool `json:"Enabled,optional"`
	// BridgeMode 编排拓扑："browser"(默认/Mode A，前端驱动本机 bridge) | "cloud"(Mode B)。
	BridgeMode string `json:"BridgeMode,optional"`
	// BridgeBaseURL Mode B 时云端直连 bridge 的地址（Mode A 不用）。
	BridgeBaseURL string `json:"BridgeBaseURL,optional"`
	// BridgeSecret Mode B 时与 bridge 共享的 Bearer 密钥（Mode A 不用）。
	BridgeSecret string `json:"BridgeSecret,optional"`
	// IngestSecret Mode A 时校验来自客户端/网关的事件回灌（可选，叠加用户会话鉴权）。
	IngestSecret string `json:"IngestSecret,optional"`
	// OrchestratorTimeoutSeconds 编排决策超时秒数，默认 30。
	OrchestratorTimeoutSeconds int `json:"OrchestratorTimeoutSeconds,optional"`
}

// TelemetryExporterConf controls OpenTelemetry exporter behavior that go-zero
// does not expose directly in trace.Config.
type TelemetryExporterConf struct {
	// TimeoutSeconds controls OTLP exporter and batch processor export timeout.
	// Defaults to the OpenTelemetry SDK value when unset.
	TimeoutSeconds int `json:"TimeoutSeconds,optional"`
}

// AgentMCPConf configures the trusted Agent MCP channel.
type AgentMCPConf struct {
	// BugReadToken authorizes only the separate BUG credential management surface.
	BugReadToken string `json:"BugReadToken,optional"`
	ServiceToken string `json:"ServiceToken,optional"`
	// PublicBaseURL 是外部 Agent 客户端连接 MCP 用的根地址（协议 + 域名，不带路径），
	// 每个环境不同，并且**不等于页面域名**：页面域名挂着 SSO 网关，会把 /agent-mcp/*
	// 302 到登录页，MCP 客户端处理不了。前端不得按 hostname 推导，一律以本配置为准。
	PublicBaseURL string `json:"PublicBaseURL,optional"`
	// AttachmentUploadBaseURL overrides PublicBaseURL for CLI file uploads when
	// the public API has a separate HTTPS entry point.
	AttachmentUploadBaseURL string `json:"AttachmentUploadBaseURL,optional"`
	// CatalogBaseURL 是 backend 读取工具目录用的地址；留空则复用 PublicBaseURL。
	CatalogBaseURL string `json:"CatalogBaseURL,optional"`
	// IdempotencyReplayWindowSeconds 改状态/转换/通知类写工具的幂等重放窗口（秒），默认 600。
	// 同一 actor 在窗口内重发同样内容才会命中重放；创建类工具不受此限（见
	// agentIdempotencyReplayPolicy）。0 或负数按默认值处理。
	IdempotencyReplayWindowSeconds int `json:"IdempotencyReplayWindowSeconds,optional"`
}

// AgentMCPIdempotencyReplayWindow 返回改状态类写工具的幂等重放窗口（默认 10 分钟）。
func (c *Config) AgentMCPIdempotencyReplayWindow() time.Duration {
	if c == nil || c.AgentMCP.IdempotencyReplayWindowSeconds <= 0 {
		return 10 * time.Minute
	}
	return time.Duration(c.AgentMCP.IdempotencyReplayWindowSeconds) * time.Second
}

const (
	// AgentMCPEndpointPath 与 apps/agent-mcp 的 mcp-routes.ts 保持一致。
	AgentMCPEndpointPath = "/agent-mcp/external/mcp"
	// AgentMCPCursorEndpointPath 是 Cursor 兼容端点：Cursor 的工具名校验器
	// 不接受 codrive.bug.save 里的点号，只能用下划线别名。
	AgentMCPCursorEndpointPath = "/agent-mcp/external/cursor/mcp"
)

// AgentMCPPublicBaseURL 返回规范化后的公共 MCP 根地址；未配置时返回空串，
// 调用方必须据此报错，绝不能拼出一份可能错误的客户端配置。
func (c *Config) AgentMCPPublicBaseURL() string {
	if c == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(c.AgentMCP.PublicBaseURL), "/")
}

// AgentMCPCatalogBaseURL 返回读取工具目录的根地址，缺省复用公共地址。
func (c *Config) AgentMCPCatalogBaseURL() string {
	if c == nil {
		return ""
	}
	if configured := strings.TrimRight(strings.TrimSpace(c.AgentMCP.CatalogBaseURL), "/"); configured != "" {
		return configured
	}
	return c.AgentMCPPublicBaseURL()
}

// MulticaConf configures the server-side Mutica integration. Credentials and
// endpoint selection are deliberately kept in backend configuration; clients
// may never submit a base URL or endpoint profile.
type MulticaConf struct {
	Enabled            bool   `json:"Enabled,optional"`
	IssueCreateEnabled bool   `json:"IssueCreateEnabled,optional"`
	BaseURL            string `json:"BaseURL,optional"`
	// CodriveBaseURL is the environment-specific public Codrive root used to
	// turn controlled artifact paths into absolute links in Mutica issues.
	CodriveBaseURL string `json:"CodriveBaseURL,optional"`
	// CodriveEnv is the environment-specific Codrive value passed to Multica
	// when an issue is created.
	CodriveEnv      string `json:"CodriveEnv,optional"`
	EndpointProfile string `json:"EndpointProfile,optional"`
	TimeoutSeconds  int    `json:"TimeoutSeconds,optional"`
	CredentialKey   string `json:"CredentialKey,optional"`
}

// ContextMCPConf keeps Context cursor encryption independent from the Agent
// MCP service credential. CursorKey is server-only and must never be accepted
// from an HTTP or MCP caller.
type ContextMCPConf struct {
	CursorKey                string `json:"CursorKey,optional"`
	NamespaceID              string `json:"NamespaceID,optional"`
	V2Enabled                bool   `json:"V2Enabled,optional"`
	SearchCursorTTLSeconds   int    `json:"SearchCursorTTLSeconds,optional"`
	EvidenceTTLSeconds       int    `json:"EvidenceTTLSeconds,optional"`
	ReadMaxLines             int    `json:"ReadMaxLines,optional"`
	ReadMaxBytes             int    `json:"ReadMaxBytes,optional"`
	PerLaneOverfetch         int    `json:"PerLaneOverfetch,optional"`
	QueryTimeoutSeconds      int    `json:"QueryTimeoutSeconds,optional"`
	PostgresLaneEnabled      bool   `json:"PostgresLaneEnabled,optional"`
	MongoTopicLaneEnabled    bool   `json:"MongoTopicLaneEnabled,optional"`
	MongoFileLaneEnabled     bool   `json:"MongoFileLaneEnabled,optional"`
	MongoActivityLaneEnabled bool   `json:"MongoActivityLaneEnabled,optional"`
	ExactStrategyEnabled     bool   `json:"ExactStrategyEnabled,optional"`
}

// ContextBackfillConf configures the Backend admin proxy to Data Platform's
// cluster-internal asynchronous Context backfill API.
type ContextBackfillConf struct {
	BaseURL        string `json:"BaseURL,optional"`
	Token          string `json:"Token,optional"`
	TimeoutSeconds int    `json:"TimeoutSeconds,optional"`
}

// ContextSyncConf controls the Backend producer that publishes file-dirty
// locators for Data Platform. The event contains no file body, storage URL, or
// credentials; Data re-loads the current PostgreSQL/S3 facts by object ID.
type ContextSyncConf struct {
	Enabled               bool     `json:"Enabled,optional"`
	NamespaceID           string   `json:"NamespaceID,optional"`
	Brokers               []string `json:"Brokers,optional"`
	FileTopic             string   `json:"FileTopic,optional"`
	QueueSize             int      `json:"QueueSize,optional"`
	PollIntervalSeconds   int      `json:"PollIntervalSeconds,optional"`
	BatchSize             int      `json:"BatchSize,optional"`
	LeaseSeconds          int      `json:"LeaseSeconds,optional"`
	PublishTimeoutSeconds int      `json:"PublishTimeoutSeconds,optional"`
	RetryBaseSeconds      int      `json:"RetryBaseSeconds,optional"`
	RetryMaxSeconds       int      `json:"RetryMaxSeconds,optional"`
}

// TransflowIntegrationConf intentionally exposes only deployment-specific
// values. Timeouts, retry counts and worker pacing use reviewed code defaults.
type TransflowIntegrationConf struct {
	Enabled    bool                  `json:"Enabled,optional"`
	APIBaseURL string                `json:"APIBaseURL,optional"`
	Outbound   TransflowOutboundConf `json:"Outbound,optional"`
	Inbound    TransflowInboundConf  `json:"Inbound,optional"`
	Sync       TransflowSyncConf     `json:"Sync,optional"`
}

type TransflowOutboundConf struct {
	AccessToken string `json:"AccessToken,optional"`
}

type TransflowInboundConf struct {
	Tokens []string `json:"Tokens,optional"`
}

type TransflowSyncConf struct {
	Enabled bool `json:"Enabled,optional"`
}

// NimbusIntegrationConf is the Codrive <-> 云枢 inbound surface. The token is
// the shared service Bearer for query APIs; query user scope comes from X-User-Key.
// Status updates arrive through Kafka, not HTTP.
type NimbusIntegrationConf struct {
	// BaseURL is the public origin for Nimbus pages.
	BaseURL string            `json:"BaseURL,optional"`
	Enabled bool              `json:"Enabled,optional"`
	Inbound NimbusInboundConf `json:"Inbound,optional"`
	Kafka   NimbusKafkaConf   `json:"Kafka,optional"`
	// InspectionTrigger fires qcinfra test runs after a successful PUBLISHED status.
	InspectionTrigger NimbusInspectionTriggerConf `json:"InspectionTrigger,optional"`
}

type NimbusInboundConf struct {
	Token string `json:"Token,optional"`
}

// NimbusInspectionTriggerConf is the outbound qcinfra webhook used after
// Nimbus reports PUBLISHED. AppID must be non-zero and must match the Kafka
// message app_id; otherwise the trigger is skipped. AppID is not sent in the
// qcinfra HTTP body. LarkWebhookURL is a dedicated Feishu custom-bot hook for
// trigger result notices.
type NimbusInspectionTriggerConf struct {
	Enabled        bool   `json:"Enabled,optional"`
	URL            string `json:"URL,optional"`
	Token          string `json:"Token,optional"`
	AppID          int64  `json:"AppID,optional"`
	LarkWebhookURL string `json:"LarkWebhookURL,optional"`
}

// NimbusKafkaConf is the Nacos Kafka destination for 云枢 status events.
// GroupID is derived from Name so every replica joins the same consumer group.
type NimbusKafkaConf struct {
	Enabled bool     `json:"Enabled,optional"`
	Name    string   `json:"Name,optional"`
	Brokers []string `json:"Brokers,optional"`
	Topic   string   `json:"Topic,optional"`
}

const nimbusKafkaDefaultName = "tencent-kafka"

func (c NimbusKafkaConf) ClientName() string {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return nimbusKafkaDefaultName
	}
	return name
}

func (c NimbusKafkaConf) GroupID() string {
	return "codrive-" + c.ClientName()
}

func (c NimbusKafkaConf) ClientID() string {
	return "codrive-" + c.ClientName()
}

// ReleaseDashboardConf controls read-only exclusions for the release dashboard.
// Spaces named “测试空间” are always excluded in addition to these IDs.
type ReleaseDashboardConf struct {
	ExcludedSpaceIDs []string `json:"ExcludedSpaceIDs,optional"`
}

func (c *Config) ValidateReleaseDashboard() error {
	if c == nil {
		return nil
	}
	for _, rawID := range c.ReleaseDashboard.ExcludedSpaceIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			return fmt.Errorf("ReleaseDashboard.ExcludedSpaceIDs contains invalid UUID")
		}
	}
	return nil
}

// TaskProgressConf enables asynchronous Backend -> Data Platform delivery with
// durable failure compensation. It is independent from ContextSync so either deployment can be
// rolled out or disabled without changing the other module's semantics.
type TaskProgressConf struct {
	BugEnabled                     bool     `json:"BugEnabled,optional"`
	BugTopic                       string   `json:"BugTopic,optional"`
	BugAbeeEnabled                 bool     `json:"BugAbeeEnabled,optional"`
	RecommendationEnabled          bool     `json:"RecommendationEnabled,optional"`
	Enabled                        bool     `json:"Enabled,optional"`
	Brokers                        []string `json:"Brokers,optional"`
	Topic                          string   `json:"Topic,optional"`
	PublishTimeoutSeconds          int      `json:"PublishTimeoutSeconds,optional"`
	ServiceToken                   string   `json:"ServiceToken,optional"`
	QueueSize                      int      `json:"QueueSize,optional"`
	RetryIntervalSeconds           int      `json:"RetryIntervalSeconds,optional"`
	DataPlatformBaseURL            string   `json:"DataPlatformBaseURL,optional"`
	DailyScanTriggerTimeoutSeconds int      `json:"DailyScanTriggerTimeoutSeconds,optional"`
}

type FeedbackDemoConf struct {
	Enabled  bool     `json:"Enabled,optional"`
	SpaceIDs []string `json:"SpaceIDs,optional"`
}

// ResourcePoolSyncConf controls the reliable Lark personnel snapshot worker.
// Schedule is a local wall-clock time in HH:MM and Timezone is an IANA zone.
type ResourcePoolSyncConf struct {
	Enabled                         bool     `json:"Enabled,optional"`
	Timezone                        string   `json:"Timezone,optional"`
	Schedule                        string   `json:"Schedule,optional"`
	RootDepartmentIDs               []string `json:"RootDepartmentIDs,optional"`
	ExcludedBusinessBindingSpaceIDs []string `json:"ExcludedBusinessBindingSpaceIDs,optional"`
	LockTTLSeconds                  int      `json:"LockTTLSeconds,optional"`
	// HRPMOUserIDs grants resource-pool access to fixed local users by users.id.
	// Keep empty outside environments that need a test-account allowlist.
	HRPMOUserIDs []string `json:"HRPMOUserIDs,optional"`
}

const (
	defaultResourcePoolSyncTimezone       = "Asia/Shanghai"
	defaultResourcePoolSyncSchedule       = "23:59"
	defaultResourcePoolSyncLockTTLSeconds = 900
)

func (c ResourcePoolSyncConf) ResolvedTimezone() string {
	if strings.TrimSpace(c.Timezone) == "" {
		return defaultResourcePoolSyncTimezone
	}
	return strings.TrimSpace(c.Timezone)
}

func (c ResourcePoolSyncConf) ResolvedSchedule() string {
	if strings.TrimSpace(c.Schedule) == "" {
		return defaultResourcePoolSyncSchedule
	}
	return strings.TrimSpace(c.Schedule)
}

func (c ResourcePoolSyncConf) ResolvedLockTTLSeconds() int {
	return positiveOrDefault(c.LockTTLSeconds, defaultResourcePoolSyncLockTTLSeconds)
}

func (c ResourcePoolSyncConf) Validate() error {
	if !c.Enabled {
		return nil
	}
	for _, spaceID := range c.ExcludedBusinessBindingSpaceIDs {
		if strings.TrimSpace(spaceID) != spaceID || spaceID == "" {
			return errors.New("ResourcePoolSync.ExcludedBusinessBindingSpaceIDs must contain non-empty UUIDs without surrounding whitespace")
		}
		if _, err := uuid.Parse(spaceID); err != nil {
			return fmt.Errorf("ResourcePoolSync.ExcludedBusinessBindingSpaceIDs contains invalid space ID %q: %w", spaceID, err)
		}
	}
	if _, err := time.LoadLocation(c.ResolvedTimezone()); err != nil {
		return fmt.Errorf("ResourcePoolSync.Timezone is invalid: %w", err)
	}
	parsed, err := time.Parse("15:04", c.ResolvedSchedule())
	if err != nil {
		return fmt.Errorf("ResourcePoolSync.Schedule must be HH:MM: %w", err)
	}
	if parsed.Hour() > 23 || parsed.Minute() > 59 {
		return errors.New("ResourcePoolSync.Schedule must be HH:MM")
	}
	if c.LockTTLSeconds < 0 {
		return errors.New("ResourcePoolSync.LockTTLSeconds must be >= 0")
	}
	return nil
}

type ConsoleConfig struct {
	// Dedicated gateway package bucket; keys are limited to test/prod codriver-gateway.
	Storage ObjectStorageConf `json:"Storage,optional"`
	// Additional exact browser origins, supplementing built-in Console sites. Loopback origins are dev-only.
	AllowedOrigins []string `json:"AllowedOrigins,optional"`
}

// InternalAdminConf supplies the credential for privileged internal management
// routes. An empty token disables those routes; it never enables anonymous access.
type InternalAdminConf struct {
	ServiceToken string `json:"ServiceToken,optional"`
}

type Config struct {
	// Profile selects deployment defaults and fail-closed safety invariants (e.g. "oss").
	Profile string        `json:"Profile,optional"`
	Console ConsoleConfig `json:"Console,optional"`
	// go-zero 用 json tag 解析 yaml；须带 optional，否则 aicp-local.yaml 无 Nacos 段会报 "nacos" is not set
	Nacos NacosConfig `json:"Nacos,optional"` //nolint:SA5008 // go-zero conf 扩展，非标准 encoding/json
	// BugResolutionSynonyms adds deployment-specific aliases for existing enum keys.
	BugResolutionSynonyms map[string][]string `json:"BugResolutionSynonyms,optional"`
	rest.RestConf
	Inner rest.RestConf
	// TelemetryExporter 可选；补充 go-zero Telemetry 中未暴露的 exporter 超时配置。
	TelemetryExporter TelemetryExporterConf `json:"TelemetryExporter,optional"`
	// Databases 多库配置；默认库键名为 DefaultDBKey。
	Databases map[string]PGConf `json:"Databases,optional"`
	// Redis + Auth：会话与 SSO（见 docs/superpowers/specs/2026-04-14-sso-login-design.md）；Host 为空则关闭认证栈。
	Redis RedisKeyConf `json:"Redis,optional"`
	// Realtime 是 REQ-3774 C 的界面实时感知：SSE 主通道 + 客户端探针兜底。
	Realtime RealtimeConf `json:"Realtime,optional"`
	// 认证配置
	Auth          AuthConfig        `json:"Auth,optional"`
	InternalAdmin InternalAdminConf `json:"InternalAdmin,optional"`
	// InspectionAuth accepts independent long-lived credentials on ordinary API routes.
	InspectionAuth inspectionauth.Config `json:"InspectionAuth,optional"`
	// LarkUserDetail 可选；供 internal/userprofile 拉取飞书姓名/部门。
	LarkUserDetail LarkUserDetailConf `json:"LarkUserDetail,optional"`
	// LarkPlugin 可选；供头像同步 worker 通过插件接口按 email 拉头像。
	LarkPlugin LarkPluginConf `json:"LarkPlugin,optional"`
	// LarkNotify 可选；飞书群推送（Enabled=false 时不发送）。
	// RequirementInteractionPolicy 需求详情交互限制配置，由 Nacos 下发。
	RequirementInteractionPolicy RequirementInteractionPolicyConf `json:"RequirementInteractionPolicy,optional"`
	// RequirementTypeSwitch 指定可互切的常规需求 / 快速优化模板；为空时按默认模板与同名快速模板解析。
	RequirementTypeSwitch RequirementTypeSwitchConf `json:"RequirementTypeSwitch,optional"`
	LarkNotify            LarkNotifyConf            `json:"LarkNotify,optional"`
	// LarkOpenAPI 可选；飞书 Open API（部门搜索等）；Enabled=false 时不调用。
	LarkOpenAPI LarkOpenAPIConf `json:"LarkOpenAPI,optional"`
	// LarkDocumentOpenAPI 使用独立应用凭证识别飞书文档标题，并为项目相关方分析读取正文。
	LarkDocumentOpenAPI LarkOpenAPIConf `json:"LarkDocumentOpenAPI,optional"`
	// LarkAbee 可选；Abee 机器人长连接渠道配置。
	LarkAbee LarkAbeeConf `json:"LarkAbee,optional"`
	// LarkChat 可选；自动拉群（REQ-3933）；复用 LarkOpenAPI 的应用凭证。
	LarkChat LarkChatConf `json:"LarkChat,optional"`
	// LarkCallback 可选；飞书链接预览回调。Enabled=false 时接口返回 404。
	LarkCallback LarkCallbackConf `json:"LarkCallback,optional"`
	// LarkDocUnfurl 可选；云文档链接自动改写。Enabled=false 时 /lark/events 返回 404。
	LarkDocUnfurl LarkDocUnfurlConf `json:"LarkDocUnfurl,optional"`
	// GitLab 可选；未配置时 GitLab 相关接口返回 503。
	GitLab GitLabConf `json:"GitLab,optional"`
	// DesktopRelease 可选；由后端代理桌面客户端更新清单与安装包下载。
	DesktopRelease DesktopReleaseConf `json:"DesktopRelease,optional"`
	// Nexus 可选；配置完整时启用 Nexus Wiki Open API 客户端。
	Nexus NexusConf `json:"Nexus,optional"`
	// Webhook controls generic webhook subscription and outbox delivery.
	Webhook WebhookConf `json:"Webhook,optional"`
	// Artifact 产物相关开关（REQ-3732 8.1a 的可见性判定总闸）。
	Artifact ArtifactConf `json:"Artifact,optional"`
	// RequestEvent controls request_events logging middleware.
	RequestEvent RequestEventConf `json:"RequestEvent,optional"`
	// EventConsumer controls the new event-consumer path (request_events polling → route matching → webhook dispatch).
	EventConsumer EventConsumerConf `json:"EventConsumer,optional"`
	// AvatarSync controls periodic sync of users.avatar_url.
	AvatarSync AvatarSyncConf `json:"AvatarSync,optional"`
	// Activity controls internal Moments system-event delivery.
	Activity ActivityConf `json:"Activity,optional"`
	// FeedbackDemo permits authenticated node actions only in explicitly named spaces.
	FeedbackDemo FeedbackDemoConf `json:"FeedbackDemo,optional"`
	// ObjectStorage 可选；未启用时对象存储读写链路保持关闭。
	ObjectStorage ObjectStorageConf `json:"ObjectStorage,optional"`
	// ImageBed 可选；产物内引用解析 / 替换所用的图床配置。独立 S3 桶。
	ImageBed ImageBedConf `json:"ImageBed,optional"`
	// StorageMigration 控制对象存储灰度读写。
	StorageMigration StorageMigrationConf `json:"StorageMigration,optional"`
	// Gateway 网关配置（可通过 Nacos 热更新安装/卸载命令）。
	Gateway GatewayConf `json:"Gateway,optional"`
	// FeatureFlags 功能特性开关集。
	FeatureFlags FeatureFlagsConf `json:"FeatureFlags,optional"`
	// ResourcePoolSync configures the daily reliable Lark personnel snapshot.
	ResourcePoolSync        ResourcePoolSyncConf        `json:"ResourcePoolSync,optional"`
	ProductAcceptanceReview ProductAcceptanceReviewConf `json:"ProductAcceptanceReview,optional"`
	// Workbench 个人工作台查询配置。
	Workbench WorkbenchConf `json:"Workbench,optional"`
	// ReleaseTag 发布端推荐配置（Nacos 下发角色 key 映射）。
	ReleaseTag ReleaseTagConf `json:"ReleaseTag,optional"`
	// MCP MCP 配置文件目标（由 Nacos 下发）。
	// 已废弃：请使用 InstallTargets 替代。
	MCP MCPConf `json:"MCP,optional"`
	// AgentMCP Agent MCP 服务渠道鉴权与审计观察窗口配置。
	AgentMCP AgentMCPConf `json:"AgentMCP,optional"`
	// Multica Multica相关基础配置
	Multica MulticaConf `json:"Multica,optional"`
	// ContextMCP Context HTTP/MCP 共用能力的服务端安全配置。
	ContextMCP ContextMCPConf `json:"ContextMCP,optional"`
	// ContextBackfill proxies authenticated job creation/status requests to Data Platform.
	ContextBackfill ContextBackfillConf `json:"ContextBackfill,optional"`
	// ContextSync publishes task_artifact/requirement_asset dirty locators to
	// Data Platform through Kafka. It is independently gated from Context V2
	// query exposure so indexing can be warmed before search is enabled.
	ContextSync ContextSyncConf `json:"ContextSync,optional"`
	// TransflowIntegration controls the Codrive <-> Transflow server integration.
	TransflowIntegration TransflowIntegrationConf `json:"TransflowIntegration,optional"`
	// NimbusIntegration controls 云枢 query HTTP auth and Kafka status consumption.
	NimbusIntegration NimbusIntegrationConf `json:"NimbusIntegration,optional"`
	// ReleaseDashboard configures additional space IDs excluded from dashboard statistics.
	ReleaseDashboard ReleaseDashboardConf `json:"ReleaseDashboard,optional"`
	// TaskProgress publishes work-item/comment locators to Data Platform's
	// independent TaskEngine module.
	TaskProgress TaskProgressConf `json:"TaskProgress,optional"`
	// InstallTargets 统一组件安装目标（由 Nacos 下发）。
	InstallTargets InstallTargetsConf `json:"InstallTargets,optional"`
	// Mongo 协作(Topic)模块的 MongoDB 连接；Enabled=false 时整个协作模块关闭。
	Mongo MongoConf `json:"Mongo,optional"`
	// RequirementReviewAI 需求信息审查 AI 配置。
	RequirementReviewAI RequirementReviewAIConf `json:"RequirementReviewAI,optional"`
	// Topic 协作模块开关与 Bridge 接入参数。
	Topic TopicConf `json:"Topic,optional"`
	// Migration 工作项数据迁移配置；Enabled=false 时迁移接口不可用。
	Migration MigrationConf `json:"Migration,optional"`
	// MeegleMetric 可选；通过 sync 服务 OpenAPI 拉取 Meegle 交付周期基线。
	MeegleMetric MeegleMetricConf `json:"MeegleMetric,optional"`
	// RoleWhitelist 角色列表接口白名单；为空时不过滤（向后兼容）。
	RoleWhitelist []string `json:"RoleWhitelist,optional"`
	// MetricsAI 可选；通过大模型分析指标页当前筛选数据。
	MetricsAI MetricsAIConf `json:"MetricsAI,optional"`
	// Limen Abee→limen 薄代理配置；BaseURL 为空时代理路由返回 503。
	Limen LimenConf `json:"Limen,optional"`
	// RequirementBatchDefaults 批量建需求的服务端缺省值（T30）；留空则不填缺省，调用方必须显式给全。
	RequirementBatchDefaults RequirementBatchDefaultsConf `json:"RequirementBatchDefaults,optional"`
	// RequirementBusinessReadFromTable 需求业务线的读取路径。
	// 缺省或 requirement_business：详情、列表、查询仍读旧表。
	// requirement_business_line：读新表。双写和权限不看这个值。
	RequirementBusinessReadFromTable string `json:"RequirementBusinessReadFromTable,optional"`
	// BugSpaceFilter Bug 列表按 bugs.space_id 过滤的开关（F9）。
	// 默认关闭 = 保持原有的"按业务线归属推断空间"行为，上线时先关着，
	// 确认存量可见性无差异后再打开。开关只影响读路径，写路径始终写 space_id。
	BugSpaceFilter BugSpaceFilterConf `json:"BugSpaceFilter,optional"`
}

// BugSpaceFilterConf 见 Config.BugSpaceFilter。
//
// 为什么要有这个开关：Bug 的空间可见性原本靠"业务线被配置到哪些空间"间接推断，
// 换成直接读 bugs.space_id 是可见性语义的改变——判断失误的后果是
// Bug 从列表里消失（漏看）或出现在别的空间（泄漏）。两者都不能靠上线后再观察，
// 所以做成可随时回退的开关：出问题改配置即可恢复原行为，不必回滚发版。
type BugSpaceFilterConf struct {
	// Enabled=false（默认）走原有业务线推断；true 时 space_id 优先、为 NULL 的存量回退旧逻辑。
	Enabled bool `json:"Enabled,optional"`
}

// IsOSSProfile reports whether the configuration uses the public self-hosted OSS profile.
func (c *Config) IsOSSProfile() bool {
	return c != nil && strings.EqualFold(strings.TrimSpace(c.Profile), ProfileOSS)
}

// SchedulingBackfillEnabled reports whether the administrator historical
// requirement scheduling backfill worker and endpoints are enabled.
// Public self-hosted OSS deployments disable this historical migration tool
// by default because its job table is intentionally excluded from the public
// migration manifest; normal requirement scheduling and resource calendar
// flows are unaffected.
func (c *Config) SchedulingBackfillEnabled() bool {
	if c == nil {
		return false
	}
	return !c.IsOSSProfile()
}

// ValidateAgentMCP rejects production startup without the trusted channel secret.
// In the public OSS profile, optional AgentMCP is disabled unless PublicBaseURL is configured.
func (c *Config) ValidateAgentMCP() error {
	if c == nil {
		return nil
	}
	production := strings.EqualFold(c.Mode, "prod") || strings.EqualFold(c.Mode, "pro")
	if !production {
		return nil
	}
	if c.IsOSSProfile() && c.AgentMCPPublicBaseURL() == "" {
		return nil
	}
	if strings.TrimSpace(c.AgentMCP.ServiceToken) == "" {
		return errors.New("AgentMCP.ServiceToken is required in production")
	}
	return nil
}

// ValidateContextSync fails closed when the producer is explicitly enabled
// without a complete Kafka destination. Disabled configurations remain fully
// backward compatible and do not initialize a Kafka client.
func (c *Config) ValidateContextSync() error {
	if c == nil || !c.ContextSync.Enabled {
		return nil
	}
	if len(c.ContextSync.Brokers) == 0 {
		return errors.New("ContextSync.Brokers is required when ContextSync is enabled")
	}
	for _, broker := range c.ContextSync.Brokers {
		if strings.TrimSpace(broker) == "" {
			return errors.New("ContextSync.Brokers cannot contain an empty broker")
		}
	}
	if strings.TrimSpace(c.ContextSync.FileTopic) == "" {
		return errors.New("ContextSync.FileTopic is required when ContextSync is enabled")
	}
	if !c.HasDefaultDatabase() {
		return errors.New("Databases.default is required when ContextSync is enabled")
	}
	if c.ContextSyncLeaseSeconds() <= c.ContextSyncPublishTimeoutSeconds() {
		return errors.New("ContextSync.LeaseSeconds must exceed ContextSync.PublishTimeoutSeconds")
	}
	return nil
}

func (c *Config) ValidateNimbus() error {
	if c == nil || !c.NimbusIntegration.Kafka.Enabled {
		return nil
	}
	if len(c.NimbusIntegration.Kafka.Brokers) == 0 {
		return errors.New("NimbusIntegration.Kafka.Brokers is required when Kafka is enabled")
	}
	for _, broker := range c.NimbusIntegration.Kafka.Brokers {
		if strings.TrimSpace(broker) == "" {
			return errors.New("NimbusIntegration.Kafka.Brokers cannot contain an empty broker")
		}
	}
	if strings.TrimSpace(c.NimbusIntegration.Kafka.Topic) == "" {
		return errors.New("NimbusIntegration.Kafka.Topic is required when Kafka is enabled")
	}
	if !c.HasDefaultDatabase() {
		return errors.New("Databases.default is required when NimbusIntegration.Kafka is enabled")
	}
	return nil
}

func (c *Config) ValidateResourcePoolSync() error {
	if c == nil {
		return nil
	}
	return c.ResourcePoolSync.Validate()
}

func (c *Config) ValidateTaskProgress() error {
	if c == nil || (!c.TaskProgress.Enabled && !c.TaskProgress.BugEnabled && !c.TaskProgress.BugAbeeEnabled && !c.TaskProgress.RecommendationEnabled) {
		return nil
	}
	if !c.HasDefaultDatabase() {
		return errors.New("Databases.default is required when progress publishing, Bug Abee or recommendation is enabled")
	}
	if c.TaskProgress.BugAbeeEnabled && !c.MongoEnabled() {
		return errors.New("Mongo must be configured when TaskProgress.BugAbeeEnabled is true")
	}
	if !c.TaskProgress.Enabled && !c.TaskProgress.BugEnabled {
		return nil
	}
	if len(c.TaskProgress.Brokers) == 0 {
		return errors.New("TaskProgress.Brokers is required when task or Bug progress is enabled")
	}
	if c.TaskProgress.Enabled && strings.TrimSpace(c.TaskProgress.Topic) == "" {
		return errors.New("TaskProgress.Topic is required when TaskProgress is enabled")
	}
	if c.TaskProgress.BugEnabled && (strings.TrimSpace(c.TaskProgress.BugTopic) == "" || strings.TrimSpace(c.TaskProgress.BugTopic) == strings.TrimSpace(c.TaskProgress.Topic)) {
		return errors.New("TaskProgress.BugTopic must be set and differ from the work-item topic")
	}
	for _, broker := range c.TaskProgress.Brokers {
		if strings.TrimSpace(broker) == "" {
			return errors.New("TaskProgress.Brokers cannot contain an empty broker")
		}
	}
	if strings.TrimSpace(c.TaskProgress.ServiceToken) == "" {
		return errors.New("TaskProgress.ServiceToken is required when TaskProgress is enabled")
	}
	return nil
}

func (c *Config) TaskProgressPublishTimeout() time.Duration {
	if c == nil || c.TaskProgress.PublishTimeoutSeconds <= 0 {
		return 10 * time.Second
	}
	return time.Duration(c.TaskProgress.PublishTimeoutSeconds) * time.Second
}

// TaskProgressDailyScanTriggerTimeout only covers Redis lock acquisition and
// asynchronous worker creation in Data Platform, never the scan itself.
func (c *Config) TaskProgressDailyScanTriggerTimeout() time.Duration {
	if c == nil || c.TaskProgress.DailyScanTriggerTimeoutSeconds <= 0 {
		return 10 * time.Second
	}
	return time.Duration(c.TaskProgress.DailyScanTriggerTimeoutSeconds) * time.Second
}

// ContextV1CursorSecret returns the dedicated cursor secret when configured.
// The Agent MCP service token remains a compatibility fallback so this field
// can be rolled out before Nacos/secret configuration without invalidating the
// existing HTTP preview deployment.
func (c *Config) ContextV1CursorSecret() string {
	if c == nil {
		return ""
	}
	if secret := strings.TrimSpace(c.ContextMCP.CursorKey); secret != "" {
		return secret
	}
	return strings.TrimSpace(c.AgentMCP.ServiceToken)
}

// ContextV2CursorSecret intentionally shares only the server-side key material
// with V1. V2 tokens use separate AEAD domains and cannot be decoded as V1.
func (c *Config) ContextV2CursorSecret() string {
	return c.ContextV1CursorSecret()
}

func (c *Config) ContextV2NamespaceID() string {
	if c == nil || strings.TrimSpace(c.ContextMCP.NamespaceID) == "" {
		return "default"
	}
	return strings.TrimSpace(c.ContextMCP.NamespaceID)
}

func (c *Config) ContextSyncNamespaceID() string {
	if c != nil && strings.TrimSpace(c.ContextSync.NamespaceID) != "" {
		return strings.TrimSpace(c.ContextSync.NamespaceID)
	}
	return c.ContextV2NamespaceID()
}

func (c *Config) ContextSyncPollIntervalSeconds() int {
	if c == nil || c.ContextSync.PollIntervalSeconds <= 0 {
		return 2
	}
	return c.ContextSync.PollIntervalSeconds
}

func (c *Config) ContextSyncQueueSize() int {
	if c == nil || c.ContextSync.QueueSize <= 0 || c.ContextSync.QueueSize > 100000 {
		return 1024
	}
	return c.ContextSync.QueueSize
}

func (c *Config) ContextSyncBatchSize() int {
	if c == nil || c.ContextSync.BatchSize <= 0 || c.ContextSync.BatchSize > 200 {
		return 50
	}
	return c.ContextSync.BatchSize
}

func (c *Config) ContextSyncLeaseSeconds() int {
	if c == nil || c.ContextSync.LeaseSeconds <= 0 {
		return 60
	}
	return c.ContextSync.LeaseSeconds
}

func (c *Config) ContextSyncPublishTimeoutSeconds() int {
	if c == nil || c.ContextSync.PublishTimeoutSeconds <= 0 {
		return 10
	}
	return c.ContextSync.PublishTimeoutSeconds
}

func (c *Config) ContextSyncRetryBaseSeconds() int {
	if c == nil || c.ContextSync.RetryBaseSeconds <= 0 {
		return 5
	}
	return c.ContextSync.RetryBaseSeconds
}

func (c *Config) ContextSyncRetryMaxSeconds() int {
	if c == nil || c.ContextSync.RetryMaxSeconds <= 0 {
		return 300
	}
	return c.ContextSync.RetryMaxSeconds
}

func (c *Config) ContextV2SearchCursorTTLSeconds() int {
	if c == nil || c.ContextMCP.SearchCursorTTLSeconds <= 0 {
		return 900
	}
	return c.ContextMCP.SearchCursorTTLSeconds
}

func (c *Config) ContextV2EvidenceTTLSeconds() int {
	if c == nil || c.ContextMCP.EvidenceTTLSeconds <= 0 {
		return 900
	}
	return c.ContextMCP.EvidenceTTLSeconds
}

func (c *Config) ContextV2ReadMaxLines() int {
	if c == nil || c.ContextMCP.ReadMaxLines <= 0 || c.ContextMCP.ReadMaxLines > 100 {
		return 100
	}
	return c.ContextMCP.ReadMaxLines
}

func (c *Config) ContextV2ReadMaxBytes() int {
	if c == nil || c.ContextMCP.ReadMaxBytes <= 0 || c.ContextMCP.ReadMaxBytes > 64<<10 {
		return 64 << 10
	}
	return c.ContextMCP.ReadMaxBytes
}

func (c *Config) ContextV2PerLaneOverfetch() int {
	if c == nil || c.ContextMCP.PerLaneOverfetch <= 0 {
		return 50
	}
	return c.ContextMCP.PerLaneOverfetch
}

func (c *Config) ContextV2QueryTimeoutSeconds() int {
	if c == nil || c.ContextMCP.QueryTimeoutSeconds <= 0 {
		return 10
	}
	return c.ContextMCP.QueryTimeoutSeconds
}

// CliInfoConf CLI 版本控制配置。
type CliInfoConf struct {
	// LatestVersion 最新版本号。
	LatestVersion string `json:"LatestVersion,optional"`
	// WarnVersion 警告版本阈值，[fatal_version, warn_version) 为警告区间。
	WarnVersion string `json:"WarnVersion,optional"`
	// FatalVersion 终止版本阈值，[0, fatal_version) 为终止区间。
	FatalVersion string `json:"FatalVersion,optional"`
	// WarnMessageZH 警告消息模板，支持 ${current_version} 占位符。
	WarnMessageZH string `json:"WarnMessageZH,optional"`
	// FatalMessageZH 终止消息模板，支持 ${current_version} 占位符。
	FatalMessageZH string `json:"FatalMessageZH,optional"`
}

// GatewayConf 本地网关配置（安装/卸载命令 + 版本控制）。
type GatewayConf struct {
	Environments []protocol.GatewayEnvironment `json:"Environments,optional"`
	// Empty by default. Enable each Provider after its real CLI acceptance passes.
	ProviderSetupProviders []string `json:"ProviderSetupProviders,optional"`
	// BindExecutable 仅指定绑定命令的可执行文件，空值使用已安装的 codriver-gateway。
	BindExecutable string `json:"BindExecutable,optional"`
	// BindConfigFile 仅用于开发绑定命令的 -f 参数；空值使用安装配置。
	// 相对路径以用户执行绑定命令时的工作目录为准。
	BindConfigFile string `json:"BindConfigFile,optional"`
	// ConversationBackendURL 是 local-gateway 绑定及 WebSocket 使用的 Backend Inner 根地址。
	// 本地 Outer/Inner 分端口部署时必须显式配置，避免安装命令误用 Outer 地址。
	ConversationBackendURL string `json:"ConversationBackendURL,optional"`
	// 安装时写入的环境来源；绑定沿用本机文件，不再传入白名单。会话来源禁止通配符。
	AllowedOrigins             []string `json:"AllowedOrigins,optional"`
	ConversationAllowedOrigins []string `json:"ConversationAllowedOrigins,optional"`
	// WebInstallScriptURL is the complete optional shell command returned verbatim to the web UI.
	WebInstallScriptURL string `json:"WebInstallScriptURL,optional"`
	// InstallCommand 安装命令模板（为空时由 S3Root 动态构造）。
	InstallCommand string `json:"InstallCommand,optional"`
	// UninstallCommand 卸载命令模板（为空时由 S3Root 动态构造）。
	UninstallCommand string `json:"UninstallCommand,optional"`
	// StartCommand 启动命令模板（Nacos 配置，支持 {{.ZipURL}} 占位符）。
	StartCommand string `json:"StartCommand,optional"`
	// S3Root S3 存储根地址，用于动态拼接平台特定的安装/卸载命令。
	// 例: https://downloads.example.com/shiphelm-gateway
	S3Root string `json:"S3Root,optional"`
	// CliInfoConf CLI 版本控制配置。
	CliInfoConf CliInfoConf `json:"CliInfoConf,optional"`
	// InstallZipURL 安装包 ZIP 下载地址基址（Nacos 配置）。
	// 非空时按平台拼接为 {base}/codriver-gateway-{os}-{arch}.zip；
	// 为空时回退到 S3Root/install/ 路径。
	InstallZipURL string `json:"InstallZipURL,optional"`
}

// HasDefaultDatabase 是否已配置可连接的默认库（Sources 或 Replicas 非空）。
func (c *Config) HasDefaultDatabase() bool {
	if c == nil {
		return false
	}
	pc, ok := c.Databases[DefaultDBKey]
	if !ok {
		return false
	}
	return len(pc.Sources) > 0 || len(pc.Replicas) > 0
}

// ValidateDatabases 校验 Databases.default 若存在则须配置 Sources 或 Replicas。
func ValidateDatabases(c *Config) error {
	if c == nil {
		return nil
	}
	conf, ok := c.Databases[DefaultDBKey]
	if !ok {
		return nil
	}
	if err := conf.Validate(); err != nil {
		return fmt.Errorf("Databases.default: %w", err)
	}
	return nil
}

const (
	// RequirementBusinessReadFromOldTable 旧路径：requirements 两列 + requirement_business。
	RequirementBusinessReadFromOldTable = "requirement_business"
	// RequirementBusinessReadFromNewTable 新表 requirement_business_line。
	RequirementBusinessReadFromNewTable = "requirement_business_line"
)

// ReadsRequirementBusinessFromNewTable 仅当配置明确指向新表时为真。缺省、旧表名或其他值都读旧路径。
func (c *Config) ReadsRequirementBusinessFromNewTable() bool {
	if c == nil {
		return false
	}
	return strings.TrimSpace(c.RequirementBusinessReadFromTable) == RequirementBusinessReadFromNewTable
}

// GitLabEnabled 是否已配置 GitLab（BaseURL + Token 均显式配置且非空）。
func (c *Config) GitLabEnabled() bool {
	if c == nil {
		return false
	}
	return configuredString(c.GitLab.BaseURL) && configuredString(c.GitLab.Token)
}

// NexusEnabled reports whether Nexus config has the required endpoint and credentials.
func (c *Config) NexusEnabled() bool {
	if c == nil {
		return false
	}
	if c.Nexus.Enabled != nil && !*c.Nexus.Enabled {
		return false
	}
	return configuredString(firstConfiguredString(c.Nexus.BaseURL, c.Nexus.URL)) &&
		configuredString(firstConfiguredString(c.Nexus.APIKey, c.Nexus.Auth.APIKey)) &&
		configuredString(firstConfiguredString(c.Nexus.APIToken, configBearerTokenValue(c.Nexus.Auth.Authorization)))
}

// NexusMaterialUploadEnabled reports whether AICP should submit material-import
// jobs. Direct imports follow the canonical Nexus switch and client readiness;
// legacy per-path upload flags are intentionally ignored.
func (c *Config) NexusMaterialUploadEnabled() bool {
	return c.NexusEnabled()
}

// WebhookPublishEnabled 是否允许写 webhook outbox 事件（总开关）。
// 开源 Profile 下缺省为 false（需显式开启）；传统配置下 nil/缺省=开启（向后兼容）。
func (c *Config) WebhookPublishEnabled() bool {
	if c == nil {
		return false
	}
	if c.Webhook.Enabled != nil {
		return *c.Webhook.Enabled
	}
	if c.IsOSSProfile() {
		return false
	}
	return true
}

// IsRouteDeprecated checks if the given HTTP method+path is in the deprecation
// list, meaning it has been migrated to the new event-consumer path and should
// no longer write to webhook_events.
func (c *Config) IsRouteDeprecated(method, path string) bool {
	if c == nil {
		return false
	}
	for _, rule := range c.Webhook.DeprecatedRoutes {
		if matchDeprecatedRule(rule, method, path) {
			return true
		}
	}
	return false
}

// matchDeprecatedRule matches a single DeprecatedRules entry against method+path.
func matchDeprecatedRule(rule WebhookDeprecatedRoute, method, path string) bool {
	// Method match: empty or "*" matches all methods.
	if rule.Method != "" && rule.Method != "*" && rule.Method != method {
		return false
	}
	// Path match: exact or single-level wildcard suffix.
	if rule.Path == path {
		return true
	}
	if strings.HasSuffix(rule.Path, "/*") {
		prefix := rule.Path[:len(rule.Path)-1] // "/api/requirements/"
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// EventConsumerEnabled 新路径是否开启。nil/缺省=关闭；
// 显式 true 时启用 event-consumer（request_events → Nexus outbox → webhook dispatch）。
func (c *Config) EventConsumerEnabled() bool {
	if c == nil {
		return false
	}
	if c.EventConsumer.Enabled != nil {
		return *c.EventConsumer.Enabled
	}
	return false
}

func configuredString(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && !strings.HasPrefix(value, "${")
}

func firstConfiguredString(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if configuredString(value) {
			return value
		}
	}
	return ""
}

func configBearerTokenValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= len("Bearer ") && strings.EqualFold(raw[:len("Bearer ")], "Bearer ") {
		return strings.TrimSpace(raw[len("Bearer "):])
	}
	return raw
}

// MongoEnabled 是否启用 MongoDB（Enabled 为真且 URI/环境变量非空）。
func (c *Config) MongoEnabled() bool {
	if c == nil || !c.Mongo.Enabled {
		return false
	}
	return strings.TrimSpace(c.Mongo.URI) != "" || strings.TrimSpace(firstEnv("MONGODB_URI", "MONGO_URI")) != ""
}

// TopicEnabled 是否启用协作(Topic)模块；依赖 Mongo 可用。
func (c *Config) TopicEnabled() bool {
	if c == nil || !c.Topic.Enabled {
		return false
	}
	return c.MongoEnabled()
}

// NormalizeMongo 在 URI 为空时从环境变量 MONGODB_URI 兜底，并补默认库名。
func (c *Config) NormalizeMongo() {
	if c == nil {
		return
	}
	environmentURI := firstEnv("MONGODB_URI", "MONGO_URI")
	if value, ok := firstEnvBool("MONGO_ENABLED", "MONGODB_ENABLED"); ok {
		c.Mongo.Enabled = value
	} else if strings.TrimSpace(environmentURI) != "" {
		// A deployment that injects a Mongo URI has explicitly configured the
		// dependency. Keep MONGO_ENABLED=false as the opt-out, but do not require
		// a second environment variable merely to activate the supplied URI.
		c.Mongo.Enabled = true
	}
	if strings.TrimSpace(c.Mongo.URI) == "" {
		c.Mongo.URI = environmentURI
	}
	if strings.TrimSpace(c.Mongo.Database) == "" {
		c.Mongo.Database = firstEnv("MONGO_DB", "MONGODB_DATABASE")
	}
	if strings.TrimSpace(c.Mongo.Database) == "" {
		c.Mongo.Database = "ai_product"
	}
	if strings.TrimSpace(c.Topic.BridgeMode) == "" {
		c.Topic.BridgeMode = "browser"
	}
}

// caseEnforcedPrefixDefaults 内置强制权限前缀（§4.0-1）：即使 Nacos 未同步
// PermissionEnforcedPrefixes，用例域也不被 `/* GET` 全量白名单放行（fail-closed）。
var caseEnforcedPrefixDefaults = []string{"/api/case", "/api/agent/case"}

// EnforcedPermissionPrefixes 返回强制权限校验前缀表：配置值 ∪ 内置缺省（去重）。
func (c *Config) EnforcedPermissionPrefixes() []string {
	out := append([]string(nil), caseEnforcedPrefixDefaults...)
	if c == nil {
		return out
	}
	seen := map[string]struct{}{}
	for _, p := range out {
		seen[p] = struct{}{}
	}
	for _, p := range c.Auth.PermissionEnforcedPrefixes {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}

// CaseQCInfraBaseURL 返回可选的外部 QC 代理服务地址；未显式配置时返回空字符串，避免内部默认外呼。
func (c *Config) CaseQCInfraBaseURL() string {
	if c != nil {
		if u := strings.TrimSpace(c.FeatureFlags.CaseManagement.QCInfraBaseURL); configuredString(u) {
			return strings.TrimRight(u, "/")
		}
	}
	return ""
}

// ShowMcpSkillMenu 返回是否展示"MCP&Skill配置"菜单；未配置时默认 true（向后兼容）。
func (c *Config) ShowMcpSkillMenu() bool {
	if c == nil || c.FeatureFlags.ShowMcpSkillMenu == nil {
		return true
	}
	return *c.FeatureFlags.ShowMcpSkillMenu
}

// ResourcePoolExcludeTestSpace 报告资源池选项是否排除测试空间。未配置时默认 false。
func (c *Config) ResourcePoolExcludeTestSpace() bool {
	if c == nil || c.FeatureFlags.ResourcePoolExcludeTestSpace == nil {
		return false
	}
	return *c.FeatureFlags.ResourcePoolExcludeTestSpace
}

// ResolveReleaseTagByRoleKey 根据 Nacos 的 RoleKeyMapping 解析发布端。
// 一人多角色时按 APP > FE > SERVER 取唯一值；全为非发布角色或未配置时 ok=false。
func (c *Config) ResolveReleaseTagByRoleKey(roleKeys ...string) (releaseTag string, ok bool) {
	if c == nil {
		return "", false
	}
	hasAPP, hasFE, hasSERVER := false, false, false
	for _, roleKey := range roleKeys {
		switch tag, hit := c.resolveReleaseTagBySingleRoleKey(roleKey); {
		case !hit:
		case tag == "APP":
			hasAPP = true
		case tag == "FE":
			hasFE = true
		case tag == "SERVER":
			hasSERVER = true
		}
	}
	if hasAPP {
		return "APP", true
	}
	if hasFE {
		return "FE", true
	}
	if hasSERVER {
		return "SERVER", true
	}
	return "", false
}

func (c *Config) resolveReleaseTagBySingleRoleKey(roleKey string) (releaseTag string, ok bool) {
	normalizedRoleKey := strings.ToUpper(strings.TrimSpace(roleKey))
	if normalizedRoleKey == "" {
		return "", false
	}

	mapping := c.ReleaseTag.RoleKeyMapping
	if releaseTagRoleKeyContains(mapping.FE, normalizedRoleKey) {
		return "FE", true
	}
	if releaseTagRoleKeyContains(mapping.APP, normalizedRoleKey) {
		return "APP", true
	}
	if releaseTagRoleKeyContains(mapping.SERVER, normalizedRoleKey) {
		return "SERVER", true
	}
	return "", false
}

func releaseTagRoleKeyContains(candidates []string, normalizedRoleKey string) bool {
	for _, candidate := range candidates {
		if strings.ToUpper(strings.TrimSpace(candidate)) == normalizedRoleKey {
			return true
		}
	}
	return false
}

// ObjectStorageEnabled reports whether object storage writes/reads may initialize.
func (c *Config) ObjectStorageEnabled() bool {
	if c == nil || !c.ObjectStorage.Enabled {
		return false
	}
	return strings.TrimSpace(c.ObjectStorage.Bucket) != ""
}

// ImageBedEnabled reports whether the image-bed pipeline may initialize.
// Falls back to enabled when ObjectStorage is enabled — same S3
// account, same creds, isolation by BasePath prefix is sufficient.
func (c *Config) ImageBedEnabled() bool {
	if c == nil {
		return false
	}
	if c.ImageBed.Enabled {
		return true
	}
	return c.ObjectStorageEnabled()
}

// ImageBedBucket returns the effective image-bed bucket name, falling
// back to the ObjectStorage bucket so the two share the same physical
// account by default.
func (c *Config) ImageBedBucket() string {
	if c == nil {
		return ""
	}
	if bucket := strings.TrimSpace(c.ImageBed.Bucket); bucket != "" {
		return bucket
	}
	return strings.TrimSpace(c.ObjectStorage.Bucket)
}

// imageBedRegion / imageBedAccessKey / imageBedSecretKey fall back to
// the ObjectStorage counterparts when not explicitly configured. Split
// into helpers so the access logic isn't duplicated across callers.
func (c *Config) ImageBedRegion() string {
	if c == nil {
		return ""
	}
	if r := strings.TrimSpace(c.ImageBed.Region); r != "" {
		return r
	}
	return strings.TrimSpace(c.ObjectStorage.Region)
}

func (c *Config) ImageBedAccessKey() string {
	if c == nil {
		return ""
	}
	if k := strings.TrimSpace(c.ImageBed.AccessKey); k != "" {
		return k
	}
	return strings.TrimSpace(c.ObjectStorage.AccessKey)
}

func (c *Config) ImageBedSecretKey() string {
	if c == nil {
		return ""
	}
	if k := strings.TrimSpace(c.ImageBed.SecretKey); k != "" {
		return k
	}
	return strings.TrimSpace(c.ObjectStorage.SecretKey)
}

// ImageBedPublicURLTemplate resolves the public URL template used to
// render the persistent URL returned to clients. Defaults to
// "https://{bucket}.s3.{region}.amazonaws.com/{key}" when not configured.
func (c *Config) ImageBedPublicURLTemplate() string {
	if c == nil {
		return ""
	}
	if tpl := strings.TrimSpace(c.ImageBed.PublicURLTemplate); tpl != "" {
		return tpl
	}
	bucket := c.ImageBedBucket()
	region := c.ImageBedRegion()
	if bucket == "" || region == "" {
		return ""
	}
	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/{key}", bucket, region)
}

// ImageBedMaxBytes returns the per-file size limit (bytes) for image-bed
// uploads. Defaults to 20 MiB when unset.
func (c *Config) ImageBedMaxBytes() int {
	if c == nil || c.ImageBed.MaxBytes <= 0 {
		return 20 << 20
	}
	return c.ImageBed.MaxBytes
}

// NormalizeImageBed fills image-bed config from environment variables when
// the corresponding YAML fields are empty. Falls back to ObjectStorage
// env vars (S3_*, OBJECT_STORAGE_*) when IMAGE_BED_* is unset.
// S3 credentials are resolved by the AWS SDK, including container IAM roles.
func (c *Config) NormalizeImageBed() {
	if c == nil {
		return
	}
	if value, ok := firstEnvBool("IMAGE_BED_ENABLED"); ok {
		c.ImageBed.Enabled = value
	}
	if strings.EqualFold(strings.TrimSpace(c.ImageBed.Provider), "cos") {
		if strings.TrimSpace(c.ImageBed.AccessKey) == "" {
			c.ImageBed.AccessKey = firstEnv("IMAGE_BED_ACCESS_KEY", "OBJECT_STORAGE_ACCESS_KEY", "COS_SECRET_ID")
		}
		if strings.TrimSpace(c.ImageBed.SecretKey) == "" {
			c.ImageBed.SecretKey = firstEnv("IMAGE_BED_SECRET_KEY", "OBJECT_STORAGE_SECRET_KEY", "COS_SECRET_KEY")
		}
	}
	if strings.TrimSpace(c.ImageBed.Bucket) == "" {
		c.ImageBed.Bucket = firstEnv("IMAGE_BED_BUCKET", "OBJECT_STORAGE_BUCKET", "S3_BUCKET")
	}
	if strings.TrimSpace(c.ImageBed.Region) == "" {
		c.ImageBed.Region = firstEnv("IMAGE_BED_REGION", "OBJECT_STORAGE_REGION", "S3_REGION", "AWS_REGION")
	}
	if strings.TrimSpace(c.ImageBed.Endpoint) == "" {
		c.ImageBed.Endpoint = firstEnv("IMAGE_BED_ENDPOINT", "OBJECT_STORAGE_ENDPOINT", "S3_ENDPOINT")
	}
	if strings.TrimSpace(c.ImageBed.BasePath) == "" {
		c.ImageBed.BasePath = firstEnv("IMAGE_BED_BASE_PATH", "image-bed")
	}
	if strings.TrimSpace(c.ImageBed.UploadEnv) == "" {
		c.ImageBed.UploadEnv = firstEnv("IMAGE_BED_UPLOAD_ENV", "dev")
	}
	if len(c.ImageBed.AllowedMimePrefixes) == 0 {
		c.ImageBed.AllowedMimePrefixes = []string{
			"image/",
			"text/",
			"application/pdf",
			"application/json",
		}
	}
}

// ObjectStorageUploadEnv 返回富文本物料上传 S3 路径中的 env 段。
// 优先级：ObjectStorage.UploadEnv（非空直接用）→ 归一化 RestConf.Mode → "dev"。
// 归一化规则：pro/prod/production/release → "prod"；pre/staging/gray/canary/preview → "pre"；
// test/testing/qa → "test"；dev/development/local 与空 → "dev"；其它原样小写。
func (c *Config) ObjectStorageUploadEnv() string {
	if c == nil {
		return "dev"
	}
	if v := strings.ToLower(strings.TrimSpace(c.ObjectStorage.UploadEnv)); v != "" {
		return v
	}
	return NormalizeUploadEnvSegment(c.Mode)
}

// ObjectStorageS3BaseURL 返回富文本物料上传响应 URL 用的公网域名前缀。
// 优先级：ObjectStorage.S3BaseUrl（非空直接用）→ ObjectStorage.BaseURL（兜底）→ ""。
// 与 BaseURL 区别：BaseURL 同时被 S3 SDK 拿去当 Endpoint 兜底，
// 而 S3BaseUrl 是显式只用于拼响应 URL 的"对外域名"，与 SDK 走哪个 endpoint 解耦。
func (c *Config) ObjectStorageS3BaseURL() string {
	if c == nil {
		return ""
	}
	if v := strings.TrimSpace(c.ObjectStorage.S3BaseUrl); v != "" {
		return v
	}
	return strings.TrimSpace(c.ObjectStorage.BaseURL)
}

// NormalizeUploadEnvSegment 把 RestConf.Mode 归一化为 S3 路径友好的 env 短码。
func NormalizeUploadEnvSegment(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pro", "prod", "production", "release":
		return "prod"
	case "pre", "staging", "gray", "canary", "preview":
		return "pre"
	case "test", "testing", "qa":
		return "test"
	case "dev", "development", "local", "":
		return "dev"
	default:
		return strings.ToLower(strings.TrimSpace(mode))
	}
}

// NormalizeObjectStorage fills object-storage config from environment variables.
// S3 credentials are resolved by the AWS SDK; static keys apply only to COS.
func (c *Config) NormalizeObjectStorage() {
	if c == nil {
		return
	}
	if value, ok := firstEnvBool("OBJECT_STORAGE_ENABLED", "COS_ENABLED", "S3_ENABLED"); ok {
		c.ObjectStorage.Enabled = value
	}
	if strings.TrimSpace(c.ObjectStorage.Provider) == "" {
		c.ObjectStorage.Provider = firstEnv("OBJECT_STORAGE_PROVIDER", "COS_PROVIDER")
	}
	if strings.TrimSpace(c.ObjectStorage.Bucket) == "" {
		c.ObjectStorage.Bucket = firstEnv("COS_BUCKET", "S3_BUCKET")
	}
	if strings.TrimSpace(c.ObjectStorage.Region) == "" {
		c.ObjectStorage.Region = firstEnv("COS_REGION", "S3_REGION", "AWS_REGION")
	}
	if strings.TrimSpace(c.ObjectStorage.Endpoint) == "" {
		c.ObjectStorage.Endpoint = firstEnv("COS_ENDPOINT", "S3_ENDPOINT")
	}
	if strings.TrimSpace(c.ObjectStorage.BasePath) == "" {
		c.ObjectStorage.BasePath = firstEnv("COS_BASE_PATH", "S3_BASE_PATH")
	}
	if strings.TrimSpace(c.ObjectStorage.Provider) == "" {
		if firstEnv("COS_BUCKET", "COS_SECRET_ID") != "" {
			c.ObjectStorage.Provider = "cos"
		} else if strings.TrimSpace(c.ObjectStorage.Bucket) != "" {
			c.ObjectStorage.Provider = "s3"
		}
	}
	if strings.EqualFold(strings.TrimSpace(c.ObjectStorage.Provider), "cos") {
		if strings.TrimSpace(c.ObjectStorage.AccessKey) == "" {
			c.ObjectStorage.AccessKey = firstEnv("COS_SECRET_ID")
		}
		if strings.TrimSpace(c.ObjectStorage.SecretKey) == "" {
			c.ObjectStorage.SecretKey = firstEnv("COS_SECRET_KEY")
		}
	}
	if !c.ObjectStorage.Enabled && strings.TrimSpace(c.ObjectStorage.Bucket) != "" && strings.TrimSpace(c.ObjectStorage.Provider) != "" {
		c.ObjectStorage.Enabled = true
	}
	if value, ok := firstEnvBool("DOCUMENT_WRITE_OBJECT_ENABLED"); ok {
		c.StorageMigration.DocumentWriteObjectEnabled = value
	}
	if value, ok := firstEnvBool("DOCUMENT_READ_OBJECT_ENABLED"); ok {
		c.StorageMigration.DocumentReadObjectEnabled = value
	}
	if value, ok := firstEnvBool("SKILL_UPLOAD_OBJECT_ENABLED"); ok {
		c.StorageMigration.SkillUploadObjectEnabled = value
	}
	if value, ok := firstEnvBool("SKILL_READ_OBJECT_ENABLED"); ok {
		c.StorageMigration.SkillReadObjectEnabled = value
	}
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func firstEnvBool(keys ...string) (bool, bool) {
	for _, key := range keys {
		value, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "1", "true", "yes", "on":
			return true, true
		case "0", "false", "no", "off":
			return false, true
		}
	}
	return false, false
}
